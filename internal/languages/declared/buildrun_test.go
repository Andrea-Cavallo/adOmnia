package declared

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
)

func nativeAdapterFor(t *testing.T, id string) nativeAdapter {
	t.Helper()
	for _, language := range Languages() {
		if language.ID() == id {
			adapter, ok := language.(nativeAdapter)
			if !ok {
				t.Fatalf("%s is not a native adapter", id)
			}
			return adapter
		}
	}
	t.Fatalf("language %s not registered", id)
	return nativeAdapter{}
}

func fakeToolchain(t *testing.T, tools ...string) {
	t.Helper()
	t.Cleanup(func() { lookPath = defaultLookPath })
	available := map[string]bool{}
	for _, tool := range tools {
		available[tool] = true
	}
	lookPath = func(name string) (string, error) {
		if available[name] {
			return "/usr/bin/" + name, nil
		}
		return "", errors.New("not found")
	}
}

// scriptOf is the generated script a spec runs: cmd.exe starts it directly, sh takes it as argument.
func scriptOf(spec run.CommandSpec) string {
	return append([]string{spec.Executable}, spec.Arguments...)[len(spec.Arguments)]
}

func TestBuildRunCompilesLegacyCAndRunsIt(t *testing.T) {
	fakeToolchain(t, "clang")
	root := t.TempDir()
	writeProjectFile(t, root, "hello.c", "main() { return 0; }\n")

	spec, err := nativeAdapterFor(t, "cpp").CommandSpec(run.Request{
		Kind: KindBuildRun, Root: root, WorkingDirectory: root,
		LanguageOptions: []byte(`{"source":"hello.c"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(spec.DisplayCommand, "/usr/bin/clang") || !strings.Contains(spec.DisplayCommand, "&&") {
		t.Fatalf("display command = %q", spec.DisplayCommand)
	}
	content, err := os.ReadFile(scriptOf(spec))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "-Wno-implicit-int") {
		t.Fatalf("legacy C needs -Wno-implicit-int:\n%s", content)
	}
}

func TestBuildRunGathersTheFolderSourcesOfACppProgram(t *testing.T) {
	fakeToolchain(t, "g++")
	root := t.TempDir()
	writeProjectFile(t, root, "main.cpp", "int main() { return 0; }\n")
	writeProjectFile(t, root, "stock.cpp", "int stock() { return 1; }\n")
	writeProjectFile(t, root, "notes.txt", "not a source\n")

	spec, err := nativeAdapterFor(t, "cpp").CommandSpec(run.Request{
		Kind: KindBuildRun, Root: root, WorkingDirectory: root,
		LanguageOptions: []byte(`{"source":"main.cpp"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(scriptOf(spec))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "main.cpp") || !strings.Contains(string(content), "stock.cpp") || strings.Contains(string(content), "notes.txt") {
		t.Fatalf("sources = %s", content)
	}
	if strings.Contains(string(content), "-Wno-implicit-int") {
		t.Fatalf("C++ must not get the C flag:\n%s", content)
	}
}

func TestBuildRunKeepsSeparateProgramsApart(t *testing.T) {
	fakeToolchain(t, "g++")
	root := t.TempDir()
	writeProjectFile(t, root, "one.cpp", "int main() { return 0; }\n")
	writeProjectFile(t, root, "two.cpp", "int main() { return 1; }\n")

	spec, err := nativeAdapterFor(t, "cpp").CommandSpec(run.Request{
		Kind: KindBuildRun, Root: root, WorkingDirectory: root,
		LanguageOptions: []byte(`{"source":"one.cpp"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(scriptOf(spec))
	if strings.Contains(string(content), "two.cpp") {
		t.Fatalf("two programs in one folder must not be compiled together:\n%s", content)
	}
}

func TestBuildRunNeedsACompilerAndASource(t *testing.T) {
	fakeToolchain(t)
	root := t.TempDir()
	writeProjectFile(t, root, "hello.c", "main() { return 0; }\n")
	adapter := nativeAdapterFor(t, "cpp")

	if _, err := adapter.CommandSpec(run.Request{Kind: KindBuildRun, Root: root, WorkingDirectory: root,
		LanguageOptions: []byte(`{"source":"hello.c"}`)}); err == nil || !strings.HasPrefix(err.Error(), "clang is not on PATH") {
		t.Fatalf("missing compiler must be explained: %v", err)
	}
	if _, err := adapter.CommandSpec(run.Request{Kind: KindBuildRun, Root: root, WorkingDirectory: root,
		LanguageOptions: []byte(`{}`)}); err == nil {
		t.Fatal("empty source must be refused")
	}
}
