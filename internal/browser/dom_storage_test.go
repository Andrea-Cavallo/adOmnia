package browser

import (
	"reflect"
	"strings"
	"testing"
)

func TestDOMInspectorCommands(t *testing.T) {
	b, fake := connectFake(t)

	if _, err := b.QuerySelector("#app"); err == nil || !strings.Contains(err.Error(), "EnableDOM first") {
		t.Fatalf("query before enable err = %v", err)
	}
	fake.set("DOM.getDocument", map[string]any{"root": map[string]any{
		"nodeId": 1, "nodeType": 9, "nodeName": "#document", "childNodeCount": 1,
		"children": []any{
			map[string]any{"nodeId": 2, "nodeType": 1, "nodeName": "HTML", "localName": "html", "attributes": []any{"lang", "en"}},
			"not-a-node",
		},
	}})
	if err := b.EnableDOM(); err != nil {
		t.Fatal(err)
	}
	if len(fake.callsOf("DOM.enable")) != 1 {
		t.Fatal("DOM.enable not sent")
	}

	doc, err := b.GetDocument(2)
	if err != nil {
		t.Fatal(err)
	}
	if doc.NodeID != 1 || doc.ChildCount != 1 || len(doc.Children) != 1 || len(doc.Attributes) != 0 {
		t.Fatalf("document = %+v", doc)
	}
	if html := doc.Children[0]; html.LocalName != "html" || !reflect.DeepEqual(html.Attributes, []string{"lang", "en"}) {
		t.Fatalf("html child = %+v", html)
	}
	if got := fake.lastCall(t, "DOM.getDocument").Params["depth"]; got != float64(2) {
		t.Fatalf("depth = %v", got)
	}

	fake.set("DOM.getOuterHTML", map[string]any{"outerHTML": "<div id=app></div>"})
	if html, err := b.GetNodeHTML(5); err != nil || html != "<div id=app></div>" {
		t.Fatalf("outer html = %q, %v", html, err)
	}

	fake.set("DOM.querySelector", map[string]any{"nodeId": 7})
	fake.set("DOM.describeNode", map[string]any{"node": map[string]any{"nodeId": 0, "nodeName": "DIV", "localName": "div"}})
	node, err := b.QuerySelector("#app")
	if err != nil || node.NodeID != 7 || node.LocalName != "div" {
		t.Fatalf("query = %+v, %v", node, err)
	}
	if got := fake.lastCall(t, "DOM.querySelector").Params; got["nodeId"] != float64(1) || got["selector"] != "#app" {
		t.Fatalf("querySelector params = %v", got)
	}

	// describeNode failing still returns the node id.
	fake.fail("DOM.describeNode", "gone")
	if node, err := b.QuerySelector("#app"); err != nil || node.NodeID != 7 || node.LocalName != "" {
		t.Fatalf("query without describe = %+v, %v", node, err)
	}

	fake.set("DOM.querySelector", map[string]any{"nodeId": 0})
	if _, err := b.QuerySelector(".missing"); err == nil || !strings.Contains(err.Error(), "no node found") {
		t.Fatalf("missing selector err = %v", err)
	}

	fake.set("CSS.getComputedStyleForNode", map[string]any{"computedStyle": []any{
		map[string]any{"name": "color", "value": "red"},
		map[string]any{"name": "display", "value": "block"},
	}})
	styles, err := b.GetComputedStyle(7)
	if err != nil || !reflect.DeepEqual(styles, map[string]string{"color": "red", "display": "block"}) {
		t.Fatalf("styles = %v, %v", styles, err)
	}

	if err := b.HighlightNode(7); err != nil {
		t.Fatal(err)
	}
	if got := fake.lastCall(t, "DOM.highlightNode").Params["nodeId"]; got != float64(7) {
		t.Fatalf("highlight node = %v", got)
	}
	if err := b.HideHighlight(); err != nil {
		t.Fatal(err)
	}
}

