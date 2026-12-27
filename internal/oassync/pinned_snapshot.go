package oassync

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	maxSnapshotScanDepth   = 16
	maxSnapshotScanEntries = 10000
	maxPinnedSnapshots     = 1000
)

// PinnedSnapshot describes a last-applied spec snapshot. List results omit
// Content; read and apply results include it. CollectionDir is absolute so a
// listed entry can be passed directly to ReadPinnedSnapshot.
type PinnedSnapshot struct {
	CollectionDir string `json:"collectionDir"`
	Content       string `json:"content,omitempty"`
	Exists        bool   `json:"exists"`
	Path          string `json:"path"`
	Size          int64  `json:"size,omitempty"`
}

// ListPinnedSnapshots finds last-applied openapi/spec.json files below root.
// It does not follow symlinks, skips dependency and VCS directories, and caps
// scan depth, entries and results. Remote version history is outside this core.
func ListPinnedSnapshots(root string) ([]PinnedSnapshot, error) {
	rootAbs, err := snapshotRoot(root)
	if err != nil {
		return nil, err
	}
	snapshots := make([]PinnedSnapshot, 0)
	entries := 0
	err = filepath.WalkDir(rootAbs, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == rootAbs {
			return nil
		}
		entries++
		if entries > maxSnapshotScanEntries {
			return fmt.Errorf("snapshot scan exceeds %d entries", maxSnapshotScanEntries)
		}
		rel, relErr := filepath.Rel(rootAbs, path)
		if relErr != nil {
			return relErr
		}
		if strings.Count(rel, string(filepath.Separator))+1 > maxSnapshotScanDepth {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if IsLastAppliedSpecPath(path) {
			return appendPinnedSnapshot(&snapshots, rootAbs, path, entry)
		}
		if entry.Type()&os.ModeSymlink != 0 {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.IsDir() {
			return nil
		}
		if skipSnapshotDirectory(entry.Name()) {
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("listing pinned snapshots: %w", err)
	}
	sort.Slice(snapshots, func(i, j int) bool {
		if snapshots[i].Path == snapshots[j].Path {
			return snapshots[i].CollectionDir < snapshots[j].CollectionDir
		}
		return snapshots[i].Path < snapshots[j].Path
	})
	return snapshots, nil
}

// ReadPinnedSnapshot reads one last-applied snapshot. A missing snapshot is a
// successful result with Exists=false; malformed paths and read failures return
// an error. Relative collection directories must remain inside root.
func ReadPinnedSnapshot(root, collectionDir string) (PinnedSnapshot, error) {
	resolved, err := resolvePinnedCollectionDir(root, collectionDir)
	if err != nil {
		return PinnedSnapshot{}, err
	}
	result := ReadLastAppliedSpec(snapshotDisplayRoot(root), resolved)
	snapshot := PinnedSnapshot{
		CollectionDir: resolved,
		Content:       result.Content,
		Exists:        result.Exists,
		Path:          result.Path,
		Size:          int64(len(result.Content)),
	}
	if result.Error != "" {
		return snapshot, errors.New(result.Error)
	}
	return snapshot, nil
}

// ApplyPinnedSnapshot validates and atomically stores reviewed content as the
// last-applied snapshot, then reads it back. It does not rewrite collection
// requests; projection and conflict review belong to the caller.
func ApplyPinnedSnapshot(root, collectionDir, content string) (PinnedSnapshot, error) {
	resolved, err := resolvePinnedCollectionDir(root, collectionDir)
	if err != nil {
		return PinnedSnapshot{}, err
	}
	if _, err := specDocumentKind(content); err != nil {
		return PinnedSnapshot{}, fmt.Errorf("invalid spec snapshot: %w", err)
	}
	if err := WriteLastAppliedSpec(resolved, content); err != nil {
		return PinnedSnapshot{}, fmt.Errorf("writing pinned snapshot: %w", err)
	}
	return ReadPinnedSnapshot(root, resolved)
}

// DeletePinnedSnapshot removes a last-applied snapshot. A missing snapshot is
// not an error.
func DeletePinnedSnapshot(root, collectionDir string) error {
	resolved, err := resolvePinnedCollectionDir(root, collectionDir)
	if err != nil {
		return err
	}
	return DeleteLastAppliedSpec(resolved)
}

func appendPinnedSnapshot(snapshots *[]PinnedSnapshot, root, path string, entry fs.DirEntry) error {
	if entry.Type()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing snapshot symlink %s", path)
	}
	info, err := entry.Info()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	if info.Size() > maxSpecReadBytes {
		return fmt.Errorf("%s is larger than %d MB", path, maxSpecReadBytes/(1024*1024))
	}
	if len(*snapshots) >= maxPinnedSnapshots {
		return fmt.Errorf("snapshot list exceeds %d entries", maxPinnedSnapshots)
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return err
	}
	*snapshots = append(*snapshots, PinnedSnapshot{
		CollectionDir: filepath.Dir(filepath.Dir(path)),
		Exists:        true,
		Path:          filepath.ToSlash(rel),
		Size:          info.Size(),
	})
	return nil
}

func snapshotRoot(root string) (string, error) {
	if strings.TrimSpace(root) == "" {
		return "", errors.New("the snapshot root is empty")
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolving snapshot root: %w", err)
	}
	info, err := os.Lstat(rootAbs)
	if err != nil {
		return "", fmt.Errorf("reading snapshot root: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("the snapshot root must be a real directory")
	}
	return rootAbs, nil
}

func resolvePinnedCollectionDir(root, collectionDir string) (string, error) {
	value := strings.TrimSpace(collectionDir)
	if value == "" {
		return "", errors.New("the collection directory is empty")
	}
	clean := filepath.Clean(value)
	if filepath.IsAbs(clean) {
		return filepath.Abs(clean)
	}
	rootAbs, err := snapshotRoot(root)
	if err != nil {
		return "", err
	}
	resolved := filepath.Join(rootAbs, clean)
	if !pathWithin(rootAbs, resolved) || !pathWithin(realPathOrSelf(rootAbs), realPathOrSelf(resolved)) {
		return "", fmt.Errorf("the collection directory must stay inside %s", rootAbs)
	}
	return resolved, nil
}

func snapshotDisplayRoot(root string) string {
	if strings.TrimSpace(root) == "" {
		return root
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return root
	}
	return absolute
}

func skipSnapshotDirectory(name string) bool {
	switch strings.ToLower(name) {
	case ".git", "node_modules", "vendor":
		return true
	default:
		return false
	}
}
