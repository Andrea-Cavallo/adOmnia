package blood

import (
	"os"
	"path/filepath"
	"testing"

	idetesting "github.com/Andrea-Cavallo/adOmnia/internal/ide/testing"
)

func writeProjectFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func treeFromEvents(t *testing.T, events []idetesting.Event) []idetesting.TestResult {
	t.Helper()
	tree := idetesting.NewTree()
	for _, event := range events {
		tree.Apply(event)
	}
	results, _ := tree.Snapshot()
	return results
}

func findTest(results []idetesting.TestResult, pkg, name string) *idetesting.TestResult {
	for i := range results {
		if results[i].Package == pkg && results[i].Name == name {
			return &results[i]
		}
	}
	return nil
}
