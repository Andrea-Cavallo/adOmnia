package codestudio

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

// A branch switch: many files created, rewritten and deleted at once. The tree gets few batches and the
// Quick Open index ends up equal to a fresh scan.
func TestTenThousandChangesEndInTheSameIndex(t *testing.T) {
	root := t.TempDir()
	write := func(folder, file int, text string) {
		path := filepath.Join(root, fmt.Sprintf("d%02d", folder), fmt.Sprintf("f%03d.go", file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for index := range 5000 {
		write(index/500, index%500, "package a\n")
	}
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.QuickOpen(string(session.ID), "", 1); err != nil {
		t.Fatal(err)
	}
	var batches atomic.Int32
	manager := NewWatchManager(func(id SessionID, batch FilesChanged) {
		batches.Add(1)
		service.filesChanged(id, batch)
	})
	t.Cleanup(manager.Shutdown)
	if err := manager.Watch(session.ID, session.Project.RealPath, nil); err != nil {
		t.Fatal(err)
	}
	for index := range 5000 {
		write(10+index/500, index%500, "package b\n") // new folders
	}
	for index := range 2500 {
		write(index/500, index%500, "package c\n")
	}
	for index := 2500; index < 5000; index++ { // files, not folders: Windows may still hold a watched folder
		if err := os.Remove(filepath.Join(root, fmt.Sprintf("d%02d", index/500), fmt.Sprintf("f%03d.go", index%500))); err != nil {
			t.Fatal(err)
		}
	}
	want, err := walkProjectFiles(context.Background(), session.Project.RealPath)
	if err != nil {
		t.Fatal(err)
	}
	paths := func(files []indexedFile) []string {
		result := make([]string, len(files))
		for i, file := range files {
			result[i] = file.relative
		}
		slices.Sort(result)
		return result
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		got, err := service.documents.projectFiles(session.Project)
		if err == nil && slices.Equal(paths(got), paths(want)) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("index has %d files, a clean scan %d (%v)", len(got), len(want), err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond) // the last batch
	t.Logf("%d files, %d batches for 10,000 changes", len(want), batches.Load())
	if batches.Load() > 100 {
		t.Fatalf("%d batches", batches.Load())
	}
}
