package plugins

import (
	"context"
	jsonv1 "encoding/json"
	"fmt"
)

// MaxPluginStorageValueBytes caps a single value written through PluginStorageSet.
const MaxPluginStorageValueBytes = 1 << 20

// NotifyPlugin shows a desktop notification on behalf of an enabled plugin.
// It is the web view bridge's equivalent of the ui.notify host function and is
// gated by the same "notifications" permission.
func (pm *PluginManager) NotifyPlugin(pluginID, title, message, kind string) error {
	inst, err := pm.enabledPluginCopy(pluginID)
	if err != nil {
		return err
	}
	if !hasPluginPermission(inst.Manifest.Permissions, "notifications") {
		return fmt.Errorf("permission denied: notify requires the notifications permission")
	}
	args, err := jsonv1.Marshal(map[string]any{
		"pluginId": pluginID,
		"title":    title,
		"message":  message,
		"type":     kind,
	})
	if err != nil {
		return fmt.Errorf("failed to encode notify args: %w", err)
	}
	_, err = hostUINotify(context.Background(), args)
	return err
}

// PluginStorageGet reads a key from the plugin's own persistent storage,
// gated by the "storage" permission like the storage.get host function.
func (pm *PluginManager) PluginStorageGet(pluginID, key string) (string, error) {
	if err := pm.checkStoragePermission(pluginID); err != nil {
		return "", err
	}
	args, err := jsonv1.Marshal(map[string]any{"pluginId": pluginID, "key": key})
	if err != nil {
		return "", fmt.Errorf("failed to encode storage.get args: %w", err)
	}
	raw, err := hostStorageGet(context.Background(), args)
	if err != nil {
		return "", err
	}
	var result struct {
		Value *string `json:"value"`
	}
	if err := jsonv1.Unmarshal(raw, &result); err != nil {
		return "", fmt.Errorf("invalid storage.get result: %w", err)
	}
	if result.Value == nil {
		return "", nil
	}
	return *result.Value, nil
}

// PluginStorageSet writes a key in the plugin's own persistent storage,
// gated by the "storage" permission like the storage.set host function.
func (pm *PluginManager) PluginStorageSet(pluginID, key, value string) error {
	if err := pm.checkStoragePermission(pluginID); err != nil {
		return err
	}
	if len(value) > MaxPluginStorageValueBytes {
		return fmt.Errorf("storage value exceeds %d bytes", MaxPluginStorageValueBytes)
	}
	args, err := jsonv1.Marshal(map[string]any{"pluginId": pluginID, "key": key, "value": value})
	if err != nil {
		return fmt.Errorf("failed to encode storage.set args: %w", err)
	}
	_, err = hostStorageSet(context.Background(), args)
	return err
}

// PluginStorageDelete removes a key from the plugin's own persistent storage,
// gated by the "storage" permission like the storage.delete host function.
func (pm *PluginManager) PluginStorageDelete(pluginID, key string) error {
	if err := pm.checkStoragePermission(pluginID); err != nil {
		return err
	}
	args, err := jsonv1.Marshal(map[string]any{"pluginId": pluginID, "key": key})
	if err != nil {
		return fmt.Errorf("failed to encode storage.delete args: %w", err)
	}
	_, err = hostStorageDelete(context.Background(), args)
	return err
}

// checkStoragePermission verifies the plugin is enabled, healthy and granted
// the "storage" permission.
func (pm *PluginManager) checkStoragePermission(pluginID string) error {
	inst, err := pm.enabledPluginCopy(pluginID)
	if err != nil {
		return err
	}
	if !hasPluginPermission(inst.Manifest.Permissions, "storage") {
		return fmt.Errorf("permission denied: storage requires the storage permission")
	}
	return nil
}
