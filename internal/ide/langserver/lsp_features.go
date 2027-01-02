package langserver

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/workspace"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

const (
	maxLocationResults        = 500
	maxWorkspaceSymbolResults = 200
	maxCompletionItems        = 300
)

var locationMethods = map[string]string{
	"definition":     "textDocument/definition",
	"typeDefinition": "textDocument/typeDefinition",
	"implementation": "textDocument/implementation",
	"references":     "textDocument/references",
	plainReferences:  "textDocument/references",
}

// plainReferences are references without their usage, for who only counts or lists them: classifying costs requests.
const plainReferences = "plainReferences"

func withRequestTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, defaultRequestTimeout)
}

func positionParams(document trackedDocument, line, column int) lsp.TextDocumentPositionParams {
	return lsp.TextDocumentPositionParams{TextDocument: lsp.TextDocumentIdentifier{URI: document.uri}, Position: lspPosition(line, column)}
}

// Completion restituisce i suggerimenti gopls per il buffer sincronizzato, inclusi gli import automatici.
func (m *LSPManager) Completion(ctx context.Context, sessionID SessionID, documentID DocumentID, line, column int) (CompletionResult, error) {
	document, process, err := m.snapshot(sessionID, documentID)
	if err != nil {
		return CompletionResult{}, err
	}
	ctx, cancel := withRequestTimeout(ctx)
	defer cancel()
	state, _ := m.forDocument(sessionID, documentID)
	if fallback := state.completionFallback(process); fallback != nil {
		items := fallback(ctx, lsp.CompletionRequest{Path: document.path, Text: document.text, Position: lspPosition(line, column), OpenTexts: m.openTexts(state)})
		if err := ctx.Err(); err != nil {
			return CompletionResult{}, err
		}
		return completionResult(document.version, lsp.CompletionList{Items: items}), nil
	}
	var raw jsonv1.RawMessage
	if err := process.conn.CallLatest(ctx, document.uri, "textDocument/completion", positionParams(document, line, column), &raw); err != nil {
		return CompletionResult{}, err
	}
	list := lsp.CompletionList{}
	if len(raw) > 0 && raw[0] == '[' {
		_ = json.Unmarshal(raw, &list.Items)
	} else if len(raw) > 0 {
		_ = json.Unmarshal(raw, &list)
	}
	return completionResult(document.version, list), nil
}

// completionFallback is the adapter's own completion, nil when the server offers one: the server wins.
func (s *lspSession) completionFallback(process *serverProcess) func(context.Context, lsp.CompletionRequest) []lsp.CompletionItem {
	if s == nil || providerEnabled(process.capabilities.CompletionProvider) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.options.CompletionFallback
}

// openTexts returns the open documents of the language of state in its session, by path: a language with
// one server per unit keeps them in several states.
func (m *LSPManager) openTexts(state *lspSession) map[string]string {
	texts := map[string]string{}
	for _, unit := range m.statesOf(state.id, state.language) {
		unit.mu.Lock()
		for _, document := range unit.documents {
			texts[document.path] = document.text
		}
		unit.mu.Unlock()
	}
	return texts
}

func completionResult(version int, list lsp.CompletionList) CompletionResult {
	result := CompletionResult{Version: version, Incomplete: list.IsIncomplete, Items: make([]CompletionEntry, 0, min(len(list.Items), maxCompletionItems))}
	for _, item := range list.Items {
		if len(result.Items) == maxCompletionItems {
			result.Incomplete = true
			break
		}
		result.Items = append(result.Items, completionEntry(item))
	}
	return result
}

func completionEntry(item lsp.CompletionItem) CompletionEntry {
	entry := CompletionEntry{
		Label: item.Label, Kind: item.Kind, Detail: item.Detail, Documentation: markupText(item.Documentation),
		SortText: item.SortText, FilterText: item.FilterText, InsertText: item.InsertText, Snippet: item.InsertTextFormat == 2,
		AdditionalEdits: editorEdits(item.AdditionalTextEdits), Preselect: item.Preselect, Deprecated: item.Deprecated,
	}
	for _, tag := range item.Tags {
		entry.Deprecated = entry.Deprecated || tag == 1
	}
	if item.TextEdit != nil {
		replace := editorRange(item.TextEdit.Range)
		entry.Range = &replace
		entry.InsertText = item.TextEdit.NewText
	}
	if entry.InsertText == "" {
		entry.InsertText = item.Label
	}
	return entry
}

