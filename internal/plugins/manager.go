// Package plugins is adOmnia's plugin system: directories with a manifest.json and optional scripts or assets, run in a sandboxed JavaScript or WebAssembly runtime, with hook registration, an event bus, signature checks, IDE contributions and lifecycle management.
package plugins

import (
	"encoding/json/v2"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	bolt "go.etcd.io/bbolt"
)

var dataDirectory string

// Configure supplies the local application directory used for plugin assets.
func Configure(dataDir string) {
	dataDirectory = dataDir
}

// AvailableHookEvents lists all hookable events in the plugin system.
var AvailableHookEvents = []string{
	"onRequest",
	"onResponse",
	"onSend",
	"onSave",
	"onImport",
	"onExport",
	"onStartup",
	"onShutdown",
	"onThemeChange",
	"onEnvChange",
	"onTabOpen",
	"onTabClose",
}

// RegisterHookEvents adds events published by other modules (e.g. Code Studio) to the hookable list.
// It must run at startup, before plugins are loaded; duplicates are ignored.
func RegisterHookEvents(events ...string) {
	for _, event := range events {
		if !slices.Contains(AvailableHookEvents, event) {
			AvailableHookEvents = append(AvailableHookEvents, event)
		}
	}
}

// PluginManager manages plugin lifecycle, hooks, and event dispatch.
type PluginManager struct {
	mu        sync.RWMutex
	plugins   map[string]*PluginInstance
	eventBus  chan PluginEvent
	hooks     map[string][]pluginHookEntry
	pluginDir string
	stopCh    chan struct{}
	runtime   *WasmRuntime
}

// AttachRuntime connects lifecycle management and execution. It is kept as a
// package function so it is not exposed as a Wails binding.
func AttachRuntime(pm *PluginManager, runtime *WasmRuntime) {
	pm.mu.Lock()
	pm.runtime = runtime
	pm.mu.Unlock()
	runtime.attachManager(pm)
}

// NewPluginManager creates a new PluginManager instance.
func NewPluginManager() *PluginManager {
	return &PluginManager{
		plugins:  make(map[string]*PluginInstance),
		eventBus: make(chan PluginEvent, 64),
		hooks:    make(map[string][]pluginHookEntry),
		stopCh:   make(chan struct{}),
	}
}

// Init scans the plugin directory, loads manifests, and registers hooks for enabled plugins.
func (pm *PluginManager) Init() error {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if pm.runtime != nil {
		if err := pm.runtime.Init(); err != nil {
			return fmt.Errorf("failed to initialize plugin runtime: %w", err)
		}
	}

	pm.pluginDir = filepath.Join(dataDirectory, "plugins")
	if err := os.MkdirAll(pm.pluginDir, 0755); err != nil {
		return fmt.Errorf("failed to create plugin directory: %w", err)
	}

	// Ensure bbolt bucket exists
	if storage.DB() != nil {
		err := storage.DB().Update(func(tx *bolt.Tx) error {
			_, err := tx.CreateBucketIfNotExists([]byte("plugins"))
			if err != nil {
				return err
			}
			_, err = tx.CreateBucketIfNotExists([]byte("plugin_storage"))
			return err
		})
		if err != nil {
			return fmt.Errorf("failed to create plugins bucket: %w", err)
		}
	}

	// Load persisted state first
	if err := pm.loadPluginStateInternal(); err != nil {
		log.Printf("[plugins] warning: failed to load persisted state: %v", err)
	}

	// Scan plugin directory for manifests
	entries, err := os.ReadDir(pm.pluginDir)
	if err != nil {
		return fmt.Errorf("failed to read plugin directory: %w", err)
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		manifestPath := filepath.Join(pm.pluginDir, entry.Name(), "manifest.json")
		data, err := os.ReadFile(manifestPath)
		if err != nil {
			log.Printf("[plugins] skipping %s: no manifest.json", entry.Name())
			continue
		}

		var manifest PluginManifest
		if err := json.Unmarshal(data, &manifest); err != nil {
			log.Printf("[plugins] skipping %s: invalid manifest: %v", entry.Name(), err)
			continue
		}

		if manifest.ID == "" {
			manifest.ID = entry.Name()
		}
		if err := normalizePluginManifest(&manifest); err != nil {
			log.Printf("[plugins] skipping %s: invalid manifest: %v", entry.Name(), err)
			continue
		}
		installDir := filepath.Join(pm.pluginDir, entry.Name())
		if manifest.Runtime != "none" {
			if _, err := ResolvePluginEntryPoint(installDir, manifest.EntryPoint); err != nil {
				log.Printf("[plugins] skipping %s: invalid entrypoint: %v", entry.Name(), err)
				continue
			}
		}

		// Merge with persisted state if it exists
		if existing, ok := pm.plugins[manifest.ID]; ok {
			existing.Manifest = manifest
			existing.InstallDir = installDir
			existing.Error = ""
			if existing.InstalledAt == "" {
				existing.InstalledAt = time.Now().UTC().Format(time.RFC3339)
			}
		} else {
			instance := &PluginInstance{
				Manifest:    manifest,
				Enabled:     false,
				Settings:    make(map[string]string),
				InstallDir:  installDir,
				InstalledAt: time.Now().UTC().Format(time.RFC3339),
			}
			// Apply default settings
			for _, s := range manifest.Settings {
				instance.Settings[s.Key] = s.Default
			}
			pm.plugins[manifest.ID] = instance
		}
		if inst := pm.plugins[manifest.ID]; inst != nil {
			if err := validatePluginEntrypoint(inst); err != nil {
				inst.Error = err.Error()
			}
		}
	}

	// Verify signatures before hooks: an invalid signature disables the plugin.
	trusted := pm.trustedKeySet()
	for _, inst := range pm.plugins {
		pm.applySignatureLocked(inst, trusted)
	}

	// Register hooks for enabled plugins
	for _, inst := range pm.plugins {
		if inst.Enabled {
			pm.registerHooksInternal(inst)
		}
	}

	log.Printf("[plugins] initialized: %d plugins loaded from %s", len(pm.plugins), pm.pluginDir)
	go pm.eventDispatchLoop()
	go pm.resumeDevLinks()
	log.Printf("[plugins] event dispatch loop started")
	return nil
}

