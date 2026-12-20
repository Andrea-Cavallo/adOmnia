package plugins

import (
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

const (
	maxPluginPackageBytes = 64 << 20
	maxPluginPackageFiles = 4096
)

// InstallPlugin installs a plugin from manifest JSON, creating its directory and saving manifest.json.
func (pm *PluginManager) InstallPlugin(manifestJSON string) (*PluginInstance, error) {
	var manifest PluginManifest
	if err := json.Unmarshal([]byte(manifestJSON), &manifest); err != nil {
		return nil, fmt.Errorf("invalid manifest JSON: %w", err)
	}

	if err := normalizePluginManifest(&manifest); err != nil {
		return nil, err
	}
	if err := validateExecutableRuntime(manifest); err != nil {
		return nil, err
	}

	pm.mu.Lock()
	defer pm.mu.Unlock()

	if _, exists := pm.plugins[manifest.ID]; exists {
		return nil, fmt.Errorf("plugin already installed: %s", manifest.ID)
	}

	// Create plugin directory — verify the resolved path stays inside pm.pluginDir.
	pluginPath := filepath.Join(pm.pluginDir, manifest.ID)
	if !isUnderDir(pm.pluginDir, pluginPath) {
		return nil, fmt.Errorf("plugin id escapes plugin directory: %s", manifest.ID)
	}
	if manifest.Runtime != "none" {
		if _, err := ResolvePluginEntryPoint(pluginPath, manifest.EntryPoint); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(pluginPath, 0755); err != nil {
		return nil, fmt.Errorf("failed to create plugin directory: %w", err)
	}

	// Write manifest.json
	manifestData, err := jsonutil.Marshal(manifest, jsontext.WithIndent("  "))
	if err != nil {
		return nil, fmt.Errorf("failed to marshal manifest: %w", err)
	}
	if err := os.WriteFile(filepath.Join(pluginPath, "manifest.json"), manifestData, 0644); err != nil {
		os.RemoveAll(pluginPath)
		return nil, fmt.Errorf("failed to write manifest: %w", err)
	}

	instance := &PluginInstance{
		Manifest:    manifest,
		Enabled:     false,
		Settings:    make(map[string]string),
		InstallDir:  pluginPath,
		InstalledAt: time.Now().UTC().Format(time.RFC3339),
	}
	if err := validatePluginEntrypoint(instance); err != nil {
		instance.Error = err.Error()
	}

	// Apply default settings
	for _, s := range manifest.Settings {
		instance.Settings[s.Key] = s.Default
	}

	pm.plugins[manifest.ID] = instance

	if err := pm.savePluginStateInternal(); err != nil {
		log.Printf("[plugins] warning: failed to persist state after install: %v", err)
	}

	log.Printf("[plugins] installed: %s v%s", manifest.Name, manifest.Version)
	return instance, nil
}

// InstallPluginPackage installs a complete local plugin folder. File contents
// are provided as base64 so JavaScript files and assets survive the desktop
// bridge without browser filesystem assumptions.
func (pm *PluginManager) InstallPluginPackage(manifestJSON string, encodedFiles map[string]string) (*PluginInstance, error) {
	var manifest PluginManifest
	if err := json.Unmarshal([]byte(manifestJSON), &manifest); err != nil {
		return nil, fmt.Errorf("invalid manifest JSON: %w", err)
	}
	if err := normalizePluginManifest(&manifest); err != nil {
		return nil, err
	}
	if err := validateExecutableRuntime(manifest); err != nil {
		return nil, err
	}

	if len(encodedFiles) > maxPluginPackageFiles {
		return nil, fmt.Errorf("plugin package contains too many files (max %d)", maxPluginPackageFiles)
	}
	files := make(map[string][]byte, len(encodedFiles))
	var packageBytes int64
	for relativePath, encoded := range encodedFiles {
		relativePath = filepath.Clean(filepath.FromSlash(relativePath))
		if filepath.IsAbs(relativePath) || relativePath == "." || relativePath == ".." || strings.HasPrefix(relativePath, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("invalid plugin package path: %s", relativePath)
		}
		data, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, fmt.Errorf("invalid plugin file encoding for %s: %w", relativePath, err)
		}
		packageBytes += int64(len(data))
		if packageBytes > maxPluginPackageBytes {
			return nil, fmt.Errorf("plugin package exceeds %d MiB", maxPluginPackageBytes>>20)
		}
		files[relativePath] = data
	}

	entryPoint := filepath.Clean(filepath.FromSlash(manifest.EntryPoint))
	if manifest.Runtime != "" && manifest.Runtime != "none" && manifest.EntryPoint != "" {
		if _, ok := files[entryPoint]; !ok {
			return nil, fmt.Errorf("plugin package must include entrypoint %s", manifest.EntryPoint)
		}
	}

	pm.mu.RLock()
	instance, repairing := pm.plugins[manifest.ID]
	pm.mu.RUnlock()

	created := false
	if !repairing {
		var err error
		instance, err = pm.InstallPlugin(manifestJSON)
		if err != nil {
			return nil, err
		}
		created = true
	} else if !isUnderDir(pm.pluginDir, instance.InstallDir) {
		return nil, fmt.Errorf("refusing to repair plugin outside plugin dir: %s", manifest.ID)
	}

	rollbackNewInstall := func() {
		if created {
			_ = pm.UninstallPlugin(manifest.ID)
		}
	}

	for relativePath, data := range files {
		// Write every file verbatim, including manifest.json, so a signed plugin
		// installs byte-for-byte what was signed (install must not rewrite it).
		target := filepath.Join(instance.InstallDir, relativePath)
		if !isUnderDir(instance.InstallDir, target) {
			rollbackNewInstall()
			return nil, fmt.Errorf("plugin file escapes install directory: %s", relativePath)
		}
		if err := rejectSymlinkPath(instance.InstallDir, target); err != nil {
			rollbackNewInstall()
			return nil, fmt.Errorf("unsafe plugin package path %s: %w", relativePath, err)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			rollbackNewInstall()
			return nil, fmt.Errorf("failed to create plugin file directory: %w", err)
		}
		if err := os.WriteFile(target, data, 0644); err != nil {
			rollbackNewInstall()
			return nil, fmt.Errorf("failed to install plugin file %s: %w", relativePath, err)
		}
	}

	if repairing {
		manifestData, err := jsonutil.Marshal(manifest, jsontext.WithIndent("  "))
		if err != nil {
			return nil, fmt.Errorf("failed to marshal repaired manifest: %w", err)
		}
		manifestPath := filepath.Join(instance.InstallDir, "manifest.json")
		if err := rejectSymlinkPath(instance.InstallDir, manifestPath); err != nil {
			return nil, fmt.Errorf("unsafe repaired manifest path: %w", err)
		}
		if err := os.WriteFile(manifestPath, manifestData, 0644); err != nil {
			return nil, fmt.Errorf("failed to update repaired manifest: %w", err)
		}

		pm.mu.Lock()
		pm.unregisterHooksInternal(manifest.ID)
		instance.Manifest = manifest
		instance.Error = ""
		for _, setting := range manifest.Settings {
			if _, ok := instance.Settings[setting.Key]; !ok {
				instance.Settings[setting.Key] = setting.Default
			}
		}
		if instance.Enabled {
			pm.registerHooksInternal(instance)
		}
		if err := pm.savePluginStateInternal(); err != nil {
			log.Printf("[plugins] warning: failed to persist state after repair: %v", err)
		}
		pm.mu.Unlock()
		log.Printf("[plugins] repaired package files: %s v%s", manifest.Name, manifest.Version)
	}
	if created {
		pm.mu.Lock()
		instance.Error = ""
		if err := validatePluginEntrypoint(instance); err != nil {
			instance.Error = err.Error()
		}
		if err := pm.savePluginStateInternal(); err != nil {
			log.Printf("[plugins] warning: failed to persist state after package install: %v", err)
		}
		pm.mu.Unlock()
		log.Printf("[plugins] installed package files: %s v%s", manifest.Name, manifest.Version)
	}
	pm.refreshSignatures()
	return instance, nil
}

// InstallPluginDirectory reads a directory selected through the native Wails
// picker and installs it as a complete package. Links and special files are
// rejected so the selected tree cannot escape its root or block the reader.
func (pm *PluginManager) InstallPluginDirectory(sourceDir string) (*PluginInstance, error) {
	sourceDir = strings.TrimSpace(sourceDir)
	if sourceDir == "" {
		return nil, fmt.Errorf("plugin directory is required")
	}
	root, err := filepath.Abs(sourceDir)
	if err != nil {
		return nil, fmt.Errorf("invalid plugin directory: %w", err)
	}
	rootInfo, err := os.Lstat(root)
	if err != nil {
		return nil, fmt.Errorf("could not inspect plugin directory: %w", err)
	}
	if rootInfo.Mode()&os.ModeSymlink != 0 || !rootInfo.IsDir() {
		return nil, fmt.Errorf("plugin source must be a real directory")
	}

	encodedFiles := make(map[string]string)
	var totalBytes int64
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("plugin directory contains a symbolic link: %s", entry.Name())
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("plugin directory contains a non-regular file: %s", entry.Name())
		}
		if len(encodedFiles) >= maxPluginPackageFiles {
			return fmt.Errorf("plugin package contains too many files (max %d)", maxPluginPackageFiles)
		}
		totalBytes += info.Size()
		if totalBytes > maxPluginPackageBytes {
			return fmt.Errorf("plugin package exceeds %d MiB", maxPluginPackageBytes>>20)
		}
		relativePath, err := filepath.Rel(root, path)
		if err != nil || relativePath == "." || relativePath == ".." || strings.HasPrefix(relativePath, ".."+string(filepath.Separator)) {
			return fmt.Errorf("plugin file escapes selected directory: %s", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("could not read plugin file %s: %w", relativePath, err)
		}
		encodedFiles[filepath.ToSlash(relativePath)] = base64.StdEncoding.EncodeToString(data)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("could not read plugin directory: %w", err)
	}

	encodedManifest, ok := encodedFiles["manifest.json"]
	if !ok {
		return nil, fmt.Errorf("plugin directory must contain manifest.json at its root")
	}
	manifestData, err := base64.StdEncoding.DecodeString(encodedManifest)
	if err != nil {
		return nil, fmt.Errorf("could not decode plugin manifest: %w", err)
	}
	return pm.InstallPluginPackage(string(manifestData), encodedFiles)
}

// UninstallPlugin removes a plugin directory and unregisters its hooks.
func (pm *PluginManager) UninstallPlugin(id string) error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	inst, ok := pm.plugins[id]
	if !ok {
		return fmt.Errorf("plugin not found: %s", id)
	}

	// Unregister hooks
	pm.unregisterHooksInternal(id)

	// Remove plugin directory — guard against a tampered InstallDir escaping pluginDir.
	if inst.InstallDir != "" {
		if !isUnderDir(pm.pluginDir, inst.InstallDir) {
			return fmt.Errorf("refusing to remove directory outside plugin dir: %s", inst.InstallDir)
		}
		if err := os.RemoveAll(inst.InstallDir); err != nil {
			log.Printf("[plugins] warning: failed to remove plugin directory: %v", err)
		}
	}

	delete(pm.plugins, id)

	if err := pm.savePluginStateInternal(); err != nil {
		log.Printf("[plugins] warning: failed to persist state after uninstall: %v", err)
	}

	log.Printf("[plugins] uninstalled: %s", id)
	return nil
}
