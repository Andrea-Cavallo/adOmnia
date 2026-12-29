package git

import (
	"os"
	"path/filepath"
	"strings"
)

func repositoryMarker(dir string) bool {
	info, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil && (info.IsDir() || info.Mode().IsRegular())
}

// RepositoryFolders stops at the project boundary. A wrapper such as
// example-workspace/example owns its namesake checkout, not neighbouring clones.
// Multi-service folders without a primary checkout expose direct children only.
func RepositoryFolders(root string) ([]string, error) {
	root = filepath.Clean(root)
	if repositoryMarker(root) {
		return []string{root}, nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	name := strings.ToLower(filepath.Base(root))
	primary := strings.TrimSuffix(name, "-workspace")
	var result []string
	for _, entry := range entries {
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		child := strings.ToLower(entry.Name())
		if strings.HasPrefix(child, ".") || strings.HasPrefix(child, "_") {
			continue
		}
		switch child {
		case "node_modules", "vendor", "target", "dist", "build", "out", "third_party", "third-party", "deps", "dependencies", "artifacts", "external":
			continue
		}
		dir := filepath.Join(root, entry.Name())
		if !repositoryMarker(dir) {
			continue
		}
		if primary != name && child == primary {
			return []string{dir}, nil
		}
		result = append(result, dir)
	}
	return result, nil
}
