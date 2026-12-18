package langserver

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

// Gerarchie di gopls (chiamate e tipi) esposte in forma uniforme: l'elemento LSP
// viaggia come token opaco, così gopls ritrova i propri dati per espandere il nodo.

const maxHierarchyChildren = 200

// HierarchyItem è un nodo di Call Hierarchy o Type Hierarchy.
type HierarchyItem struct {
	Name     string         `json:"name"`
	Detail   string         `json:"detail,omitempty"`
	Kind     int            `json:"kind"`
	Location EditorLocation `json:"location"`
	// CallSites sono le righe delle chiamate (nel chiamante per incoming, nel nodo corrente per outgoing).
	CallSites []EditorRange `json:"callSites,omitempty"`
	// Token è l'elemento LSP originale, da ripassare a ExpandHierarchy.
	Token string `json:"token"`
}

type hierarchyItem struct {
	Name           string            `json:"name"`
	Kind           int               `json:"kind"`
	Detail         string            `json:"detail,omitempty"`
	URI            string            `json:"uri"`
	Range          lsp.Range         `json:"range"`
	SelectionRange lsp.Range         `json:"selectionRange"`
	Data           jsonv1.RawMessage `json:"data,omitempty"`
}

var (
	hierarchyPrepareMethods = map[string]string{"call": "textDocument/prepareCallHierarchy", "type": "textDocument/prepareTypeHierarchy"}
	hierarchyExpandMethods  = map[string]string{
		"incoming": "callHierarchy/incomingCalls", "outgoing": "callHierarchy/outgoingCalls",
		"supertypes": "typeHierarchy/supertypes", "subtypes": "typeHierarchy/subtypes",
	}
)

