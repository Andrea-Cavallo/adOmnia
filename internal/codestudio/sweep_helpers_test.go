package codestudio

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/git"
)

// sweepGoFiles è un piccolo progetto Go con una route HTTP e un package interno importato.
var sweepGoFiles = map[string]string{
	"go.mod": "module example.test/sweep\n\ngo 1.22\n",
	"main.go": `package main

import (
	"encoding/json"
	"net/http"

	"example.test/sweep/store"
)

type User struct {
	Name string ` + "`json:\"name\"`" + `
}

func getUser(w http.ResponseWriter, r *http.Request) {
	_ = json.NewEncoder(w).Encode(User{Name: store.Name()})
}

func main() {
	http.HandleFunc("/users", getUser)
	_ = http.ListenAndServe("127.0.0.1:0", nil)
}
`,
	"store/store.go": "package store\n\n// Name restituisce un nome fisso.\nfunc Name() string { return \"ada\" }\n",
}

// writeProjectFiles scrive i file (percorsi con /) sotto root.
func writeProjectFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// sweepRepo crea un repository Git con i file indicati in un unico commit.
func sweepRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := filepath.Join(t.TempDir(), "repo")
	if err := git.Init(git.Config{RepoPath: root, Branch: "main", AuthorName: "T", AuthorEmail: "t@e.com"}); err != nil {
		t.Fatal(err)
	}
	writeProjectFiles(t, root, files)
	if _, err := git.CommitAll(root, "init"); err != nil {
		t.Fatal(err)
	}
	return root
}

// requireGo salta il test quando il toolchain Go non c'è.
func requireGo(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
}

// openSweepSession apre root in un nuovo Service; trusted autorizza gli strumenti.
func openSweepSession(t *testing.T, root string, trusted bool) (*Service, string) {
	t.Helper()
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if trusted {
		if _, err := service.SetToolAuthorization(string(session.ID), true); err != nil {
			t.Fatal(err)
		}
	}
	return service, string(session.ID)
}
