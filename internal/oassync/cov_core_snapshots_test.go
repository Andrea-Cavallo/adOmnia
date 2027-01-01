package oassync

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type covCoreSnapshotEntry struct {
	mode    fs.FileMode
	info    fs.FileInfo
	infoErr error
}

func (e covCoreSnapshotEntry) Name() string               { return lastAppliedSpecFile }
func (e covCoreSnapshotEntry) IsDir() bool                { return e.mode.IsDir() }
func (e covCoreSnapshotEntry) Type() fs.FileMode          { return e.mode.Type() }
func (e covCoreSnapshotEntry) Info() (fs.FileInfo, error) { return e.info, e.infoErr }

type covCoreSnapshotInfo struct {
	mode fs.FileMode
	size int64
}

func (i covCoreSnapshotInfo) Name() string       { return lastAppliedSpecFile }
func (i covCoreSnapshotInfo) Size() int64        { return i.size }
func (i covCoreSnapshotInfo) Mode() fs.FileMode  { return i.mode }
func (i covCoreSnapshotInfo) ModTime() time.Time { return time.Time{} }
func (i covCoreSnapshotInfo) IsDir() bool        { return i.mode.IsDir() }
func (i covCoreSnapshotInfo) Sys() any           { return nil }

func TestCovCoreAppendPinnedSnapshotValidatesEntriesAndCaps(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "collection", lastAppliedSpecDir, lastAppliedSpecFile)
	regular := covCoreSnapshotInfo{mode: 0o644, size: 12}
	tests := []struct {
		name      string
		entry     covCoreSnapshotEntry
		snapshots []PinnedSnapshot
		wantErr   string
	}{
		{name: "symlink", entry: covCoreSnapshotEntry{mode: fs.ModeSymlink, info: regular}, wantErr: "refusing snapshot symlink"},
		{name: "info failure", entry: covCoreSnapshotEntry{infoErr: errors.New("info failed")}, wantErr: "info failed"},
		{name: "non-regular file", entry: covCoreSnapshotEntry{info: covCoreSnapshotInfo{mode: fs.ModeDir | 0o755}}, wantErr: "not a regular file"},
		{name: "size cap", entry: covCoreSnapshotEntry{info: covCoreSnapshotInfo{mode: 0o644, size: maxSpecReadBytes + 1}}, wantErr: "larger than 100 MB"},
		{name: "result cap", entry: covCoreSnapshotEntry{info: regular}, snapshots: make([]PinnedSnapshot, maxPinnedSnapshots), wantErr: "snapshot list exceeds 1000 entries"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			snapshots := append([]PinnedSnapshot(nil), tc.snapshots...)
			err := appendPinnedSnapshot(&snapshots, root, path, tc.entry)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("appendPinnedSnapshot error = %v, want it to contain %q", err, tc.wantErr)
			}
		})
	}

	snapshots := []PinnedSnapshot{}
	if err := appendPinnedSnapshot(&snapshots, root, path, covCoreSnapshotEntry{info: regular}); err != nil {
		t.Fatalf("appendPinnedSnapshot: %v", err)
	}
	if len(snapshots) != 1 {
		t.Fatalf("snapshots = %+v", snapshots)
	}
	got := snapshots[0]
	if got.CollectionDir != filepath.Join(root, "collection") || got.Path != "collection/openapi/spec.json" || !got.Exists || got.Size != 12 || got.Content != "" {
		t.Fatalf("snapshot = %+v", got)
	}
}

func TestCovCoreListPinnedSnapshotsSkipsDirectoriesAndExcessDepth(t *testing.T) {
	root := t.TempDir()
	content := `{"openapi":"3.0.3"}`
	visibleDir := filepath.Join(root, "collections", "visible")
	if err := WriteLastAppliedSpec(visibleDir, content); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".git", "NODE_MODULES", "Vendor"} {
		if err := WriteLastAppliedSpec(filepath.Join(root, name, "hidden"), content); err != nil {
			t.Fatal(err)
		}
	}
	deep := root
	for i := 0; i < maxSnapshotScanDepth; i++ {
		deep = filepath.Join(deep, "d"+strconv.Itoa(i))
	}
	if err := WriteLastAppliedSpec(deep, content); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deep, "too-deep.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	snapshots, err := ListPinnedSnapshots(root)
	if err != nil {
		t.Fatalf("ListPinnedSnapshots: %v", err)
	}
	if len(snapshots) != 1 || snapshots[0].CollectionDir != visibleDir {
		t.Fatalf("snapshots = %+v, want only %s", snapshots, visibleDir)
	}
}

