package lsp

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
)

// Position usa coordinate zero-based con colonne in unità di codice UTF-16, come da LSP.
type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

type Location struct {
	URI   string `json:"uri"`
	Range Range  `json:"range"`
}

// LocationLink è la forma estesa che alcuni server restituiscono per definition.
type LocationLink struct {
	TargetURI            string `json:"targetUri"`
	TargetRange          Range  `json:"targetRange"`
	TargetSelectionRange Range  `json:"targetSelectionRange"`
}

type TextDocumentIdentifier struct {
	URI string `json:"uri"`
}

type TextDocumentItem struct {
	URI        string `json:"uri"`
	LanguageID string `json:"languageId"`
	Version    int    `json:"version"`
	Text       string `json:"text"`
}

type VersionedTextDocumentIdentifier struct {
	URI     string `json:"uri"`
	Version int    `json:"version"`
}

type TextDocumentPositionParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Position     Position               `json:"position"`
}

type TextEdit struct {
	Range   Range  `json:"range"`
	NewText string `json:"newText"`
}

type TextDocumentEdit struct {
	TextDocument VersionedTextDocumentIdentifier `json:"textDocument"`
	Edits        []TextEdit                      `json:"edits"`
}

// WorkspaceEdit accetta sia la forma `changes` sia `documentChanges` (solo edit testuali).
type WorkspaceEdit struct {
	Changes         map[string][]TextEdit `json:"changes,omitempty"`
	DocumentChanges []jsonv1.RawMessage   `json:"documentChanges,omitempty"`
}

// Normalize unisce `changes` e `documentChanges` in una mappa URI → edit, con i file da creare e quelli da
// rinominare (vecchio URI → nuovo). Gli edit restano sul vecchio URI anche quando il server li indirizza al nuovo.
// Delete, sovrascritture e rename incompleti sono rifiutati.
func (w WorkspaceEdit) Normalize() (changes map[string][]TextEdit, created []string, renamed map[string]string, ok bool) {
	changes = make(map[string][]TextEdit, len(w.Changes))
	for uri, edits := range w.Changes {
		changes[uri] = append(changes[uri], edits...)
	}
	renamed = map[string]string{}
	previous := map[string]string{} // new URI → old URI
	for _, raw := range w.DocumentChanges {
		var operation fileOperation
		if json.Unmarshal(raw, &operation) == nil && operation.Kind != "" {
			uri := operation.URI
			switch {
			case operation.Options.Overwrite:
				return nil, nil, nil, false
			case operation.Kind == "create" && uri != "":
				created = append(created, uri)
			case operation.Kind == "rename" && operation.OldURI != "" && operation.NewURI != "" && previous[operation.OldURI] == "":
				uri = operation.OldURI
				renamed[uri] = operation.NewURI
				previous[operation.NewURI] = uri
			default:
				return nil, nil, nil, false
			}
			if _, present := changes[uri]; !present {
				changes[uri] = nil
			}
			continue
		}
		var edit TextDocumentEdit
		if err := json.Unmarshal(raw, &edit); err != nil {
			return nil, nil, nil, false
		}
		uri := edit.TextDocument.URI
		if old := previous[uri]; old != "" {
			uri = old
		}
		changes[uri] = append(changes[uri], edit.Edits...)
	}
	return changes, created, renamed, true
}

type fileOperation struct {
	Kind    string `json:"kind"`
	URI     string `json:"uri"`
	OldURI  string `json:"oldUri"`
	NewURI  string `json:"newUri"`
	Options struct {
		Overwrite bool `json:"overwrite"`
	} `json:"options"`
}

type Diagnostic struct {
	Range    Range             `json:"range"`
	Severity int               `json:"severity,omitzero"`
	Code     jsonv1.RawMessage `json:"code,omitempty"`
	Source   string            `json:"source,omitempty"`
	Message  string            `json:"message"`
	// RelatedInformation points at the other places involved, often in other files (e.g. the first declaration).
	RelatedInformation []DiagnosticRelatedInformation `json:"relatedInformation,omitempty"`
}

