package plugins

import (
	"encoding/json/v2"
	"fmt"
	"log"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

func (pm *PluginManager) emitEvent(event PluginEvent) ([]HookResult, map[string]any) {
	pm.mu.RLock()
	entries := append([]pluginHookEntry(nil), pm.hooks[event.Type]...)
	runtime := pm.runtime
	pm.mu.RUnlock()

	current := event.Payload
	if current == nil {
		current = map[string]any{}
	}
	if len(entries) == 0 {
		return nil, current
	}

	results := make([]HookResult, 0, len(entries))
	for _, entry := range entries {
		log.Printf("[plugins] hook triggered: event=%s plugin=%s handler=%s", event.Type, entry.PluginID, entry.Handler)
		if runtime == nil {
			results = append(results, HookResult{Error: "plugin runtime is not initialized"})
			continue
		}
		execResult := runtime.Execute(ExecRequest{
			PluginID: entry.PluginID,
			Function: entry.Handler,
			Args: map[string]any{
				"event":   event.Type,
				"payload": current,
			},
		})
		if !execResult.Success {
			results = append(results, HookResult{Error: execResult.Error})
			continue
		}
		hookResult := hookResultFromData(execResult.Data)
		if hookResult.Modified && hookResult.Data != nil {
			current = hookResult.Data
		}
		results = append(results, hookResult)
	}

	return results, current
}

// EmitEvent fires an event through the hook system and collects results from all registered handlers.
func (pm *PluginManager) EmitEvent(event PluginEvent) []HookResult {
	results, _ := pm.emitEvent(event)
	return results
}

// ApplyEventJSON runs all hooks sequentially and returns the final payload.
// A hook error aborts the operation so callers never silently send a request
// that an enabled plugin failed to prepare.
func (pm *PluginManager) ApplyEventJSON(eventType, payloadJSON string) (string, error) {
	var payload map[string]any
	if err := json.Unmarshal([]byte(payloadJSON), &payload); err != nil {
		return "", fmt.Errorf("invalid %s payload: %w", eventType, err)
	}
	results, finalPayload := pm.emitEvent(PluginEvent{Type: eventType, Payload: payload})
	for _, result := range results {
		if result.Error != "" {
			return "", fmt.Errorf("plugin hook %s failed: %s", eventType, result.Error)
		}
	}
	encoded, err := jsonutil.Marshal(finalPayload)
	if err != nil {
		return "", fmt.Errorf("failed to encode %s payload: %w", eventType, err)
	}
	return string(encoded), nil
}

// FireEvent queues a plugin event for async delivery.
// Returns false if the bus is full and the event was dropped.
func (pm *PluginManager) FireEvent(event PluginEvent) bool {
	select {
	case pm.eventBus <- event:
		return true
	default:
		log.Printf("[plugins] event bus full, dropping event: %s", event.Type)
		return false
	}
}

// eventDispatchLoop drains eventBus and dispatches each event to registered hooks.
func (pm *PluginManager) eventDispatchLoop() {
	for {
		select {
		case event, ok := <-pm.eventBus:
			if !ok {
				return
			}
			pm.dispatchToHooks(event)
		case <-pm.stopCh:
			return
		}
	}
}

// dispatchToHooks delivers an event to all registered handlers for its type.
func (pm *PluginManager) dispatchToHooks(event PluginEvent) {
	results := pm.EmitEvent(event)
	for _, result := range results {
		if result.Error != "" {
			log.Printf("[plugins] hook dispatch failed: event=%s error=%s", event.Type, result.Error)
		}
	}
}

// GetRegisteredHooks returns a map of event names to the list of plugin IDs with registered handlers.
func (pm *PluginManager) GetRegisteredHooks() map[string][]string {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	result := make(map[string][]string)
	for event, entries := range pm.hooks {
		ids := make([]string, 0, len(entries))
		for _, e := range entries {
			ids = append(ids, e.PluginID)
		}
		result[event] = ids
	}
	return result
}

// GetAvailableEvents returns the list of all hookable event names.
func (pm *PluginManager) GetAvailableEvents() []string {
	result := make([]string, len(AvailableHookEvents))
	copy(result, AvailableHookEvents)
	return result
}

// --- internal helpers (must be called with lock held) ---

func (pm *PluginManager) registerHooksInternal(inst *PluginInstance) {
	if err := validatePluginEntrypoint(inst); err != nil {
		inst.Error = err.Error()
		log.Printf("[plugins] refusing to register hooks for %s: %v", inst.Manifest.ID, err)
		return
	}
	if inst.Manifest.Runtime == "none" {
		return
	}
	for _, hook := range inst.Manifest.Hooks {
		entry := pluginHookEntry{
			PluginID: inst.Manifest.ID,
			Handler:  hook.Handler,
		}
		pm.hooks[hook.Event] = append(pm.hooks[hook.Event], entry)
	}
}

func (pm *PluginManager) unregisterHooksInternal(pluginID string) {
	for event, entries := range pm.hooks {
		filtered := make([]pluginHookEntry, 0, len(entries))
		for _, e := range entries {
			if e.PluginID != pluginID {
				filtered = append(filtered, e)
			}
		}
		if len(filtered) == 0 {
			delete(pm.hooks, event)
		} else {
			pm.hooks[event] = filtered
		}
	}
}
