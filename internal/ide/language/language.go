// Package language definisce il contratto dei language adapter e il loro registro.
//
// Il core dell'IDE dipende solo da questo package, mai da un adapter concreto: un linguaggio
// implementa Language più le sole capability che supporta, e il core le scopre per type assertion.
// Le capability si aggiungono qui quando il core ne ha un consumatore reale (vedi
// docs/architecture/ide-package-rules.md).
package language

import (
	"context"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/dap"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
	idetesting "github.com/Andrea-Cavallo/adOmnia/internal/ide/testing"
)

// Language è l'unica interfaccia obbligatoria per un language adapter.
type Language interface {
	// ID è stabile e minuscolo (es. "go"); finisce in project.Unit.Language e nei dati persistiti.
	ID() string
	// Name è il nome mostrato all'utente (es. "Go").
	Name() string
}

type Runner = run.Runner
type RunTargetResolver = run.TargetResolver
type RunTarget = run.RunTarget
type DebugAdapterProvider = dap.DebugAdapterProvider
type TestRunner = idetesting.TestRunner
type ServerProvider = lsp.ServerProvider

// NativeLLDBDebugger is implemented by adapters whose DebugAdapter launches a native executable
// under an LLDB DAP binary (CodeLLDB or lldb-dap) located by the host. Script debuggers (PHP, Dart…)
// do not implement it, so a broken managed CodeLLDB never blocks their debug.
type NativeLLDBDebugger interface {
	UsesLLDB() bool
}

// DebuggerInstaller describes how to install the debugger an adapter uses. The host exposes it as
// an explicit, visible install action (codeStudioToolInstall), never silently.
type DebuggerInstaller interface {
	DebuggerInstallPlan(toolsRoot string) (lsp.InstallPlan, error)
}

// TestRunnerInstaller describes how to install the test runner an adapter needs outside a build tool (the
// JUnit Console Launcher for Ant and Eclipse projects). Same rule: an explicit, visible install action.
type TestRunnerInstaller interface {
	TestRunnerInstallPlan(toolsRoot string) (lsp.InstallPlan, error)
}

// UnitServers è la capability di un linguaggio il cui language server va avviato una volta per
// unità invece di una volta per progetto. Serve quando l'unità porta con sé il proprio ambiente
// (un interprete o un venv per servizio, una toolchain per modulo): un solo server multi-root
// userebbe l'ambiente di una sola unità e risolverebbe gli import di tutti con quello.
// Il core non nomina linguaggi: lo dichiara l'adapter e l'host gli passa una spec per unità.
// ServerBlocker is an optional capability: a language server that cannot model this project even
// when it is installed explains why, and the host leaves it stopped. Publishing diagnostics that
// are wrong for the whole workspace is worse than no language server (JDT LS on a Tycho/PDE one).
type ServerBlocker interface {
	ServerBlocked(projectRoot string) string
}

type UnitServers interface {
	ServersPerUnit() bool
	// UnitServerSpec retains the workspace root, where machine-local settings live,
	// while configuring the server for one unit's environment.
	UnitServerSpec(projectRoot, unitRoot, toolsRoot string) (lsp.ServerSpec, error)
}

// LowResourceServer is for languages whose server can leave out its heaviest work in Low-Resource Mode. The host
// passes the spec of each server it starts and low, which says at any moment whether the mode is on.
type LowResourceServer interface {
	LowResourceSpec(spec lsp.ServerSpec, projectRoot string, low func() bool) lsp.ServerSpec
}

// ServerRoots è la capability di un linguaggio il cui language server copre più unità: raggruppa le
// unità nelle radici dei server da avviare. Serve quando l'unità di build non è l'unità del server:
// rust-analyzer serve un workspace Cargo intero, non il singolo crate, e un server per crate
// caricherebbe N volte lo stesso grafo. Un linguaggio che non la implementa resta con un server per
// unità (UnitServers) o per progetto.
type ServerRoots interface {
	// ServerRoots restituisce le radici dei server per le unità della lingua in sessione. projectRoot
	// è la radice del progetto, dove finiscono i file fuori da ogni unità.
	ServerRoots(projectRoot string, units []project.Unit) []string
}

