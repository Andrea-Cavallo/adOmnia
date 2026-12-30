package declared

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

func TestBloodPackagesReadsTheLockAndTheCache(t *testing.T) {
	root, cache := t.TempDir(), t.TempDir()
	hash := strings.Repeat("ab", 32)
	t.Setenv("BLOOD_PKG_CACHE", cache)
	if err := os.Mkdir(filepath.Join(cache, hash), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package.blood", "Package {\n    deps: [\n        Dep { name: \"mcp\", source: .Blood }\n        Dep { name: \"fresh\", source: .Blood }\n        // Dep { name: \"old\" }\n    ]\n}\n")
	write("package.lock", "Lock {\n  deps: [\n    LockedDep {\n      name: \"mcp\"\n      version: \"0.1.0\"\n      hash: \"blake3:"+hash+"\"\n    }\n    LockedDep {\n      name: \"jsonrpc\"\n      hash: \"blake3:../../evil\"\n    }\n  ]\n}\n")
	got := map[string]BloodPackage{}
	for _, item := range BloodPackages(root) {
		got[item.Name] = item
	}
	if item := got["mcp"]; !item.Direct || item.Version != "0.1.0" || item.Directory != filepath.Join(cache, hash) {
		t.Errorf("mcp = %+v", item)
	}
	if item := got["jsonrpc"]; item.Name == "" || item.Direct || item.Directory != "" || item.Note == "" {
		t.Errorf("jsonrpc = %+v", item)
	}
	if item := got["fresh"]; !item.Direct || !strings.Contains(item.Note, "blood pkg lock") {
		t.Errorf("fresh = %+v", item)
	}
	if _, listed := got["old"]; listed {
		t.Error("a commented dependency was listed")
	}
}

func TestBloodSymbolAt(t *testing.T) {
	text := "@derive(Eq, std.Json)\n"
	for column, want := range map[int]string{3: "derive", 9: "Eq", 13: "std", 18: "std.Json"} {
		symbol, attribute := bloodSymbolAt(text, lsp.Position{Character: column})
		if symbol != want || attribute != (want == "derive") {
			t.Errorf("column %d = %q, attribute %v", column, symbol, attribute)
		}
	}
}
