package browser

import (
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"log"
	"sort"
	"strings"
)

// ScriptInfo represents a JavaScript source known by the Debugger domain.
type ScriptInfo struct {
	ScriptID           string `json:"scriptId"`
	URL                string `json:"url"`
	StartLine          int    `json:"startLine"`
	EndLine            int    `json:"endLine"`
	ExecutionContextID int    `json:"executionContextId"`
	Hash               string `json:"hash"`
}

// SourceFileInfo represents a source/resource visible in the debugger source view.
type SourceFileInfo struct {
	ID               string `json:"id"`
	URL              string `json:"url"`
	Type             string `json:"type"`
	MimeType         string `json:"mimeType"`
	ScriptID         string `json:"scriptId,omitempty"`
	FrameID          string `json:"frameId,omitempty"`
	StartLine        int    `json:"startLine"`
	EndLine          int    `json:"endLine"`
	CanSetBreakpoint bool   `json:"canSetBreakpoint"`
	FromDebugger     bool   `json:"fromDebugger"`
}

// GetScripts returns the JavaScript sources seen by the Debugger domain.
func (b *BrowserDebug) GetScripts() []ScriptInfo {
	debugScriptsMu.Lock()
	defer debugScriptsMu.Unlock()

	result := make([]ScriptInfo, 0, len(debugScripts))
	for _, script := range debugScripts {
		result = append(result, script)
	}

	sort.Slice(result, func(i, j int) bool {
		leftURL := result[i].URL
		rightURL := result[j].URL
		if leftURL == "" {
			leftURL = "inline:" + result[i].ScriptID
		}
		if rightURL == "" {
			rightURL = "inline:" + result[j].ScriptID
		}
		if leftURL == rightURL {
			return result[i].ScriptID < result[j].ScriptID
		}
		return leftURL < rightURL
	})

	return result
}

// GetScriptSource returns the source text for a Debugger scriptId.
func (b *BrowserDebug) GetScriptSource(scriptId string) (string, error) {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return "", fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	if strings.TrimSpace(scriptId) == "" {
		return "", fmt.Errorf("script id is required")
	}

	result, err := b.sendCommandWithResult("Debugger.getScriptSource", map[string]any{
		"scriptId": scriptId,
	})
	if err != nil {
		return "", fmt.Errorf("failed to get script source: %w", err)
	}

	var resp struct {
		ScriptSource string `json:"scriptSource"`
		Bytecode     string `json:"bytecode"`
	}
	if err := json.Unmarshal(result, &resp); err != nil {
		return "", fmt.Errorf("failed to parse script source response: %w", err)
	}
	if resp.ScriptSource == "" && resp.Bytecode != "" {
		return "[compiled bytecode source is not available]", nil
	}
	return resp.ScriptSource, nil
}

// GetSourceFiles returns debugger scripts merged with the page resource tree.
func (b *BrowserDebug) GetSourceFiles() ([]SourceFileInfo, error) {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return nil, fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	if err := b.disableBrowserCache(); err != nil {
		return nil, err
	}
	_ = b.sendCommand("Page.enable", nil)

	scripts := b.GetScripts()
	filesByID := make(map[string]SourceFileInfo)
	resourceByURL := make(map[string]string)

	result, err := b.sendCommandWithResult("Page.getResourceTree", nil)
	if err == nil {
		var resp struct {
			FrameTree pageFrameTree `json:"frameTree"`
		}
		if err := json.Unmarshal(result, &resp); err == nil {
			collectPageResources(resp.FrameTree, filesByID, resourceByURL)
		}
	}

	for _, script := range scripts {
		id := "script:" + script.ScriptID
		file := SourceFileInfo{
			ID:               id,
			URL:              script.URL,
			Type:             "Script",
			MimeType:         "text/javascript",
			ScriptID:         script.ScriptID,
			StartLine:        script.StartLine,
			EndLine:          script.EndLine,
			CanSetBreakpoint: true,
			FromDebugger:     true,
		}
		if script.URL != "" {
			if resourceID, ok := resourceByURL[script.URL]; ok {
				resource := filesByID[resourceID]
				file.Type = resource.Type
				if file.Type == "" {
					file.Type = "Script"
				}
				if resource.MimeType != "" {
					file.MimeType = resource.MimeType
				}
				file.FrameID = resource.FrameID
				delete(filesByID, resourceID)
			}
		}
		filesByID[file.ID] = file
	}

	files := make([]SourceFileInfo, 0, len(filesByID))
	for _, file := range filesByID {
		files = append(files, file)
	}

	sort.Slice(files, func(i, j int) bool {
		leftRank := sourceTypeRank(files[i].Type)
		rightRank := sourceTypeRank(files[j].Type)
		if leftRank != rightRank {
			return leftRank < rightRank
		}
		left := files[i].URL
		right := files[j].URL
		if left == "" {
			left = files[i].ID
		}
		if right == "" {
			right = files[j].ID
		}
		return left < right
	})

	return files, nil
}

