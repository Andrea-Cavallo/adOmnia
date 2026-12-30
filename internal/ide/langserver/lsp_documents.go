package langserver

import (
	"fmt"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/workspace"
)

// ErrStaleDocumentVersion indica una modifica con versione non successiva a quella già sincronizzata.
var ErrStaleDocumentVersion = fmt.Errorf("versione documento obsoleta")

// TrackDocument registra un documento aperto e lo invia al language server del suo linguaggio se attivo;
// i file che nessun linguaggio registrato riconosce vengono ignorati.
func (m *LSPManager) TrackDocument(session Session, document Document, text string, readOnly bool) {
	owner, languageID, ok := m.languages.ForPath(document.Path)
	if !ok {
		return
	}
	unitRoot := ""
	if m.unitServerLanguage(owner.ID()) {
		unitRoot = m.serverRootForPath(session, owner.ID(), document.Path)
	}
	state := m.ensureUnit(session, owner.ID(), unitRoot)
	unlockLifecycle := lockLifecycleUnlessLaunching(state)
	state.documentsMu.Lock()
	state.mu.Lock()
	state.idleEpoch++
	resume := state.suspended

	if _, exists := state.documents[document.ID]; exists {
		state.mu.Unlock()
		state.documentsMu.Unlock()
		unlockLifecycle()
		if resume {
			m.resumeSuspended(state, true)
		} else {
			m.armIdle(state)
		}
		return
	}
	if original, ok := state.virtualURIs[document.Path]; ok {
		document.URI = original
	}
	tracked := &trackedDocument{id: document.ID, uri: document.URI, path: document.Path, languageID: languageID, version: 1, text: text, readOnly: readOnly}
	state.documents[document.ID] = tracked
	state.byURI[document.URI] = document.ID
	process := state.synced
	state.mu.Unlock()
	if process != nil {
		_ = process.conn.Notify("textDocument/didOpen", map[string]any{"textDocument": lsp.TextDocumentItem{URI: tracked.uri, LanguageID: languageID, Version: 1, Text: text}})
	}
	state.documentsMu.Unlock()
	unlockLifecycle()
	if resume {
		m.resumeSuspended(state, true)
		return
	}
	m.armIdle(state)
}

// lockLifecycleUnlessLaunching takes the lifecycle lock, except while the server is launching: startState
// holds it through the whole initialize handshake, which on a project never built (JDT LS import,
// rust-analyzer) lasts minutes, and the file must open right away. Skipping it is safe there: no suspend or
// stop can run meanwhile, and reopenDocuments sends the document once the handshake ends.
func lockLifecycleUnlessLaunching(state *lspSession) (unlock func()) {
	state.mu.Lock()
	launching := state.launching
	state.mu.Unlock()
	if launching {
		return func() {}
	}
	state.lifecycle.Lock()
	return state.lifecycle.Unlock
}

// UpdateDocument sincronizza il buffer non salvato; versioni non crescenti vengono rifiutate come obsolete.
func (m *LSPManager) UpdateDocument(sessionID SessionID, documentID DocumentID, version int, text string) error {
	if int64(len(text)) > workspace.MaxDocumentBytes {
		return fmt.Errorf("document too large to synchronize")
	}
	state, ok := m.forDocument(sessionID, documentID)
	if !ok {
		return nil
	}
	state.documentsMu.Lock()
	defer state.documentsMu.Unlock()
	state.mu.Lock()
	tracked, ok := state.documents[documentID]
	if !ok {
		state.mu.Unlock()
		return nil
	}
	if tracked.readOnly {
		state.mu.Unlock()
		return fmt.Errorf("documento in sola lettura")
	}
	if version <= tracked.version {
		state.mu.Unlock()
		return ErrStaleDocumentVersion
	}
	before := tracked.text
	tracked.version = version
	tracked.text = text
	tracked.unsettled = true
	uri := tracked.uri
	process := state.synced
	state.mu.Unlock()
	if process == nil {
		return nil
	}
	process.conn.CancelDocument(uri)
	if process.syncKind == 0 {
		return nil
	}
	change := lsp.ContentChange{Text: text}
	if process.syncKind == 2 {
		change = lsp.IncrementalChange(before, text)
	}
	return process.conn.Notify("textDocument/didChange", map[string]any{
		"textDocument":   lsp.VersionedTextDocumentIdentifier{URI: uri, Version: version},
		"contentChanges": []lsp.ContentChange{change},
	})
}

// DocumentSaved notifica a gopls il salvataggio del documento.
func (m *LSPManager) DocumentSaved(sessionID SessionID, documentID DocumentID) {
	state, ok := m.forDocument(sessionID, documentID)
	if !ok {
		return
	}
	state.mu.Lock()
	tracked, ok := state.documents[documentID]
	process := state.synced
	state.mu.Unlock()
	if ok && process != nil {
		_ = process.conn.Notify("textDocument/didSave", map[string]any{"textDocument": lsp.TextDocumentIdentifier{URI: tracked.uri}})
	}
}

