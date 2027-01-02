package rust

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/sdk"
)

// rust-analyzer è il language server Rust. La fonte preferita è il componente rustup
// (`rustup component add rust-analyzer`), allineato alla toolchain dell'unità; il binario standalone
// è l'alternativa quando la toolchain non è rustup. Il binario nel PATH (lo shim rustup o
// un'installazione standalone) copre entrambi i casi: nessun download silenzioso (RS-4.1).
const (
	rustAnalyzerName        = "rust-analyzer"
	rustAnalyzerInstallTask = "install-rust-language-server"
)

// lookPath è sostituibile nei test.
var lookPath = lookPathOrCargoHome

// lookPathOrCargoHome cerca nel PATH e poi nella cartella bin di rustup ($CARGO_HOME/bin o
// ~/.cargo/bin): Rust installato con adOmnia già aperto non è nel PATH del processo, ma c'è.
func lookPathOrCargoHome(name string) (string, error) {
	path, err := exec.LookPath(name)
	if err == nil {
		return path, nil
	}
	if home := cargoHome(); home != "" {
		if candidate := filepath.Join(home, "bin", name); hasFile(candidate) {
			return candidate, nil
		}
	}
	return "", err
}

// emptyRustupProxy reports a rust-analyzer that is only the proxy rustup puts next to itself, while no
// toolchain has the component: it starts and fails at once, so the server counts as missing and the
// editor offers the install.
// ponytail: any toolchain counts, not the one the project selects, because asking rustup can download one.
func emptyRustupProxy(binary string) bool {
	if !hasFile(filepath.Join(filepath.Dir(binary), sdk.ExecutableName("rustup"))) {
		return false
	}
	home := os.Getenv("RUSTUP_HOME")
	if home == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		home = filepath.Join(user, ".rustup")
	}
	toolchains, err := os.ReadDir(filepath.Join(home, "toolchains"))
	if err != nil {
		return false // not where rustup keeps them: let the binary speak for itself
	}
	for _, toolchain := range toolchains {
		if hasFile(filepath.Join(home, "toolchains", toolchain.Name(), "bin", sdk.ExecutableName(rustAnalyzerName))) {
			return false
		}
	}
	return true
}

// LocateServer implementa lsp.ServerProvider: il rust-analyzer della toolchain/PATH. Un server
// mancante non è fatale: l'editor continua con le funzioni di Monaco, e la UI offre "Install…".
func (*Language) LocateServer(root, toolsRoot string) lsp.ServerInfo {
	info := lsp.ServerInfo{Language: ID, Name: rustAnalyzerName}
	if binary := managedRustAnalyzer(toolsRoot); binary != "" && hasFile(binary) {
		if err := verifyManagedRustAnalyzer(toolsRoot); err == nil {
			info.Available, info.Binary, info.Source = true, binary, "adOmnia tools"
			return info
		}
	}
	if binary, err := lookPath(sdk.ExecutableName(rustAnalyzerName)); err == nil && hasFile(binary) && !emptyRustupProxy(binary) {
		info.Available, info.Binary, info.Source = true, binary, "PATH"
		return info
	}
	info.Error = "rust-analyzer is not installed: install it from the editor notice (`rustup component add rust-analyzer`, or the pinned standalone build when rustup is absent)"
	return info
}

// ServersPerUnit implementa language.UnitServers: rust-analyzer lavora per workspace Cargo. Le unità
// sono raggruppate da ServerRoots (serverroots.go), così un workspace con molti membri resta UN server
// invece di uno per crate (RS-4.2).
func (*Language) ServersPerUnit() bool { return true }

// ServerSpec è il fallback per il server non-per-unità: usa la radice come unità.
func (l *Language) ServerSpec(root, toolsRoot string) (lsp.ServerSpec, error) {
	return l.UnitServerSpec(root, root, toolsRoot)
}

// UnitServerSpec costruisce la spec del server per un'unità Cargo. rust-analyzer avvia in stdio e
// riceve la sola cartella dell'unità come workspace; la configurazione arriva a ogni richiesta.
func (l *Language) UnitServerSpec(projectRoot, unitRoot, toolsRoot string) (lsp.ServerSpec, error) {
	info := l.LocateServer(unitRoot, toolsRoot)
	if !info.Available {
		return lsp.ServerSpec{}, fmt.Errorf("%s", info.Error)
	}
	spec := lsp.ServerSpec{
		Language: ID, Name: info.Name, Binary: info.Binary,
		WatchesFile:      watchesRustFile,
		TraceEnvironment: []string{"RUSTUP_HOME", "CARGO_HOME", "RUSTUP_TOOLCHAIN"},

		MacroExpansionMethod:      macroExpansionMethod,
		ClassifyUsagesByHighlight: l.ClassifiesUsagesByHighlight(),
	}
	return l.LowResourceSpec(spec, projectRoot, func() bool { return false }), nil
}

