package languagecatalog

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
)

// Every language that detects a unit must also offer a start for the ▶ beside it in the tree:
// a badge whose Play answers "nothing to start" is a broken promise.
func TestEveryDetectedUnitHasAStart(t *testing.T) {
	root := t.TempDir()
	fixtures := map[string]map[string]string{
		"go":      {"go.mod": "module demo\n\ngo 1.22\n", "main.go": "package main\nfunc main() {}\n"},
		"java":    {"pom.xml": "<project><artifactId>demo</artifactId></project>", "src/main/java/demo/App.java": "package demo; public class App { public static void main(String[] a) {} }"},
		"python":  {"pyproject.toml": "[project]\nname = \"demo\"\n", "main.py": "print(1)\n"},
		"rust":    {"Cargo.toml": "[package]\nname = \"demo\"\nversion = \"0.1.0\"\n", "src/main.rs": "fn main() {}\n"},
		"node":    {"package.json": `{"name":"demo","scripts":{"start":"node index.js"}}`, "index.js": ""},
		"cpp":     {"CMakeLists.txt": "project(demo)\n", "src/app.cpp": "int main() { return 0; }\n"},
		"csharp":  {"demo.csproj": "<Project Sdk=\"Microsoft.NET.Sdk\"></Project>", "Program.cs": ""},
		"fsharp":  {"demo.fsproj": "<Project Sdk=\"Microsoft.NET.Sdk\"></Project>", "Program.fs": ""},
		"php":     {"composer.json": "{}", "public/index.php": "<?php"},
		"ruby":    {"Gemfile": "source 'https://rubygems.org'", "main.rb": ""},
		"dart":    {"pubspec.yaml": "name: demo\n", "bin/demo.dart": "void main() {}"},
		"swift":   {"Package.swift": "// swift-tools-version:5.9", "Sources/demo/main.swift": ""},
		"zig":     {"build.zig": "", "src/main.zig": ""},
		"blood":   {"package.blood": "Package { name: \"demo\", entry: \"demo.main\" }", "main.blood": ""},
		"elixir":  {"mix.exs": "defmodule Demo.MixProject do end", "lib/demo.ex": ""},
		"scala":   {"build.sbt": "name := \"demo\"", "src/main/scala/Main.scala": ""},
		"haskell": {"stack.yaml": "resolver: lts-22.0", "demo.cabal": "name: demo", "app/Main.hs": ""},
		"lua":     {"demo-1.0-1.rockspec": "package = 'demo'", "main.lua": ""},
		"perl":    {"cpanfile": "", "main.pl": ""},
		"julia":   {"Project.toml": "name = \"Demo\"", "main.jl": ""},
		"clojure": {"project.clj": "(defproject demo \"0.1.0\")", "src/demo/core.clj": ""},
		"erlang":  {"rebar.config": "{erl_opts, []}.", "src/demo.erl": ""},
	}
	for name, files := range fixtures {
		for path, content := range files {
			full := filepath.Join(root, name, filepath.FromSlash(path))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	registry := NewRegistry()
	units, err := registry.DetectUnits(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	started := map[string]string{}
	for _, unit := range units {
		adapter, _ := registry.Get(unit.Language)
		provider, ok := adapter.(run.SuggestionProvider)
		if !ok {
			continue
		}
		for _, suggestion := range provider.Suggest(context.Background(), root, unit) {
			if suggestion.Action == "run" {
				started[filepath.Base(unit.Root)] = unit.Language + ": " + suggestion.Title
			}
		}
	}
	for name := range fixtures {
		if started[name] == "" {
			t.Errorf("%s: unit detected without a start for ▶", name)
		} else {
			t.Logf("%-8s %s", name, started[name])
		}
	}
}
