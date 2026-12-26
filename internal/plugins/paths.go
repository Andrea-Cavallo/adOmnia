package plugins

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// isUnderDir returns true when target (after Abs resolution) is inside base.
// Used to guard against path-traversal attacks where a crafted ID escapes pluginDir.
func isUnderDir(base, target string) bool {
	absBase, err := filepath.Abs(base)
	if err != nil {
		return false
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(absBase, absTarget)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func rejectSymlinkPath(base, target string) error {
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("path escapes plugin directory")
	}
	current := base
	for part := range strings.SplitSeq(rel, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("plugin path contains a symbolic link: %s", rel)
		}
	}
	return nil
}

func ResolvePluginEntryPoint(pluginDir, entryPoint string) (string, error) {
	entryPoint = strings.TrimSpace(entryPoint)
	if entryPoint == "" {
		return "", fmt.Errorf("plugin entryPoint is required")
	}
	if filepath.IsAbs(entryPoint) {
		return "", fmt.Errorf("plugin entryPoint must be relative to the plugin directory: %s", entryPoint)
	}
	target := filepath.Join(pluginDir, entryPoint)
	target = filepath.Clean(target)
	if !isUnderDir(pluginDir, target) {
		return "", fmt.Errorf("plugin entryPoint escapes plugin directory: %s", entryPoint)
	}
	if err := rejectSymlinkPath(pluginDir, target); err != nil {
		return "", fmt.Errorf("invalid plugin entryPoint %s: %w", entryPoint, err)
	}
	return target, nil
}
