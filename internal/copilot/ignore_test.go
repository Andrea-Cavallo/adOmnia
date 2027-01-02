package copilot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeAIIgnore(t *testing.T, content string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".adomnia"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".adomnia", "aiignore"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestContextFilterDirectoryPatterns(t *testing.T) {
	for _, tc := range []struct {
		pattern            string
		excluded, included []string
	}{
		{"customers/", []string{"customers/a.csv", "customers/2026/b.csv", "data/customers/c.csv"}, []string{"customers.go", "old-customers/a.csv", "internal/customers.go"}},
		{"/customers/", []string{"customers/a.csv", "data/customers/c.csv"}, []string{"main.go"}},
		{"data/private/", []string{"data/private/a.go", "apps/data/private/b/c.go"}, []string{"data/public/a.go", "private/a.go"}},
		{"**/fixtures/", []string{"fixtures/a.json", "internal/api/fixtures/b.json"}, []string{"fixtures.go"}},
		{"build-*/", []string{"build-linux/out.txt", "ci/build-mac/a/b.txt"}, []string{"build/out.txt", "build-notes.md"}},
		{"app/[id]/**", []string{"app/[id]/page.tsx"}, []string{"app/page.tsx"}},
		{"./customers/", []string{"customers/a.csv"}, []string{"main.go"}},
		{"private", []string{"private", "private/a.go", "apps/private/b/c.go"}, []string{"private.go", "myprivate/a.go"}},
		{"data/private", []string{"data/private/a.go", "apps/data/private/b.go"}, []string{"private/a.go"}},
		{"**/config/prod.yaml", []string{"config/prod.yaml", "services/config/prod.yaml", "a/b/config/prod.yaml"}, []string{"config/dev.yaml", "prod.yaml"}},
		{"**/config/*.json", []string{"app/config/a.json"}, []string{"app/config/a.yaml", "app/a.json"}},
		{".env.local", []string{".env.local", "web/.env.local"}, []string{"env.local"}},
		{"# customers/", nil, []string{"customers/a.csv"}},
		{"/", nil, []string{"main.go", "customers/a.csv"}},
	} {
		t.Run(tc.pattern, func(t *testing.T) {
			filter := LoadContextFilter(writeAIIgnore(t, tc.pattern+"\n"))
			for _, path := range tc.excluded {
				if !filter.Excluded(path) {
					t.Errorf("%q is not excluded", path)
				}
			}
			for _, path := range tc.included {
				if filter.Excluded(path) {
					t.Errorf("%q is excluded", path)
				}
			}
		})
	}
}

func TestContextFilterFailsClosedWhenAIIgnoreCannotBeRead(t *testing.T) {
	// A directory in place of the file opens but cannot be read; a symlink loop cannot be opened.
	directory := t.TempDir()
	if err := os.MkdirAll(filepath.Join(directory, ".adomnia", "aiignore"), 0o700); err != nil {
		t.Fatal(err)
	}
	loop := writeAIIgnore(t, "")
	link := filepath.Join(loop, ".adomnia", "aiignore")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	roots := map[string]string{"directory": directory, "line too long": writeAIIgnore(t, strings.Repeat("a", 1<<20)+"\ncustomers/\n")}
	if os.Symlink("aiignore", link) == nil { // Windows may not allow symlinks.
		roots["unopenable"] = loop
	}
	for name, root := range roots {
		for _, local := range []bool{false, true} {
			if !LoadContextFilterFor(root, local).Excluded("main.go") {
				t.Errorf("%s (local %v): main.go is not excluded", name, local)
			}
		}
	}
	if LoadContextFilter(t.TempDir()).Excluded("main.go") {
		t.Error("a missing aiignore must not exclude anything")
	}
}