func TestDOMInspectorErrors(t *testing.T) {
	b, fake := connectFake(t)
	for _, method := range []string{"DOM.enable", "DOM.getOuterHTML", "CSS.getComputedStyleForNode", "DOM.highlightNode", "DOM.hideHighlight"} {
		fake.fail(method, "boom")
	}
	if err := b.EnableDOM(); err == nil || !strings.Contains(err.Error(), "failed to enable DOM domain") {
		t.Fatalf("enable err = %v", err)
	}
	if _, err := b.GetNodeHTML(1); err == nil || !strings.Contains(err.Error(), "failed to get outer HTML") {
		t.Fatalf("outer html err = %v", err)
	}
	if _, err := b.GetComputedStyle(1); err == nil || !strings.Contains(err.Error(), "failed to get computed style") {
		t.Fatalf("style err = %v", err)
	}
	if err := b.HighlightNode(1); err == nil || !strings.Contains(err.Error(), "failed to highlight node") {
		t.Fatalf("highlight err = %v", err)
	}
	if err := b.HideHighlight(); err == nil || !strings.Contains(err.Error(), "failed to hide highlight") {
		t.Fatalf("hide err = %v", err)
	}

	// A document without a root cannot be parsed.
	fake.set("DOM.getDocument", map[string]any{})
	if _, err := b.GetDocument(1); err == nil || !strings.Contains(err.Error(), "failed to parse DOM tree") {
		t.Fatalf("empty document err = %v", err)
	}
	fake.fail("DOM.getDocument", "boom")
	if _, err := b.GetDocument(1); err == nil || !strings.Contains(err.Error(), "failed to get document") {
		t.Fatalf("document err = %v", err)
	}

	domRootNodeIDMu.Lock()
	domRootNodeID = 1
	domRootNodeIDMu.Unlock()
	fake.fail("DOM.querySelector", "bad selector")
	if _, err := b.QuerySelector("[["); err == nil || !strings.Contains(err.Error(), "failed to query selector") {
		t.Fatalf("query err = %v", err)
	}
}

func TestDOMBreakpoints(t *testing.T) {
	b, fake := connectFake(t)

	if err := b.SetDOMBreakpoint(0, "node-removed"); err == nil || !strings.Contains(err.Error(), "greater than zero") {
		t.Fatalf("zero node err = %v", err)
	}
	if err := b.SetDOMBreakpoint(3, "clicked"); err == nil || !strings.Contains(err.Error(), "invalid DOM breakpoint type") {
		t.Fatalf("bad type err = %v", err)
	}
	for _, kind := range []string{"subtree-modified", "attribute-modified", "node-removed"} {
		if err := b.SetDOMBreakpoint(3, kind); err != nil {
			t.Fatal(err)
		}
	}
	// Setting the same breakpoint twice does not duplicate it.
	if err := b.SetDOMBreakpoint(3, "node-removed"); err != nil {
		t.Fatal(err)
	}
	if got := b.GetDOMBreakpoints(); len(got) != 3 {
		t.Fatalf("breakpoints = %v", got)
	}
	if len(fake.callsOf("Debugger.enable")) == 0 {
		t.Fatal("DOM breakpoints must keep the Debugger enabled")
	}

	if err := b.RemoveDOMBreakpoint(-1, "node-removed"); err == nil {
		t.Fatal("negative node must be rejected")
	}
	if err := b.RemoveDOMBreakpoint(3, "nope"); err == nil {
		t.Fatal("invalid type must be rejected")
	}
	if err := b.RemoveDOMBreakpoint(3, "attribute-modified"); err != nil {
		t.Fatal(err)
	}
	want := []DOMBreakpointInfo{{NodeID: 3, Type: "subtree-modified"}, {NodeID: 3, Type: "node-removed"}}
	if got := b.GetDOMBreakpoints(); !reflect.DeepEqual(got, want) {
		t.Fatalf("after remove = %v", got)
	}

	fake.fail("DOMDebugger.removeDOMBreakpoint", "boom")
	if err := b.RemoveDOMBreakpoint(3, "node-removed"); err == nil || !strings.Contains(err.Error(), "failed to remove DOM breakpoint") {
		t.Fatalf("remove err = %v", err)
	}
	fake.fail("DOMDebugger.setDOMBreakpoint", "boom")
	if err := b.SetDOMBreakpoint(4, "node-removed"); err == nil || !strings.Contains(err.Error(), "failed to set DOM breakpoint") {
		t.Fatalf("set err = %v", err)
	}
	fake.fail("Debugger.enable", "boom")
	if err := b.SetDOMBreakpoint(4, "node-removed"); err == nil || !strings.Contains(err.Error(), "failed to enable Debugger domain") {
		t.Fatalf("debugger err = %v", err)
	}
}