// PrepareHierarchy restituisce il nodo radice (di solito uno) per il simbolo al cursore.
func (m *LSPManager) PrepareHierarchy(ctx context.Context, sessionID SessionID, documentID DocumentID, kind string, line, column int) ([]HierarchyItem, error) {
	method, ok := hierarchyPrepareMethods[kind]
	if !ok {
		return nil, fmt.Errorf("unsupported hierarchy: %q", kind)
	}
	document, process, err := m.snapshot(sessionID, documentID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := withRequestTimeout(ctx)
	defer cancel()
	var items []hierarchyItem
	if err := process.conn.Call(ctx, method, positionParams(document, line, column), &items); err != nil {
		return nil, err
	}
	state, _ := m.forDocument(sessionID, documentID)
	return m.hierarchyItems(state, items, nil), nil
}

// ExpandHierarchy restituisce i figli di un nodo: chiamanti o chiamati, supertipi o sottotipi.
func (m *LSPManager) ExpandHierarchy(ctx context.Context, sessionID SessionID, direction, token string) ([]HierarchyItem, error) {
	method, ok := hierarchyExpandMethods[direction]
	if !ok {
		return nil, fmt.Errorf("unsupported direction: %q", direction)
	}
	var item hierarchyItem
	if err := json.Unmarshal([]byte(token), &item); err != nil || item.URI == "" {
		return nil, fmt.Errorf("invalid hierarchy node")
	}
	// Il nodo può stare in un file non aperto: il server è quello del linguaggio del file.
	state, path, ok := m.hierarchyTarget(sessionID, item.URI)
	if !ok {
		return nil, fmt.Errorf("no language server started for %s", filepath.Base(path))
	}
	state.mu.Lock()
	process, ready, name := state.process, state.status.State == LanguageServerReady, state.options.DisplayName()
	state.mu.Unlock()
	if process == nil || !ready {
		return nil, fmt.Errorf("%s is not ready", name)
	}
	ctx, cancel := withRequestTimeout(ctx)
	defer cancel()
	switch direction {
	case "incoming", "outgoing":
		var calls []struct {
			From       *hierarchyItem `json:"from"`
			To         *hierarchyItem `json:"to"`
			FromRanges []lsp.Range    `json:"fromRanges"`
		}
		if err := process.conn.Call(ctx, method, map[string]any{"item": item}, &calls); err != nil {
			return nil, err
		}
		result := make([]HierarchyItem, 0, len(calls))
		for _, call := range calls {
			target := call.From
			if direction == "outgoing" {
				target = call.To
			}
			if target == nil {
				continue
			}
			sites := make([]EditorRange, 0, len(call.FromRanges))
			for _, site := range call.FromRanges {
				sites = append(sites, editorRange(site))
			}
			result = append(result, m.hierarchyItems(state, []hierarchyItem{*target}, sites)...)
			if len(result) == maxHierarchyChildren {
				break
			}
		}
		return result, nil
	default:
		var items []hierarchyItem
		if err := process.conn.Call(ctx, method, map[string]any{"item": item}, &items); err != nil {
			return nil, err
		}
		if len(items) > maxHierarchyChildren {
			items = items[:maxHierarchyChildren]
		}
		return m.hierarchyItems(state, items, nil), nil
	}
}

func (m *LSPManager) hierarchyItems(state *lspSession, items []hierarchyItem, callSites []EditorRange) []HierarchyItem {
	result := make([]HierarchyItem, 0, len(items))
	for _, item := range items {
		token, err := jsonutil.Marshal(item)
		if err != nil {
			continue
		}
		locations := m.editorLocations(state, []lsp.Location{{URI: item.URI, Range: item.SelectionRange}})
		if len(locations) == 0 {
			continue
		}
		result = append(result, HierarchyItem{
			Name: item.Name, Detail: strings.TrimSpace(item.Detail), Kind: item.Kind,
			Location: locations[0], CallSites: callSites, Token: string(token),
		})
	}
	return result
}

// hierarchyTarget is the server and the file of a hierarchy node. A file URI names its file; a server URI
// (jdt:// for a JDK or library class) names the virtual copy the server saved, found through the server
// that knows that URI.
func (m *LSPManager) hierarchyTarget(sessionID SessionID, uri string) (*lspSession, string, bool) {
	if path := PathFromURI(uri); path != "" {
		state, ok := m.forPath(sessionID, path)
		return state, path, ok
	}
	for _, state := range m.servers(sessionID) {
		if path := m.virtualDocumentPath(state, uri); path != "" {
			return state, path, true
		}
	}
	return nil, uri, false
}

// HierarchyTokenPath is the file of a hierarchy node token: the source file, or the virtual copy of a
// JDK or library class. The host checks it against the permitted source roots.
func (m *LSPManager) HierarchyTokenPath(sessionID SessionID, token string) (string, error) {
	var item hierarchyItem
	if err := json.Unmarshal([]byte(token), &item); err != nil || item.URI == "" {
		return "", fmt.Errorf("invalid hierarchy node")
	}
	if _, path, ok := m.hierarchyTarget(sessionID, item.URI); ok {
		return path, nil
	}
	return "", fmt.Errorf("hierarchy source unavailable")
}

// HierarchyPreview reads an existing hierarchy target without opening a tab or notifying didOpen.
func (m *LSPManager) HierarchyPreview(sessionID SessionID, token string) (QuickDefinitionResult, error) {
	var item hierarchyItem
	if err := json.Unmarshal([]byte(token), &item); err != nil || item.URI == "" {
		return QuickDefinitionResult{}, fmt.Errorf("invalid hierarchy node")
	}
	state, _, ok := m.hierarchyTarget(sessionID, item.URI)
	if !ok {
		return QuickDefinitionResult{}, fmt.Errorf("no language server for hierarchy target")
	}
	items := m.hierarchyItems(state, []hierarchyItem{item}, nil)
	if len(items) == 0 {
		return QuickDefinitionResult{}, fmt.Errorf("hierarchy source unavailable")
	}
	location := items[0].Location
	text := m.documentText(state, location.URI, location.Path)
	code, start, truncated := declarationSource(m.languages, location.Path, text, location.Range)
	if code == "" {
		lines := strings.Split(text, "\n")
		start = max(1, location.Range.StartLine-3)
		end := min(len(lines), max(location.Range.EndLine+8, start+16))
		if start <= end {
			code, start, truncated = clipLines(strings.Join(lines[start-1:end], "\n"), start)
			truncated = truncated || end < len(lines)
		}
	}
	return QuickDefinitionResult{Found: code != "", Location: location, Code: code, StartLine: start, Truncated: truncated}, nil
}
