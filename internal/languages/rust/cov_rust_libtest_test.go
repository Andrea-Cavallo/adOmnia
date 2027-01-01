package rust

import (
	"os"
	"path/filepath"
	"testing"
)

// TestCovRustLibtestFinishHasNothingToClose: Finish non chiude nessun test "in corso": ogni riga
// di esito libtest è definitiva, quindi alla fine del processo non c'è nulla da marcare.
func TestCovRustLibtestFinishHasNothingToClose(t *testing.T) {
	parser := newLibtestParser("mylib")
	if events := parser.Finish(); events != nil {
		t.Fatalf("Finish = %+v, want nil", events)
	}
	_, _ = parser.Parse([]byte("running 1 test"))
	if events := parser.Finish(); events != nil {
		t.Fatalf("Finish after parse = %+v, want nil", events)
	}
}

// TestCovRustLibtestErrorWithoutColonIsIgnored: una riga che inizia per "error" ma non è nel
// formato rustc (manca il ':' dopo error o il codice [E....]) non produce eventi.
func TestCovRustLibtestErrorWithoutColonIsIgnored(t *testing.T) {
	parser := newLibtestParser("mylib")
	if event, ok := parser.Parse([]byte("error happened without a colon")); ok {
		t.Fatalf("event = %+v, want none", event)
	}
}

// TestCovRustLibtestPanicPathResolvedFromWorkspaceRoot: dentro il blocco stdout del test, il path
// del panic stampato relativo alla radice del workspace viene risolto rispetto alla cartella di
// lavoro (File) e riportati alla radice per il frontend (RelativePath).
func TestCovRustLibtestPanicPathResolvedFromWorkspaceRoot(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "src/lib.rs", "pub fn f() {}\n")
	directory := filepath.Join(root, "crates", "api")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	parser := newLibtestParser("api")
	parser.paths = workspacePaths{directory: directory, root: root}

	if _, ok := parser.Parse([]byte("---- tests::fails stdout ----")); ok {
		t.Fatal("the output block header must not emit an event")
	}
	event, ok := parser.Parse([]byte("thread 'tests::fails' panicked at src/lib.rs:5:5:"))
	if !ok {
		t.Fatal("the panic line must emit an output event")
	}
	if event.Action != "output" || event.Package != "api" || event.Test != "tests/fails" {
		t.Fatalf("event = %+v", event)
	}
	if event.Failure == nil {
		t.Fatal("the panic line must carry the failure location")
	}
	// Il file esiste solo alla radice del workspace: resolve lo risale dalla cartella di lavoro.
	if event.Failure.File != "../../src/lib.rs" || event.Failure.RelativePath != "src/lib.rs" || event.Failure.Line != 5 {
		t.Fatalf("failure = %+v", event.Failure)
	}
}

// TestCovRustAtoiOrZeroRejectsNonDigits: atoiOrZero restituisce 0 su input non numerico, non un
// valore parziale.
func TestCovRustAtoiOrZeroRejectsNonDigits(t *testing.T) {
	cases := []struct {
		value string
		want  int
	}{
		{"5", 5},
		{"007", 7},
		{"", 0},
		{"12x", 0},
		{"x12", 0},
	}
	for _, tc := range cases {
		if got := atoiOrZero(tc.value); got != tc.want {
			t.Errorf("atoiOrZero(%q) = %d, want %d", tc.value, got, tc.want)
		}
	}
}
