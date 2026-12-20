package browser

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"log"
	"sync"
)

// =============================================================================
// DOM Inspector
// =============================================================================

// DOMNode represents a node in the DOM tree.
type DOMNode struct {
	NodeID     int       `json:"nodeId"`
	NodeType   int       `json:"nodeType"`
	NodeName   string    `json:"nodeName"`
	LocalName  string    `json:"localName"`
	NodeValue  string    `json:"nodeValue"`
	Attributes []string  `json:"attributes"`
	ChildCount int       `json:"childCount"`
	Children   []DOMNode `json:"children,omitempty"`
}

// DOMBreakpointInfo represents a DOM mutation breakpoint bound to a node.
type DOMBreakpointInfo struct {
	NodeID int    `json:"nodeId"`
	Type   string `json:"type"`
}

var (
	domRootNodeID   int
	domRootNodeIDMu sync.Mutex

	domBreakpoints   []DOMBreakpointInfo
	domBreakpointsMu sync.Mutex
)

// EnableDOM enables the DOM domain and gets the document root.
func (b *BrowserDebug) EnableDOM() error {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	if err := b.sendCommand("DOM.enable", nil); err != nil {
		return fmt.Errorf("failed to enable DOM domain: %w", err)
	}

	result, err := b.sendCommandWithResult("DOM.getDocument", map[string]any{
		"depth": 0,
	})
	if err != nil {
		return fmt.Errorf("failed to get document root: %w", err)
	}

	var resp struct {
		Root struct {
			NodeID int `json:"nodeId"`
		} `json:"root"`
	}
	if err := json.Unmarshal(result, &resp); err != nil {
		return fmt.Errorf("failed to parse document root: %w", err)
	}

	domRootNodeIDMu.Lock()
	domRootNodeID = resp.Root.NodeID
	domRootNodeIDMu.Unlock()

	log.Printf("[debug] DOM domain enabled, root nodeId=%d", resp.Root.NodeID)
	return nil
}

