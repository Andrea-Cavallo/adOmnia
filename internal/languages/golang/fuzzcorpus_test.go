package golang

import (
	"path/filepath"
	"testing"
)

func TestFuzzCacheDirStaysInsideTheCache(t *testing.T) {
	cache := t.TempDir()
	want := filepath.Join(cache, "fuzz", "example.com", "m", "pkg", "FuzzParse")
	if dir := FuzzCacheDir(cache, "example.com/m/pkg", "FuzzParse"); dir != want {
		t.Fatalf("a valid import path must resolve inside the cache, got %q want %q", dir, want)
	}
	sep := string(filepath.Separator)
	refused := []string{
		"..",
		"../../evil",
		"example.com/../evil",
		"/abs/path",
		"example.com//pkg",
		"example.com/./pkg",
		"example.com/m/pkg/",
		".." + sep + ".." + sep + "evil",
		`..\..\evil`,
		`example.com\m\pkg`,
	}
	for _, importPath := range refused {
		if dir := FuzzCacheDir(cache, importPath, "FuzzParse"); dir != "" {
			t.Errorf("import path %q must be refused, got %q", importPath, dir)
		}
	}
	if filepath.IsAbs(filepath.FromSlash("C:/evil")) {
		if dir := FuzzCacheDir(cache, "C:/evil", "FuzzParse"); dir != "" {
			t.Errorf("an absolute import path must be refused, got %q", dir)
		}
	}
	if dir := FuzzCacheDir(cache, "example.com/m", "notATarget"); dir != "" {
		t.Errorf("an invalid target name must stay refused, got %q", dir)
	}
}
