package plugins

import (
	"encoding/json/v2"
	"fmt"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	bolt "go.etcd.io/bbolt"
)

// SavePluginState persists enabled/disabled state and settings to bbolt.
func (pm *PluginManager) SavePluginState() error {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	return pm.savePluginStateInternal()
}

// LoadPluginState restores plugin state from bbolt.
func (pm *PluginManager) LoadPluginState() error {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	return pm.loadPluginStateInternal()
}

// pluginState is the serialized form for persistence.
type pluginState struct {
	Enabled   bool              `json:"enabled"`
	Settings  map[string]string `json:"settings"`
	DevSource string            `json:"devSource,omitempty"`
}

func (pm *PluginManager) savePluginStateInternal() error {
	if storage.DB() == nil {
		return fmt.Errorf("storage not available")
	}

	states := make(map[string]pluginState)
	for id, inst := range pm.plugins {
		states[id] = pluginState{
			Enabled:   inst.Enabled,
			Settings:  inst.Settings,
			DevSource: inst.DevSource,
		}
	}

	data, err := jsonutil.Marshal(states)
	if err != nil {
		return fmt.Errorf("failed to marshal plugin state: %w", err)
	}

	return storage.DB().Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("plugins"))
		if b == nil {
			return fmt.Errorf("plugins bucket not found")
		}
		return b.Put([]byte("state"), data)
	})
}

func (pm *PluginManager) loadPluginStateInternal() error {
	if storage.DB() == nil {
		return fmt.Errorf("storage not available")
	}

	var data []byte
	err := storage.DB().View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("plugins"))
		if b == nil {
			return nil
		}
		v := b.Get([]byte("state"))
		if v != nil {
			data = make([]byte, len(v))
			copy(data, v)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if data == nil {
		return nil
	}

	var states map[string]pluginState
	if err := json.Unmarshal(data, &states); err != nil {
		return fmt.Errorf("failed to unmarshal plugin state: %w", err)
	}

	for id, state := range states {
		if inst, ok := pm.plugins[id]; ok {
			inst.Enabled = state.Enabled
			inst.DevSource = state.DevSource
			if state.Settings != nil {
				inst.Settings = state.Settings
			}
		} else {
			// Plugin dir may have been removed; create a placeholder
			pm.plugins[id] = &PluginInstance{
				Manifest:  PluginManifest{ID: id},
				Enabled:   state.Enabled,
				Settings:  state.Settings,
				Error:     "plugin directory not found",
				DevSource: state.DevSource,
			}
		}
	}

	return nil
}
