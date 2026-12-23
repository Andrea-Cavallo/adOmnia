package rust

import (
	"fmt"
	"regexp"
	"runtime"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/sdk"
)

var (
	componentName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	// channelName accetta stable/beta/nightly, versioni complete o parziali e nightly datate
	// ("nightly-2024-01-01"), ma rifiuta path e metacaratteri di shell.
	channelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]*$`)
)

// ComponentInstallPlan è l'installazione di un componente rustup come comando visibile e
// confermato (RS-2.3): `rustup component add <component>`. Nessun `rustup update`/`default`
// implicito, nessun download silenzioso.
func (*Language) ComponentInstallPlan(component string) (lsp.InstallPlan, error) {
	if !componentName.MatchString(component) {
		return lsp.InstallPlan{}, fmt.Errorf("enter a valid rustup component name")
	}
	return rustupInstallPlan("install-rust-component-"+component, "Install the Rust component?", "Installing "+component,
		[]string{"component", "add", component})
}

// ToolchainInstallPlan è l'installazione di un canale rustup (RS-2.3): `rustup toolchain install
// <channel>`. Non cambia mai il default della macchina senza conferma.
func (*Language) ToolchainInstallPlan(channel string) (lsp.InstallPlan, error) {
	if !channelName.MatchString(channel) {
		return lsp.InstallPlan{}, fmt.Errorf("enter a valid toolchain (stable, nightly or a version like 1.85.0)")
	}
	return rustupInstallPlan("install-rust-toolchain", "Install the Rust toolchain?", "Installing toolchain "+channel,
		[]string{"toolchain", "install", channel})
}

func rustupInstallPlan(task, title, label string, arguments []string) (lsp.InstallPlan, error) {
	if _, err := lookPath(sdk.ExecutableName("rustup")); err != nil {
		return lsp.InstallPlan{}, fmt.Errorf("rustup is required to install Rust toolchains and components: install Rust (https://rustup.rs) and try again")
	}
	command := sdk.ExecutableName("rustup") + " " + strings.Join(arguments, " ")
	return lsp.InstallPlan{
		Task:       task,
		Title:      title,
		Label:      label,
		Note:       "Installs via rustup for the active toolchain. Needs network access now; afterwards it works offline. The default toolchain is never changed without your confirmation.",
		Command:    command,
		Executable: sdk.ExecutableName("rustup"),
		Arguments:  arguments,
		Languages:  []string{ID},
	}, nil
}

// RustupURL è la pagina ufficiale di installazione, mostrata quando non c'è un comando da proporre.
const RustupURL = "https://rustup.rs"

// RustInstallPlan installa Rust (rustup + toolchain stable) quando sulla macchina non c'è nulla:
// winget su Windows, lo script ufficiale di rustup.rs altrove. Comando visibile e confermato, come
// ogni installazione di tool; dopo, cargo viene trovato in ~/.cargo/bin senza riavviare adOmnia.
func (*Language) RustInstallPlan() (lsp.InstallPlan, error) {
	plan := lsp.InstallPlan{
		Task:      "install-rust",
		Title:     "Install Rust?",
		Label:     "Installing Rust",
		Note:      "Installs rustup and the stable toolchain for your user. Needs network access now; afterwards it works offline.",
		Languages: []string{ID},
	}
	if runtime.GOOS == "windows" {
		winget, err := lookPath("winget.exe")
		if err != nil {
			return lsp.InstallPlan{}, fmt.Errorf("winget is not available: download the Rust installer from %s", RustupURL)
		}
		plan.Executable = winget
		plan.Arguments = []string{"install", "--id", "Rustlang.Rustup", "-e", "--accept-source-agreements", "--accept-package-agreements"}
		plan.Command = "winget " + strings.Join(plan.Arguments, " ")
		plan.Note += " Building on Windows also needs the Visual Studio C++ Build Tools."
		return plan, nil
	}
	sh, err := lookPath("sh")
	if err != nil {
		return lsp.InstallPlan{}, fmt.Errorf("no shell found: install Rust from %s", RustupURL)
	}
	script := "curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh -s -- -y"
	plan.Executable = sh
	plan.Arguments = []string{"-c", script}
	plan.Command = script
	return plan, nil
}
