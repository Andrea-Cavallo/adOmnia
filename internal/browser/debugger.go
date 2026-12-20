package browser

import (
	"encoding/json/v2"
	"fmt"
	"log"
	"strings"
	"sync"
)

// =============================================================================
// Debugger — JS Breakpoints
// =============================================================================

// BreakpointInfo represents a set breakpoint.
type BreakpointInfo struct {
	ID           string `json:"id"`
	ScriptURL    string `json:"scriptUrl"`
	ScriptID     string `json:"scriptId,omitempty"`
	LineNumber   int    `json:"lineNumber"`
	ColumnNumber int    `json:"columnNumber"`
	Condition    string `json:"condition,omitempty"`
}

// PausedState represents the current debugger paused state.
type PausedState struct {
	Paused     bool        `json:"paused"`
	Reason     string      `json:"reason"`
	CallFrames []CallFrame `json:"callFrames"`
	ScriptURL  string      `json:"scriptUrl"`
	ScriptID   string      `json:"scriptId"`
	LineNumber int         `json:"lineNumber"`
}

// CallFrame represents a single frame in the call stack.
type CallFrame struct {
	ID           string `json:"id"`
	FunctionName string `json:"functionName"`
	URL          string `json:"url"`
	ScriptID     string `json:"scriptId"`
	LineNumber   int    `json:"lineNumber"`
	ColumnNumber int    `json:"columnNumber"`
}

var (
	debugBreakpoints   []BreakpointInfo
	debugBreakpointsMu sync.Mutex

	pausedState   PausedState
	pausedStateMu sync.RWMutex

	debugScripts   map[string]ScriptInfo
	debugScriptsMu sync.Mutex
)

// EnableDebugger enables the Debugger domain.
func (b *BrowserDebug) EnableDebugger() error {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	if err := b.sendCommand("Debugger.enable", nil); err != nil {
		return fmt.Errorf("failed to enable Debugger domain: %w", err)
	}
	if err := b.disableBrowserCache(); err != nil {
		log.Printf("[debug] warning: failed to disable browser cache: %v", err)
	}

	log.Printf("[debug] Debugger domain enabled")
	return nil
}

// DisableDebugger disables the Debugger domain.
func (b *BrowserDebug) DisableDebugger() error {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	if err := b.sendCommand("Debugger.disable", nil); err != nil {
		return fmt.Errorf("failed to disable Debugger domain: %w", err)
	}

	debugBreakpointsMu.Lock()
	debugBreakpoints = nil
	debugBreakpointsMu.Unlock()

	pausedStateMu.Lock()
	pausedState = PausedState{}
	pausedStateMu.Unlock()

	log.Printf("[debug] Debugger domain disabled")
	return nil
}

// SetBreakpoint sets a breakpoint at the given URL and line. Returns breakpoint ID.
func (b *BrowserDebug) SetBreakpoint(url string, line int, condition string) (string, error) {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return "", fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	params := map[string]any{
		"url":        url,
		"lineNumber": line,
	}
	if condition != "" {
		params["condition"] = condition
	}

	result, err := b.sendCommandWithResult("Debugger.setBreakpointByUrl", params)
	if err != nil {
		return "", fmt.Errorf("failed to set breakpoint: %w", err)
	}

	var resp struct {
		BreakpointID string `json:"breakpointId"`
		Locations    []struct {
			ScriptID     string `json:"scriptId"`
			LineNumber   int    `json:"lineNumber"`
			ColumnNumber int    `json:"columnNumber"`
		} `json:"locations"`
	}
	if err := json.Unmarshal(result, &resp); err != nil {
		return "", fmt.Errorf("failed to parse breakpoint response: %w", err)
	}

	info := BreakpointInfo{
		ID:         resp.BreakpointID,
		ScriptURL:  url,
		LineNumber: line,
		Condition:  condition,
	}
	if len(resp.Locations) > 0 {
		info.ScriptID = resp.Locations[0].ScriptID
		info.LineNumber = resp.Locations[0].LineNumber
		info.ColumnNumber = resp.Locations[0].ColumnNumber
	}

	debugBreakpointsMu.Lock()
	debugBreakpoints = append(debugBreakpoints, info)
	debugBreakpointsMu.Unlock()

	log.Printf("[debug] breakpoint set: id=%s url=%s line=%d", resp.BreakpointID, url, line)
	return resp.BreakpointID, nil
}

