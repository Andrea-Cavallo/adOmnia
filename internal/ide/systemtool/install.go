package systemtool

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

// pkg is one installable package. An empty id means that manager cannot install it for adOmnia.
type pkg struct{ name, winget, brew, apt string }

var (
	compiler = pkg{"a C/C++ compiler (GCC)", "BrechtSanders.WinLibs.POSIX.UCRT", "gcc", "build-essential"}
	cmake    = pkg{"CMake", "Kitware.CMake", "cmake", "cmake"}
	node     = pkg{"Node.js", "OpenJS.NodeJS.LTS", "node", "nodejs npm"}
	perl     = pkg{"Perl", "StrawberryPerl.StrawberryPerl", "perl", "perl"}
	lua      = pkg{"Lua", "DEVCOM.Lua", "lua", "lua5.4"}
	elixir   = pkg{"Elixir", "", "elixir", "elixir"}
	python   = pkg{"Python 3", "Python.Python.3.13", "python", "python3 python3-venv"}
)

// packages maps the command a run did not find to the package that brings it.
var packages = map[string]pkg{
	"clang": compiler, "clang++": compiler, "gcc": compiler, "g++": compiler, "cc": compiler, "c++": compiler,
	"cmake": cmake, "ctest": cmake,
	"node": node, "npm": node,
	"python": python, "python3": python,
	"dotnet": {"the .NET SDK", "Microsoft.DotNet.SDK.10", "dotnet", "dotnet-sdk-10.0"},
	"php":    {"PHP", "PHP.PHP.8.4", "php", "php-cli"},
	"ruby":   {"Ruby", "RubyInstallerTeam.Ruby.3.4", "ruby", "ruby-full"},
	"lua":    lua, "luajit": lua,
	"dart": {"the Dart SDK", "Google.DartSDK", "", ""},
	"perl": perl, "prove": perl,
	"elixir": elixir, "mix": elixir,
	"Rscript": {"R", "", "r", "r-base"},
	"julia":   {"Julia", "Julialang.Juliaup", "juliaup", ""},
	"pwsh":    {"PowerShell 7", "Microsoft.PowerShell", "", ""},
	"zig":     {"Zig", "zig.zig", "zig", ""},
	"swift":   {"Swift", "Swift.Toolchain", "", ""},
	"sbt":     {"sbt", "sbt.sbt", "sbt", ""},
	"claude":  {"Claude Code", "Anthropic.ClaudeCode", "claude-code", ""},
	"codex":   {"Codex CLI", "OpenAI.Codex", "codex", ""},
	"stack":   {"Haskell Stack", "commercialhaskell.stack", "haskell-stack", "haskell-stack"},
}

// InstallPlan is the one visible command that installs the package bringing command. It runs nothing.
func InstallPlan(command string) (lsp.InstallPlan, error) {
	return installPlan(command, runtime.GOOS, LookPath)
}

func installPlan(command, goos string, lookPath func(string) (string, error)) (lsp.InstallPlan, error) {
	item, ok := packages[command]
	if !ok {
		return lsp.InstallPlan{}, fmt.Errorf("adOmnia cannot install %s by itself: install it, then press Play again (no restart needed)", command)
	}
	manager, id, arguments := "", "", []string(nil)
	switch goos {
	case "windows":
		manager, id = "winget", item.winget
		arguments = []string{"install", "--id", id, "-e", "--accept-source-agreements", "--accept-package-agreements", "--disable-interactivity"}
	case "darwin":
		manager, id = "brew", item.brew
		arguments = []string{"install", id}
	default:
		// Linux package managers need the administrator password, which the Run console cannot ask.
		if item.apt == "" {
			return lsp.InstallPlan{}, fmt.Errorf("install %s with your distribution's package manager, then press Play again", item.name)
		}
		return lsp.InstallPlan{}, fmt.Errorf("install %s from a terminal, then press Play again. Debian/Ubuntu: sudo apt install %s", item.name, item.apt)
	}
	if id == "" {
		return lsp.InstallPlan{}, fmt.Errorf("%s has no %s package adOmnia can install: install %s, then press Play again (no restart needed)", item.name, manager, item.name)
	}
	binary, err := lookPath(manager)
	if err != nil {
		return lsp.InstallPlan{}, fmt.Errorf("%s is not available on this computer: install %s, then press Play again (no restart needed)", manager, item.name)
	}
	return lsp.InstallPlan{
		Task:       "install-system-" + command,
		Title:      "Install " + item.name + "?",
		Label:      "Installing " + strings.TrimPrefix(strings.TrimPrefix(item.name, "a "), "the "),
		Note:       "This program needs " + item.name + ", which was not found on this computer. adOmnia installs it with " + manager + " and then starts the program again. It needs network access, and the system may ask for permission.",
		Command:    manager + " " + strings.Join(arguments, " "),
		Executable: binary,
		Arguments:  arguments,
	}, nil
}