// DirectDependencies elenca i pacchetti dichiarati direttamente da un'unità, nella forma che
// l'ecosistema usa (percorso di modulo Go, nome PyPI normalizzato, coordinate Maven). Serve a chi
// riconosce i servizi esterni del progetto (Database Studio, Docker Lab, Broker Studio) senza
// conoscere i formati dei singoli manifest: è l'adapter a saperlo leggere.
type DirectDependencies interface {
	DirectDependencies(unit project.Unit) []string
}

// Direzioni dei marcatori di implementazione: quale relazione descrive `textDocument/implementation`
// per un simbolo. `implementedBy` = il simbolo è implementato o sovrascritto altrove (freccia in
// basso), `implements` = il simbolo implementa altre interfacce (freccia in alto).
const (
	MarkerImplementedBy = "implementedBy"
	MarkerImplements    = "implements"
)

// ImplementationMarkers dichiara come il language server del linguaggio risponde a
// `textDocument/implementation` per un simbolo di un certo kind LSP. I server non sono d'accordo:
// gopls su un tipo concreto restituisce le interfacce che implementa, JDT LS i sottotipi. Il core
// non indovina: chiede all'adapter. Senza questa capability resta la semantica di Go, l'unica
// verificata prima di Java.
type ImplementationMarkers interface {
	ImplementationDirection(kind int) string
}

// ConfiguredDatabase è un database che un'unità dichiara nella propria configurazione statica
// (per Spring Boot: `spring.datasource.*`). Contiene solo ciò che è scritto: la password non è mai
// inclusa, solo la sua presenza, così i segreti non attraversano binding, log o file condivisi.
type ConfiguredDatabase struct {
	// Name è il nome leggibile, con vendor e database quando noti.
	Name string `json:"name"`
	// Driver è l'identificatore del Database Studio ("postgres", "mysql", "sqlite", …) oppure vuoto
	// quando il vendor è dichiarato ma lo Studio non lo sa aprire: in quel caso resta Vendor.
	Driver string `json:"driver,omitempty"`
	// Vendor è il database come lo dichiara la configurazione ("postgresql", "sqlserver", "h2"…).
	Vendor string `json:"vendor,omitempty"`
	Host   string `json:"host,omitempty"`
	Port   int    `json:"port,omitzero"`
	// Database è il nome del database (per SQLite il percorso del file).
	Database string `json:"database,omitempty"`
	User     string `json:"user,omitempty"`
	SSLMode  string `json:"sslMode,omitempty"`
	// PasswordConfigured dice che una password è dichiarata, mai il suo valore.
	PasswordConfigured bool `json:"passwordConfigured,omitzero"`
	// Profile è il profilo di configurazione che descrive questo database ("" = base).
	Profile string `json:"profile,omitempty"`
	// Active è true per il profilo effettivamente selezionato quando la configurazione lo dice.
	Active bool `json:"active,omitzero"`
	// File è il percorso del file di configurazione relativo alla radice dell'unità.
	File string `json:"file,omitempty"`
	Line int    `json:"line,omitzero"`
	// Unresolved elenca i campi che la configurazione non risolve (placeholder `${…}`): non sono
	// valori, vanno chiesti all'utente prima di aprire una connessione.
	Unresolved []string `json:"unresolved,omitempty"`
}

// ConfiguredDatabases elenca i database dichiarati dalla configurazione statica di un'unità.
// Serve a Project services: un progetto Spring con `spring.datasource.url` apre Database Studio
// con host, porta e database già noti, senza leggere segreti e senza connettersi da sola.
type ConfiguredDatabases interface {
	ConfiguredDatabases(unit project.Unit) []ConfiguredDatabase
}

// ProjectDetector riconosce le unità di build del linguaggio sotto root.
type ProjectDetector interface {
	DetectUnits(ctx context.Context, root string) ([]project.Unit, error)
}

