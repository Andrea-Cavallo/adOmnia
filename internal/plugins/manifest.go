package plugins

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// PluginManifest describes a plugin's metadata and capabilities.
type PluginManifest struct {
	ID            string          `json:"id"`
	Name          string          `json:"name"`
	Version       string          `json:"version"`
	Author        string          `json:"author"`
	Description   string          `json:"description"`
	Homepage      string          `json:"homepage"`
	License       string          `json:"license"`
	MinAppVersion string          `json:"minAppVersion"`
	Runtime       string          `json:"runtime"`
	Permissions   []string        `json:"permissions"`
	Hooks         []PluginHook    `json:"hooks"`
	Settings      []PluginSetting `json:"settings"`
	EntryPoint    string          `json:"entryPoint"`
	Icon          string          `json:"icon"`
	UISlots       []string        `json:"ui_slots,omitempty"`
	Actions       []PluginAction  `json:"actions,omitempty"`
	// Contributes is the IDE extension API: commands, code actions, analyzers, templates, languages, adapters.
	Contributes PluginContributes `json:"contributes,omitempty"`
}

// UnmarshalJSON accepts both entryPoint and entrypoint for compatibility with
// older local manifests that predate the camel-case manifest key.
func (m *PluginManifest) UnmarshalJSON(data []byte) error {
	type manifestAlias PluginManifest
	var value manifestAlias
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*m = PluginManifest(value)
	var legacy struct {
		Entrypoint string `json:"entrypoint"`
	}
	if err := json.Unmarshal(data, &legacy); err != nil {
		return err
	}
	if m.EntryPoint == "" {
		m.EntryPoint = legacy.Entrypoint
	}
	return nil
}

// PluginAction defines an executable action exposed in a plugin panel.
type PluginAction struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Streaming   bool   `json:"streaming"`
}

// PluginHook maps an event to a handler function name in the plugin entry point.
type PluginHook struct {
	Event   string `json:"event"`
	Handler string `json:"handler"`
}

// UnmarshalJSON accepts both the compact "onSend" form and the expanded
// {"event":"onSend","handler":"..."} form.
func (h *PluginHook) UnmarshalJSON(data []byte) error {
	var event string
	if err := json.Unmarshal(data, &event); err == nil {
		h.Event = event
		h.Handler = event
		return nil
	}
	type hookAlias PluginHook
	var value hookAlias
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*h = PluginHook(value)
	if h.Handler == "" {
		h.Handler = h.Event
	}
	return nil
}

// PluginSetting defines a configurable setting for a plugin.
type PluginSetting struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Type        string   `json:"type"`
	Default     string   `json:"default"`
	Options     []string `json:"options,omitempty"`
	Description string   `json:"description"`
}

// UnmarshalJSON normalizes string, boolean and numeric default values into
// the string settings storage used by the existing UI and persistence layer.
func (s *PluginSetting) UnmarshalJSON(data []byte) error {
	type rawSetting struct {
		Key         string            `json:"key"`
		Label       string            `json:"label"`
		Type        string            `json:"type"`
		Default     jsonv1.RawMessage `json:"default"`
		Options     []string          `json:"options,omitempty"`
		Description string            `json:"description"`
	}
	var raw rawSetting
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	s.Key, s.Label, s.Type, s.Options, s.Description = raw.Key, raw.Label, raw.Type, raw.Options, raw.Description
	if len(raw.Default) == 0 || string(raw.Default) == "null" {
		return nil
	}
	var stringValue string
	if err := json.Unmarshal(raw.Default, &stringValue); err == nil {
		s.Default = stringValue
		return nil
	}
	var value any
	if err := json.Unmarshal(raw.Default, &value); err != nil {
		return err
	}
	s.Default = fmt.Sprint(value)
	return nil
}

// PluginInstance represents an installed plugin with its runtime state.
type PluginInstance struct {
	Manifest    PluginManifest    `json:"manifest"`
	Enabled     bool              `json:"enabled"`
	Settings    map[string]string `json:"settings"`
	InstallDir  string            `json:"installDir"`
	InstalledAt string            `json:"installedAt"`
	Error       string            `json:"error,omitempty"`
	// Signature is the result of verifying signature.json (nil until checked).
	Signature *PluginSignature `json:"signature,omitempty"`
	// DevSource is the source folder of a plugin linked in developer mode (hot reload).
	DevSource string `json:"devSource,omitempty"`
}

