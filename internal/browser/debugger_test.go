package browser

import (
	"encoding/base64"
	"reflect"
	"strings"
	"testing"
)

func TestEvalJSResultShapes(t *testing.T) {
	b, fake := connectFake(t)
	cases := []struct {
		name     string
		result   any
		wantType string
		wantText string
	}{
		{"value", map[string]any{"result": map[string]any{"type": "number", "value": 42}}, "result", "42"},
		{"description", map[string]any{"result": map[string]any{"type": "object", "description": "Window"}}, "result", "Window"},
		{"type only", map[string]any{"result": map[string]any{"type": "undefined"}}, "result", "undefined"},
		{"exception description", map[string]any{"result": map[string]any{}, "exceptionDetails": map[string]any{"text": "Uncaught", "exception": map[string]any{"description": "ReferenceError: x is not defined"}}}, "error", "ReferenceError: x is not defined"},
		{"exception text", map[string]any{"result": map[string]any{}, "exceptionDetails": map[string]any{"text": "SyntaxError"}}, "error", "SyntaxError"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake.set("Runtime.evaluate", tc.result)
			entry, err := b.EvalJS("1 + 1")
			if err != nil {
				t.Fatal(err)
			}
			if entry.Type != tc.wantType || entry.Text != tc.wantText || !strings.HasPrefix(entry.ID, "eval-") || entry.Timestamp == 0 {
				t.Fatalf("entry = %+v", entry)
			}
		})
	}
	if call := fake.lastCall(t, "Runtime.evaluate"); call.Params["expression"] != "1 + 1" || call.Params["returnByValue"] != true {
		t.Fatalf("params = %v", call.Params)
	}
	fake.set("Runtime.evaluate", []int{1})
	if _, err := b.EvalJS("x"); err == nil || !strings.Contains(err.Error(), "failed to parse eval result") {
		t.Fatalf("parse err = %v", err)
	}
	fake.fail("Runtime.evaluate", "context destroyed")
	if _, err := b.EvalJS("x"); err == nil || !strings.Contains(err.Error(), "context destroyed") {
		t.Fatalf("CDP err = %v", err)
	}
}

func TestConsoleCollectsAndCapsMessages(t *testing.T) {
	b, fake := connectFake(t)
	if err := b.EnableConsole(); err != nil {
		t.Fatal(err)
	}
	if len(fake.callsOf("Runtime.enable")) != 1 {
		t.Fatal("Runtime.enable not sent")
	}
	b.HandleConsoleEvent(map[string]any{
		"type":      "log",
		"timestamp": 1234.0,
		"args": []any{
			map[string]any{"value": "count"},
			map[string]any{"value": 3.0},
			map[string]any{"description": "Array(2)"},
			map[string]any{"preview": map[string]any{"description": "Object"}},
			map[string]any{"preview": map[string]any{}},
			"not a map",
		},
	})
	logs := b.GetConsoleLogs()
	if len(logs) != 1 || logs[0].Type != "log" || logs[0].Text != "count 3 Array(2) Object" || logs[0].Timestamp != 1234 {
		t.Fatalf("logs = %+v", logs)
	}
	for range maxConsoleLogs + 5 {
		b.HandleConsoleEvent(map[string]any{"type": "info", "args": []any{map[string]any{"value": "x"}}})
	}
	if logs := b.GetConsoleLogs(); len(logs) != maxConsoleLogs || logs[0].Type != "info" {
		t.Fatalf("cap: len=%d first=%+v", len(logs), logs[0])
	}
	b.ClearConsoleLogs()
	if len(b.GetConsoleLogs()) != 0 {
		t.Fatal("ClearConsoleLogs must empty the log")
	}
	fake.fail("Runtime.enable", "nope")
	if err := b.EnableConsole(); err == nil || !strings.Contains(err.Error(), "failed to enable Runtime domain") {
		t.Fatalf("err = %v", err)
	}
}