// SetBreakpointByScriptID sets a breakpoint directly in a parsed script.
func (b *BrowserDebug) SetBreakpointByScriptID(scriptId string, line int, column int, condition string) (string, error) {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return "", fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	if strings.TrimSpace(scriptId) == "" {
		return "", fmt.Errorf("script id is required")
	}
	if line < 0 {
		return "", fmt.Errorf("line must be greater than or equal to zero")
	}
	if column < 0 {
		column = 0
	}

	params := map[string]any{
		"location": map[string]any{
			"scriptId":     scriptId,
			"lineNumber":   line,
			"columnNumber": column,
		},
	}
	if condition != "" {
		params["condition"] = condition
	}

	result, err := b.sendCommandWithResult("Debugger.setBreakpoint", params)
	if err != nil {
		return "", fmt.Errorf("failed to set script breakpoint: %w", err)
	}

	var resp struct {
		BreakpointID   string `json:"breakpointId"`
		ActualLocation struct {
			ScriptID     string `json:"scriptId"`
			LineNumber   int    `json:"lineNumber"`
			ColumnNumber int    `json:"columnNumber"`
		} `json:"actualLocation"`
	}
	if err := json.Unmarshal(result, &resp); err != nil {
		return "", fmt.Errorf("failed to parse breakpoint response: %w", err)
	}

	scriptURL := ""
	debugScriptsMu.Lock()
	if script, ok := debugScripts[scriptId]; ok {
		scriptURL = script.URL
	}
	debugScriptsMu.Unlock()

	info := BreakpointInfo{
		ID:           resp.BreakpointID,
		ScriptID:     scriptId,
		ScriptURL:    scriptURL,
		LineNumber:   line,
		ColumnNumber: column,
		Condition:    condition,
	}
	if resp.ActualLocation.ScriptID != "" {
		info.ScriptID = resp.ActualLocation.ScriptID
		info.LineNumber = resp.ActualLocation.LineNumber
		info.ColumnNumber = resp.ActualLocation.ColumnNumber
	}

	debugBreakpointsMu.Lock()
	debugBreakpoints = append(debugBreakpoints, info)
	debugBreakpointsMu.Unlock()

	log.Printf("[debug] script breakpoint set: id=%s scriptId=%s line=%d", resp.BreakpointID, scriptId, line)
	return resp.BreakpointID, nil
}

// RemoveBreakpoint removes a breakpoint by ID.
func (b *BrowserDebug) RemoveBreakpoint(breakpointId string) error {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	if err := b.sendCommand("Debugger.removeBreakpoint", map[string]any{
		"breakpointId": breakpointId,
	}); err != nil {
		return fmt.Errorf("failed to remove breakpoint: %w", err)
	}

	debugBreakpointsMu.Lock()
	for i, bp := range debugBreakpoints {
		if bp.ID == breakpointId {
			debugBreakpoints = append(debugBreakpoints[:i], debugBreakpoints[i+1:]...)
			break
		}
	}
	debugBreakpointsMu.Unlock()

	log.Printf("[debug] breakpoint removed: %s", breakpointId)
	return nil
}

// GetBreakpoints returns all active breakpoints.
func (b *BrowserDebug) GetBreakpoints() []BreakpointInfo {
	debugBreakpointsMu.Lock()
	defer debugBreakpointsMu.Unlock()
	result := make([]BreakpointInfo, len(debugBreakpoints))
	copy(result, debugBreakpoints)
	return result
}

// Resume resumes execution after a breakpoint pause.
func (b *BrowserDebug) Resume() error {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	if err := b.sendCommand("Debugger.resume", nil); err != nil {
		return fmt.Errorf("failed to resume: %w", err)
	}
	log.Printf("[debug] debugger resumed")
	return nil
}