func TestStorageViewer(t *testing.T) {
	b, fake := connectFake(t)

	fake.set("Network.getCookies", map[string]any{"cookies": []any{
		map[string]any{"name": "sid", "value": "abc", "domain": "app.test", "path": "/", "httpOnly": true, "secure": true, "sameSite": "Lax", "size": 6, "expires": 12.5},
	}})
	cookies, err := b.GetCookies()
	want := []CookieEntry{{Name: "sid", Value: "abc", Domain: "app.test", Path: "/", Expires: 12.5, Size: 6, HttpOnly: true, Secure: true, SameSite: "Lax"}}
	if err != nil || !reflect.DeepEqual(cookies, want) {
		t.Fatalf("cookies = %+v, %v", cookies, err)
	}
	if err := b.DeleteCookie("sid", "app.test"); err != nil {
		t.Fatal(err)
	}
	if got := fake.lastCall(t, "Network.deleteCookies").Params; got["name"] != "sid" || got["domain"] != "app.test" {
		t.Fatalf("delete params = %v", got)
	}

	fake.set("Runtime.evaluate", map[string]any{"result": map[string]any{"value": `[["theme","dark"],["broken"],["lang","it"]]`}})
	local, err := b.GetLocalStorage()
	if err != nil || !reflect.DeepEqual(local, []StorageItem{{Key: "theme", Value: "dark"}, {Key: "lang", Value: "it"}}) {
		t.Fatalf("local = %v, %v", local, err)
	}
	if expr := fake.lastCall(t, "Runtime.evaluate").Params["expression"]; !strings.Contains(expr.(string), "localStorage") {
		t.Fatalf("expression = %v", expr)
	}
	fake.set("Runtime.evaluate", map[string]any{"result": map[string]any{}})
	if session, err := b.GetSessionStorage(); err != nil || len(session) != 0 {
		t.Fatalf("empty session = %v, %v", session, err)
	}
	fake.set("Runtime.evaluate", map[string]any{"exceptionDetails": map[string]any{"text": "SecurityError"}})
	if _, err := b.GetSessionStorage(); err == nil || !strings.Contains(err.Error(), "sessionStorage query failed: SecurityError") {
		t.Fatalf("exception err = %v", err)
	}
	if _, err := b.GetIndexedDBDatabases(); err == nil || !strings.Contains(err.Error(), "IndexedDB query failed") {
		t.Fatalf("indexeddb exception err = %v", err)
	}
	fake.set("Runtime.evaluate", map[string]any{"result": map[string]any{"value": 42}})
	if _, err := b.GetLocalStorage(); err == nil || !strings.Contains(err.Error(), "failed to unwrap localStorage") {
		t.Fatalf("unwrap err = %v", err)
	}
	if _, err := b.GetIndexedDBDatabases(); err == nil || !strings.Contains(err.Error(), "failed to parse IndexedDB database names") {
		t.Fatalf("indexeddb parse err = %v", err)
	}
	fake.set("Runtime.evaluate", map[string]any{"result": map[string]any{"value": "not json"}})
	if _, err := b.GetLocalStorage(); err == nil || !strings.Contains(err.Error(), "failed to parse localStorage entries") {
		t.Fatalf("entries err = %v", err)
	}
	fake.set("Runtime.evaluate", map[string]any{"result": map[string]any{"value": []any{"orders", "cache"}}})
	if names, err := b.GetIndexedDBDatabases(); err != nil || !reflect.DeepEqual(names, []string{"orders", "cache"}) {
		t.Fatalf("indexeddb = %v, %v", names, err)
	}

	for _, method := range []string{"Network.getCookies", "Network.deleteCookies", "Runtime.evaluate"} {
		fake.fail(method, "boom")
	}
	if _, err := b.GetCookies(); err == nil {
		t.Fatal("cookie failure expected")
	}
	if err := b.DeleteCookie("x", "y"); err == nil {
		t.Fatal("delete failure expected")
	}
	if _, err := b.GetLocalStorage(); err == nil || !strings.Contains(err.Error(), "failed to get localStorage") {
		t.Fatalf("storage err = %v", err)
	}
	if _, err := b.GetIndexedDBDatabases(); err == nil || !strings.Contains(err.Error(), "failed to get IndexedDB databases") {
		t.Fatalf("indexeddb err = %v", err)
	}
}