// Hover restituisce la documentazione Markdown del simbolo sotto il cursore.
func (m *LSPManager) Hover(ctx context.Context, sessionID SessionID, documentID DocumentID, line, column int) (HoverResult, error) {
	document, process, err := m.snapshot(sessionID, documentID)
	if err != nil {
		return HoverResult{}, err
	}
	ctx, cancel := withRequestTimeout(ctx)
	defer cancel()
	var hover *lsp.Hover
	if err := process.conn.CallLatest(ctx, document.uri, "textDocument/hover", positionParams(document, line, column), &hover); err != nil {
		return HoverResult{}, err
	}
	result := HoverResult{Version: document.version}
	if hover == nil {
		return result, nil
	}
	result.Markdown = hover.Contents.Value
	if hover.Range != nil {
		value := editorRange(*hover.Range)
		result.Range = &value
	}
	return result, nil
}

// SignatureHelp restituisce le firme della chiamata sotto il cursore con il parametro attivo.
func (m *LSPManager) SignatureHelp(ctx context.Context, sessionID SessionID, documentID DocumentID, line, column int) (SignatureResult, error) {
	document, process, err := m.snapshot(sessionID, documentID)
	if err != nil {
		return SignatureResult{}, err
	}
	ctx, cancel := withRequestTimeout(ctx)
	defer cancel()
	var help *lsp.SignatureHelp
	if err := process.conn.CallLatest(ctx, document.uri, "textDocument/signatureHelp", positionParams(document, line, column), &help); err != nil {
		return SignatureResult{}, err
	}
	result := SignatureResult{Version: document.version, Signatures: []SignatureEntry{}}
	if help == nil {
		return result, nil
	}
	result.ActiveSignature = help.ActiveSignature
	result.ActiveParameter = help.ActiveParameter
	for _, signature := range help.Signatures {
		entry := SignatureEntry{Label: signature.Label, Documentation: markupText(signature.Documentation), Parameters: []SignatureParameter{}}
		for _, parameter := range signature.Parameters {
			entry.Parameters = append(entry.Parameters, SignatureParameter{
				Label: parameterLabel(signature.Label, parameter.Label), Documentation: markupText(parameter.Documentation),
			})
		}
		result.Signatures = append(result.Signatures, entry)
	}
	return result, nil
}

// Locations esegue definition, typeDefinition, implementation o references con anteprima della riga.
func (m *LSPManager) Locations(ctx context.Context, sessionID SessionID, documentID DocumentID, kind string, line, column int) ([]EditorLocation, error) {
	method, ok := locationMethods[kind]
	if !ok {
		return nil, fmt.Errorf("unsupported navigation type")
	}
	document, process, err := m.snapshot(sessionID, documentID)
	if err != nil {
		return nil, err
	}
	state, _ := m.forDocument(sessionID, documentID)
	position := lspPosition(line, column)
	requestCtx, cancel := withRequestTimeout(ctx)
	defer cancel()
	params := locationParams(kind, document, position)
	var locations []lsp.Location
	if fallback := state.referencesFallback(process); method == locationMethods["references"] && fallback != nil {
		locations, err = state.fallbackReferences(ctx, m.referencesRequest(state, document, position), fallback)
	} else {
		locations, err = process.locations(requestCtx, method, params)
	}
	if err != nil {
		return nil, err
	}
	if fallback := state.options.DefinitionFallback; len(locations) == 0 && kind == "definition" && fallback != nil {
		locations = fallback(ctx, document.text, position)
	}
	if len(locations) > maxLocationResults {
		locations = locations[:maxLocationResults]
	}
	result := m.editorLocations(state, locations)
	if kind == "references" {
		classifyUsages(m.languages, result, func(location EditorLocation) string { return m.documentText(state, location.URI, location.Path) })
		if state.options.ClassifyUsagesByHighlight {
			edited := func() bool { return state.documentVersion(documentID) != document.version }
			classifyUsagesByHighlight(requestCtx, referencesRequest{process.conn, params, edited}, result)
		}
	}
	return result, nil
}

