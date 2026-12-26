package maven

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestPomPathRejectsTraversal verifica che coordinate Maven malevole (con "..",
// separatori di percorso o valori assoluti) non producano un percorso che esce
// dalla repository locale.
func TestPomPathRejectsTraversal(t *testing.T) {
	repo := t.TempDir()
	for _, c := range []Coordinate{
		{GroupID: "..", ArtifactID: "x", Version: "1"},
		{GroupID: "a/b", ArtifactID: "x", Version: "1"},
		{GroupID: "a", ArtifactID: "..", Version: "1"},
		{GroupID: "a", ArtifactID: "x", Version: "../../etc"},
		{GroupID: "a", ArtifactID: "x", Version: `C:\evil`},
		{GroupID: "a", ArtifactID: "x", Version: "/etc"},
	} {
		if got := PomPath(repo, c); got != "" {
			t.Fatalf("PomPath(%+v) = %q, attesa stringa vuota", c, got)
		}
	}

	ok := PomPath(repo, Coordinate{GroupID: "org.example", ArtifactID: "demo", Version: "1.2.3"})
	if ok == "" || !strings.HasPrefix(ok, repo) {
		t.Fatalf("PomPath valida = %q", ok)
	}
	rel, err := filepath.Rel(repo, ok)
	if err != nil || strings.HasPrefix(rel, "..") {
		t.Fatalf("PomPath valida esce dalla repository: %q", ok)
	}
}
