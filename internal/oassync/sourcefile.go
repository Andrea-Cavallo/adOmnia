package oassync

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SpecFilePath describes a spec file path resolved against a root.
type SpecFilePath struct {
	Path     string `json:"path"`
	Relative string `json:"relative"`
	Exists   bool   `json:"exists"`
	IsDir    bool   `json:"isDir,omitempty"`
	Error    string `json:"error,omitempty"`
}

// ResolveSourcePath resolves a spec source against root: it strips a "file://"
// prefix, expands a leading "~/", joins relative paths to root (slash-separated
// input) and cleans the result. It never touches the disk.
func ResolveSourcePath(root, source string) (string, error) {
	value := strings.TrimSpace(source)
	value = strings.TrimPrefix(value, "file://")
	if value == "" {
		return "", errors.New("the spec path is empty")
	}
	if strings.HasPrefix(value, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			value = filepath.Join(home, value[2:])
		}
	}
	if !filepath.IsAbs(value) {
		value = filepath.Join(root, filepath.FromSlash(value))
	}
	return filepath.Clean(value), nil
}

// ReadSourceFile reads the spec file a source points at, following symlinks.
// Directories and files larger than maxSpecReadBytes are refused.
func ReadSourceFile(root, source string) SpecFileResult {
	path, err := ResolveSourcePath(root, source)
	if err != nil {
		return SpecFileResult{Error: err.Error()}
	}
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return SpecFileResult{Path: path, Error: fmt.Sprintf("%s does not exist", source)}
		}
		return SpecFileResult{Path: path, Error: err.Error()}
	}
	if info.IsDir() {
		return SpecFileResult{Path: path, Error: fmt.Sprintf("%s is a folder, not a spec file", source)}
	}
	if info.Size() > maxSpecReadBytes {
		return SpecFileResult{Path: path, Error: fmt.Sprintf("%s is larger than %d MB", source, maxSpecReadBytes/(1024*1024))}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return SpecFileResult{Path: path, Error: err.Error()}
	}
	return SpecFileResult{Content: string(data), Exists: true, Path: path}
}

// ResolveSpecFilePath resolves a spec source like ResolveSourcePath and adds
// what the sync UI shows: whether the file exists, and its path relative to the
// repository (or workspace folder) that contains root, but only for absolute
// and ~/ sources. Relative sources keep Relative empty: they are already
// relative to root.
func ResolveSpecFilePath(root, source string) SpecFilePath {
	resolved, err := ResolveSourcePath(root, source)
	if err != nil {
		return SpecFilePath{Error: err.Error()}
	}
	result := SpecFilePath{Path: resolved}
	if info, err := os.Stat(resolved); err == nil {
		result.Exists = !info.IsDir()
		result.IsDir = info.IsDir()
	}
	value := strings.TrimPrefix(strings.TrimSpace(source), "file://")
	if filepath.IsAbs(value) || strings.HasPrefix(value, "~/") {
		result.Relative = relativeSpecPath(root, resolved)
	}
	return result
}

// relativeSpecPath returns target relative to root, slash-separated, when target
// stays inside the repository root (the closest .git parent) or, without one,
// inside root itself. Symlinks are resolved on both sides first.
func relativeSpecPath(root, target string) string {
	base := realPathOrSelf(root)
	target = realPathOrSelf(target)
	limit := repoRoot(base)
	if limit == "" {
		limit = base
	}
	if !pathWithin(limit, target) {
		return ""
	}
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == "." {
		return ""
	}
	return filepath.ToSlash(rel)
}

// realPathOrSelf resolves symlinks of value, or of its parent when value
// itself does not exist yet, and falls back to the cleaned path.
func realPathOrSelf(value string) string {
	clean := filepath.Clean(value)
	if real, err := filepath.EvalSymlinks(clean); err == nil {
		return real
	}
	if real, err := filepath.EvalSymlinks(filepath.Dir(clean)); err == nil {
		return filepath.Join(real, filepath.Base(clean))
	}
	return clean
}

// repoRoot returns the closest parent of dir that contains a .git entry, ""
// when there is none.
func repoRoot(dir string) string {
	for current := dir; ; {
		if _, err := os.Stat(filepath.Join(current, ".git")); err == nil {
			return current
		}
		parent := filepath.Dir(current)
		if parent == current {
			return ""
		}
		current = parent
	}
}

// pathWithin reports whether child is parent itself or inside it, lexically.
func pathWithin(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