func decodeLocations(raw jsonv1.RawMessage) []lsp.Location {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if raw[0] == '{' {
		var single lsp.Location
		if json.Unmarshal(raw, &single) == nil {
			return []lsp.Location{single}
		}
		return nil
	}
	var entries []jsonv1.RawMessage
	if json.Unmarshal(raw, &entries) != nil {
		return nil
	}
	locations := make([]lsp.Location, 0, len(entries))
	for _, entry := range entries {
		var link lsp.LocationLink
		if json.Unmarshal(entry, &link) == nil && link.TargetURI != "" {
			locations = append(locations, lsp.Location{URI: link.TargetURI, Range: link.TargetSelectionRange})
			continue
		}
		var location lsp.Location
		if json.Unmarshal(entry, &location) == nil && location.URI != "" {
			locations = append(locations, location)
		}
	}
	return locations
}

func (m *LSPManager) editorLocations(state *lspSession, locations []lsp.Location) []EditorLocation {
	texts := map[string]string{}
	result := make([]EditorLocation, 0, len(locations))
	for _, location := range locations {
		path := PathFromURI(location.URI)
		if path == "" {
			path = m.virtualDocumentPath(state, location.URI)
		}
		text, ok := texts[location.URI]
		if !ok {
			text = m.documentText(state, location.URI, path)
			texts[location.URI] = text
		}
		relative := relativeWithin(state.root, path)
		result = append(result, EditorLocation{
			URI: location.URI, Path: path, RelativePath: relative, External: relative == "",
			Range: editorRange(location.Range), Preview: strings.TrimSpace(lsp.LineText(text, location.Range.Start.Line)),
		})
	}
	sort.SliceStable(result, func(left, right int) bool {
		if result[left].Path != result[right].Path {
			return result[left].Path < result[right].Path
		}
		return result[left].Range.StartLine < result[right].Range.StartLine
	})
	return result
}

// documentText preferisce il buffer sincronizzato al contenuto su disco.
func (m *LSPManager) documentText(state *lspSession, uri, path string) string {
	state.mu.Lock()
	if id, ok := state.lookupDocument(uri); ok {
		text := state.documents[id].text
		state.mu.Unlock()
		return text
	}
	state.mu.Unlock()
	text, _, _, err := workspace.ReadTextFile(path)
	if err != nil {
		return ""
	}
	return text
}

// DocumentSymbols restituisce la struttura gerarchica del file.
func (m *LSPManager) DocumentSymbols(ctx context.Context, sessionID SessionID, documentID DocumentID) ([]SymbolNode, int, error) {
	document, process, err := m.snapshot(sessionID, documentID)
	if err != nil {
		return nil, 0, err
	}
	ctx, cancel := withRequestTimeout(ctx)
	defer cancel()
	var symbols []lsp.DocumentSymbol
	// Not CallLatest: Structure, Code Vision and the gutter markers ask for the same file at the same
	// time, and each needs its answer. A newer request does not replace the one of another feature.
	if err := process.conn.Call(ctx, "textDocument/documentSymbol", map[string]any{"textDocument": lsp.TextDocumentIdentifier{URI: document.uri}}, &symbols); err != nil {
		return nil, 0, err
	}
	return symbolNodes(symbols), document.version, nil
}

func symbolNodes(symbols []lsp.DocumentSymbol) []SymbolNode {
	nodes := make([]SymbolNode, 0, len(symbols))
	for _, symbol := range symbols {
		nodes = append(nodes, SymbolNode{
			Name: symbol.Name, Detail: symbol.Detail, Kind: symbol.Kind, Range: editorRange(symbol.Range),
			SelectionRange: editorRange(symbol.SelectionRange), Children: symbolNodes(symbol.Children),
		})
	}
	return nodes
}

// WorkspaceSymbols cerca simboli in tutto il workspace della sessione, su ogni language server pronto.
// Un server che fallisce non nasconde i risultati degli altri; l'errore torna solo se nessuno risponde.
func (m *LSPManager) WorkspaceSymbols(ctx context.Context, sessionID SessionID, query string) ([]WorkspaceSymbol, error) {
	servers := m.readyServers(sessionID)
	if len(servers) == 0 {
		return nil, fmt.Errorf("no language server ready for this session")
	}
	type symbolResponse struct {
		server  readyServer
		symbols []lsp.SymbolInformation
		err     error
	}
	responses := make([]symbolResponse, len(servers))
	var requests sync.WaitGroup
	for index, server := range servers {
		requests.Add(1)
		go func(index int, server readyServer) {
			defer requests.Done()
			requestCtx, cancel := withRequestTimeout(ctx)
			defer cancel()
			responses[index].server = server
			responses[index].err = server.process.conn.Call(requestCtx, "workspace/symbol", map[string]string{"query": query}, &responses[index].symbols)
		}(index, server)
	}
	requests.Wait()
	converted := make([]WorkspaceSymbol, 0)
	var failure error
	answered := false
	for _, response := range responses {
		if response.err != nil {
			failure = response.err
			continue
		}
		answered = true
		for _, symbol := range response.symbols {
			if len(converted) >= maxWorkspaceSymbolResults {
				break
			}
			path := PathFromURI(symbol.Location.URI)
			relative := relativeWithin(response.server.state.root, path)
			converted = append(converted, WorkspaceSymbol{
				Name: symbol.Name, Kind: symbol.Kind, Container: symbol.ContainerName,
				Location: EditorLocation{URI: symbol.Location.URI, Path: path, RelativePath: relative, External: relative == "", Range: editorRange(symbol.Location.Range)},
			})
		}
	}
	if !answered {
		return nil, failure
	}
	return converted, nil
}