// GetPlugins returns all installed plugins.
func (pm *PluginManager) GetPlugins() []PluginInstance {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	result := make([]PluginInstance, 0, len(pm.plugins))
	for _, inst := range pm.plugins {
		result = append(result, *inst)
	}
	return result
}

// GetPlugin returns a single plugin by ID.
func (pm *PluginManager) GetPlugin(id string) (*PluginInstance, error) {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	inst, ok := pm.plugins[id]
	if !ok {
		return nil, fmt.Errorf("plugin not found: %s", id)
	}
	return inst, nil
}

func (pm *PluginManager) pluginForExecution(id string) (PluginInstance, error) {
	pm.mu.RLock()
	inst, ok := pm.plugins[id]
	if !ok {
		pm.mu.RUnlock()
		return PluginInstance{}, fmt.Errorf("plugin not found: %s", id)
	}
	copy := *inst
	copy.Settings = make(map[string]string, len(inst.Settings))
	maps.Copy(copy.Settings, inst.Settings)
	pm.mu.RUnlock()

	if !copy.Enabled {
		return PluginInstance{}, fmt.Errorf("plugin is disabled: %s", id)
	}
	if copy.Manifest.Runtime == "none" {
		return PluginInstance{}, fmt.Errorf("plugin has no executable runtime: %s", id)
	}
	if err := validatePluginEntrypoint(&copy); err != nil {
		return PluginInstance{}, err
	}
	return copy, nil
}

// ExecuteAction invokes an action declared by an enabled plugin.
func (pm *PluginManager) ExecuteAction(pluginID, actionID string, args map[string]any) ExecResult {
	pm.mu.RLock()
	inst, ok := pm.plugins[pluginID]
	runtime := pm.runtime
	declared := false
	if ok {
		for _, action := range inst.Manifest.Actions {
			if action.ID == actionID {
				declared = true
				break
			}
		}
	}
	pm.mu.RUnlock()
	if !ok {
		return failedExecResult(fmt.Errorf("plugin not found: %s", pluginID))
	}
	if !declared {
		return failedExecResult(fmt.Errorf("plugin action is not declared: %s", actionID))
	}
	if runtime == nil {
		return failedExecResult(fmt.Errorf("plugin runtime is not initialized"))
	}
	if args == nil {
		args = map[string]any{}
	}
	return runtime.Execute(ExecRequest{PluginID: pluginID, Function: actionID, Args: args})
}

// EnablePlugin enables a plugin and registers its hooks.
func (pm *PluginManager) EnablePlugin(id string) error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	inst, ok := pm.plugins[id]
	if !ok {
		return fmt.Errorf("plugin not found: %s", id)
	}

	if inst.Enabled {
		return nil
	}
	if inst.Signature != nil && inst.Signature.Status == "invalid" {
		return fmt.Errorf("plugin %s has an invalid signature: %s", id, inst.Signature.Detail)
	}
	if err := validatePluginEntrypoint(inst); err != nil {
		inst.Error = err.Error()
		return err
	}

	inst.Enabled = true
	inst.Error = ""
	pm.registerHooksInternal(inst)

	if err := pm.savePluginStateInternal(); err != nil {
		log.Printf("[plugins] warning: failed to persist state after enable: %v", err)
	}

	log.Printf("[plugins] enabled: %s", id)
	return nil
}

// DisablePlugin disables a plugin and unregisters its hooks.
func (pm *PluginManager) DisablePlugin(id string) error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	inst, ok := pm.plugins[id]
	if !ok {
		return fmt.Errorf("plugin not found: %s", id)
	}

	if !inst.Enabled {
		return nil
	}

	inst.Enabled = false
	pm.unregisterHooksInternal(id)

	if err := pm.savePluginStateInternal(); err != nil {
		log.Printf("[plugins] warning: failed to persist state after disable: %v", err)
	}

	log.Printf("[plugins] disabled: %s", id)
	return nil
}

// GetPluginSettings returns the settings map for a plugin.
func (pm *PluginManager) GetPluginSettings(id string) (map[string]string, error) {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	inst, ok := pm.plugins[id]
	if !ok {
		return nil, fmt.Errorf("plugin not found: %s", id)
	}

	// Return a copy
	result := make(map[string]string, len(inst.Settings))
	maps.Copy(result, inst.Settings)
	return result, nil
}

// SetPluginSetting updates a single setting value for a plugin.
func (pm *PluginManager) SetPluginSetting(id string, key string, value string) error {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	inst, ok := pm.plugins[id]
	if !ok {
		return fmt.Errorf("plugin not found: %s", id)
	}

	// Validate that the setting key exists in the manifest
	valid := false
	for _, s := range inst.Manifest.Settings {
		if s.Key == key {
			valid = true
			break
		}
	}
	if !valid {
		return fmt.Errorf("unknown setting key: %s", key)
	}

	inst.Settings[key] = value

	if err := pm.savePluginStateInternal(); err != nil {
		log.Printf("[plugins] warning: failed to persist state after setting change: %v", err)
	}

	return nil
}

// Shutdown signals the event dispatch loop to exit.
func (pm *PluginManager) Shutdown() {
	select {
	case <-pm.stopCh:
	default:
		close(pm.stopCh)
	}
}
