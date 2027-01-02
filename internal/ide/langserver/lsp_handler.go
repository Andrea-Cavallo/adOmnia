package langserver

import (
	"context"
	"crypto/sha256"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"sort"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

// initializationOptions runs without the state lock: an adapter may read its settings from disk.
func initializationOptions(state *lspSession) any {
	state.mu.Lock()
	spec := state.options
	state.mu.Unlock()
	if spec.InitializationOptionsAtLaunch != nil {
		return spec.InitializationOptionsAtLaunch()
	}
	return spec.InitializationOptions
}

func initializeParams(state *lspSession) map[string]any {
	options := initializationOptions(state)
	state.mu.Lock()
	defer state.mu.Unlock()
	resourceOperations := []string{}
	if state.options.FileOperations {
		resourceOperations = []string{"create", "rename", "delete"}
	}
	return map[string]any{
		"processId":             nil,
		"clientInfo":            map[string]any{"name": "adOmnia IDE"},
		"rootUri":               state.serverRootURI(),
		"workspaceFolders":      state.workspaceFolders(),
		"initializationOptions": options,
		"capabilities": map[string]any{
			"general": map[string]any{"positionEncodings": []string{"utf-16"}},
			"workspace": map[string]any{
				"applyEdit": true, "configuration": true, "workspaceFolders": true,
				"workspaceEdit": map[string]any{"documentChanges": true, "resourceOperations": resourceOperations},
				"symbol":        map[string]any{"dynamicRegistration": false},
			},
			"window": map[string]any{"workDoneProgress": true, "showMessage": map[string]any{}},
			"textDocument": map[string]any{
				"synchronization": map[string]any{"didSave": true, "willSave": false},
				"completion": map[string]any{
					"completionItem": map[string]any{
						"snippetSupport": true, "documentationFormat": []string{"markdown", "plaintext"},
						"deprecatedSupport": true, "preselectSupport": true, "tagSupport": map[string]any{"valueSet": []int{1}},
					},
					"contextSupport": true,
				},
				"hover":          map[string]any{"contentFormat": []string{"markdown", "plaintext"}},
				"signatureHelp":  map[string]any{"signatureInformation": map[string]any{"documentationFormat": []string{"markdown", "plaintext"}, "parameterInformation": map[string]any{"labelOffsetSupport": true}}},
				"definition":     map[string]any{"linkSupport": true},
				"typeDefinition": map[string]any{"linkSupport": true},
				"implementation": map[string]any{"linkSupport": true},
				"references":     map[string]any{},
				"documentSymbol": map[string]any{"hierarchicalDocumentSymbolSupport": true},
				"formatting":     map[string]any{},
				"rename":         map[string]any{"prepareSupport": true},
				"codeAction": map[string]any{
					"codeActionLiteralSupport": map[string]any{"codeActionKind": map[string]any{"valueSet": []string{
						"", "quickfix", "refactor", "refactor.extract", "refactor.inline", "refactor.rewrite", "source", "source.organizeImports", "source.fixAll",
					}}},
					"resolveSupport": map[string]any{"properties": []string{"edit"}},
					"dataSupport":    true, "isPreferredSupport": true, "disabledSupport": true,
				},
				"publishDiagnostics": map[string]any{"relatedInformation": true, "versionSupport": true},
				"documentHighlight":  map[string]any{},
				"callHierarchy":      map[string]any{},
				"typeHierarchy":      map[string]any{},
				"inlayHint":          map[string]any{},
				"semanticTokens": map[string]any{
					"requests":       map[string]any{"full": true, "range": false},
					"tokenTypes":     semanticTokenTypes,
					"tokenModifiers": semanticTokenModifiers,
					"formats":        []string{"relative"},
				},
			},
		},
	}
}

type lspHandler struct {
	manager *LSPManager
	session *lspSession
	process *serverProcess
}

// HandleNotification scarta i messaggi di processi del server non più correnti.
func (h *lspHandler) HandleNotification(method string, params jsonv1.RawMessage) {
	if !h.manager.isCurrent(h.session, h.process) {
		return
	}
	switch method {
	case "textDocument/publishDiagnostics":
		var report lsp.PublishDiagnosticsParams
		if json.Unmarshal(params, &report) == nil {
			h.manager.publishDiagnostics(h.session, report)
			h.manager.repairDiagnostics(h.session, report)
		}
	case "window/logMessage", "window/showMessage":
		var message LanguageServerMessage
		if json.Unmarshal(params, &message) != nil {
			return
		}
		h.manager.appendLog(h.session, message.Message)
		if method == "window/showMessage" && message.Type <= 2 {
			h.manager.publish("lsp.message", h.session.id, string(h.session.id), message)
		}
	case "$/progress":
		h.manager.publishProgress(h.session, params)
	}
}

// sectionSettings risolve la sezione richiesta dentro le impostazioni: LSP chiede il sottoalbero
// della sezione (per Java `java` → il contenuto di `java`), non l'intero albero. Quando la sezione
// non è un cammino delle impostazioni vale la risposta intera: i server che ricevono già il
// contenuto della sezione (gopls, i server web) continuano a funzionare come prima.
func sectionSettings(settings any, section string) any {
	current := settings
	for part := range strings.SplitSeq(section, ".") {
		if part == "" {
			continue
		}
		object, ok := current.(map[string]any)
		if !ok {
			return settings
		}
		value, ok := object[part]
		if !ok {
			return settings
		}
		current = value
	}
	return current
}

// HandleRequest risponde alle richieste del server necessarie; workspace/applyEdit viene catturato per l'anteprima.
func (h *lspHandler) HandleRequest(_ context.Context, method string, params jsonv1.RawMessage) (any, error) {
	switch method {
	case "workspace/configuration":
		var request struct {
			Items []jsonv1.RawMessage `json:"items"`
		}
		_ = json.Unmarshal(params, &request)
		h.session.mu.Lock()
		configuration := h.session.options.Configuration
		h.session.mu.Unlock()
		var settings any
		if configuration != nil {
			settings = configuration()
		}
		result := make([]any, len(request.Items))
		for index, item := range request.Items {
			var entry struct {
				Section string `json:"section"`
			}
			_ = json.Unmarshal(item, &entry)
			result[index] = sectionSettings(settings, entry.Section)
		}
		return result, nil
	case "window/workDoneProgress/create", "client/registerCapability", "client/unregisterCapability":
		return nil, nil
	case "workspace/workspaceFolders":
		return h.session.workspaceFolders(), nil
	case "workspace/applyEdit":
		var request lsp.ApplyWorkspaceEditParams
		if err := json.Unmarshal(params, &request); err != nil {
			return map[string]any{"applied": false, "failureReason": "edit non valido"}, nil
		}
		h.session.mu.Lock()
		h.session.applyEdits = append(h.session.applyEdits, request.Edit)
		h.session.mu.Unlock()
		return map[string]any{"applied": true}, nil
	case "window/showDocument":
		return map[string]any{"success": false}, nil
	}
	return nil, lsp.ErrMethodNotFound
}

func (m *LSPManager) publishProgress(state *lspSession, params jsonv1.RawMessage) {
	token, value, ok := parseProgress(params)
	if !ok {
		return
	}
	m.traceProgress(state, token, value)
	m.publish("lsp.progress", state.id, string(state.id), LanguageServerProgress{
		Token: token, Kind: value.Kind, Title: value.Title, Message: value.Message, Percentage: value.Percentage,
	})
}

func (m *LSPManager) publishDiagnostics(state *lspSession, report lsp.PublishDiagnosticsParams) {
	path := PathFromURI(report.URI)
	// Un file generato enorme può produrre migliaia di voci: la UI ne riceve al massimo maxDiagnosticsPerFile, errori prima.
	shown := report.Diagnostics
	if len(shown) > maxDiagnosticsPerFile {
		shown = append([]lsp.Diagnostic(nil), shown...)
		sort.SliceStable(shown, func(i, j int) bool { return max(1, shown[i].Severity) < max(1, shown[j].Severity) })
		shown = shown[:maxDiagnosticsPerFile]
	}
	diagnostics := make([]EditorDiagnostic, 0, len(shown))
	for _, diagnostic := range shown {
		diagnostics = append(diagnostics, EditorDiagnostic{
			Range: editorRange(diagnostic.Range), Severity: max(1, diagnostic.Severity), Message: diagnostic.Message,
			Source: diagnostic.Source, Code: strings.Trim(string(diagnostic.Code), `"`),
			Related: relatedDiagnostics(state.root, diagnostic.RelatedInformation),
		})
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if tracked, ok := state.documents[state.documentIDFor(report.URI)]; ok {
		tracked.unsettled = false
	}
	if len(report.Diagnostics) == 0 {
		delete(state.diagnostics, report.URI)
	} else {
		// The full report stays available per URI (the UI cap is separate), but the
		// aggregate across URIs is bounded: a chatty server must not grow the
		// retained state without limit. Other URIs are evicted, never the current one.
		state.diagnostics[report.URI] = report.Diagnostics
		total := 0
		for _, diags := range state.diagnostics {
			total += len(diags)
		}
		for uri, diags := range state.diagnostics {
			if total <= maxRetainedDiagnostics {
				break
			}
			if uri == report.URI {
				continue
			}
			delete(state.diagnostics, uri)
			total -= len(diags)
		}
	}
	if state.closed {
		return
	}
	next := DiagnosticsReport{
		URI: report.URI, Path: path, RelativePath: relativeWithin(state.root, path), DocumentID: state.documentIDFor(report.URI),
		Diagnostics: diagnostics,
	}
	previous, exists := state.diagnosticSignatures[report.URI]
	if len(diagnostics) == 0 {
		if !exists {
			return
		}
		delete(state.diagnosticSignatures, report.URI)
	} else {
		// Compare the visible, capped report, not raw diagnostics: invisible fields
		// still refresh above for code actions. Metadata is part of the identity.
		encoded, _ := jsonutil.Marshal(next) // report contains only JSON-safe value types
		signature := sha256.Sum256(encoded)
		if exists && previous == signature {
			return
		}
		if state.diagnosticSignatures == nil {
			state.diagnosticSignatures = make(map[string][sha256.Size]byte)
		}
		state.diagnosticSignatures[report.URI] = signature
	}
	if state.pendingDiagnostics == nil {
		state.pendingDiagnostics = make(map[string]DiagnosticsReport)
	}
	state.pendingDiagnostics[report.URI] = next
	if state.diagnosticsTimer == nil {
		state.diagnosticsTimer = time.AfterFunc(diagnosticsThrottle, func() { m.flushDiagnostics(state) })
	}
}

func relatedDiagnostics(root string, related []lsp.DiagnosticRelatedInformation) []RelatedDiagnostic {
	var result []RelatedDiagnostic
	for _, item := range related {
		path := PathFromURI(item.Location.URI)
		if path == "" {
			continue // a virtual document: nothing the editor could open
		}
		relative := relativeWithin(root, path)
		result = append(result, RelatedDiagnostic{Message: item.Message, Location: EditorLocation{
			URI: item.Location.URI, Path: path, RelativePath: relative, External: relative == "", Range: editorRange(item.Location.Range),
		}})
	}
	return result
}

// withdrawDiagnostics removes from the UI what a dead server reported: a problem fixed before the next one is
// ready would otherwise stay, and one that is still there would look unchanged and not be sent again.
func (m *LSPManager) withdrawDiagnostics(state *lspSession) {
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.closed {
		return
	}
	if state.pendingDiagnostics == nil {
		state.pendingDiagnostics = make(map[string]DiagnosticsReport)
	}
	for uri := range state.diagnosticSignatures {
		path := PathFromURI(uri)
		state.pendingDiagnostics[uri] = DiagnosticsReport{
			URI: uri, Path: path, RelativePath: relativeWithin(state.root, path), DocumentID: state.documentIDFor(uri), Diagnostics: []EditorDiagnostic{},
		}
	}
	state.diagnosticSignatures = nil
	clear(state.diagnostics)
	if len(state.pendingDiagnostics) > 0 && state.diagnosticsTimer == nil {
		state.diagnosticsTimer = time.AfterFunc(diagnosticsThrottle, func() { m.flushDiagnostics(state) })
	}
}

// flushDiagnostics invia alla UI l'ultima diagnostica di ogni file cambiato nella finestra di throttling.
func (m *LSPManager) flushDiagnostics(state *lspSession) {
	state.mu.Lock()
	pending := state.pendingDiagnostics
	state.pendingDiagnostics, state.diagnosticsTimer = nil, nil
	closed := state.closed
	state.mu.Unlock()
	if closed {
		return
	}
	for uri, report := range pending {
		m.publish("lsp.diagnostics", state.id, uri, report)
	}
}