func TestBreakpointsByURLAndScript(t *testing.T) {
	b, fake := connectFake(t)
	if err := b.EnableDebugger(); err != nil {
		t.Fatal(err)
	}
	b.HandleDebuggerEvent("Debugger.scriptParsed", map[string]any{"scriptId": "7", "url": "https://app.test/main.js", "startLine": 0.0, "endLine": 40.0, "executionContextId": 1.0, "hash": "abc"})

	fake.set("Debugger.setBreakpointByUrl", map[string]any{"breakpointId": "bp-url", "locations": []any{map[string]any{"scriptId": "7", "lineNumber": 12, "columnNumber": 4}}})
	id, err := b.SetBreakpoint("https://app.test/main.js", 10, "x > 1")
	if err != nil || id != "bp-url" {
		t.Fatalf("SetBreakpoint = %q, %v", id, err)
	}
	if params := fake.lastCall(t, "Debugger.setBreakpointByUrl").Params; params["condition"] != "x > 1" || params["lineNumber"] != 10.0 {
		t.Fatalf("params = %v", params)
	}
	fake.set("Debugger.setBreakpointByUrl", map[string]any{"breakpointId": "bp-pending"})
	if _, err := b.SetBreakpoint("https://app.test/later.js", 3, ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := fake.lastCall(t, "Debugger.setBreakpointByUrl").Params["condition"]; ok {
		t.Fatal("an empty condition must not be sent")
	}

	fake.set("Debugger.setBreakpoint", map[string]any{"breakpointId": "bp-script", "actualLocation": map[string]any{"scriptId": "7", "lineNumber": 21, "columnNumber": 2}})
	if id, err := b.SetBreakpointByScriptID("7", 20, -5, "ready"); err != nil || id != "bp-script" {
		t.Fatalf("SetBreakpointByScriptID = %q, %v", id, err)
	}
	location := fake.lastCall(t, "Debugger.setBreakpoint").Params["location"].(map[string]any)
	if location["columnNumber"] != 0.0 || location["scriptId"] != "7" {
		t.Fatalf("location = %v", location)
	}
	fake.set("Debugger.setBreakpoint", map[string]any{"breakpointId": "bp-unknown"})
	if _, err := b.SetBreakpointByScriptID("99", 1, 1, ""); err != nil {
		t.Fatal(err)
	}

	want := []BreakpointInfo{
		{ID: "bp-url", ScriptURL: "https://app.test/main.js", ScriptID: "7", LineNumber: 12, ColumnNumber: 4, Condition: "x > 1"},
		{ID: "bp-pending", ScriptURL: "https://app.test/later.js", LineNumber: 3},
		{ID: "bp-script", ScriptURL: "https://app.test/main.js", ScriptID: "7", LineNumber: 21, ColumnNumber: 2, Condition: "ready"},
		{ID: "bp-unknown", ScriptID: "99", LineNumber: 1, ColumnNumber: 1},
	}
	if got := b.GetBreakpoints(); !reflect.DeepEqual(got, want) {
		t.Fatalf("breakpoints =\n%+v\nwant\n%+v", got, want)
	}

	if err := b.RemoveBreakpoint("bp-pending"); err != nil {
		t.Fatal(err)
	}
	if err := b.RemoveBreakpoint("not-there"); err != nil {
		t.Fatal(err)
	}
	if got := b.GetBreakpoints(); len(got) != 3 || got[1].ID != "bp-script" {
		t.Fatalf("after remove = %+v", got)
	}

	if err := b.DisableDebugger(); err != nil {
		t.Fatal(err)
	}
	if len(b.GetBreakpoints()) != 0 || b.GetPausedState().Paused {
		t.Fatal("DisableDebugger must clear breakpoints and the paused state")
	}
}

func TestBreakpointErrors(t *testing.T) {
	b, fake := connectFake(t)
	if _, err := b.SetBreakpointByScriptID("  ", 1, 0, ""); err == nil || !strings.Contains(err.Error(), "script id is required") {
		t.Fatalf("empty id err = %v", err)
	}
	if _, err := b.SetBreakpointByScriptID("1", -1, 0, ""); err == nil || !strings.Contains(err.Error(), "line must be") {
		t.Fatalf("negative line err = %v", err)
	}
	fake.set("Debugger.setBreakpointByUrl", map[string]any{"breakpointId": 1})
	fake.set("Debugger.setBreakpoint", map[string]any{"breakpointId": 1})
	if _, err := b.SetBreakpoint("u", 1, ""); err == nil || !strings.Contains(err.Error(), "failed to parse breakpoint response") {
		t.Fatalf("parse err = %v", err)
	}
	if _, err := b.SetBreakpointByScriptID("1", 1, 0, ""); err == nil || !strings.Contains(err.Error(), "failed to parse breakpoint response") {
		t.Fatalf("parse err = %v", err)
	}
	for _, method := range []string{"Debugger.setBreakpointByUrl", "Debugger.setBreakpoint", "Debugger.removeBreakpoint", "Debugger.enable", "Debugger.disable"} {
		fake.fail(method, "no debugger")
	}
	if _, err := b.SetBreakpoint("u", 1, ""); err == nil || !strings.Contains(err.Error(), "failed to set breakpoint") {
		t.Fatalf("err = %v", err)
	}
	if _, err := b.SetBreakpointByScriptID("1", 1, 0, ""); err == nil || !strings.Contains(err.Error(), "failed to set script breakpoint") {
		t.Fatalf("err = %v", err)
	}
	if err := b.RemoveBreakpoint("x"); err == nil || !strings.Contains(err.Error(), "failed to remove breakpoint") {
		t.Fatalf("err = %v", err)
	}
	if err := b.EnableDebugger(); err == nil || !strings.Contains(err.Error(), "failed to enable Debugger domain") {
		t.Fatalf("err = %v", err)
	}
	if err := b.DisableDebugger(); err == nil || !strings.Contains(err.Error(), "failed to disable Debugger domain") {
		t.Fatalf("err = %v", err)
	}
}

func TestSteppingCommands(t *testing.T) {
	b, fake := connectFake(t)
	steps := []struct {
		method string
		call   func() error
	}{
		{"Debugger.resume", b.Resume},
		{"Debugger.stepOver", b.StepOver},
		{"Debugger.stepInto", b.StepInto},
		{"Debugger.stepOut", b.StepOut},
	}
	for _, step := range steps {
		if err := step.call(); err != nil {
			t.Fatalf("%s: %v", step.method, err)
		}
		if len(fake.callsOf(step.method)) != 1 {
			t.Fatalf("%s not sent", step.method)
		}
		fake.fail(step.method, "not paused")
		if err := step.call(); err == nil || !strings.Contains(err.Error(), "not paused") {
			t.Fatalf("%s err = %v", step.method, err)
		}
	}
}

func TestDebuggerEventsTrackPauseState(t *testing.T) {
	resetDebuggerGlobals()
	b := NewBrowserDebug()
	b.HandleDebuggerEvent("Debugger.scriptParsed", map[string]any{"url": "ignored: no id"})
	b.HandleDebuggerEvent("Debugger.scriptParsed", map[string]any{"scriptId": "3", "url": "https://app.test/a.js"})
	b.HandleDebuggerEvent("Debugger.paused", map[string]any{
		"reason": "breakpoint",
		"callFrames": []any{
			map[string]any{"callFrameId": "cf-0", "functionName": "load", "location": map[string]any{"scriptId": "3", "lineNumber": 8.0, "columnNumber": 2.0}},
			"garbage",
			map[string]any{"callFrameId": "cf-1", "functionName": "", "url": "https://app.test/b.js", "location": map[string]any{"scriptId": "4", "lineNumber": 1.0}},
		},
	})
	state := b.GetPausedState()
	wantFrames := []CallFrame{
		{ID: "cf-0", FunctionName: "load", URL: "https://app.test/a.js", ScriptID: "3", LineNumber: 8, ColumnNumber: 2},
		{ID: "cf-1", URL: "https://app.test/b.js", ScriptID: "4", LineNumber: 1},
	}
	if !state.Paused || state.Reason != "breakpoint" || state.ScriptURL != "https://app.test/a.js" || state.ScriptID != "3" || state.LineNumber != 8 || !reflect.DeepEqual(state.CallFrames, wantFrames) {
		t.Fatalf("state = %+v", state)
	}
	b.HandleDebuggerEvent("Debugger.paused", map[string]any{"reason": "other"})
	if s := b.GetPausedState(); !s.Paused || s.ScriptURL != "" || len(s.CallFrames) != 0 {
		t.Fatalf("frameless pause = %+v", s)
	}
	b.HandleDebuggerEvent("Debugger.resumed", nil)
	if b.GetPausedState().Paused {
		t.Fatal("resumed must clear the pause")
	}
	b.HandleDebuggerEvent("Debugger.unknown", nil)

	// A nil script table is created on first use.
	debugScriptsMu.Lock()
	debugScripts = nil
	debugScriptsMu.Unlock()
	b.HandleDebuggerEvent("Debugger.scriptParsed", map[string]any{"scriptId": "5"})
	if len(b.GetScripts()) != 1 {
		t.Fatal("script not recorded into a fresh table")
	}
}

func TestGetScriptsSortsByURLThenID(t *testing.T) {
	resetDebuggerGlobals()
	b := NewBrowserDebug()
	for _, script := range []map[string]any{
		{"scriptId": "20", "url": "https://b.test/x.js"},
		{"scriptId": "11", "url": ""},
		{"scriptId": "10", "url": ""},
		{"scriptId": "31", "url": "https://a.test/x.js"},
		{"scriptId": "30", "url": "https://a.test/x.js"},
	} {
		b.HandleDebuggerEvent("Debugger.scriptParsed", script)
	}
	var ids []string
	for _, script := range b.GetScripts() {
		ids = append(ids, script.ScriptID)
	}
	if want := []string{"30", "31", "20", "10", "11"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("order = %v, want %v", ids, want)
	}
}

func TestGetScriptSource(t *testing.T) {
	b, fake := connectFake(t)
	fake.set("Debugger.getScriptSource", map[string]any{"scriptSource": "console.log(1)"})
	if src, err := b.GetScriptSource("7"); err != nil || src != "console.log(1)" {
		t.Fatalf("source = %q, %v", src, err)
	}
	fake.set("Debugger.getScriptSource", map[string]any{"bytecode": "AAEC"})
	if src, _ := b.GetScriptSource("7"); src != "[compiled bytecode source is not available]" {
		t.Fatalf("bytecode source = %q", src)
	}
	if _, err := b.GetScriptSource(" "); err == nil || !strings.Contains(err.Error(), "script id is required") {
		t.Fatalf("empty id err = %v", err)
	}
	fake.set("Debugger.getScriptSource", map[string]any{"scriptSource": 1})
	if _, err := b.GetScriptSource("7"); err == nil || !strings.Contains(err.Error(), "failed to parse script source") {
		t.Fatalf("parse err = %v", err)
	}
	fake.fail("Debugger.getScriptSource", "gone")
	if _, err := b.GetScriptSource("7"); err == nil || !strings.Contains(err.Error(), "failed to get script source") {
		t.Fatalf("err = %v", err)
	}
}

func resourceTree() map[string]any {
	return map[string]any{"frameTree": map[string]any{
		"frame": map[string]any{"id": "F1", "url": "https://app.test/", "mimeType": "text/html"},
		"resources": []any{
			map[string]any{"url": "https://app.test/main.js", "type": "Script", "mimeType": "application/javascript"},
			map[string]any{"url": "https://app.test/vendor.js", "type": "", "mimeType": ""},
			map[string]any{"url": "https://app.test/style.css", "type": "Stylesheet", "mimeType": "text/css"},
			map[string]any{"url": "https://app.test/logo.png", "type": "Image", "mimeType": "image/png"},
			map[string]any{"url": "https://app.test/manifest.json", "type": "Manifest", "mimeType": "application/json"},
			map[string]any{"url": "", "type": "Script"},
		},
		"childFrames": []any{map[string]any{
			"frame":     map[string]any{"id": "F2", "url": "https://ads.test/"},
			"resources": []any{map[string]any{"url": "https://ads.test/data", "type": "XHR", "mimeType": "application/json"}},
		}},
	}}
}

func TestGetSourceFilesMergesScriptsWithResources(t *testing.T) {
	b, fake := connectFake(t)
	b.HandleDebuggerEvent("Debugger.scriptParsed", map[string]any{"scriptId": "1", "url": "https://app.test/main.js", "endLine": 99.0})
	b.HandleDebuggerEvent("Debugger.scriptParsed", map[string]any{"scriptId": "2", "url": ""})
	b.HandleDebuggerEvent("Debugger.scriptParsed", map[string]any{"scriptId": "3", "url": "https://app.test/vendor.js"})
	fake.set("Page.getResourceTree", resourceTree())

	files, err := b.GetSourceFiles()
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	byID := map[string]SourceFileInfo{}
	for _, file := range files {
		key := file.URL
		if key == "" {
			key = file.ID
		}
		order = append(order, key)
		byID[file.ID] = file
	}
	want := []string{
		"https://ads.test/", "https://app.test/", // documents
		"https://app.test/main.js", "https://app.test/vendor.js", "script:2", // scripts
		"https://app.test/style.css",     // stylesheets
		"https://ads.test/data",          // xhr
		"https://app.test/manifest.json", // other
		"https://app.test/logo.png",      // images
	}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("order =\n%v\nwant\n%v", order, want)
	}
	main := byID["script:1"]
	if main.Type != "Script" || main.MimeType != "application/javascript" || main.FrameID != "F1" || !main.FromDebugger || !main.CanSetBreakpoint || main.EndLine != 99 {
		t.Fatalf("main.js = %+v", main)
	}
	vendor := byID["script:3"]
	if vendor.Type != "Script" || vendor.MimeType != "text/javascript" || vendor.FrameID != "F1" {
		t.Fatalf("vendor.js = %+v", vendor)
	}
	css := byID[makeResourceSourceID("F1", "https://app.test/style.css")]
	if css.CanSetBreakpoint || css.FromDebugger || css.Type != "Stylesheet" {
		t.Fatalf("style.css = %+v", css)
	}
	if !byID[makeResourceSourceID("F2", "https://ads.test/data")].CanSetBreakpoint == true {
		// JSON is not JavaScript: no breakpoints.
	} else {
		t.Fatal("XHR JSON must not accept breakpoints")
	}

	// Without a resource tree the debugger scripts are still listed.
	fake.fail("Page.getResourceTree", "no page")
	files, err = b.GetSourceFiles()
	if err != nil || len(files) != 3 {
		t.Fatalf("scripts only = %+v, %v", files, err)
	}
	fake.fail("Network.setCacheDisabled", "nope")
	if _, err := b.GetSourceFiles(); err == nil || !strings.Contains(err.Error(), "failed to disable browser cache") {
		t.Fatalf("cache err = %v", err)
	}
}

