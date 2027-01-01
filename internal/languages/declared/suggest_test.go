package declared

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
)

// suggestUnit builds a unit of the row id in a fresh folder with the given files and asks the row
// for its run suggestion. manifest is the unit's manifest file name; the file itself is written
// only when it is also in files.
func suggestUnit(t *testing.T, id, manifest string, files map[string]string) (string, []run.Suggestion) {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		writeProjectFile(t, root, name, content)
	}
	unit := project.Unit{Language: id, Root: root, Manifest: filepath.Join(root, manifest)}
	provider, ok := rowAdapter(t, id).(run.SuggestionProvider)
	if !ok {
		t.Fatalf("%s provides no run suggestions", id)
	}
	return root, provider.Suggest(t.Context(), root, unit)
}

func TestSuggestIgnoresUnitsOfOtherLanguages(t *testing.T) {
	root := t.TempDir()
	unit := project.Unit{Language: "zig", Root: root, Manifest: filepath.Join(root, "build.zig")}
	if got := rowAdapter(t, "swift").(run.SuggestionProvider).Suggest(t.Context(), root, unit); got != nil {
		t.Fatalf("swift suggested a zig unit: %+v", got)
	}
}

// The manifest alone decides the command for the ecosystems with a canonical "run this project".
func TestSuggestManifestCommand(t *testing.T) {
	for _, tc := range []struct {
		id, manifest, title, target string
		args                        []string
	}{
		{"swift", "package.swift", "swift run", "swift", []string{"run"}},
		{"zig", "build.zig", "zig build run", "zig", []string{"build", "run"}},
		{"blood", "package.blood", "blood run", "blood", []string{"run"}},
		{"scala", "build.sbt", "sbt run", "sbt", []string{"run"}},
		{"clojure", "project.clj", "lein run", "lein", []string{"run"}},
		{"erlang", "rebar.config", "rebar3 shell", "rebar3", []string{"shell"}},
	} {
		t.Run(tc.id, func(t *testing.T) {
			root, got := suggestUnit(t, tc.id, tc.manifest, nil)
			if len(got) != 1 {
				t.Fatalf("suggestions = %+v", got)
			}
			s := got[0]
			if s.ID != tc.id+"|"+root+"|run" || s.Language != tc.id || s.Action != "run" || s.UnitRoot != root {
				t.Errorf("suggestion = %+v", s)
			}
			if want := rowAdapter(t, tc.id).Name() + " · " + tc.title; s.Title != want {
				t.Errorf("title = %q, want %q", s.Title, want)
			}
			c := s.Configuration
			if c.Language != tc.id || c.Name != tc.title || c.Kind != "command" || c.Target != tc.target ||
				!slices.Equal(c.ProgramArguments, tc.args) || len(c.LanguageOptions) != 0 {
				t.Errorf("configuration = %+v", c)
			}
		})
	}
}

func TestSuggestDotnetProject(t *testing.T) {
	for _, tc := range []struct{ id, manifest string }{
		{"csharp", "App.csproj"},
		{"fsharp", "Lib.fsproj"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			_, got := suggestUnit(t, tc.id, tc.manifest, map[string]string{tc.manifest: "<Project/>"})
			if len(got) != 1 {
				t.Fatalf("suggestions = %+v", got)
			}
			c := got[0].Configuration
			if c.Kind != KindDotnet || c.Name != "dotnet run" || c.Language != tc.id {
				t.Errorf("configuration = %+v", c)
			}
			var options map[string]string
			if err := json.Unmarshal(c.LanguageOptions, &options); err != nil || options["project"] != tc.manifest {
				t.Errorf("options = %s, %v", c.LanguageOptions, err)
			}
			if want := rowAdapter(t, tc.id).Name() + " · dotnet run"; got[0].Title != want {
				t.Errorf("title = %q, want %q", got[0].Title, want)
			}
		})
	}
	// A solution is not a runnable project: the dotnet row suggests nothing for it.
	if _, got := suggestUnit(t, "csharp", "App.sln", map[string]string{"App.sln": ""}); got != nil {
		t.Fatalf("a .sln unit got a suggestion: %+v", got)
	}
}