// GetDocument returns the DOM tree up to the specified depth.
func (b *BrowserDebug) GetDocument(depth int) (*DOMNode, error) {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return nil, fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	result, err := b.sendCommandWithResult("DOM.getDocument", map[string]any{
		"depth": depth,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get document: %w", err)
	}

	var resp struct {
		Root jsonv1.RawMessage `json:"root"`
	}
	if err := json.Unmarshal(result, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse document response: %w", err)
	}

	node, err := parseDOMNode(resp.Root)
	if err != nil {
		return nil, fmt.Errorf("failed to parse DOM tree: %w", err)
	}

	return node, nil
}

// GetNodeHTML returns outerHTML for a given nodeId.
func (b *BrowserDebug) GetNodeHTML(nodeId int) (string, error) {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return "", fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	result, err := b.sendCommandWithResult("DOM.getOuterHTML", map[string]any{
		"nodeId": nodeId,
	})
	if err != nil {
		return "", fmt.Errorf("failed to get outer HTML: %w", err)
	}

	var resp struct {
		OuterHTML string `json:"outerHTML"`
	}
	if err := json.Unmarshal(result, &resp); err != nil {
		return "", fmt.Errorf("failed to parse outer HTML response: %w", err)
	}
	return resp.OuterHTML, nil
}

// QuerySelector finds a node matching the CSS selector.
func (b *BrowserDebug) QuerySelector(selector string) (*DOMNode, error) {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return nil, fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	domRootNodeIDMu.Lock()
	rootID := domRootNodeID
	domRootNodeIDMu.Unlock()

	if rootID == 0 {
		return nil, fmt.Errorf("DOM not enabled; call EnableDOM first")
	}

	result, err := b.sendCommandWithResult("DOM.querySelector", map[string]any{
		"nodeId":   rootID,
		"selector": selector,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to query selector: %w", err)
	}

	var resp struct {
		NodeID int `json:"nodeId"`
	}
	if err := json.Unmarshal(result, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse querySelector response: %w", err)
	}

	if resp.NodeID == 0 {
		return nil, fmt.Errorf("no node found matching selector: %s", selector)
	}

	// Describe the found node to get details
	descResult, err := b.sendCommandWithResult("DOM.describeNode", map[string]any{
		"nodeId": resp.NodeID,
		"depth":  0,
	})
	if err != nil {
		// Return at least the nodeId even if describe fails
		return &DOMNode{NodeID: resp.NodeID}, nil
	}

	var descResp struct {
		Node jsonv1.RawMessage `json:"node"`
	}
	if err := json.Unmarshal(descResult, &descResp); err != nil {
		return &DOMNode{NodeID: resp.NodeID}, nil
	}

	node, err := parseDOMNode(descResp.Node)
	if err != nil {
		return &DOMNode{NodeID: resp.NodeID}, nil
	}
	node.NodeID = resp.NodeID
	return node, nil
}

// GetComputedStyle returns computed CSS properties for a node.
func (b *BrowserDebug) GetComputedStyle(nodeId int) (map[string]string, error) {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return nil, fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	// Enable CSS domain if not already enabled
	_ = b.sendCommand("CSS.enable", nil)

	result, err := b.sendCommandWithResult("CSS.getComputedStyleForNode", map[string]any{
		"nodeId": nodeId,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get computed style: %w", err)
	}

	var resp struct {
		ComputedStyle []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"computedStyle"`
	}
	if err := json.Unmarshal(result, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse computed style response: %w", err)
	}

	styles := make(map[string]string, len(resp.ComputedStyle))
	for _, prop := range resp.ComputedStyle {
		styles[prop.Name] = prop.Value
	}
	return styles, nil
}

// HighlightNode highlights a node in the page with an overlay.
func (b *BrowserDebug) HighlightNode(nodeId int) error {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	if err := b.sendCommand("DOM.highlightNode", map[string]any{
		"nodeId": nodeId,
		"highlightConfig": map[string]any{
			"showInfo": true,
			"contentColor": map[string]any{
				"r": 111, "g": 168, "b": 220, "a": 0.66,
			},
			"paddingColor": map[string]any{
				"r": 147, "g": 196, "b": 125, "a": 0.55,
			},
			"borderColor": map[string]any{
				"r": 255, "g": 229, "b": 153, "a": 0.75,
			},
			"marginColor": map[string]any{
				"r": 246, "g": 178, "b": 107, "a": 0.50,
			},
		},
	}); err != nil {
		return fmt.Errorf("failed to highlight node: %w", err)
	}

	log.Printf("[debug] highlighting node %d", nodeId)
	return nil
}

// HideHighlight removes the highlight overlay.
func (b *BrowserDebug) HideHighlight() error {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	if err := b.sendCommand("DOM.hideHighlight", nil); err != nil {
		return fmt.Errorf("failed to hide highlight: %w", err)
	}
	return nil
}

// SetDOMBreakpoint pauses JavaScript execution when a DOM mutation touches nodeId.
func (b *BrowserDebug) SetDOMBreakpoint(nodeId int, breakpointType string) error {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	if nodeId <= 0 {
		return fmt.Errorf("node id must be greater than zero")
	}
	if !isValidDOMBreakpointType(breakpointType) {
		return fmt.Errorf("invalid DOM breakpoint type: %s", breakpointType)
	}

	// DOM breakpoints surface as debugger pauses, so keep Debugger enabled.
	if err := b.sendCommand("Debugger.enable", nil); err != nil {
		return fmt.Errorf("failed to enable Debugger domain: %w", err)
	}

	if err := b.sendCommand("DOMDebugger.setDOMBreakpoint", map[string]any{
		"nodeId": nodeId,
		"type":   breakpointType,
	}); err != nil {
		return fmt.Errorf("failed to set DOM breakpoint: %w", err)
	}

	domBreakpointsMu.Lock()
	defer domBreakpointsMu.Unlock()
	for _, bp := range domBreakpoints {
		if bp.NodeID == nodeId && bp.Type == breakpointType {
			return nil
		}
	}
	domBreakpoints = append(domBreakpoints, DOMBreakpointInfo{NodeID: nodeId, Type: breakpointType})
	return nil
}

// RemoveDOMBreakpoint removes a DOM mutation breakpoint from nodeId.
func (b *BrowserDebug) RemoveDOMBreakpoint(nodeId int, breakpointType string) error {
	b.mu.Lock()
	if !b.connected {
		b.mu.Unlock()
		return fmt.Errorf("not connected to CDP")
	}
	b.mu.Unlock()

	if nodeId <= 0 {
		return fmt.Errorf("node id must be greater than zero")
	}
	if !isValidDOMBreakpointType(breakpointType) {
		return fmt.Errorf("invalid DOM breakpoint type: %s", breakpointType)
	}

	if err := b.sendCommand("DOMDebugger.removeDOMBreakpoint", map[string]any{
		"nodeId": nodeId,
		"type":   breakpointType,
	}); err != nil {
		return fmt.Errorf("failed to remove DOM breakpoint: %w", err)
	}

	domBreakpointsMu.Lock()
	defer domBreakpointsMu.Unlock()
	for i, bp := range domBreakpoints {
		if bp.NodeID == nodeId && bp.Type == breakpointType {
			domBreakpoints = append(domBreakpoints[:i], domBreakpoints[i+1:]...)
			break
		}
	}
	return nil
}

// GetDOMBreakpoints returns all active DOM mutation breakpoints.
func (b *BrowserDebug) GetDOMBreakpoints() []DOMBreakpointInfo {
	domBreakpointsMu.Lock()
	defer domBreakpointsMu.Unlock()
	result := make([]DOMBreakpointInfo, len(domBreakpoints))
	copy(result, domBreakpoints)
	return result
}

func isValidDOMBreakpointType(breakpointType string) bool {
	switch breakpointType {
	case "subtree-modified", "attribute-modified", "node-removed":
		return true
	default:
		return false
	}
}

// parseDOMNode recursively parses a CDP DOM node JSON into a DOMNode struct.
func parseDOMNode(raw jsonv1.RawMessage) (*DOMNode, error) {
	if raw == nil {
		return nil, fmt.Errorf("nil node data")
	}

	var nodeMap struct {
		NodeID     int                 `json:"nodeId"`
		NodeType   int                 `json:"nodeType"`
		NodeName   string              `json:"nodeName"`
		LocalName  string              `json:"localName"`
		NodeValue  string              `json:"nodeValue"`
		Attributes []string            `json:"attributes"`
		ChildCount int                 `json:"childNodeCount"`
		Children   []jsonv1.RawMessage `json:"children"`
	}
	if err := json.Unmarshal(raw, &nodeMap); err != nil {
		return nil, err
	}

	node := &DOMNode{
		NodeID:     nodeMap.NodeID,
		NodeType:   nodeMap.NodeType,
		NodeName:   nodeMap.NodeName,
		LocalName:  nodeMap.LocalName,
		NodeValue:  nodeMap.NodeValue,
		Attributes: nodeMap.Attributes,
		ChildCount: nodeMap.ChildCount,
	}

	if node.Attributes == nil {
		node.Attributes = []string{}
	}

	for _, childRaw := range nodeMap.Children {
		child, err := parseDOMNode(childRaw)
		if err != nil {
			continue
		}
		node.Children = append(node.Children, *child)
	}

	return node, nil
}
