package browser

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// installFakeBrowser copies the test binary to the Edge path findBrowserExecutable
// looks for, so launching "the browser" starts runFakeBrowser (see TestMain).
func installFakeBrowser(t *testing.T) {
	t.Helper()
	withoutBrowser(t)
	self, err := os.Executable()
	if err != nil {
		t.Skipf("test binary not found: %v", err)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "Microsoft", "Edge", "Application")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	copyExecutable(t, self, filepath.Join(dir, "msedge.exe"))
	t.Setenv("LOCALAPPDATA", root)
	t.Setenv(fakeBrowserEnv, "1")
}

func copyExecutable(t *testing.T, from, to string) {
	t.Helper()
	src, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }() // read-only handle
	dst, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close() // the copy already failed
		t.Fatal(err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestLaunchBrowserConnectAndStop(t *testing.T) {
	installFakeBrowser(t)
	resetDebuggerGlobals()
	b := NewBrowserDebug()
	t.Cleanup(func() { _ = b.StopBrowser() })

	if err := b.LaunchBrowser("https://app.test/"); err != nil {
		t.Fatal(err)
	}
	if err := b.LaunchBrowser("https://app.test/"); err == nil || !strings.Contains(err.Error(), "already launched") {
		t.Fatalf("second launch err = %v", err)
	}
	if _, err := b.LaunchBrowserForDebug("", 0); err == nil || !strings.Contains(err.Error(), "already launched") {
		t.Fatalf("launch for debug while running err = %v", err)
	}
	if err := b.Connect(); err != nil {
		t.Fatal(err)
	}
	if !b.IsConnected() || b.GetDebugStatus().BrowserPID == 0 {
		t.Fatalf("status = %+v", b.GetDebugStatus())
	}
	if err := b.StopBrowser(); err != nil {
		t.Fatal(err)
	}
	if b.IsConnected() || b.GetDebugStatus().BrowserPID != 0 {
		t.Fatalf("after stop = %+v", b.GetDebugStatus())
	}
	if err := b.StopBrowser(); err != nil {
		t.Fatalf("second stop must be a no-op: %v", err)
	}
}

func TestLaunchBrowserForDebugReturnsPageTargets(t *testing.T) {
	installFakeBrowser(t)
	b := NewBrowserDebug()
	t.Cleanup(func() { _ = b.StopBrowser() })

	targets, err := b.LaunchBrowserForDebug("https://app.test/", availableDebugPort(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || targets[0].ID != "page-1" {
		t.Fatalf("targets = %+v", targets)
	}

	listed, err := b.ListTargets(0)
	if err != nil || len(listed) != 3 {
		t.Fatalf("listed = %+v, %v", listed, err)
	}
	if !listed[2].Attached {
		t.Fatal("a target without a socket URL must be reported attached")
	}

	if err := b.ConnectToTargetByID(0, "busy"); err == nil || !strings.Contains(err.Error(), "no webSocket URL") {
		t.Fatalf("busy target err = %v", err)
	}
	if err := b.ConnectToTargetByID(0, "ghost"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing target err = %v", err)
	}
	if err := b.ConnectToTargetByID(0, "page-1"); err != nil {
		t.Fatal(err)
	}
	if !b.IsConnected() {
		t.Fatal("must be connected to page-1")
	}
}

// Do not assume the desktop browser or a previous test released port 9223.
func availableDebugPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func TestEnableDebuggingOnBrowser(t *testing.T) {
	installFakeBrowser(t)
	b := NewBrowserDebug()
	t.Cleanup(func() { _ = b.StopBrowser() })
	if err := b.EnableDebuggingOnBrowser(availableDebugPort(t)); err != nil {
		t.Fatal(err)
	}
	port := b.debugPort
	eventually(t, "the fake browser to listen", func() bool { return isPortOpen(port) })

	// A second browser on the same port is refused.
	other := NewBrowserDebug()
	if err := other.EnableDebuggingOnBrowser(port); err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("busy port err = %v", err)
	}
}

func TestLaunchWithoutBrowser(t *testing.T) {
	withoutBrowser(t)
	b := NewBrowserDebug()
	if err := b.LaunchBrowser("https://x.test"); err == nil || !strings.Contains(err.Error(), "no supported browser") {
		t.Fatalf("launch err = %v", err)
	}
	if _, err := b.LaunchBrowserForDebug("https://x.test", 0); err == nil || !strings.Contains(err.Error(), "no supported browser") {
		t.Fatalf("launch for debug err = %v", err)
	}
	if err := b.EnableDebuggingOnBrowser(availableDebugPort(t)); err == nil || !strings.Contains(err.Error(), "no supported browser") {
		t.Fatalf("enable debugging err = %v", err)
	}
}

func TestListTargetsOnClosedPort(t *testing.T) {
	fake := startFakeCDP(t)
	b := NewBrowserDebug()
	b.debugPort = fake.port()
	targets, err := b.ListTargets(0)
	if err != nil || len(targets) != 3 || targets[1].FaviconURL == "" {
		t.Fatalf("targets = %+v, %v", targets, err)
	}
	fake.close()
	if _, err := b.ListTargets(fake.port()); err == nil || !strings.Contains(err.Error(), "failed to list targets") {
		t.Fatalf("closed port err = %v", err)
	}
	if err := b.ConnectToTargetByID(fake.port(), "page-1"); err == nil {
		t.Fatal("closed port must fail")
	}
}

func TestDiscoverEndpointsReportsOnlyKnownPorts(t *testing.T) {
	for _, endpoint := range NewBrowserDebug().DiscoverEndpoints() {
		if endpoint.Port < 9222 || endpoint.Port > 9230 || endpoint.Host != "localhost" {
			t.Fatalf("unexpected endpoint %+v", endpoint)
		}
	}
}
