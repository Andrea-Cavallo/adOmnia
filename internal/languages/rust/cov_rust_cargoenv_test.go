package rust

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// covRustRedirectUserCache porta la cache utente in una cartella temporanea: su Windows vale
// LocalAppData, su Linux XDG_CACHE_HOME. Così le pulizie della cache restino hermetic.
func covRustRedirectUserCache(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("LocalAppData", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	return dir
}

// TestCovRustCleanAnalyzerCacheRunsTheManagedClean: senza CARGO_TARGET_DIR la pulizia passa dalla
// cartella gestita sotto la cache utente (qui reindirizzata in temp): silenziosa se manca, e
// cancella i file restituendo i byte liberati se c'è.
func TestCovRustCleanAnalyzerCacheRunsTheManagedClean(t *testing.T) {
	cache := covRustRedirectUserCache(t)
	t.Setenv("CARGO_TARGET_DIR", "")
	root := t.TempDir()

	if freed, err := CleanAnalyzerCache(root); err != nil || freed != 0 {
		t.Fatalf("missing cache: freed=%d err=%v", freed, err)
	}
	dir := managedAnalyzerDir(root)
	if dir == "" || !strings.HasPrefix(dir, cache) {
		t.Fatalf("managed dir = %q, want under %q", dir, cache)
	}
	writeFile(t, dir, "debug/blob.bin", "0123456789")
	freed, err := CleanAnalyzerCache(root)
	if err != nil {
		t.Fatal(err)
	}
	if freed != 10 {
		t.Fatalf("freed = %d, want 10", freed)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the managed cache still exists: %v", err)
	}
}

// TestCovRustCacheDirsWithoutUserCache: senza cache utente (LocalAppData/XDG_CACHE_HOME/HOME vuoti)
// le cartelle gestite non esistono e la pulizia non ha nulla da pulire.
func TestCovRustCacheDirsWithoutUserCache(t *testing.T) {
	t.Setenv("LocalAppData", "")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "")
	t.Setenv("CARGO_TARGET_DIR", "")

	if dir := managedAnalyzerDir(t.TempDir()); dir != "" {
		t.Fatalf("managedAnalyzerDir = %q, want empty", dir)
	}
	if _, err := managedAnalyzerRoot(); err == nil {
		t.Fatal("managedAnalyzerRoot must fail without a user cache folder")
	}
	if _, err := removeManagedAnalyzerDir(filepath.Join(t.TempDir(), "x")); err == nil {
		t.Fatal("removeManagedAnalyzerDir must fail without a user cache folder")
	}
	if dir := AnalyzerCacheDir(t.TempDir()); dir != "" {
		t.Fatalf("AnalyzerCacheDir = %q, want empty", dir)
	}
}

// TestCovRustRemoveManagedAnalyzerDirRefusesAFile: un file dentro la cache gestita non è una
// cartella: la pulizia lo rifiuta e non lo tocca.
func TestCovRustRemoveManagedAnalyzerDirRefusesAFile(t *testing.T) {
	covRustRedirectUserCache(t)
	root, err := managedAnalyzerRoot()
	if err != nil {
		t.Fatal(err)
	}
	probe := writeFile(t, root, "probe.txt", "data")
	if _, err := removeManagedAnalyzerDir(probe); err == nil || !strings.Contains(err.Error(), "not a folder") {
		t.Fatalf("a file inside the managed cache must be refused: %v", err)
	}
	if _, err := os.Stat(probe); err != nil {
		t.Fatalf("the refused file was touched: %v", err)
	}
}

// TestCovRustHomeDirsWithoutUserHome: senza home utente (USERPROFILE/HOME vuoti) e senza override
// CARGO_HOME/RUSTUP_HOME, cargoHome e rustupHome sono vuote.
func TestCovRustHomeDirsWithoutUserHome(t *testing.T) {
	t.Setenv("CARGO_HOME", "")
	t.Setenv("RUSTUP_HOME", "")
	t.Setenv("USERPROFILE", "")
	t.Setenv("HOME", "")
	if got := cargoHome(); got != "" {
		t.Fatalf("cargoHome = %q, want empty", got)
	}
	if got := rustupHome(); got != "" {
		t.Fatalf("rustupHome = %q, want empty", got)
	}
}