func TestCovCoreListPinnedSnapshotsEnforcesScanEntryCap(t *testing.T) {
	root := t.TempDir()
	for i := 0; i <= maxSnapshotScanEntries; i++ {
		path := filepath.Join(root, "f"+strconv.Itoa(i))
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, err := ListPinnedSnapshots(root)
	if err == nil || !strings.Contains(err.Error(), "snapshot scan exceeds 10000 entries") {
		t.Fatalf("scan cap error = %v", err)
	}
}

func TestCovCoreSnapshotRootAndResolutionValidatePaths(t *testing.T) {
	root := t.TempDir()
	if got, err := snapshotRoot(root); err != nil || got != root {
		t.Fatalf("snapshotRoot = %q, %v, want %q", got, err, root)
	}
	for name, value := range map[string]string{"empty": " ", "missing": filepath.Join(root, "missing")} {
		t.Run(name+" root", func(t *testing.T) {
			if _, err := snapshotRoot(value); err == nil {
				t.Fatal("snapshotRoot accepted an invalid root")
			}
			if _, err := ListPinnedSnapshots(value); err == nil {
				t.Fatal("ListPinnedSnapshots accepted an invalid root")
			}
		})
	}
	fileRoot := filepath.Join(root, "file")
	if err := os.WriteFile(fileRoot, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := snapshotRoot(fileRoot); err == nil || !strings.Contains(err.Error(), "real directory") {
		t.Fatalf("file root error = %v", err)
	}
	if got, err := resolvePinnedCollectionDir(root, filepath.Join("collections", "Pets")); err != nil || got != filepath.Join(root, "collections", "Pets") {
		t.Fatalf("relative collection = %q, %v", got, err)
	}
	outside := t.TempDir()
	if got, err := resolvePinnedCollectionDir(root, outside); err != nil || got != outside {
		t.Fatalf("absolute collection = %q, %v, want %q", got, err, outside)
	}
	for name, collectionDir := range map[string]string{"empty": " ", "relative escape": "../outside"} {
		t.Run(name, func(t *testing.T) {
			if _, err := resolvePinnedCollectionDir(root, collectionDir); err == nil {
				t.Fatal("resolvePinnedCollectionDir accepted an invalid path")
			}
		})
	}
	if _, err := resolvePinnedCollectionDir(filepath.Join(root, "missing"), "collection"); err == nil {
		t.Fatal("resolvePinnedCollectionDir accepted a missing root")
	}
	if got := snapshotDisplayRoot(" "); got != " " {
		t.Fatalf("blank display root = %q", got)
	}
	absolute, err := filepath.Abs("relative-root")
	if err != nil {
		t.Fatal(err)
	}
	if got := snapshotDisplayRoot("relative-root"); got != absolute {
		t.Fatalf("display root = %q, want %q", got, absolute)
	}
}

func TestCovCoreSkipSnapshotDirectoryIsCaseInsensitive(t *testing.T) {
	for name, want := range map[string]bool{
		".git": true, ".GIT": true, "node_modules": true, "Node_Modules": true,
		"vendor": true, "VENDOR": true, "src": false, "": false,
	} {
		if got := skipSnapshotDirectory(name); got != want {
			t.Errorf("skipSnapshotDirectory(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestCovCoreLastAppliedSpecReadAndWriteFailures(t *testing.T) {
	t.Run("read invalid path", func(t *testing.T) {
		collectionDir := filepath.Join(t.TempDir(), "bad\x00collection")
		if got := ReadLastAppliedSpec(t.TempDir(), collectionDir); got.Error == "" || got.Exists {
			t.Fatalf("ReadLastAppliedSpec = %+v", got)
		}
	})
	t.Run("write invalid path", func(t *testing.T) {
		collectionDir := filepath.Join(t.TempDir(), "bad\x00collection")
		if err := WriteLastAppliedSpec(collectionDir, "{}"); err == nil {
			t.Fatal("WriteLastAppliedSpec accepted an invalid path")
		}
	})
	t.Run("read size cap", func(t *testing.T) {
		root := t.TempDir()
		collectionDir := filepath.Join(root, "collection")
		path := LastAppliedSpecPath(collectionDir)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, maxSpecReadBytes+1); err != nil {
			t.Fatal(err)
		}
		if got := ReadLastAppliedSpec(root, collectionDir); !strings.Contains(got.Error, "larger than 100 MB") || got.Exists {
			t.Fatalf("ReadLastAppliedSpec = %+v", got)
		}
	})
}

func TestCovCoreDeleteLastAppliedSpecHandlesFailuresAndNonemptyFolders(t *testing.T) {
	t.Run("remove failure", func(t *testing.T) {
		collectionDir := t.TempDir()
		path := LastAppliedSpecPath(collectionDir)
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "child"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := DeleteLastAppliedSpec(collectionDir); err == nil {
			t.Fatal("DeleteLastAppliedSpec removed a nonempty directory")
		}
	})
	t.Run("retain nonempty openapi folder", func(t *testing.T) {
		collectionDir := t.TempDir()
		if err := WriteLastAppliedSpec(collectionDir, "{}"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(collectionDir, lastAppliedSpecDir, "keep.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := DeleteLastAppliedSpec(collectionDir); err != nil {
			t.Fatalf("DeleteLastAppliedSpec: %v", err)
		}
		if _, err := os.Stat(LastAppliedSpecPath(collectionDir)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("snapshot still exists: %v", err)
		}
		if _, err := os.Stat(filepath.Join(collectionDir, lastAppliedSpecDir)); err != nil {
			t.Fatalf("nonempty openapi folder was removed: %v", err)
		}
	})
}

func TestCovCorePinnedSnapshotReadApplyAndDeleteFailures(t *testing.T) {
	root := t.TempDir()
	if _, err := ApplyPinnedSnapshot(root, " ", `{"openapi":"3.0.3"}`); err == nil {
		t.Fatal("ApplyPinnedSnapshot accepted an empty collection directory")
	}
	if err := DeletePinnedSnapshot(root, " "); err == nil {
		t.Fatal("DeletePinnedSnapshot accepted an empty collection directory")
	}
	collectionDir := filepath.Join(root, "collection")
	if err := os.MkdirAll(LastAppliedSpecPath(collectionDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if snapshot, err := ReadPinnedSnapshot(root, collectionDir); err == nil || !strings.Contains(err.Error(), "regular") || snapshot.Path == "" {
		t.Fatalf("ReadPinnedSnapshot = %+v, %v", snapshot, err)
	}
	if err := DeletePinnedSnapshot(root, collectionDir); err != nil {
		t.Fatalf("DeletePinnedSnapshot removed an empty directory: %v", err)
	}

	blocker := filepath.Join(root, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyPinnedSnapshot(root, blocker, `{"openapi":"3.0.3"}`); err == nil || !strings.Contains(err.Error(), "writing pinned snapshot") {
		t.Fatalf("ApplyPinnedSnapshot write error = %v", err)
	}

	validDir := filepath.Join(root, "valid")
	if err := WriteLastAppliedSpec(validDir, `{"openapi":"3.0.3"}`); err != nil {
		t.Fatal(err)
	}
	if err := DeletePinnedSnapshot(root, filepath.Join("valid")); err != nil {
		t.Fatalf("DeletePinnedSnapshot: %v", err)
	}
	if err := DeletePinnedSnapshot(root, "valid"); err != nil {
		t.Fatalf("DeletePinnedSnapshot missing snapshot: %v", err)
	}
	if snapshot, err := ReadPinnedSnapshot(root, "valid"); err != nil || snapshot.Exists {
		t.Fatalf("ReadPinnedSnapshot after delete = %+v, %v", snapshot, err)
	}
}
