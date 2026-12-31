package adomniacli

import (
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/eclipsepde"
)

func TestTailBufferKeepsTheLastBytes(t *testing.T) {
	buf := newTailBuffer(8)
	if _, err := buf.Write([]byte("abcdefghij")); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != "cdefghij" {
		t.Fatalf("tail = %q", got)
	}
	if logTail(buf, 1) != "cdefghij" {
		t.Fatalf("logTail single line = %q", logTail(buf, 1))
	}
	empty := newTailBuffer(4)
	if logTail(empty, 3) != "" {
		t.Fatal("empty logTail")
	}
}

func TestLogTailKeepsTheLastLines(t *testing.T) {
	buf := newTailBuffer(1024)
	_, _ = buf.Write([]byte("one\ntwo\nthree\nfour"))
	if got := logTail(buf, 2); got != "three\nfour" {
		t.Fatalf("logTail = %q", got)
	}
}

func TestSameRuntimeStates(t *testing.T) {
	left := []eclipsepde.RuntimeBundle{{ID: 1, State: "ACTIVE"}, {ID: 2, State: "RESOLVED"}}
	right := []eclipsepde.RuntimeBundle{{ID: 1, State: "ACTIVE"}, {ID: 2, State: "RESOLVED"}}
	if !sameRuntimeStates(left, right) {
		t.Fatal("identical states must match")
	}
	right[1].State = "ACTIVE"
	if sameRuntimeStates(left, right) {
		t.Fatal("changed state must differ")
	}
	if sameRuntimeStates(left, left[:1]) {
		t.Fatal("length mismatch must differ")
	}
}

func TestMCPFreePortAndRuntimeLookup(t *testing.T) {
	port, err := mcpFreePort()
	if err != nil || port <= 0 {
		t.Fatalf("port = %d %v", port, err)
	}
	server := &mcpServer{runtimes: map[string]*osgiRuntimeProcess{}}
	if server.runtimeLocked("/missing") != nil {
		t.Fatal("missing runtime")
	}
	if _, err := server.runtimeFor("/missing"); err == nil || !strings.Contains(err.Error(), "osgi_runtime_start") {
		t.Fatalf("runtimeFor = %v", err)
	}
}

func TestMCPRuntimeToolsErrorPaths(t *testing.T) {
	root := mcpOsgiWorkspace(t)
	server := osgiMCPServer(t, root, false)
	server.runtimes = map[string]*osgiRuntimeProcess{}

	if _, err := server.callRuntimeTool("osgi_runtime", []byte(`{`)); err == nil || !strings.Contains(err.Error(), "invalid arguments") {
		t.Fatalf("invalid args = %v", err)
	}
	if _, err := server.callRuntimeTool("osgi_runtime_unknown", []byte(`{}`)); err == nil || !strings.Contains(err.Error(), "unknown runtime tool") {
		t.Fatalf("unknown = %v", err)
	}
	if _, err := server.callRuntimeTool("osgi_runtime_snapshot", []byte(`{}`)); err == nil || !strings.Contains(err.Error(), "not running") {
		t.Fatalf("snapshot without runtime = %v", err)
	}
	text, err := server.callRuntimeTool("osgi_runtime_stop", []byte(`{}`))
	if err == nil || !strings.Contains(err.Error(), "--write") {
		t.Fatalf("stop without write = %q %v", text, err)
	}

	server.allowWrite = true
	text, err = server.callRuntimeTool("osgi_runtime_stop", []byte(`{}`))
	if err != nil || (!strings.Contains(text, `"stopped": false`) && !strings.Contains(text, `"stopped":false`)) {
		t.Fatalf("stop idle runtime = %s %v", text, err)
	}

	if _, err := server.workspaceRoot(filepathMissing()); err == nil {
		t.Fatal("missing workspace must fail")
	}
}

func TestMCPRuntimeStatusIncludesWorkspace(t *testing.T) {
	root := mcpOsgiWorkspace(t)
	server := osgiMCPServer(t, root, false)
	text, err := server.osgiRuntimeStatus(mcpWorkspaceArgs{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, `"running": false`) && !strings.Contains(text, `"running":false`) {
		t.Fatalf("status = %s", text)
	}

	server.runtimes = map[string]*osgiRuntimeProcess{
		root: {root: root, address: "127.0.0.1:9", port: 9, startedAt: time.Unix(0, 0).UTC()},
	}
	text, err = server.osgiRuntimeStatus(mcpWorkspaceArgs{})
	if err != nil || !strings.Contains(text, `"running": true`) && !strings.Contains(text, `"running":true`) {
		t.Fatalf("running status = %s %v", text, err)
	}
	server.stopAllRuntimes()
	if server.runtimeLocked(root) != nil {
		t.Fatal("stopAllRuntimes must drop the process")
	}
}

func TestClearRuntimeOverlayResetsCachedReport(t *testing.T) {
	root := mcpOsgiWorkspace(t)
	server := osgiMCPServer(t, root, false)
	report, _, err := server.osgiReport("")
	if err != nil {
		t.Fatal(err)
	}
	report.Runtime = &eclipsepde.RuntimeSnapshot{}
	report.Summary.Active = 2
	if len(report.Bundles) > 0 {
		report.Bundles[0].RuntimeState = "ACTIVE"
		report.Bundles[0].ActiveAtMs = 12
	}
	server.clearRuntimeOverlay(root)
	report, _, err = server.osgiReport("")
	if err != nil {
		t.Fatal(err)
	}
	if report.Runtime != nil || report.Summary.Active != 0 {
		t.Fatalf("overlay not cleared: %+v", report.Summary)
	}
	if len(report.Bundles) > 0 && (report.Bundles[0].RuntimeState != "" || report.Bundles[0].ActiveAtMs != 0) {
		t.Fatalf("bundle overlay remains: %+v", report.Bundles[0])
	}
}

func filepathMissing() string { return "/definitely/missing/adomnia-mcp-workspace" }