type DiagnosticRelatedInformation struct {
	Location Location `json:"location"`
	Message  string   `json:"message"`
}

type PublishDiagnosticsParams struct {
	URI         string       `json:"uri"`
	Version     *int         `json:"version,omitempty"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

type MarkupContent struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

type Hover struct {
	Contents MarkupContent `json:"contents"`
	Range    *Range        `json:"range,omitempty"`
}

type Command struct {
	Title     string              `json:"title"`
	Command   string              `json:"command"`
	Arguments []jsonv1.RawMessage `json:"arguments,omitempty"`
}

type CompletionItem struct {
	Label               string            `json:"label"`
	Kind                int               `json:"kind,omitzero"`
	Detail              string            `json:"detail,omitempty"`
	Documentation       jsonv1.RawMessage `json:"documentation,omitempty"`
	SortText            string            `json:"sortText,omitempty"`
	FilterText          string            `json:"filterText,omitempty"`
	InsertText          string            `json:"insertText,omitempty"`
	InsertTextFormat    int               `json:"insertTextFormat,omitzero"`
	TextEdit            *TextEdit         `json:"textEdit,omitempty"`
	AdditionalTextEdits []TextEdit        `json:"additionalTextEdits,omitempty"`
	Preselect           bool              `json:"preselect,omitzero"`
	Deprecated          bool              `json:"deprecated,omitzero"`
	Tags                []int             `json:"tags,omitempty"`
}

type CompletionList struct {
	IsIncomplete bool             `json:"isIncomplete"`
	Items        []CompletionItem `json:"items"`
}

type ParameterInformation struct {
	Label         jsonv1.RawMessage `json:"label"`
	Documentation jsonv1.RawMessage `json:"documentation,omitempty"`
}

type SignatureInformation struct {
	Label           string                 `json:"label"`
	Documentation   jsonv1.RawMessage      `json:"documentation,omitempty"`
	Parameters      []ParameterInformation `json:"parameters,omitempty"`
	ActiveParameter *int                   `json:"activeParameter,omitempty"`
}

type SignatureHelp struct {
	Signatures      []SignatureInformation `json:"signatures"`
	ActiveSignature int                    `json:"activeSignature"`
	ActiveParameter int                    `json:"activeParameter"`
}

type DocumentSymbol struct {
	Name           string           `json:"name"`
	Detail         string           `json:"detail,omitempty"`
	Kind           int              `json:"kind"`
	Range          Range            `json:"range"`
	SelectionRange Range            `json:"selectionRange"`
	Children       []DocumentSymbol `json:"children,omitempty"`
}

type SymbolInformation struct {
	Name          string   `json:"name"`
	Kind          int      `json:"kind"`
	Location      Location `json:"location"`
	ContainerName string   `json:"containerName,omitempty"`
}

type CodeAction struct {
	Title       string                   `json:"title"`
	Kind        string                   `json:"kind,omitempty"`
	Diagnostics []Diagnostic             `json:"diagnostics,omitempty"`
	IsPreferred bool                     `json:"isPreferred,omitzero"`
	Disabled    *struct{ Reason string } `json:"disabled,omitempty"`
	Edit        *WorkspaceEdit           `json:"edit,omitempty"`
	Command     *Command                 `json:"command,omitempty"`
	Data        jsonv1.RawMessage        `json:"data,omitempty"`
}

// PrepareRenameResult holds both answers a server can give: a plain range (JDT LS: start and end at the top
// level) or a range with its placeholder (gopls).
type PrepareRenameResult struct {
	Range       Range     `json:"range"`
	Placeholder string    `json:"placeholder"`
	Start       *Position `json:"start,omitempty"`
	End         *Position `json:"end,omitempty"`
}

type ApplyWorkspaceEditParams struct {
	Label string        `json:"label,omitempty"`
	Edit  WorkspaceEdit `json:"edit"`
}