func TestGetSourceFileContent(t *testing.T) {
	b, fake := connectFake(t)
	fake.set("Debugger.getScriptSource", map[string]any{"scriptSource": "let a = 1"})
	if src, err := b.GetSourceFileContent("script:4"); err != nil || src != "let a = 1" {
		t.Fatalf("script source = %q, %v", src, err)
	}
	if fake.lastCall(t, "Debugger.getScriptSource").Params["scriptId"] != "4" {
		t.Fatal("script id not forwarded")
	}

	resourceID := makeResourceSourceID("F1", "https://app.test/style.css")
	fake.set("Page.getResourceContent", map[string]any{"content": "body{}", "base64Encoded": false})
	if src, err := b.GetSourceFileContent(resourceID); err != nil || src != "body{}" {
		t.Fatalf("resource = %q, %v", src, err)
	}
	if params := fake.lastCall(t, "Page.getResourceContent").Params; params["frameId"] != "F1" || params["url"] != "https://app.test/style.css" {
		t.Fatalf("params = %v", params)
	}
	fake.set("Page.getResourceContent", map[string]any{"content": "AAAA", "base64Encoded": true})
	if src, _ := b.GetSourceFileContent(resourceID); src != "[binary resource content is not displayed in the source viewer]" {
		t.Fatalf("binary = %q", src)
	}
	fake.set("Page.getResourceContent", map[string]any{"content": 1})
	if _, err := b.GetSourceFileContent(resourceID); err == nil || !strings.Contains(err.Error(), "failed to parse resource content") {
		t.Fatalf("parse err = %v", err)
	}

	errorCases := []struct{ id, want string }{
		{"file:x", "unknown source id"},
		{"resource:***", "invalid resource id"},
		{"resource:" + base64.RawURLEncoding.EncodeToString([]byte("no-newline")), "invalid resource id payload"},
		{"resource:" + base64.RawURLEncoding.EncodeToString([]byte("\nhttps://x")), "invalid resource id payload"},
	}
	for _, tc := range errorCases {
		if _, err := b.GetSourceFileContent(tc.id); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", tc.id, err, tc.want)
		}
	}
	fake.fail("Page.getResourceContent", "evicted")
	if _, err := b.GetSourceFileContent(resourceID); err == nil || !strings.Contains(err.Error(), "failed to get resource content") {
		t.Fatalf("err = %v", err)
	}
	fake.fail("Network.enable", "nope")
	if _, err := b.GetSourceFileContent(resourceID); err == nil || !strings.Contains(err.Error(), "failed to enable Network domain") {
		t.Fatalf("cache err = %v", err)
	}
}