// StepOver steps over the current statement.
func (b *BrowserDebug) StepOver() error {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	if err := b.sendCommand("Debugger.stepOver", nil); err != nil {
		return fmt.Errorf("failed to step over: %w", err)
	}
	log.Printf("[debug] debugger step over")
	return nil
}

// StepInto steps into the current function call.
func (b *BrowserDebug) StepInto() error {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	if err := b.sendCommand("Debugger.stepInto", nil); err != nil {
		return fmt.Errorf("failed to step into: %w", err)
	}
	log.Printf("[debug] debugger step into")
	return nil
}

// StepOut steps out of the current function.
func (b *BrowserDebug) StepOut() error {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	if err := b.sendCommand("Debugger.stepOut", nil); err != nil {
		return fmt.Errorf("failed to step out: %w", err)
	}
	log.Printf("[debug] debugger step out")
	return nil
}

// GetPausedState returns current debugger state.
func (b *BrowserDebug) GetPausedState() PausedState {
	pausedStateMu.RLock()
	defer pausedStateMu.RUnlock()
	return pausedState
}

// HandleDebuggerEvent processes Debugger.paused and Debugger.resumed events.
// This should be called from the handleEvent method in browser_debug.go when
// msg.Method starts with "Debugger.".
func (b *BrowserDebug) HandleDebuggerEvent(method string, params map[string]any) {
	switch method {
	case "Debugger.scriptParsed":
		scriptID, _ := params["scriptId"].(string)
		if scriptID == "" {
			return
		}

		script := ScriptInfo{
			ScriptID:           scriptID,
			URL:                stringFromMap(params, "url"),
			StartLine:          intFromMap(params, "startLine"),
			EndLine:            intFromMap(params, "endLine"),
			ExecutionContextID: intFromMap(params, "executionContextId"),
			Hash:               stringFromMap(params, "hash"),
		}

		debugScriptsMu.Lock()
		if debugScripts == nil {
			debugScripts = make(map[string]ScriptInfo)
		}
		debugScripts[scriptID] = script
		debugScriptsMu.Unlock()

	case "Debugger.paused":
		reason, _ := params["reason"].(string)
		callFramesRaw, _ := params["callFrames"].([]any)

		var frames []CallFrame
		for _, cfRaw := range callFramesRaw {
			cfMap, ok := cfRaw.(map[string]any)
			if !ok {
				continue
			}
			frame := CallFrame{
				ID:           fmt.Sprintf("%v", cfMap["callFrameId"]),
				FunctionName: stringFromMap(cfMap, "functionName"),
			}
			if loc, ok := cfMap["location"].(map[string]any); ok {
				frame.ScriptID = stringFromMap(loc, "scriptId")
				frame.LineNumber = intFromMap(loc, "lineNumber")
				frame.ColumnNumber = intFromMap(loc, "columnNumber")
			}
			if urlVal, ok := cfMap["url"].(string); ok {
				frame.URL = urlVal
			}
			if frame.URL == "" && frame.ScriptID != "" {
				debugScriptsMu.Lock()
				if script, ok := debugScripts[frame.ScriptID]; ok {
					frame.URL = script.URL
				}
				debugScriptsMu.Unlock()
			}
			frames = append(frames, frame)
		}

		state := PausedState{
			Paused:     true,
			Reason:     reason,
			CallFrames: frames,
		}
		if len(frames) > 0 {
			state.ScriptURL = frames[0].URL
			state.ScriptID = frames[0].ScriptID
			state.LineNumber = frames[0].LineNumber
		}

		pausedStateMu.Lock()
		pausedState = state
		pausedStateMu.Unlock()

		log.Printf("[debug] debugger paused: reason=%s at %s:%d", reason, state.ScriptURL, state.LineNumber)

	case "Debugger.resumed":
		pausedStateMu.Lock()
		pausedState = PausedState{Paused: false}
		pausedStateMu.Unlock()

		log.Printf("[debug] debugger resumed")
	}
}