func TestSuggestBuildRun(t *testing.T) {
	for _, tc := range []struct {
		name   string
		files  map[string]string
		source string
	}{
		{"main by name", map[string]string{"main.cpp": "int main() {}\n"}, "main.cpp"},
		{"main in src", map[string]string{"src/main.c": "int main(void) { return 0; }\n"}, "src/main.c"},
		{"main by content", map[string]string{
			"program.cxx": "int main() {\n\treturn 0;\n}\n",
			"notes.txt":   "not a source\n",
		}, "program.cxx"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, got := suggestUnit(t, "cpp", "CMakeLists.txt", tc.files)
			if len(got) != 1 {
				t.Fatalf("suggestions = %+v", got)
			}
			c := got[0].Configuration
			if c.Kind != KindBuildRun || c.Name != "build & run "+tc.source {
				t.Errorf("configuration = %+v", c)
			}
			var options map[string]string
			if err := json.Unmarshal(c.LanguageOptions, &options); err != nil || options["source"] != tc.source {
				t.Errorf("options = %s, %v", c.LanguageOptions, err)
			}
		})
	}
	// Without a main there is nothing to build and run.
	if _, got := suggestUnit(t, "cpp", "CMakeLists.txt",
		map[string]string{"helper.cpp": "int add(int a, int b) { return a + b; }\n"}); got != nil {
		t.Fatalf("a main-less unit got a suggestion: %+v", got)
	}
}

