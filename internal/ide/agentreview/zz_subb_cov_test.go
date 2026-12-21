package agentreview

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSubbAcceptAllAndNotices(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "a.go", "a\n")
	tracker := NewTracker()
	agentTurn(t, tracker, root, func() { writeFile(t, root, "a.go", "b\n") })
	if len(tracker.Get(root).Files) != 1 {
		t.Fatal("expected one pending change")
	}
	if err := tracker.AcceptAll(root); err != nil {
		t.Fatal(err)
	}
	if files := tracker.Get(root).Files; len(files) != 0 {
		t.Fatalf("AcceptAll left files: %+v", files)
	}
	// AcceptAll with no review entry fails with a clear error.
	if err := tracker.AcceptAll(t.TempDir()); err == nil || !strings.Contains(err.Error(), "no agent changes") {
		t.Fatalf("AcceptAll without review = %v", err)
	}
	// Blank root returns a no-op end function.
	end := tracker.BeginTurn("   ", "agent")
	end()

	// A nonexistent project produces a notice instead of panicking.
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	end = tracker.BeginTurn(missing, "agent")
	end()
	review := tracker.Get(missing)
	if review.Notice == "" || !strings.Contains(review.Notice, "cannot be reviewed") {
		t.Fatalf("notice = %q", review.Notice)
	}
	if !strings.Contains(unavailableMessage(errProjectTooLarge), "too large") && !strings.Contains(unavailableMessage(errProjectTooLarge), "20000") {
		t.Fatalf("too-large message = %q", unavailableMessage(errProjectTooLarge))
	}
	if got := unavailableMessage(errors.New("boom")); !strings.Contains(got, "boom") {
		t.Fatalf("generic message = %q", got)
	}
}

func TestSubbBinaryDetectionAndReadText(t *testing.T) {
	if !isBinary([]byte("ok\x00rest")) {
		t.Fatal("NUL byte must be binary")
	}
	if !isBinary([]byte{0xff, 0xfe}) {
		t.Fatal("invalid UTF-8 must be binary")
	}
	if isBinary([]byte("plain text")) {
		t.Fatal("plain text must not be binary")
	}
	// NUL after the sniff window is ignored.
	long := make([]byte, binarySniffBytes+10)
	for i := range long {
		long[i] = 'a'
	}
	long[len(long)-1] = 0
	if isBinary(long) {
		t.Fatal("NUL beyond sniff window should not be detected")
	}
	root := t.TempDir()
	if _, ok := readText(filepath.Join(root, "missing")); ok {
		t.Fatal("missing file must not be readable text")
	}
	if _, ok := readText(root); ok {
		t.Fatal("directory must not be readable text")
	}
	bin := filepath.Join(root, "bin.dat")
	if err := os.WriteFile(bin, []byte{0, 1, 2}, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := readText(bin); ok {
		t.Fatal("binary file must not be readable text")
	}
	huge := filepath.Join(root, "huge.txt")
	if err := os.WriteFile(huge, make([]byte, maxTextFileBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := readText(huge); ok {
		t.Fatal("oversized file must not be readable text")
	}
}

func TestSubbSelectionEdgeCasesAndCheckPath(t *testing.T) {
	root := t.TempDir()
	tracker := NewTracker()
	// Non-reviewable file rejected by ApplySelection.
	writeFile(t, root, "logo.png", "old\x00bin")
	agentTurn(t, tracker, root, func() { writeFile(t, root, "logo.png", "new\x00bin") })
	if err := tracker.ApplySelection(root, "logo.png", "x", "old\x00bin", "new\x00bin", true); err == nil || !strings.Contains(err.Error(), "whole file") {
		t.Fatalf("non-reviewable selection = %v", err)
	}
	// Unknown path in selection fails via pendingAt.
	if err := tracker.ApplySelection(root, "missing.go", "x", "", "", true); err == nil || !strings.Contains(err.Error(), "no longer waiting") {
		t.Fatalf("unknown path selection = %v", err)
	}
	// Path escaping the project is rejected by checkReviewPath.
	if err := tracker.ApplySelection(root, "../escape.go", "x", "", "", true); err == nil {
		t.Fatal("escaping path must be rejected")
	}
	if err := checkReviewPath(filepath.Join(root, "nope"), "a.go"); err == nil {
		t.Fatal("checkReviewPath on missing root must fail")
	}

	// Accept a deleted file with empty content removes it from review.
	root2 := t.TempDir()
	tracker2 := NewTracker()
	writeFile(t, root2, "gone.go", "content\n")
	agentTurn(t, tracker2, root2, func() {
		if err := os.Remove(filepath.Join(root2, "gone.go")); err != nil {
			t.Fatal(err)
		}
	})
	if err := tracker2.ApplySelection(root2, "gone.go", "", "content\n", "", true, StatusDeleted); err != nil {
		t.Fatal(err)
	}
	if files := tracker2.Get(root2).Files; len(files) != 0 {
		t.Fatalf("accepted deletion still pending: %+v", files)
	}

	// Reject an added file with empty content deletes it from disk.
	root3 := t.TempDir()
	tracker3 := NewTracker()
	agentTurn(t, tracker3, root3, func() { writeFile(t, root3, "new.go", "hello\n") })
	if err := tracker3.ApplySelection(root3, "new.go", "", "", "hello\n", false, StatusAdded); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root3, "new.go")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rejected added file still exists: %v", err)
	}

	// update rejects a blank root before touching any project.
	if err := tracker3.AcceptFile("  ", "new.go"); err == nil || !strings.Contains(err.Error(), "project folder is required") {
		t.Fatalf("blank root update = %v", err)
	}
}

func TestSubbPairRenamesAndScanErrors(t *testing.T) {
	// pairRenames with no deletions returns the same slice.
	files := []FileChange{{Path: "a", Status: StatusAdded, Reviewable: true}}
	if got := pairRenames(files); len(got) != 1 || got[0].Path != "a" {
		t.Fatalf("pairRenames no deletes = %+v", got)
	}
	// Only first deleted baseline is eligible; non-reviewable added is skipped.
	paired := pairRenames([]FileChange{
		{Path: "old1", Status: StatusDeleted, Baseline: "same"},
		{Path: "old2", Status: StatusDeleted, Baseline: "same"},
		{Path: "new.png", Status: StatusAdded, Current: "same", Reviewable: false},
		{Path: "new.txt", Status: StatusAdded, Current: "same", Reviewable: true},
		{Path: "new2.txt", Status: StatusAdded, Current: "same", Reviewable: true},
	})
	if len(paired) != 4 {
		t.Fatalf("paired files = %+v", paired)
	}
	renamed := 0
	for _, f := range paired {
		if f.Status == StatusRenamed {
			renamed++
			if f.From != "old1" {
				t.Fatalf("rename source = %q", f.From)
			}
		}
	}
	if renamed != 1 {
		t.Fatalf("renamed count = %d", renamed)
	}
	// scanProject on missing root reports an error.
	if _, err := scanProject(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("scanProject missing root must fail")
	}
	if _, err := captureBaseline(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("captureBaseline missing root must fail")
	}
}
