package codestudio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/largefile"
)

func TestLargeTextOpensReadOnlyInBlocks(t *testing.T) {
	root := t.TempDir()
	line := strings.Repeat("x", 99) + "\n"
	files := map[string]string{"big.log": strings.Repeat(line, int(MaxDocumentBytes)/100+1), "big.bin": strings.Repeat("\x00", int(MaxDocumentBytes)+1)}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	project := Project{RealPath: root, RootPath: root}
	session := Session{ID: "s", Project: project}
	manager := NewDocumentManager()
	opened, err := manager.OpenDocument(session, "big.log")
	if err != nil {
		t.Fatal(err)
	}
	if opened.Document.Language != largefile.Language || !opened.Document.ReadOnly || opened.Content != "" {
		t.Fatalf("not a read-only large text: %+v", opened.Document)
	}
	// The editor has no text of this file: a save must never reach the disk.
	if _, err := manager.SaveDocument(session, opened.Document.ID, "", "", true); err == nil {
		t.Fatal("a large file was overwritten")
	}
	if _, err := manager.OpenDocument(session, "big.bin"); err == nil {
		t.Fatal("binary file opened")
	}
	if _, err := manager.resolveProjectPathLimit(project, "../outside.log", 1<<40); err == nil {
		t.Fatal("path outside the project accepted")
	}
}