// LowResourceSpec implements language.LowResourceServer: while low is true the server runs no code of the project
// (procedural macros, build scripts, Cargo check on save), the heaviest part of its work (RS-9.5).
func (*Language) LowResourceSpec(spec lsp.ServerSpec, projectRoot string, low func() bool) lsp.ServerSpec {
	targetDir := rustAnalyzerTargetDir(projectRoot)
	// Rivalutata a ogni richiesta.
	spec.Configuration = func() any { return rustAnalyzerSettings(targetDir, low()) }
	// rust-analyzer reads workspace/configuration only after a change, and decides on procedural macros and
	// build scripts while it starts: without these options it would start with its own defaults.
	spec.InitializationOptionsAtLaunch = func() any { return rustAnalyzerOptions(targetDir, low()) }
	spec.MacroExpansionRefusal = macroExpansionRefusal(low)
	return spec
}

// rustAnalyzerSettings è la configurazione servita a workspace/configuration (RS-4.3): i default
// sensati per un editor. `targetDir` separato dall'utente è RS-9.2: rust-analyzer e la Run non
// condividono più `target/`, quindi nessun `Blocking waiting for file lock`. Con `lowResources`
// proc-macro e build script restano spenti (RS-9.5): sono la parte più pesante di rust-analyzer
// (build.rs e proc-macro eseguono codice del progetto) e spegnerli non tocca l'editor né la Run.
func rustAnalyzerSettings(targetDir string, lowResources bool) any {
	return map[string]any{"rust-analyzer": rustAnalyzerOptions(targetDir, lowResources)}
}

// rustAnalyzerOptions are the settings without their section name, the form initialize wants them in.
func rustAnalyzerOptions(targetDir string, lowResources bool) map[string]any {
	cargo := map[string]any{
		"buildScripts": map[string]any{"enable": !lowResources},
	}
	if targetDir != "" {
		cargo["targetDir"] = targetDir
	}
	return map[string]any{
		"cargo": cargo,
		// The check on save runs Cargo, and Cargo runs the build scripts and the macros that the option turns off.
		"checkOnSave": !lowResources,
		"check": map[string]any{
			"command": "check",
		},
		"procMacro": map[string]any{
			"enable": !lowResources,
		},
	}
}

// watchesRustFile dice quali file cambiati su disco interessano il server: manifest Cargo, sorgenti
// e il rust-toolchain (che cambia la toolchain del progetto).
func watchesRustFile(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	switch base {
	case "cargo.toml", "cargo.lock", "rust-toolchain.toml", "rust-toolchain", ".cargo":
		return true
	}
	if strings.HasSuffix(base, ".rs") {
		return true
	}
	// .cargo/config.toml cambia alias, env e target-dir del progetto.
	return strings.HasSuffix(filepath.ToSlash(path), ".cargo/config.toml")
}

// InstallPlan installs rust-analyzer with a single visible command: the rustup component when rustup
// is available (aligned with the toolchain), otherwise the pinned standalone release. No implicit
// `rustup update`/`default` (RS-4.1, RS-9.4).
func (*Language) InstallPlan(toolsRoot string) (lsp.InstallPlan, error) {
	if _, err := lookPath(sdk.ExecutableName("rustup")); err == nil {
		command := sdk.ExecutableName("rustup") + " component add rust-analyzer"
		return lsp.InstallPlan{
			Task:       rustAnalyzerInstallTask,
			Title:      "Install the Rust language server?",
			Label:      "Installing rust-analyzer",
			Note:       "Installs the rust-analyzer component for the active toolchain via rustup. Needs network access now; afterwards rust-analyzer works offline.",
			Command:    command,
			Executable: sdk.ExecutableName("rustup"),
			Arguments:  []string{"component", "add", "rust-analyzer"},
			Languages:  []string{ID},
		}, nil
	}
	return rustAnalyzerStandaloneInstallPlan(toolsRoot)
}

// ClassifiesUsagesByHighlight implements language.HighlightUsages: rust-analyzer marks the reads and the writes of
// fields and variables in its highlights, for any file of the project. Uses of functions and types have no kind.
func (l *Language) ClassifiesUsagesByHighlight() bool { return true }
