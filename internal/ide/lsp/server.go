package lsp

import (
	"context"
	"strings"
)

// ServerSpec descrive come avviare il language server di un linguaggio. Il lifecycle (spawn,
// initialize, riavvio dopo un crash, shutdown) è generico; tutto ciò che è specifico del server
// arriva da qui, prodotto dal language adapter (per Go: gopls).
type ServerSpec struct {
	// Language è l'ID del linguaggio servito (registry), es. "go": un server per linguaggio e sessione.
	Language string
	// Name è il nome del server nei messaggi e nei log (es. "gopls").
	Name        string
	Binary      string
	Arguments   []string
	Version     string
	Environment []string
	// LauncherDir overrides the host working directory for a remote launcher.
	LauncherDir string
	MapURI      func(uri string, toServer bool) string
	// InitializationOptions va in initialize; Configuration risponde a workspace/configuration
	// (rivalutata a ogni richiesta, così le impostazioni possono cambiare a server avviato).
	InitializationOptions any
	Configuration         func() any
	// InitializationOptionsAtLaunch, when set, replaces InitializationOptions and is evaluated at every launch: a
	// server that resumes or restarts after a crash must start with the settings of that moment.
	InitializationOptionsAtLaunch func() any
	// WatchesFile filtra i file cambiati su disco da notificare al server (nil: nessuno).
	WatchesFile func(path string) bool
	// VirtualDocuments descrive i documenti che il server indirizza con URI non-file (es. jdt:// per le
	// classi di libreria Java): nil se il server restituisce solo file.
	VirtualDocuments *VirtualDocuments
	// TraceEnvironment elenca le variabili d'ambiente che spiegano tempi e comportamento del server
	// (es. GOFLAGS, GOPROXY): l'host le scrive nel log di avvio, con le credenziali negli URL oscurate.
	TraceEnvironment []string
	// DiscoversNestedUnits: il server, ricevuta la sola radice del progetto, trova da sé le unità annidate
	// dei file aperti (gopls: una view per il modulo di ogni file aperto). L'host gli passa quindi solo la
	// radice: dargli ogni unità come workspace folder gli farebbe caricare subito tutti i moduli.
	DiscoversNestedUnits bool
	// PerUnitSpec, quando non è nil, chiede all'host un server per ogni unità del linguaggio: viene
	// chiamata con la radice dell'unità per costruirne la spec, così ogni unità parte con il proprio
	// ambiente (interprete, venv, toolchain). I server per unità guardano una sola cartella: quella
	// dell'unità, non il progetto. L'host la imposta solo se il linguaggio dichiara language.UnitServers.
	PerUnitSpec func(root string) (ServerSpec, error)
	// HiddenCodeActionKinds are code action kinds (and their sub-kinds) the host never offers, e.g. gopls
	// actions that open its web UI through window/showDocument: Code Studio does not open external pages.
	HiddenCodeActionKinds []string
	// ChangeSignatureCommand is the workspace/executeCommand that rewrites a signature and its callers
	// (gopls: "gopls.change_signature"); empty when the server has none.
	ChangeSignatureCommand string
	// MacroExpansionMethod is the custom request that, given a text document position, answers
	// {"name", "expansion"} for the macro call there or null; empty when the server has none.
	MacroExpansionMethod string
	// MacroExpansionRefusal explains an expansion the project settings switched off, as a sentence for the user,
	// or "" when they did not. It gets the text the server answered, "" when it found no macro.
	MacroExpansionRefusal func(expansion string) string
	// ClassifyUsagesByHighlight says the server tells reads from writes in textDocument/documentHighlight, also
	// for files that are not open: its references get their usage from there (language.HighlightUsages).
	ClassifyUsagesByHighlight bool
	// DefinitionFallback answers a definition the server returned empty (Blood: its standard library is not in
	// files). It gets the current text and must return files the host can open.
	DefinitionFallback func(ctx context.Context, text string, position Position) []Location
	// CompletionFallback answers completion for a server that does not announce completionProvider.
	// It must not start processes: it runs while the user types.
	CompletionFallback func(ctx context.Context, request CompletionRequest) []CompletionItem
	// ReferencesFallback answers Find Usages for a server that does not announce referencesProvider. It may
	// start a process, so it sets its own timeout. The declaration is part of the answer.
	ReferencesFallback func(ctx context.Context, request ReferencesRequest) ([]Location, error)
	// FileOperations advertises create/rename/delete of files in workspace edits. JDT LS renames the file of a
	// public class only when all three are declared; a delete is still refused when it arrives (Normalize).
	FileOperations bool
	// UncheckedRename: the server renames to a name that is already taken (JDT LS), so the host looks for
	// the conflict before offering the change.
	UncheckedRename bool
	// SettleBeforeRename: a rename right after an edit may use the previous text (JDT LS reconciles in the
	// background) and return wrong ranges, so the host first waits for the diagnostics of the edited files.
	SettleBeforeRename bool
	// DiagnosticsRepair, when set, may answer a published report with a workspace/executeCommand that
	// fixes the server's own model (JDT LS: a Java 6 project it no longer compiles is raised to 1.8).
	// Key groups the reports one command serves (e.g. the project); the host runs it at most
	// maxRepairs times per key and server process, so a repair that does not hold never loops.
	DiagnosticsRepair func(uri string, diagnostics []Diagnostic) (repair DiagnosticsRepair, ok bool)
	// Root, when set, is the folder the server is given as rootUri and only workspace folder instead of
	// the project root: a server that cannot read the project's own metadata (JDT LS on a PDE workspace)
	// works on a generated mirror that links the real sources. Documents keep their real URIs.
	Root string
}

// CompletionRequest is what a ServerSpec.CompletionFallback gets.
type CompletionRequest struct {
	Path, Text string
	Position   Position
	// OpenTexts holds the open documents of the language in the session, unsaved changes included, by path.
	OpenTexts map[string]string
}

// ReferencesRequest is what a ServerSpec.ReferencesFallback gets.
type ReferencesRequest struct {
	Path, Text string
	Position   Position
	// UnsavedFiles: an open document of the language differs from its file on disk.
	UnsavedFiles bool
}

// MatchesKind reports whether kind is one of kinds or a sub-kind of one ("source.doc.x" matches "source.doc").
func MatchesKind(kind string, kinds []string) bool {
	for _, prefix := range kinds {
		if kind == prefix || strings.HasPrefix(kind, prefix+".") {
			return true
		}
	}
	return false
}

// VirtualDocuments dice come leggere un documento con URI non-file: l'host lo salva in un file di sola
// lettura (così si apre come ogni file esterno) e lo sincronizza al server con l'URI originale.
type VirtualDocuments struct {
	// Method è la richiesta personalizzata che, dato {"uri": ...}, risponde col testo (es. java/classFileContents).
	Method string
	// RelativePath è il percorso del file salvato, relativo alla cartella dei documenti virtuali.
	RelativePath func(uri string) string
}

// DisplayName è il nome da mostrare nei messaggi, anche se lo spec non lo indica.
func (s ServerSpec) DisplayName() string {
	if s.Name != "" {
		return s.Name
	}
	return "language server"
}

// DiagnosticsRepair is the command a ServerSpec.DiagnosticsRepair asks the host to run.
type DiagnosticsRepair struct {
	Key       string
	Command   string
	Arguments []any
}
