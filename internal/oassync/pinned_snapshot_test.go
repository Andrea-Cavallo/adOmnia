package oassync

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPinnedSnapshotListReadAndApply(t *testing.T) {
	root := t.TempDir()
	petsDir := filepath.Join(root, "collections", "Pets")
	ownersDir := filepath.Join(root, "collections", "Owners")
	petsV1 := driftTestSpec(t, "one", false)
	petsV2 := driftTestSpec(t, "two", true)
	if err := WriteLastAppliedSpec(petsDir, petsV1); err != nil {
		t.Fatal(err)
	}
	if err := WriteLastAppliedSpec(ownersDir, driftTestSpec(t, "owners", false)); err != nil {
		t.Fatal(err)
	}

	snapshots, err := ListPinnedSnapshots(root)
	if err != nil {
		t.Fatalf("ListPinnedSnapshots: %v", err)
	}
	if len(snapshots) != 2 || snapshots[0].CollectionDir != ownersDir || snapshots[1].CollectionDir != petsDir {
		t.Fatalf("snapshots = %+v", snapshots)
	}
	for _, snapshot := range snapshots {
		if !snapshot.Exists || snapshot.Path == "" || snapshot.Size <= 0 || snapshot.Content != "" {
			t.Errorf("list entry = %+v", snapshot)
		}
	}

	read, err := ReadPinnedSnapshot(root, filepath.Join("collections", "Pets"))
	if err != nil || !read.Exists || read.Content != petsV1 {
		t.Fatalf("read = %+v, %v", read, err)
	}
	applied, err := ApplyPinnedSnapshot(root, filepath.Join("collections", "Pets"), petsV2)
	if err != nil {
		t.Fatalf("ApplyPinnedSnapshot: %v", err)
	}
	if !applied.Exists || applied.Content != petsV2 {
		t.Fatalf("applied = %+v", applied)
	}
	read, err = ReadPinnedSnapshot(root, petsDir)
	if err != nil || read.Content != petsV2 {
		t.Fatalf("read after apply = %+v, %v", read, err)
	}

	if _, err := ApplyPinnedSnapshot(root, petsDir, "not a spec"); err == nil {
		t.Fatal("apply accepted an invalid document")
	}
	read, err = ReadPinnedSnapshot(root, petsDir)
	if err != nil || read.Content != petsV2 {
		t.Fatalf("invalid apply replaced the snapshot: %+v, %v", read, err)
	}
	missing, err := ReadPinnedSnapshot(root, filepath.Join(root, "missing"))
	if err != nil || missing.Exists {
		t.Fatalf("missing snapshot = %+v, %v", missing, err)
	}
}

func TestPinnedSnapshotRejectsRelativeEscapeAndNonRegularFiles(t *testing.T) {
	root := t.TempDir()
	if _, err := ReadPinnedSnapshot(root, "../outside"); err == nil || !strings.Contains(err.Error(), "inside") {
		t.Fatalf("relative escape error = %v", err)
	}
	collectionDir := filepath.Join(root, "collection")
	if err := os.MkdirAll(LastAppliedSpecPath(collectionDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ListPinnedSnapshots(root); err == nil || !strings.Contains(err.Error(), "regular") {
		t.Fatalf("non-regular snapshot error = %v", err)
	}
}