func TestReloadPageNoCacheClearsSourcesAndPause(t *testing.T) {
	b, fake := connectFake(t)
	b.HandleDebuggerEvent("Debugger.scriptParsed", map[string]any{"scriptId": "1"})
	b.HandleDebuggerEvent("Debugger.paused", map[string]any{"reason": "debugCommand"})
	if err := b.ReloadPageNoCache(); err != nil {
		t.Fatal(err)
	}
	if len(b.GetScripts()) != 0 || b.GetPausedState().Paused {
		t.Fatal("reload must forget scripts and the pause")
	}
	if fake.lastCall(t, "Page.reload").Params["ignoreCache"] != true {
		t.Fatal("reload must bypass the cache")
	}
	fake.fail("Page.reload", "busy")
	if err := b.ReloadPageNoCache(); err == nil || !strings.Contains(err.Error(), "failed to reload page without cache") {
		t.Fatalf("reload err = %v", err)
	}
	fake.fail("Page.enable", "busy")
	if err := b.ReloadPageNoCache(); err == nil || !strings.Contains(err.Error(), "failed to enable Page domain") {
		t.Fatalf("page err = %v", err)
	}
	fake.fail("Network.setCacheDisabled", "busy")
	if err := b.ReloadPageNoCache(); err == nil || !strings.Contains(err.Error(), "failed to disable browser cache") {
		t.Fatalf("cache err = %v", err)
	}
}

func TestSourceHelpers(t *testing.T) {
	ranks := map[string]int{"Document": 0, "script": 1, "Stylesheet": 2, "XHR": 3, "fetch": 3, "Image": 5, "font": 5, "Media": 5, "Other": 4, "": 4}
	for sourceType, want := range ranks {
		if got := sourceTypeRank(sourceType); got != want {
			t.Errorf("sourceTypeRank(%q) = %d, want %d", sourceType, got, want)
		}
	}
	files, urls := map[string]SourceFileInfo{}, map[string]string{}
	addPageResource(files, urls, SourceFileInfo{URL: "https://x"}) // no frame: ignored
	addPageResource(files, urls, SourceFileInfo{FrameID: "F"})     // no url: ignored
	addPageResource(files, urls, SourceFileInfo{FrameID: "F", URL: "https://x/a.mjs", MimeType: "text/javascript"})
	if len(files) != 1 || !files[urls["https://x/a.mjs"]].CanSetBreakpoint {
		t.Fatalf("files = %+v", files)
	}
	if truncate("abcdef", 3) != "abc..." || truncate("abc", 3) != "abc" {
		t.Fatal("truncate mismatch")
	}
}