// The runners that depend on what the manifest and the folder contain: Phoenix, Flutter, Stack,
// the Clojure CLI, dune, the PHP built-in server, Rails and Rack, and the script entry files.
func TestSuggestEcosystemCommand(t *testing.T) {
	for _, tc := range []struct {
		name             string
		id, manifest     string
		files            map[string]string
		title, target    string
		args             []string
		kind, opt, value string
	}{
		{
			name: "elixir phoenix", id: "elixir", manifest: "mix.exs",
			files:  map[string]string{"mix.exs": "defmodule P do\n  def project, do: [app: :phoenix]\nend\n"},
			title:  "mix phx.server",
			target: "mix", args: []string{"phx.server"},
		},
		{
			name: "elixir plain", id: "elixir", manifest: "mix.exs",
			files:  map[string]string{"mix.exs": "defmodule P do\n  def project, do: [app: :p]\nend\n"},
			title:  "mix run --no-halt",
			target: "mix", args: []string{"run", "--no-halt"},
		},
		{
			name: "dart flutter", id: "dart", manifest: "pubspec.yaml",
			files:  map[string]string{"pubspec.yaml": "name: app\nflutter:\n  uses-material-design: true\n"},
			title:  "flutter run",
			target: "flutter", args: []string{"run"},
		},
		{
			name: "dart plain", id: "dart", manifest: "pubspec.yaml",
			files:  map[string]string{"pubspec.yaml": "name: app\n"},
			title:  "dart run",
			target: "dart", args: []string{"run"},
		},
		{
			name: "haskell stack manifest", id: "haskell", manifest: "stack.yaml",
			title:  "stack run",
			target: "stack", args: []string{"run"},
		},
		{
			name: "haskell stack file", id: "haskell", manifest: "app.cabal",
			files:  map[string]string{"stack.yaml": "resolver: lts-22\n"},
			title:  "stack run",
			target: "stack", args: []string{"run"},
		},
		{
			name: "haskell cabal", id: "haskell", manifest: "app.cabal",
			files:  map[string]string{"app.cabal": "name: app\n"},
			title:  "cabal run",
			target: "cabal", args: []string{"run"},
		},
		{
			name: "clojure deps with run alias", id: "clojure", manifest: "deps.edn",
			files:  map[string]string{"deps.edn": "{:aliases {:run {:main-opts [\"-m\" \"app\"]}}}\n"},
			title:  "clojure -M:run",
			target: "clojure", args: []string{"-M:run"},
		},
		{
			name: "clojure deps without run alias", id: "clojure", manifest: "deps.edn",
			files: map[string]string{"deps.edn": "{:deps {}}\n"},
		},
		{
			name: "ocaml dune executable", id: "ocaml", manifest: "dune-project",
			files:  map[string]string{"bin/main.ml": "let () = print_endline \"hi\"\n"},
			title:  "dune exec ./bin/main.exe",
			target: "dune", args: []string{"exec", "./bin/main.exe"},
		},
		{
			name: "ocaml no executable", id: "ocaml", manifest: "dune-project",
			files: map[string]string{"dune-project": "(lang dune 3.0)\n"},
		},
		{
			name: "php built-in server", id: "php", manifest: "composer.json",
			files:  map[string]string{"public/index.php": "<?php\n"},
			title:  "php -S localhost:8000 -t public",
			target: "php", args: []string{"-S", "localhost:8000", "-t", "public"},
		},
		{
			name: "php entry script", id: "php", manifest: "composer.json",
			files: map[string]string{"index.php": "<?php\n"},
			title: "index.php", kind: KindScript, opt: "script", value: "index.php",
		},
		{
			name: "php later entry candidate", id: "php", manifest: "composer.json",
			files: map[string]string{"main.php": "<?php\n"},
			title: "main.php", kind: KindScript, opt: "script", value: "main.php",
		},
		{
			name: "php nothing to run", id: "php", manifest: "composer.json",
			files: map[string]string{"composer.json": "{}\n"},
		},
		{
			name: "ruby rails", id: "ruby", manifest: "Gemfile",
			files:  map[string]string{"bin/rails": "#!/usr/bin/env ruby\n"},
			title:  "ruby bin/rails server",
			target: "ruby", args: []string{"bin/rails", "server"},
		},
		{
			name: "ruby rackup", id: "ruby", manifest: "Gemfile",
			files:  map[string]string{"config.ru": "run App\n"},
			title:  "rackup",
			target: "rackup", args: []string{},
		},
		{
			name: "ruby entry script", id: "ruby", manifest: "Gemfile",
			files: map[string]string{"main.rb": "puts 1\n"},
			title: "main.rb", kind: KindScript, opt: "script", value: "main.rb",
		},
		{
			name: "ruby nested entry script", id: "ruby", manifest: "Gemfile",
			files: map[string]string{"bin/main.rb": "puts 1\n"},
			title: "bin/main.rb", kind: KindScript, opt: "script", value: "bin/main.rb",
		},
		{
			name: "ruby nothing to run", id: "ruby", manifest: "Gemfile",
			files: map[string]string{"Gemfile": "source \"https://rubygems.org\"\n"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, got := suggestUnit(t, tc.id, tc.manifest, tc.files)
			if tc.title == "" {
				if got != nil {
					t.Fatalf("unexpected suggestion: %+v", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("suggestions = %+v", got)
			}
			s := got[0]
			if s.ID != tc.id+"|"+root+"|run" || s.Language != tc.id || s.Action != "run" || s.UnitRoot != root {
				t.Errorf("suggestion = %+v", s)
			}
			if want := rowAdapter(t, tc.id).Name() + " · " + tc.title; s.Title != want {
				t.Errorf("title = %q, want %q", s.Title, want)
			}
			c := s.Configuration
			if c.Language != tc.id || c.Name != tc.title {
				t.Errorf("configuration = %+v", c)
			}
			if tc.kind != "" {
				if c.Kind != run.Kind(tc.kind) {
					t.Errorf("kind = %q, want %q", c.Kind, tc.kind)
				}
				var options map[string]string
				if err := json.Unmarshal(c.LanguageOptions, &options); err != nil || options[tc.opt] != tc.value {
					t.Errorf("options = %s, %v", c.LanguageOptions, err)
				}
				return
			}
			if c.Kind != "command" || c.Target != tc.target || !slices.Equal(c.ProgramArguments, tc.args) {
				t.Errorf("configuration = %+v", c)
			}
		})
	}
}

// mainSource prefers the conventional file names, root before src, and only then reads sources.
func TestMainSourcePrefersConventionalNames(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"root before src", map[string]string{
			"main.cpp":   "int main() {}\n",
			"src/main.c": "int main(void) { return 0; }\n",
		}, "main.cpp"},
		{"src when the root has none", map[string]string{"src/main.cc": "int main() {}\n"}, "src/main.cc"},
		{"a later conventional name", map[string]string{"main.cxx": "int main() {}\n"}, "main.cxx"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for name, content := range tc.files {
				writeProjectFile(t, root, name, content)
			}
			if got := mainSource(root); got != tc.want {
				t.Errorf("mainSource = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMainSourceFallsBackToContent(t *testing.T) {
	// A prototype is not a definition, and non-C files are not read at all.
	root := t.TempDir()
	writeProjectFile(t, root, "decl.c", "int main(void);\n")
	writeProjectFile(t, root, "notes.txt", "not a source\n")
	writeProjectFile(t, root, "real.c", "int main(void) {\n\treturn 0;\n}\n")
	if got := mainSource(root); got != "real.c" {
		t.Errorf("mainSource = %q, want real.c", got)
	}
	// The content scan also looks in src/.
	root = t.TempDir()
	writeProjectFile(t, root, "readme.md", "docs\n")
	writeProjectFile(t, root, "src/util.cpp", "int main() {\n\treturn 0;\n}\n")
	if got := mainSource(root); got != "src/util.cpp" {
		t.Errorf("mainSource = %q, want src/util.cpp", got)
	}
	// No main anywhere.
	root = t.TempDir()
	writeProjectFile(t, root, "helper.c", "int add(int a, int b) { return a + b; }\n")
	if got := mainSource(root); got != "" {
		t.Errorf("mainSource = %q, want empty", got)
	}
	// An unreadable root simply has no main.
	if got := mainSource(filepath.Join(t.TempDir(), "missing")); got != "" {
		t.Errorf("mainSource = %q, want empty", got)
	}
}