// UntrackDocument chiude il documento lato gopls e lo dimentica.
func (m *LSPManager) UntrackDocument(sessionID SessionID, documentID DocumentID) {
	state, ok := m.forDocument(sessionID, documentID)
	if !ok {
		return
	}
	state.documentsMu.Lock()
	defer state.documentsMu.Unlock()
	state.mu.Lock()
	tracked, ok := state.documents[documentID]
	if ok {
		delete(state.documents, documentID)
		delete(state.byURI, tracked.uri)
	}
	process := state.synced
	state.mu.Unlock()
	if ok && process != nil {
		process.conn.CancelDocument(tracked.uri)
		_ = process.conn.Notify("textDocument/didClose", map[string]any{"textDocument": lsp.TextDocumentIdentifier{URI: tracked.uri}})
	}
	m.armIdle(state)
}

// snapshot restituisce una copia del documento e la connessione del server che lo possiede;
// errore se il server non è pronto.
// DocumentSnapshot restituisce path, languageId, testo e versione di un documento sincronizzato
// con un language server. Serve ai fallback che lavorano sul buffer (formattazione esterna).
func (m *LSPManager) DocumentSnapshot(sessionID SessionID, documentID DocumentID) (path, languageID, text string, version int, ok bool) {
	document, _, err := m.snapshot(sessionID, documentID)
	if err != nil {
		return "", "", "", 0, false
	}
	return document.path, document.languageID, document.text, document.version, true
}

func (m *LSPManager) snapshot(sessionID SessionID, documentID DocumentID) (trackedDocument, *serverProcess, error) {
	state, ok := m.forDocument(sessionID, documentID)
	if !ok {
		return trackedDocument{}, nil, fmt.Errorf("document not synchronized with a language server")
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	document, exists := state.documents[documentID]
	if !exists {
		return trackedDocument{}, nil, fmt.Errorf("document no longer synchronized with a language server")
	}
	if state.process == nil || state.status.State != LanguageServerReady {
		return trackedDocument{}, nil, fmt.Errorf("%s is not ready", state.options.DisplayName())
	}
	return *document, state.process, nil
}

func PathFromURI(uri string) string { return lsp.PathFromFileURI(uri) }

// relativeWithin restituisce il percorso relativo con "/" se path è dentro root, altrimenti stringa vuota.
func relativeWithin(root, path string) string { return project.RelativeWithin(root, path) }

func editorRange(value lsp.Range) EditorRange {
	return EditorRange{
		StartLine: value.Start.Line + 1, StartColumn: value.Start.Character + 1,
		EndLine: value.End.Line + 1, EndColumn: value.End.Character + 1,
	}
}

func lspPosition(line, column int) lsp.Position {
	return lsp.Position{Line: max(0, line-1), Character: max(0, column-1)}
}

func editorEdits(edits []lsp.TextEdit) []EditorTextEdit {
	result := make([]EditorTextEdit, 0, len(edits))
	for _, edit := range edits {
		result = append(result, EditorTextEdit{Range: editorRange(edit.Range), Text: edit.NewText})
	}
	return result
}

// NotifyWatchedFiles comunica a ogni language server della sessione i file cambiati su disco che
// osserva (WatchesFile) e che non sono aperti nell'editor.
func (m *LSPManager) NotifyWatchedFiles(sessionID SessionID, changes []DiskChange) {
	for _, state := range m.servers(sessionID) {
		state.mu.Lock()
		process := state.process
		ready := state.status.State == LanguageServerReady
		watches := state.options.WatchesFile
		events := make([]map[string]any, 0, len(changes))
		for _, change := range changes {
			uri := lsp.FileURI(change.Path)
			if _, open := state.byURI[uri]; open || watches == nil || !watches(change.Path) {
				continue
			}
			events = append(events, map[string]any{"uri": uri, "type": int(change.Kind)})
		}
		state.mu.Unlock()
		if process == nil || !ready || len(events) == 0 {
			continue
		}
		_ = process.conn.Notify("workspace/didChangeWatchedFiles", map[string]any{"changes": events})
	}
}

// normalizeDriveURI porta a minuscolo la lettera di unità di un URI file di Windows: rust-analyzer
// risponde con `file:///c:/...` ai documenti aperti come `file:///C:/...`, e va comunque riconosciuto
// lo stesso file (diagnostiche, modifiche di rename).
func normalizeDriveURI(uri string) string {
	if len(uri) > 10 && strings.HasPrefix(uri, "file:///") && uri[9] == ':' {
		return "file:///" + strings.ToLower(uri[8:9]) + uri[9:]
	}
	return uri
}

// lookupDocument trova il documento aperto per un URI riportato dal server. Chiamare con state.mu preso.
func (s *lspSession) lookupDocument(uri string) (DocumentID, bool) {
	if id, ok := s.byURI[uri]; ok {
		return id, true
	}
	normalized := normalizeDriveURI(uri)
	for known, id := range s.byURI {
		if normalizeDriveURI(known) == normalized {
			return id, true
		}
	}
	return "", false
}

// documentIDFor è lookupDocument senza il booleano: "" se il file non è aperto. Chiamare con state.mu preso.
func (s *lspSession) documentIDFor(uri string) DocumentID {
	id, _ := s.lookupDocument(uri)
	return id
}
