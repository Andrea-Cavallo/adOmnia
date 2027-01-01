package plugins

import (
	"encoding/base64"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// MaxPluginAssetBytes caps a single plugin package file read through ReadPluginAsset.
const MaxPluginAssetBytes = 16 << 20

// enabledPluginCopy returns a copy of an enabled, healthy plugin's instance.
// The copy is safe to read after the manager lock is released.
func (pm *PluginManager) enabledPluginCopy(pluginID string) (PluginInstance, error) {
	pm.refreshSignatures()
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	inst, ok := pm.plugins[pluginID]
	if !ok {
		return PluginInstance{}, fmt.Errorf("plugin not found: %s", pluginID)
	}
	if !inst.Enabled {
		return PluginInstance{}, fmt.Errorf("plugin is disabled: %s", pluginID)
	}
	if inst.Error != "" {
		return PluginInstance{}, fmt.Errorf("plugin %s is not healthy: %s", pluginID, inst.Error)
	}
	copy := *inst
	copy.Settings = maps.Clone(inst.Settings)
	copy.Manifest.Permissions = slices.Clone(inst.Manifest.Permissions)
	return copy, nil
}

// ReadPluginAsset returns the base64-encoded contents of a file inside an
// enabled, healthy plugin's directory. The path must stay inside the plugin
// directory and may not cross symbolic links; the file must be regular and
// within the size cap. The desktop layer uses it to serve package files (skin
// themes, stylesheets, web view pages and their assets) without exposing the
// host filesystem to the frontend. Base64 keeps the transport explicit for
// both text and binary assets.
func (pm *PluginManager) ReadPluginAsset(pluginID, relativePath string) (string, error) {
	inst, err := pm.enabledPluginCopy(pluginID)
	if err != nil {
		return "", err
	}
	root, err := filepath.EvalSymlinks(inst.InstallDir)
	if err != nil {
		return "", fmt.Errorf("plugin directory unavailable: %w", err)
	}
	target, err := resolvePluginAssetPath(root, relativePath)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(target)
	if err != nil {
		return "", fmt.Errorf("plugin asset unavailable: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("plugin asset is not a regular file: %s", relativePath)
	}
	if info.Size() > MaxPluginAssetBytes {
		return "", fmt.Errorf("plugin asset exceeds %d bytes: %s", MaxPluginAssetBytes, relativePath)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return "", fmt.Errorf("failed to read plugin asset: %w", err)
	}
	return base64.StdEncoding.EncodeToString(data), nil
}

// resolvePluginAssetPath resolves a manifest-supplied relative path against the
// plugin root, refusing absolute paths, traversal outside the root and symlinks.
func resolvePluginAssetPath(root, relativePath string) (string, error) {
	clean, ok := cleanPluginRelativePath(strings.TrimSpace(relativePath))
	if !ok {
		return "", fmt.Errorf("asset path must be a relative path inside the plugin directory: %s", relativePath)
	}
	target := filepath.Clean(filepath.Join(root, filepath.FromSlash(clean)))
	if !isUnderDir(root, target) {
		return "", fmt.Errorf("asset path escapes plugin directory: %s", relativePath)
	}
	if err := rejectSymlinkPath(root, target); err != nil {
		return "", fmt.Errorf("invalid asset path %s: %w", relativePath, err)
	}
	return target, nil
}