type readyServer struct {
	state   *lspSession
	process *serverProcess
}

// readyServers restituisce i language server pronti della sessione, in ordine di linguaggio.
func (m *LSPManager) readyServers(sessionID SessionID) []readyServer {
	result := make([]readyServer, 0, 1)
	for _, state := range m.servers(sessionID) {
		state.mu.Lock()
		if state.process != nil && state.status.State == LanguageServerReady {
			result = append(result, readyServer{state: state, process: state.process})
		}
		state.mu.Unlock()
	}
	return result
}

// Format restituisce gli edit di formattazione gopls/gofmt per il buffer corrente.
func (m *LSPManager) Format(ctx context.Context, sessionID SessionID, documentID DocumentID) ([]EditorTextEdit, int, error) {
	document, process, err := m.snapshot(sessionID, documentID)
	if err != nil {
		return nil, 0, err
	}
	ctx, cancel := withRequestTimeout(ctx)
	defer cancel()
	var edits []lsp.TextEdit
	params := map[string]any{"textDocument": lsp.TextDocumentIdentifier{URI: document.uri}, "options": map[string]any{"tabSize": 4, "insertSpaces": false}}
	if err := process.conn.Call(ctx, "textDocument/formatting", params, &edits); err != nil {
		return nil, 0, err
	}
	return editorEdits(edits), document.version, nil
}

// CodeActions elenca quick fix, refactoring e azioni sorgente disponibili per l'intervallo (meno le
// HiddenCodeActionKinds del server).
func (m *LSPManager) CodeActions(ctx context.Context, sessionID SessionID, documentID DocumentID, selection EditorRange, only []string) ([]CodeActionEntry, error) {
	document, process, err := m.snapshot(sessionID, documentID)
	if err != nil {
		return nil, err
	}
	state, _ := m.forDocument(sessionID, documentID)
	requested := lsp.Range{Start: lspPosition(selection.StartLine, selection.StartColumn), End: lspPosition(selection.EndLine, selection.EndColumn)}
	actionContext := map[string]any{"diagnostics": m.overlappingDiagnostics(state, document.uri, requested)}
	if len(only) > 0 {
		actionContext["only"] = only
	}
	params := map[string]any{"textDocument": lsp.TextDocumentIdentifier{URI: document.uri}, "range": requested, "context": actionContext}
	requestCtx, cancel := withRequestTimeout(ctx)
	defer cancel()
	var raw []jsonv1.RawMessage
	if err := process.conn.Call(requestCtx, "textDocument/codeAction", params, &raw); err != nil {
		return nil, err
	}
	entries := make([]CodeActionEntry, 0, len(raw))
	state.mu.Lock()
	if len(state.codeActions) > maxCodeActionCacheItems {
		state.codeActions = make(map[string]lsp.CodeAction)
	}
	for _, item := range raw {
		var action lsp.CodeAction
		if json.Unmarshal(item, &action) != nil {
			// A bare Command (allowed by LSP) has a string "command": it does not decode as a CodeAction.
			var command lsp.Command
			if json.Unmarshal(item, &command) != nil || command.Command == "" {
				continue
			}
			action = lsp.CodeAction{Title: command.Title, Command: &command}
		}
		if action.Title == "" || lsp.MatchesKind(action.Kind, state.options.HiddenCodeActionKinds) {
			continue
		}
		if action.Edit == nil && action.Command == nil && len(action.Data) == 0 {
			continue
		}
		id := workspace.NewID("action")
		state.codeActions[id] = action
		entry := CodeActionEntry{ID: id, Title: action.Title, Kind: action.Kind, Preferred: action.IsPreferred}
		if action.Disabled != nil {
			entry.Disabled = action.Disabled.Reason
		}
		entries = append(entries, entry)
	}
	state.mu.Unlock()
	return entries, nil
}

