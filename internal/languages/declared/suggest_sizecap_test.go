package declared

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The suggestion path reads only the head of a source file (security audit
// F-9d84bb562b): content beyond the cap must not be seen.
func TestFileContainsSeesOnlyTheHead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.c")
	content := strings.Repeat(" ", maxSuggestSourceBytes) + "int main() {}"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if fileContains(path, "int main") {
		t.Fatal("content beyond the read cap must not be visible")
	}
}

func TestFileContainsFindsTextInTheHead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.c")
	if err := os.WriteFile(path, []byte("int main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !fileContains(path, "int main") {
		t.Fatal("expected the head text to be found")
	}
}