// UnitScanner estende ProjectDetector con la possibilità di condividere una
// sola scansione del disco tra più linguaggi: il registry cammina l'albero una
// volta e passa ogni cartella al visitor di ogni linguaggio.
type UnitScanner interface {
	ProjectDetector
	// NewUnitsVisitor restituisce il visitor che raccoglie le unità sotto root.
	NewUnitsVisitor(root string) project.UnitsVisitor
}

// DocumentSelector dice quali file appartengono al linguaggio e con quale languageId LSP
// vanno inviati al suo language server (es. "go", "go.mod").
type DocumentSelector interface {
	DocumentLanguageID(path string) (string, bool)
}

// Tipi di utilizzo di un riferimento, mostrati nella vista Usages.
const (
	UsageDeclaration = "declaration"
	UsageWrite       = "write"
	UsageRead        = "read"
	UsageImport      = "import"
)

// UsageClassifier arricchisce i riferimenti LSP con il tipo di utilizzo, leggendo la sintassi del
// file (mai euristiche testuali). Restituisce un valore per posizione: un Usage* o "" se ignoto.
type UsageClassifier interface {
	ClassifyUsages(text string, positions []lsp.Position) []string
}

// HighlightUsages is for languages whose server tells reads from writes in its highlights: the host asks it
// (lsp.ServerSpec.ClassifyUsagesByHighlight) and the adapter needs no UsageClassifier.
type HighlightUsages interface {
	ClassifiesUsagesByHighlight() bool
}

// DeclarationExtractor estrae il sorgente della dichiarazione che contiene la posizione (con la sua
// documentazione) e la riga 1-based da cui parte; ok è false se la posizione non è in una dichiarazione.
type DeclarationExtractor interface {
	DeclarationSource(text string, at lsp.Position) (code string, startLine int, ok bool)
}

// Capabilities è derivato dalle interfacce implementate: non si dichiara a mano.
type Capabilities struct {
	Debug            bool `json:"debug"`
	Run              bool `json:"run"`
	Tests            bool `json:"tests"`
	ProjectDetection bool `json:"projectDetection"`
	Documents        bool `json:"documents"`
	Usages           bool `json:"usages"`
	Declarations     bool `json:"declarations"`
	LanguageServer   bool `json:"languageServer"`
}

// CapabilitiesOf restituisce le capability effettivamente implementate da l.
func CapabilitiesOf(l Language) Capabilities {
	_, detects := l.(ProjectDetector)
	_, selects := l.(DocumentSelector)
	_, classifies := l.(UsageClassifier)
	if server, ok := l.(HighlightUsages); ok {
		classifies = classifies || server.ClassifiesUsagesByHighlight()
	}
	_, extracts := l.(DeclarationExtractor)
	_, runs := l.(Runner)
	_, tests := l.(TestRunner)
	_, debugs := l.(DebugAdapterProvider)
	_, serves := l.(ServerProvider)
	capabilities := Capabilities{Debug: debugs, Tests: tests, Run: runs, ProjectDetection: detects, Documents: selects, Usages: classifies, Declarations: extracts, LanguageServer: serves}
	if limiter, ok := l.(CapabilityLimiter); ok {
		limited := limiter.LimitCapabilities(capabilities)
		capabilities = Capabilities{Debug: debugs && limited.Debug, Tests: tests && limited.Tests, Run: runs && limited.Run,
			ProjectDetection: detects && limited.ProjectDetection, Documents: selects && limited.Documents, Usages: classifies && limited.Usages,
			Declarations: extracts && limited.Declarations, LanguageServer: serves && limited.LanguageServer}
	}
	return capabilities
}

// CapabilityLimiter è per gli adapter guidati da una tabella (internal/languages/declared): un solo tipo
// implementa i metodi di tutte le righe e qui spegne quelli che la riga non sa usare. Può solo togliere.
type CapabilityLimiter interface {
	LimitCapabilities(Capabilities) Capabilities
}

// Info descrive un linguaggio registrato per la UI: identità e capability derivate.
type Info struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	Capabilities Capabilities `json:"capabilities"`
}

// InfoOf restituisce la descrizione di l per la UI.
func InfoOf(l Language) Info {
	return Info{ID: l.ID(), Name: l.Name(), Capabilities: CapabilitiesOf(l)}
}