// GetSourceFileContent returns source/resource text for a source file ID from GetSourceFiles.
func (b *BrowserDebug) GetSourceFileContent(sourceId string) (string, error) {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return "", fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	if err := b.disableBrowserCache(); err != nil {
		return "", err
	}

	if after, ok := strings.CutPrefix(sourceId, "script:"); ok {
		return b.GetScriptSource(after)
	}

	if !strings.HasPrefix(sourceId, "resource:") {
		return "", fmt.Errorf("unknown source id: %s", sourceId)
	}

	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(sourceId, "resource:"))
	if err != nil {
		return "", fmt.Errorf("invalid resource id: %w", err)
	}
	parts := strings.SplitN(string(payload), "\n", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", fmt.Errorf("invalid resource id payload")
	}

	result, err := b.sendCommandWithResult("Page.getResourceContent", map[string]any{
		"frameId": parts[0],
		"url":     parts[1],
	})
	if err != nil {
		return "", fmt.Errorf("failed to get resource content: %w", err)
	}

	var resp struct {
		Content       string `json:"content"`
		Base64Encoded bool   `json:"base64Encoded"`
	}
	if err := json.Unmarshal(result, &resp); err != nil {
		return "", fmt.Errorf("failed to parse resource content response: %w", err)
	}
	if resp.Base64Encoded {
		return "[binary resource content is not displayed in the source viewer]", nil
	}
	return resp.Content, nil
}

// ReloadPageNoCache clears collected source metadata and reloads the current page without cache.
func (b *BrowserDebug) ReloadPageNoCache() error {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	if err := b.disableBrowserCache(); err != nil {
		return err
	}

	clearDebuggerSources()

	if err := b.sendCommand("Page.enable", nil); err != nil {
		return fmt.Errorf("failed to enable Page domain: %w", err)
	}
	if err := b.sendCommand("Page.reload", map[string]any{
		"ignoreCache": true,
	}); err != nil {
		return fmt.Errorf("failed to reload page without cache: %w", err)
	}

	pausedStateMu.Lock()
	pausedState = PausedState{Paused: false}
	pausedStateMu.Unlock()

	log.Printf("[debug] page reloaded with cache disabled")
	return nil
}

func (b *BrowserDebug) disableBrowserCache() error {
	if err := b.sendCommand("Network.enable", nil); err != nil {
		return fmt.Errorf("failed to enable Network domain: %w", err)
	}
	if err := b.sendCommand("Network.setCacheDisabled", map[string]any{
		"cacheDisabled": true,
	}); err != nil {
		return fmt.Errorf("failed to disable browser cache: %w", err)
	}
	return nil
}

func clearDebuggerSources() {
	debugScriptsMu.Lock()
	debugScripts = make(map[string]ScriptInfo)
	debugScriptsMu.Unlock()
}

type pageFrameTree struct {
	Frame       pageFrame       `json:"frame"`
	Resources   []pageResource  `json:"resources"`
	ChildFrames []pageFrameTree `json:"childFrames"`
}

type pageFrame struct {
	ID       string `json:"id"`
	URL      string `json:"url"`
	MimeType string `json:"mimeType"`
}

type pageResource struct {
	URL      string  `json:"url"`
	Type     string  `json:"type"`
	MimeType string  `json:"mimeType"`
	Size     float64 `json:"contentSize"`
}

func collectPageResources(tree pageFrameTree, filesByID map[string]SourceFileInfo, resourceByURL map[string]string) {
	if tree.Frame.ID != "" && tree.Frame.URL != "" {
		addPageResource(filesByID, resourceByURL, SourceFileInfo{
			URL:      tree.Frame.URL,
			Type:     "Document",
			MimeType: tree.Frame.MimeType,
			FrameID:  tree.Frame.ID,
		})
	}

	for _, resource := range tree.Resources {
		if resource.URL == "" {
			continue
		}
		addPageResource(filesByID, resourceByURL, SourceFileInfo{
			URL:      resource.URL,
			Type:     resource.Type,
			MimeType: resource.MimeType,
			FrameID:  tree.Frame.ID,
		})
	}

	for _, child := range tree.ChildFrames {
		collectPageResources(child, filesByID, resourceByURL)
	}
}

func addPageResource(filesByID map[string]SourceFileInfo, resourceByURL map[string]string, file SourceFileInfo) {
	if file.FrameID == "" || file.URL == "" {
		return
	}
	file.ID = makeResourceSourceID(file.FrameID, file.URL)
	file.CanSetBreakpoint = strings.EqualFold(file.Type, "Script") || strings.Contains(file.MimeType, "javascript")
	filesByID[file.ID] = file
	resourceByURL[file.URL] = file.ID
}

func makeResourceSourceID(frameID string, url string) string {
	payload := base64.RawURLEncoding.EncodeToString([]byte(frameID + "\n" + url))
	return "resource:" + payload
}

func sourceTypeRank(sourceType string) int {
	switch strings.ToLower(sourceType) {
	case "document":
		return 0
	case "script":
		return 1
	case "stylesheet":
		return 2
	case "xhr", "fetch":
		return 3
	case "image", "font", "media":
		return 5
	default:
		return 4
	}
}
