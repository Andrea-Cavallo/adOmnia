package browser

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
)

// =============================================================================
// Console Panel — Runtime.evaluate
// =============================================================================

const maxConsoleLogs = 200

// ConsoleEntry represents a single console log or evaluation result.
type ConsoleEntry struct {
	ID        string `json:"id"`
	Type      string `json:"type"` // "log", "error", "warn", "info", "result"
	Text      string `json:"text"`
	Timestamp int64  `json:"timestamp"`
}

var (
	consoleLogs   []ConsoleEntry
	consoleLogsMu sync.Mutex
	consoleSeq    int64
)

// EvalJS executes JavaScript in the page context and returns the result as a string.
func (b *BrowserDebug) EvalJS(expression string) (ConsoleEntry, error) {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return ConsoleEntry{}, fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	result, err := b.sendCommandWithResult("Runtime.evaluate", map[string]any{
		"expression":    expression,
		"returnByValue": true,
	})
	if err != nil {
		return ConsoleEntry{}, fmt.Errorf("failed to evaluate expression: %w", err)
	}

	var resp struct {
		Result struct {
			Type        string            `json:"type"`
			Value       jsonv1.RawMessage `json:"value"`
			Description string            `json:"description"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(result, &resp); err != nil {
		return ConsoleEntry{}, fmt.Errorf("failed to parse eval result: %w", err)
	}

	entry := ConsoleEntry{
		ID:        fmt.Sprintf("eval-%d", nextConsoleSeq()),
		Timestamp: time.Now().UnixMilli(),
	}

	if resp.ExceptionDetails != nil {
		entry.Type = "error"
		errText := resp.ExceptionDetails.Text
		if resp.ExceptionDetails.Exception.Description != "" {
			errText = resp.ExceptionDetails.Exception.Description
		}
		entry.Text = errText
	} else {
		entry.Type = "result"
		if resp.Result.Value != nil {
			entry.Text = string(resp.Result.Value)
		} else if resp.Result.Description != "" {
			entry.Text = resp.Result.Description
		} else {
			entry.Text = resp.Result.Type
		}
	}

	log.Printf("[debug] EvalJS result: type=%s text=%s", entry.Type, truncate(entry.Text, 100))
	return entry, nil
}

// EnableConsole enables the Runtime domain and starts collecting console messages.
// After calling this, the existing reader loop should call HandleConsoleEvent for
// "Runtime.consoleAPICalled" events.
func (b *BrowserDebug) EnableConsole() error {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	if err := b.sendCommand("Runtime.enable", nil); err != nil {
		return fmt.Errorf("failed to enable Runtime domain: %w", err)
	}

	consoleLogsMu.Lock()
	consoleLogs = make([]ConsoleEntry, 0, maxConsoleLogs)
	consoleLogsMu.Unlock()

	log.Printf("[debug] Console enabled, collecting Runtime.consoleAPICalled events")
	return nil
}

// GetConsoleLogs returns collected console messages.
func (b *BrowserDebug) GetConsoleLogs() []ConsoleEntry {
	consoleLogsMu.Lock()
	defer consoleLogsMu.Unlock()
	result := make([]ConsoleEntry, len(consoleLogs))
	copy(result, consoleLogs)
	return result
}

// ClearConsoleLogs clears collected console messages.
func (b *BrowserDebug) ClearConsoleLogs() {
	consoleLogsMu.Lock()
	defer consoleLogsMu.Unlock()
	consoleLogs = make([]ConsoleEntry, 0, maxConsoleLogs)
	log.Printf("[debug] console logs cleared")
}

// HandleConsoleEvent processes Runtime.consoleAPICalled events.
// This should be called from the handleEvent method in browser_debug.go when
// msg.Method == "Runtime.consoleAPICalled".
func (b *BrowserDebug) HandleConsoleEvent(params map[string]any) {
	logType, _ := params["type"].(string)
	timestamp, _ := params["timestamp"].(float64)

	args, _ := params["args"].([]any)
	var textParts []string
	for _, arg := range args {
		argMap, ok := arg.(map[string]any)
		if !ok {
			continue
		}
		if val, ok := argMap["value"]; ok {
			textParts = append(textParts, fmt.Sprintf("%v", val))
		} else if desc, ok := argMap["description"].(string); ok {
			textParts = append(textParts, desc)
		} else if preview, ok := argMap["preview"].(map[string]any); ok {
			if desc, ok := preview["description"].(string); ok {
				textParts = append(textParts, desc)
			}
		}
	}

	entry := ConsoleEntry{
		ID:        fmt.Sprintf("console-%d", nextConsoleSeq()),
		Type:      logType,
		Text:      strings.Join(textParts, " "),
		Timestamp: int64(timestamp),
	}

	consoleLogsMu.Lock()
	if len(consoleLogs) >= maxConsoleLogs {
		consoleLogs = consoleLogs[1:]
	}
	consoleLogs = append(consoleLogs, entry)
	consoleLogsMu.Unlock()
}

// =============================================================================
// Internal helpers
// =============================================================================

func nextConsoleSeq() int64 {
	consoleLogsMu.Lock()
	consoleSeq++
	seq := consoleSeq
	consoleLogsMu.Unlock()
	return seq
}