// PluginEvent carries event data through the hook system.
type PluginEvent struct {
	Type    string         `json:"type"`
	Payload map[string]any `json:"payload"`
}

// HookResult is the outcome of a hook invocation.
type HookResult struct {
	Modified bool           `json:"modified"`
	Data     map[string]any `json:"data,omitempty"`
	Error    string         `json:"error,omitempty"`
}

func hookResultFromData(data any) HookResult {
	value, ok := data.(map[string]any)
	if !ok || value == nil {
		return HookResult{}
	}
	modified, _ := value["modified"].(bool)
	result := HookResult{Modified: modified}
	if rawData, ok := value["data"].(map[string]any); ok {
		result.Data = rawData
	}
	if rawError, ok := value["error"].(string); ok {
		result.Error = rawError
	}
	if result.Modified && result.Data == nil && result.Error == "" {
		result.Error = "hook returned modified=true without an object data field"
		result.Modified = false
	}
	return result
}

// pluginHookEntry maps a registered hook to a plugin and handler function.
type pluginHookEntry struct {
	PluginID string
	Handler  string
}

// pluginIDPattern intentionally excludes dots to prevent path traversal via ".." segments.
var pluginIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

func normalizePluginManifest(manifest *PluginManifest) error {
	if manifest.ID == "" {
		return fmt.Errorf("manifest must have an id field")
	}
	if !pluginIDPattern.MatchString(manifest.ID) {
		return fmt.Errorf("plugin id must match ^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$ (no dots or path separators)")
	}
	if manifest.Name == "" {
		manifest.Name = manifest.ID
	}
	if manifest.Version == "" {
		manifest.Version = "1.0.0"
	}
	if manifest.Author == "" {
		manifest.Author = "Local"
	}
	if manifest.MinAppVersion == "" {
		manifest.MinAppVersion = "0.1.0"
	}
	if manifest.Permissions == nil {
		manifest.Permissions = []string{}
	}
	if manifest.Hooks == nil {
		manifest.Hooks = []PluginHook{}
	}
	if manifest.Settings == nil {
		manifest.Settings = []PluginSetting{}
	}
	if manifest.UISlots == nil {
		manifest.UISlots = []string{}
	}
	if manifest.Actions == nil {
		manifest.Actions = []PluginAction{}
	}
	manifest.Runtime = strings.ToLower(strings.TrimSpace(manifest.Runtime))
	if manifest.Runtime == "python" {
		return fmt.Errorf("python plugin runtime is no longer supported")
	}
	if manifest.Runtime == "javascript" {
		manifest.Runtime = "js"
	}
	if manifest.Runtime == "" {
		switch strings.ToLower(filepath.Ext(manifest.EntryPoint)) {
		case ".js", ".mjs", ".cjs":
			manifest.Runtime = "js"
		case ".wasm":
			manifest.Runtime = "wasm"
		default:
			manifest.Runtime = "none"
		}
	}
	if manifest.Runtime != "js" && manifest.Runtime != "wasm" && manifest.Runtime != "none" {
		return fmt.Errorf("unsupported plugin runtime: %s", manifest.Runtime)
	}
	if manifest.EntryPoint == "" {
		switch manifest.Runtime {
		case "js":
			manifest.EntryPoint = "main.js"
		case "wasm":
			manifest.EntryPoint = "plugin.wasm"
		}
	}
	if manifest.Runtime == "none" && (len(manifest.Hooks) > 0 || len(manifest.Actions) > 0) {
		return fmt.Errorf("runtime none cannot declare hooks or actions")
	}
	return validateContributes(manifest)
}

func validateExecutableRuntime(manifest PluginManifest) error {
	if manifest.Runtime != "js" && manifest.Runtime != "wasm" && manifest.Runtime != "none" {
		return fmt.Errorf("unsupported plugin runtime: %s", manifest.Runtime)
	}
	return nil
}

func validatePluginEntrypoint(inst *PluginInstance) error {
	if err := validateExecutableRuntime(inst.Manifest); err != nil {
		return err
	}
	if inst.Manifest.Runtime == "none" {
		return nil
	}
	entryPoint, err := ResolvePluginEntryPoint(inst.InstallDir, inst.Manifest.EntryPoint)
	if err != nil {
		return err
	}
	info, err := os.Lstat(entryPoint)
	if err != nil {
		return fmt.Errorf("plugin entrypoint is unavailable: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("plugin entrypoint is not a regular file: %s", inst.Manifest.EntryPoint)
	}
	return nil
}