// ResolveCodeAction calcola le modifiche dell'azione come anteprima transazionale, senza scrivere file.
func (m *LSPManager) ResolveCodeAction(ctx context.Context, sessionID SessionID, actionID string) (WorkspaceChange, error) {
	// L'azione è nella cache del server che l'ha proposta.
	var (
		state   *lspSession
		process *serverProcess
		action  lsp.CodeAction
		found   bool
	)
	for _, server := range m.readyServers(sessionID) {
		server.state.mu.Lock()
		action, found = server.state.codeActions[actionID]
		delete(server.state.codeActions, actionID)
		server.state.mu.Unlock()
		if found {
			state, process = server.state, server.process
			break
		}
	}
	if !found {
		return WorkspaceChange{}, fmt.Errorf("action no longer available: request it again")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*defaultRequestTimeout)
	defer cancel()
	if action.Edit == nil && len(action.Data) > 0 {
		var resolved lsp.CodeAction
		if err := process.conn.Call(ctx, "codeAction/resolve", action, &resolved); err != nil {
			return WorkspaceChange{}, err
		}
		action.Edit = resolved.Edit
		if resolved.Command != nil {
			action.Command = resolved.Command
		}
	}
	if action.Edit != nil {
		return m.workspaceChange(state, action.Title, *action.Edit)
	}
	if action.Command == nil {
		return WorkspaceChange{Label: action.Title, Files: []FileChange{}}, nil
	}
	return m.executeCommand(ctx, state, process, action.Title, *action.Command)
}

const maxSignatureItems = 64

func signatureArguments(indexes []int) ([]int, error) {
	if len(indexes) > maxSignatureItems {
		return nil, fmt.Errorf("troppi parametri nella nuova firma")
	}
	for _, index := range indexes {
		if index < 0 || index >= maxSignatureItems {
			return nil, fmt.Errorf("invalid parameter index: %d", index)
		}
	}
	return append([]int{}, indexes...), nil
}