func TestNetworkThrottling(t *testing.T) {
	b, fake := connectFake(t)

	if err := b.SetThrottling(400, 200, 2000); err != nil {
		t.Fatal(err)
	}
	got := fake.lastCall(t, "Network.emulateNetworkConditions").Params
	if got["offline"] != false || got["downloadThroughput"] != float64(400*1024/8) || got["uploadThroughput"] != float64(200*1024/8) || got["latency"] != float64(2000) {
		t.Fatalf("throttle params = %v", got)
	}
	if err := b.SetThrottling(0.001, 0.001, 0); err != nil {
		t.Fatal(err)
	}
	if got := fake.lastCall(t, "Network.emulateNetworkConditions").Params; got["offline"] != true {
		t.Fatalf("offline params = %v", got)
	}
	if err := b.ClearThrottling(); err != nil {
		t.Fatal(err)
	}
	if got := fake.lastCall(t, "Network.emulateNetworkConditions").Params; got["downloadThroughput"] != float64(-1) {
		t.Fatalf("clear params = %v", got)
	}

	profiles := b.GetThrottleProfiles()
	if len(profiles) != len(ThrottleProfiles) || profiles[1].Name != "Slow 3G" {
		t.Fatalf("profiles = %v", profiles)
	}
	profiles[0].Name = "mutated"
	if ThrottleProfiles[0].Name == "mutated" {
		t.Fatal("profiles must be a copy")
	}

	fake.fail("Network.emulateNetworkConditions", "boom")
	if err := b.SetThrottling(1, 1, 1); err == nil {
		t.Fatal("set failure expected")
	}
	if err := b.ClearThrottling(); err == nil {
		t.Fatal("clear failure expected")
	}
}

func TestPageCommands(t *testing.T) {
	b, fake := connectFake(t)

	fake.set("Target.getTargetInfo", map[string]any{"targetInfo": map[string]any{"targetId": "page-1"}})
	info, err := b.GetTargetInfo()
	if err != nil || info["targetInfo"] == nil {
		t.Fatalf("info = %v, %v", info, err)
	}
	// Without Target.getTargetInfo the frame tree is the fallback.
	fake.fail("Target.getTargetInfo", "not allowed")
	fake.set("Page.getFrameTree", map[string]any{"frameTree": map[string]any{}})
	if info, err := b.GetTargetInfo(); err != nil || info["frameTree"] == nil {
		t.Fatalf("fallback info = %v, %v", info, err)
	}
	fake.fail("Page.getFrameTree", "no page")
	if _, err := b.GetTargetInfo(); err == nil || !strings.Contains(err.Error(), "failed to get target info") {
		t.Fatalf("info err = %v", err)
	}

	fake.set("Runtime.evaluate", map[string]any{"result": map[string]any{"value": "<html></html>"}})
	if src, err := b.GetPageSource(); err != nil || src != "<html></html>" {
		t.Fatalf("source = %q, %v", src, err)
	}

	if err := b.EmulateDevice(390, 844, true, 0); err != nil {
		t.Fatal(err)
	}
	if got := fake.lastCall(t, "Emulation.setDeviceMetricsOverride").Params; got["deviceScaleFactor"] != float64(1) || got["mobile"] != true || got["width"] != float64(390) {
		t.Fatalf("emulation params = %v", got)
	}
	if err := b.ClearDeviceEmulation(); err != nil {
		t.Fatal(err)
	}

	fake.set("Performance.getMetrics", map[string]any{"metrics": []any{
		map[string]any{"name": "Nodes", "value": 120},
		map[string]any{"name": "JSHeapUsedSize", "value": 2048.5},
	}})
	metrics, err := b.GetPerformanceMetrics()
	if err != nil || !reflect.DeepEqual(metrics, map[string]float64{"Nodes": 120, "JSHeapUsedSize": 2048.5}) {
		t.Fatalf("metrics = %v, %v", metrics, err)
	}

	jpeg, err := b.TakeScreenshot("jpeg", 0)
	if err != nil || jpeg == "" {
		t.Fatalf("screenshot = %q, %v", jpeg, err)
	}
	if got := fake.lastCall(t, "Page.captureScreenshot").Params; got["format"] != "jpeg" || got["quality"] != float64(80) {
		t.Fatalf("screenshot params = %v", got)
	}
	if err := b.NavigateTarget("https://app.test/next"); err != nil {
		t.Fatal(err)
	}

	for _, method := range []string{"Runtime.evaluate", "Emulation.setDeviceMetricsOverride", "Emulation.clearDeviceMetricsOverride", "Performance.getMetrics", "Page.captureScreenshot", "Page.navigate"} {
		fake.fail(method, "boom")
	}
	if _, err := b.GetPageSource(); err == nil {
		t.Fatal("source failure expected")
	}
	if err := b.EmulateDevice(1, 1, false, 2); err == nil {
		t.Fatal("emulation failure expected")
	}
	if err := b.ClearDeviceEmulation(); err == nil {
		t.Fatal("clear emulation failure expected")
	}
	if _, err := b.GetPerformanceMetrics(); err == nil {
		t.Fatal("metrics failure expected")
	}
	if _, err := b.TakeScreenshot("", 0); err == nil {
		t.Fatal("screenshot failure expected")
	}
	if err := b.NavigateTarget("https://app.test/"); err == nil {
		t.Fatal("navigate failure expected")
	}
}

