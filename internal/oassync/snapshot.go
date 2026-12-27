package oassync

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/fileio"
)

// lastAppliedSpecDir and lastAppliedSpecFile locate the last-applied spec snapshot inside a
// collection directory: <collectionDir>/openapi/spec.json.
const (
	lastAppliedSpecDir  = "openapi"
	lastAppliedSpecFile = "spec.json"
)

// maxSpecReadBytes caps a spec file read and a last-applied spec write, the same 100 MB
// ceiling the port applies to spec files.
const maxSpecReadBytes = 100 << 20

// SpecFileResult is the outcome of reading a spec file. Path is slash-separated
// and relative to the root the read was asked with, when one was given.
type SpecFileResult struct {
	Content string `json:"content"`
	Exists  bool   `json:"exists"`
	Path    string `json:"path"`
	Error   string `json:"error,omitempty"`
}

// LastAppliedSpecPath returns the snapshot path of the last-applied spec inside collectionDir.
func LastAppliedSpecPath(collectionDir string) string {
	return filepath.Join(collectionDir, lastAppliedSpecDir, lastAppliedSpecFile)
}

// IsLastAppliedSpecPath reports whether path is a last-applied spec snapshot path.
func IsLastAppliedSpecPath(path string) bool {
	return filepath.Base(path) == lastAppliedSpecFile && filepath.Base(filepath.Dir(path)) == lastAppliedSpecDir
}

// ReadLastAppliedSpec reads the last-applied spec snapshot of a collection directory. root
// only renders Result.Path relative to it; the snapshot itself is looked up by
// collectionDir. A missing snapshot is not an error: Exists stays false.
// Symlinks and other non-regular files are refused.
func ReadLastAppliedSpec(root, collectionDir string) SpecFileResult {
	path := LastAppliedSpecPath(collectionDir)
	rel, err := filepath.Rel(root, path)
	if err != nil {
		rel = path
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return SpecFileResult{Path: filepath.ToSlash(rel)}
	}
	if err != nil {
		return SpecFileResult{Path: filepath.ToSlash(rel), Error: err.Error()}
	}
	if !info.Mode().IsRegular() {
		return SpecFileResult{Path: filepath.ToSlash(rel), Error: fmt.Sprintf("%s is not a regular file", filepath.ToSlash(rel))}
	}
	if info.Size() > maxSpecReadBytes {
		return SpecFileResult{Path: filepath.ToSlash(rel), Error: fmt.Sprintf("%s is larger than %d MB", filepath.ToSlash(rel), maxSpecReadBytes/(1024*1024))}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return SpecFileResult{Path: filepath.ToSlash(rel), Error: err.Error()}
	}
	return SpecFileResult{Content: string(data), Exists: true, Path: filepath.ToSlash(rel)}
}

// WriteLastAppliedSpec stores content as the last-applied spec snapshot of a collection
// directory, atomically. It refuses to replace a non-regular file and caps the
// content at maxSpecReadBytes.
func WriteLastAppliedSpec(collectionDir, content string) error {
	if len(content) > maxSpecReadBytes {
		return fmt.Errorf("the spec is larger than %d MB", maxSpecReadBytes/(1024*1024))
	}
	path := LastAppliedSpecPath(collectionDir)
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("refusing to replace %s: it is not a regular file", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return fileio.AtomicWriteFile(path, []byte(content), 0o644)
}

// DeleteLastAppliedSpec removes the last-applied spec snapshot of a collection directory and,
// best effort, the now-empty openapi folder. A missing snapshot is not an error.
func DeleteLastAppliedSpec(collectionDir string) error {
	path := LastAppliedSpecPath(collectionDir)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	_ = os.Remove(filepath.Dir(path)) // best-effort: drop the folder once it is empty
	return nil
}
