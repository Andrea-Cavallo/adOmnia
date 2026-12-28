package declared

import (
	"context"
	jsonv1 "encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
)

// maxSuggestSourceBytes caps a source/manifest read on the suggestion path: only the head is
// needed to spot a main definition or a dependency line.
const maxSuggestSourceBytes = 1 << 20

// Suggest implements run.SuggestionProvider for every table row with a manifest: the ▶ beside a
// C/C++, C#, PHP, Swift, Zig… unit starts what that ecosystem calls "run" (`dotnet run`, `swift run`,
// `zig build run`, `mix run`…) or the conventional entry file (main.cpp, index.php, main.rb).
// Nothing runs here: only manifests and file names are read.
func (a adapter) Suggest(_ context.Context, _ string, unit project.Unit) []run.Suggestion {
	if unit.Language != a.id {
		return nil
	}
	configuration, title, ok := a.startConfiguration(unit)
	if !ok {
		return nil
	}
	configuration.Language = a.id
	if configuration.Name == "" {
		configuration.Name = title
	}
	return []run.Suggestion{{
		ID: a.id + "|" + unit.Root + "|run", Language: a.id, Title: a.name + " · " + title,
		Action: "run", UnitRoot: unit.Root, Configuration: configuration,
	}}
}

// projectCommands are the canonical "run this project" commands, keyed by manifest pattern.
var projectCommands = map[string][]string{
	"package.swift": {"swift", "run"},
	"build.zig":     {"zig", "build", "run"},
	"package.blood": {"blood", "run"},
	"build.sbt":     {"sbt", "run"},
	"rebar.config":  {"rebar3", "shell"},
	"project.clj":   {"lein", "run"},
}

func (a adapter) startConfiguration(unit project.Unit) (run.Configuration, string, bool) {
	manifest := strings.ToLower(filepath.Base(unit.Manifest))
	if args := projectCommands[manifest]; args != nil {
		return command(args...)
	}
	switch {
	case a.dotnet:
		if ext := filepath.Ext(manifest); ext == ".csproj" || ext == ".fsproj" {
			return withOptions(KindDotnet, map[string]string{"project": filepath.Base(unit.Manifest)}), "dotnet run", true
		}
		return run.Configuration{}, "", false
	case a.build:
		if source := mainSource(unit.Root); source != "" {
			return withOptions(KindBuildRun, map[string]string{"source": source}), "build & run " + source, true
		}
		return run.Configuration{}, "", false
	}
	if c, title, ok := ecosystemCommand(a.id, unit.Root, manifest); ok {
		return c, title, true
	}
	if len(a.interpreters) > 0 {
		if script := entryScript(a.id, unit.Root); script != "" {
			return withOptions(KindScript, map[string]string{"script": script}), script, true
		}
	}
	return run.Configuration{}, "", false
}

// ecosystemCommand covers the runners that depend on what the manifest says (Phoenix, Flutter, Rails…).
func ecosystemCommand(id, root, manifest string) (run.Configuration, string, bool) {
	switch id {
	case "elixir":
		if fileContains(filepath.Join(root, "mix.exs"), ":phoenix") {
			return command("mix", "phx.server")
		}
		return command("mix", "run", "--no-halt")
	case "dart":
		if fileContains(filepath.Join(root, "pubspec.yaml"), "flutter:") {
			return command("flutter", "run")
		}
		return command("dart", "run")
	case "haskell":
		if manifest == "stack.yaml" || exists(filepath.Join(root, "stack.yaml")) {
			return command("stack", "run")
		}
		return command("cabal", "run")
	case "clojure":
		if fileContains(filepath.Join(root, "deps.edn"), ":run") {
			return command("clojure", "-M:run")
		}
	case "ocaml":
		if exists(filepath.Join(root, "bin", "main.ml")) {
			return command("dune", "exec", "./bin/main.exe")
		}
	case "php":
		if exists(filepath.Join(root, "public", "index.php")) {
			return command("php", "-S", "localhost:8000", "-t", "public")
		}
	case "ruby":
		if exists(filepath.Join(root, "bin", "rails")) {
			return command("ruby", "bin/rails", "server")
		}
		if exists(filepath.Join(root, "config.ru")) {
			return command("rackup")
		}
	}
	return run.Configuration{}, "", false
}

// entryFiles are the conventional entry points of the script languages, most specific first.
var entryFiles = map[string][]string{
	"php":   {"index.php", "main.php", "app.php"},
	"ruby":  {"main.rb", "app.rb", "bin/main.rb"},
	"lua":   {"main.lua", "init.lua", "src/main.lua"},
	"perl":  {"main.pl", "app.pl", "bin/app.pl"},
	"r":     {"main.R", "app.R", "run.R"},
	"julia": {"main.jl", "run.jl", "src/main.jl"},
}

func entryScript(id, root string) string {
	for _, candidate := range entryFiles[id] {
		if exists(filepath.Join(root, filepath.FromSlash(candidate))) {
			return candidate
		}
	}
	return ""
}

// mainSource is the C/C++ file with main in the unit root or src/, by name first, then by content.
func mainSource(root string) string {
	for _, folder := range []string{"", "src"} {
		for _, name := range []string{"main.cpp", "main.cc", "main.cxx", "main.c"} {
			if candidate := filepath.Join(folder, name); exists(filepath.Join(root, candidate)) {
				return filepath.ToSlash(candidate)
			}
		}
	}
	for _, folder := range []string{"", "src"} {
		entries, err := os.ReadDir(filepath.Join(root, folder))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			switch strings.ToLower(filepath.Ext(entry.Name())) {
			case ".c", ".cpp", ".cc", ".cxx":
			default:
				continue
			}
			candidate := filepath.Join(folder, entry.Name())
			if data, err := readHead(filepath.Join(root, candidate), maxSuggestSourceBytes); err == nil && mainDefinition.Match(data) {
				return filepath.ToSlash(candidate)
			}
		}
	}
	return ""
}

func command(args ...string) (run.Configuration, string, bool) {
	return run.Configuration{Kind: "command", Target: args[0], ProgramArguments: args[1:]}, strings.Join(args, " "), true
}

func withOptions(kind string, options map[string]string) run.Configuration {
	data, _ := jsonv1.Marshal(options) // a map of strings always marshals
	return run.Configuration{Kind: run.Kind(kind), LanguageOptions: data}
}

func exists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func fileContains(path, text string) bool {
	data, err := readHead(path, maxSuggestSourceBytes)
	return err == nil && strings.Contains(string(data), text)
}