// Every CDP-backed method refuses to run without a connection.
func TestCommandsRequireConnection(t *testing.T) {
	b := NewBrowserDebug()
	calls := map[string]func() error{
		"EnableDOM":           b.EnableDOM,
		"GetDocument":         func() error { _, err := b.GetDocument(1); return err },
		"GetNodeHTML":         func() error { _, err := b.GetNodeHTML(1); return err },
		"QuerySelector":       func() error { _, err := b.QuerySelector("a"); return err },
		"GetComputedStyle":    func() error { _, err := b.GetComputedStyle(1); return err },
		"HighlightNode":       func() error { return b.HighlightNode(1) },
		"HideHighlight":       b.HideHighlight,
		"SetDOMBreakpoint":    func() error { return b.SetDOMBreakpoint(1, "node-removed") },
		"RemoveDOMBreakpoint": func() error { return b.RemoveDOMBreakpoint(1, "node-removed") },
		"GetCookies":          func() error { _, err := b.GetCookies(); return err },
		"DeleteCookie":        func() error { return b.DeleteCookie("a", "b") },
		"GetLocalStorage":     func() error { _, err := b.GetLocalStorage(); return err },
		"GetIndexedDB":        func() error { _, err := b.GetIndexedDBDatabases(); return err },
		"SetThrottling":       func() error { return b.SetThrottling(1, 1, 1) },
		"ClearThrottling":     b.ClearThrottling,
		"NavigateTarget":      func() error { return b.NavigateTarget("https://x.test") },
		"GetTargetInfo":       func() error { _, err := b.GetTargetInfo(); return err },
		"TakeScreenshot":      func() error { _, err := b.TakeScreenshot("png", 1); return err },
		"GetPageSource":       func() error { _, err := b.GetPageSource(); return err },
		"EmulateDevice":       func() error { return b.EmulateDevice(1, 1, false, 1) },
		"ClearEmulation":      b.ClearDeviceEmulation,
		"GetPerformance":      func() error { _, err := b.GetPerformanceMetrics(); return err },
	}
	for name, call := range calls {
		if err := call(); err == nil || !strings.Contains(err.Error(), "not connected") {
			t.Errorf("%s err = %v", name, err)
		}
	}
}

func TestIntFromMapAcceptsJSONShapes(t *testing.T) {
	m := map[string]any{"f": 3.9, "i": 4, "s": "5"}
	for key, want := range map[string]int{"f": 3, "i": 4, "s": 0, "missing": 0} {
		if got := intFromMap(m, key); got != want {
			t.Errorf("intFromMap(%q) = %d, want %d", key, got, want)
		}
	}
}