// ChangeSignature riscrive la firma della funzione sotto il cursore e tutte le chiamate con
// gopls.change_signature. params e results sono gli indici dei campi attuali nel nuovo ordine:
// un indice assente rimuove il campo. gopls non sa ancora aggiungere parametri nuovi.
func (m *LSPManager) ChangeSignature(ctx context.Context, sessionID SessionID, documentID DocumentID, caret EditorRange, params, results []int) (WorkspaceChange, error) {
	newParams, err := signatureArguments(params)
	if err != nil {
		return WorkspaceChange{}, err
	}
	newResults, err := signatureArguments(results)
	if err != nil {
		return WorkspaceChange{}, err
	}
	document, process, err := m.snapshot(sessionID, documentID)
	if err != nil {
		return WorkspaceChange{}, err
	}
	state, _ := m.forDocument(sessionID, documentID)
	state.mu.Lock()
	command := state.options.ChangeSignatureCommand
	state.mu.Unlock()
	if command == "" {
		return WorkspaceChange{}, fmt.Errorf("the language server cannot change signatures")
	}
	location := lsp.Location{URI: document.uri, Range: lsp.Range{Start: lspPosition(caret.StartLine, caret.StartColumn), End: lspPosition(caret.EndLine, caret.EndColumn)}}
	argument, err := jsonutil.Marshal(map[string]any{"Location": location, "NewParams": newParams, "NewResults": newResults, "ResolveEdits": false})
	if err != nil {
		return WorkspaceChange{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*defaultRequestTimeout)
	defer cancel()
	return m.executeCommand(ctx, state, process, "Change Signature", lsp.Command{Command: command, Arguments: []jsonv1.RawMessage{argument}})
}

// executeCommand esegue un comando gopls e raccoglie gli workspace/applyEdit emessi durante l'esecuzione.
func (m *LSPManager) executeCommand(ctx context.Context, state *lspSession, process *serverProcess, label string, command lsp.Command) (WorkspaceChange, error) {
	state.mu.Lock()
	state.applyEdits = nil
	state.mu.Unlock()
	params := map[string]any{"command": command.Command, "arguments": command.Arguments}
	if err := process.conn.Call(ctx, "workspace/executeCommand", params, nil); err != nil {
		return WorkspaceChange{}, err
	}
	state.mu.Lock()
	collected := state.applyEdits
	state.applyEdits = nil
	state.mu.Unlock()
	merged := lsp.WorkspaceEdit{Changes: map[string][]lsp.TextEdit{}}
	for _, edit := range collected {
		changes, created, renamed, ok := edit.Normalize()
		if !ok {
			return WorkspaceChange{}, fmt.Errorf("the action requires unsupported file operations (deleting or overwriting files)")
		}
		for _, uri := range created {
			operation, _ := jsonutil.Marshal(map[string]string{"kind": "create", "uri": uri})
			merged.DocumentChanges = append(merged.DocumentChanges, operation)
		}
		for from, to := range renamed {
			operation, _ := jsonutil.Marshal(map[string]string{"kind": "rename", "oldUri": from, "newUri": to})
			merged.DocumentChanges = append(merged.DocumentChanges, operation)
		}
		for uri, edits := range changes {
			merged.Changes[uri] = append(merged.Changes[uri], edits...)
		}
	}
	return m.workspaceChange(state, label, merged)
}

func (m *LSPManager) overlappingDiagnostics(state *lspSession, uri string, requested lsp.Range) []lsp.Diagnostic {
	state.mu.Lock()
	defer state.mu.Unlock()
	result := []lsp.Diagnostic{}
	for _, diagnostic := range state.diagnostics[uri] {
		if diagnostic.Range.End.Line < requested.Start.Line || diagnostic.Range.Start.Line > requested.End.Line {
			continue
		}
		result = append(result, diagnostic)
	}
	return result
}

// workspaceChange applica in memoria gli edit a buffer sincronizzati o file su disco, confinati al progetto.
func (m *LSPManager) workspaceChange(state *lspSession, label string, edit lsp.WorkspaceEdit) (WorkspaceChange, error) {
	changes, created, renamed, ok := edit.Normalize()
	if !ok {
		return WorkspaceChange{}, fmt.Errorf("the change requires unsupported file operations (deleting or overwriting files)")
	}
	result := WorkspaceChange{Label: label, Files: make([]FileChange, 0, len(changes))}
	for uri, edits := range changes {
		path := PathFromURI(uri)
		relative := relativeWithin(state.root, path)
		if relative == "" {
			return WorkspaceChange{}, fmt.Errorf("change outside the project rejected: %s", path)
		}
		isNew := slices.Contains(created, uri)
		if _, err := os.Lstat(path); isNew && err == nil {
			return WorkspaceChange{}, fmt.Errorf("%s already exists: the change does not overwrite it", relative)
		}
		renamedTo, err := renameTarget(state.root, path, renamed[uri])
		if err != nil {
			return WorkspaceChange{}, err
		}
		text := ""
		if !isNew {
			text = m.documentText(state, uri, path)
		}
		updated, err := lsp.ApplyEdits(text, edits)
		if err != nil {
			return WorkspaceChange{}, fmt.Errorf("%s: %w", relative, err)
		}
		state.mu.Lock()
		documentID := state.documentIDFor(uri)
		state.mu.Unlock()
		result.Files = append(result.Files, FileChange{URI: uri, Path: path, RelativePath: relative, DocumentID: documentID, Edits: editorEdits(edits), NewContent: updated, OriginalContent: text, Created: isNew, RenamedTo: renamedTo})
	}
	sort.Slice(result.Files, func(left, right int) bool { return result.Files[left].RelativePath < result.Files[right].RelativePath })
	return result, nil
}

// markupText estrae il testo da una documentazione LSP (stringa o MarkupContent).
func markupText(raw jsonv1.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var markup lsp.MarkupContent
	if json.Unmarshal(raw, &markup) == nil {
		return markup.Value
	}
	return ""
}

// parameterLabel risolve l'etichetta del parametro, espressa come stringa o come offset UTF-16 nella firma.
func parameterLabel(signature string, raw jsonv1.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var offsets [2]int
	if json.Unmarshal(raw, &offsets) != nil {
		return ""
	}
	units := utf16.Encode([]rune(signature))
	if offsets[0] < 0 || offsets[1] > len(units) || offsets[0] > offsets[1] {
		return ""
	}
	return string(utf16.Decode(units[offsets[0]:offsets[1]]))
}
