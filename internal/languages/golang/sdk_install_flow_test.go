package golang

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeGoDownloads serves the Go catalog and archives in place of go.dev: http.DefaultTransport (cloned by the
// netpolicy client) is swapped for one that dials the test server. Tests using it must not run in parallel.
type fakeGoDownloads struct {
	mu       sync.Mutex
	index    string
	status   int
	archives map[string][]byte
	block    chan struct{}
}

func newFakeGoDownloads(t *testing.T) *fakeGoDownloads {
	t.Helper()
	fake := &fakeGoDownloads{status: http.StatusOK, archives: map[string][]byte{}}
	server := httptest.NewTLSServer(http.HandlerFunc(fake.serve))
	t.Cleanup(server.Close)
	address := server.Listener.Addr().String()
	original := http.DefaultTransport
	http.DefaultTransport = &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, address)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // test server with a self-signed certificate
	}
	t.Cleanup(func() { http.DefaultTransport = original })
	return fake
}

func (f *fakeGoDownloads) serve(writer http.ResponseWriter, request *http.Request) {
	f.mu.Lock()
	index, status, block := f.index, f.status, f.block
	archive, ok := f.archives[strings.TrimPrefix(request.URL.Path, "/dl/")]
	f.mu.Unlock()
	if request.URL.Path == "/dl/" {
		writer.WriteHeader(status)
		_, _ = writer.Write([]byte(index))
		return
	}
	if block != nil {
		select {
		case <-block:
		case <-request.Context().Done():
			return
		}
	}
	if !ok {
		http.NotFound(writer, request)
		return
	}
	_, _ = writer.Write(archive)
}

// addArchive registers a zip archive and returns the matching release.
func (f *fakeGoDownloads) addArchive(t *testing.T, version string, entries map[string]string) ToolchainRelease {
	t.Helper()
	filename := version + ".test.zip"
	path := filepath.Join(t.TempDir(), filename)
	writeTestZip(t, path, entries)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	f.mu.Lock()
	f.archives[filename] = data
	f.mu.Unlock()
	return ToolchainRelease{Version: version, Filename: filename, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data)), Stable: true, OS: runtime.GOOS, Arch: runtime.GOARCH}
}

type installResult struct {
	binary string
	err    error
}

func startInstall(t *testing.T, installer *ToolchainInstaller, release ToolchainRelease) (ToolchainInstallation, chan installResult) {
	t.Helper()
	done := make(chan installResult, 1)
	state, err := installer.Start(InstallToolchainRequest{SessionID: "s1", Version: release.Version, Confirmed: true}, release, func(binary string, err error) {
		done <- installResult{binary, err}
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	return state, done
}

func waitInstall(t *testing.T, done chan installResult) installResult {
	t.Helper()
	select {
	case result := <-done:
		return result
	case <-time.After(30 * time.Second):
		t.Fatal("installation did not finish")
	}
	return installResult{}
}

type recordedEvents struct {
	mu     sync.Mutex
	states []ToolchainInstallation
}

func (r *recordedEvents) emit(event string, state ToolchainInstallation) {
	if event != "toolchain.install.progress" {
		return
	}
	r.mu.Lock()
	r.states = append(r.states, state)
	r.mu.Unlock()
}

func (r *recordedEvents) last() ToolchainInstallation {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.states) == 0 {
		return ToolchainInstallation{}
	}
	return r.states[len(r.states)-1]
}

func waitStatus(t *testing.T, events *recordedEvents, status string) ToolchainInstallation {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if state := events.last(); state.Status == status {
			return state
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("status %q never published, last %+v", status, events.last())
	return ToolchainInstallation{}
}

func TestListReleasesFiltersPlatformAndSortsNewestFirst(t *testing.T) {
	fake := newFakeGoDownloads(t)
	var releases []string
	for minor := 1; minor <= 35; minor++ {
		releases = append(releases, fmt.Sprintf(`{"version":"go1.%d.0","stable":true,"files":[
			{"filename":"src.tar.gz","os":"","arch":"","kind":"source"},
			{"filename":"other.zip","os":"plan9","arch":"%s","kind":"archive"},
			{"filename":"go1.%d.0.installer","os":"%s","arch":"%s","kind":"installer"},
			{"filename":"go1.%d.0.zip","os":"%s","arch":"%s","kind":"archive","sha256":"abc","size":42}]}`,
			minor, runtime.GOARCH, minor, runtime.GOOS, runtime.GOARCH, minor, runtime.GOOS, runtime.GOARCH))
	}
	fake.index = "[" + strings.Join(releases, ",") + "]"
	installer := NewToolchainInstaller(nil)
	got, err := installer.ListReleases(context.Background())
	if err != nil {
		t.Fatalf("ListReleases: %v", err)
	}
	if len(got) != 30 {
		t.Fatalf("want the 30 newest releases, got %d", len(got))
	}
	first := got[0]
	if first.Version != "go1.35.0" || first.Filename != "go1.35.0.zip" || first.SHA256 != "abc" || first.Size != 42 || !first.Stable || got[29].Version != "go1.6.0" {
		t.Fatalf("unexpected releases: first %+v, last %+v", first, got[29])
	}

	fake.index = "{not json"
	if _, err := installer.ListReleases(context.Background()); err == nil || !strings.Contains(err.Error(), "invalid Go catalog") {
		t.Fatalf("err = %v, want invalid catalog", err)
	}
	fake.status = http.StatusBadGateway
	if _, err := installer.ListReleases(context.Background()); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("err = %v, want HTTP status", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := installer.ListReleases(cancelled); err == nil || !strings.Contains(err.Error(), "unreachable") {
		t.Fatalf("err = %v, want unreachable", err)
	}
}

func TestToolchainInstallDownloadsVerifiesAndActivates(t *testing.T) {
	fake := newFakeGoDownloads(t)
	release := fake.addArchive(t, "go1.99.1", map[string]string{"go/bin/" + GoExecutableName(): "binary", "go/VERSION": "go1.99.1"})
	events := &recordedEvents{}
	installer := NewToolchainInstaller(events.emit)
	root := t.TempDir()
	if err := installer.ConfigureRoot(root); err != nil {
		t.Fatal(err)
	}
	state, done := startInstall(t, installer, release)
	if state.Status != "downloading" || state.TotalBytes != release.Size || !strings.HasPrefix(state.ID, "install-") || !strings.Contains(state.Log[0], release.Filename) {
		t.Fatalf("initial state = %+v", state)
	}
	result := waitInstall(t, done)
	want := filepath.Join(root, "go1.99.1", "go", "bin", GoExecutableName())
	if result.err != nil || result.binary != want {
		t.Fatalf("result = %+v, want %s", result, want)
	}
	final := waitStatus(t, events, "installed")
	if final.GoBinary != want || final.DownloadedBytes != release.Size {
		t.Fatalf("final state = %+v", final)
	}
	sawExtracting := false
	events.mu.Lock()
	for _, item := range events.states {
		sawExtracting = sawExtracting || item.Status == "extracting"
	}
	events.mu.Unlock()
	if !sawExtracting {
		t.Fatal("extracting state never published")
	}
	installed, err := installer.ListInstalled()
	if err != nil || len(installed) != 1 || installed[0].GoBinary != want {
		t.Fatalf("ListInstalled = %+v, %v", installed, err)
	}
	// Temporary folders are removed.
	entries, _ := os.ReadDir(root)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".install-") {
			t.Fatalf("temporary folder left behind: %s", entry.Name())
		}
	}
	if _, err := installer.Start(InstallToolchainRequest{Version: release.Version, Confirmed: true}, release, func(string, error) {}); err == nil || !strings.Contains(err.Error(), "already installed") {
		t.Fatalf("err = %v, want already installed", err)
	}
}

func TestToolchainInstallFailures(t *testing.T) {
	fake := newFakeGoDownloads(t)
	cases := []struct {
		name    string
		release func() ToolchainRelease
		want    string
	}{
		{"bad checksum", func() ToolchainRelease {
			release := fake.addArchive(t, "go1.90.1", map[string]string{"go/bin/" + GoExecutableName(): "x"})
			release.SHA256 = strings.Repeat("0", 64)
			return release
		}, "checksum"},
		{"no binary", func() ToolchainRelease {
			return fake.addArchive(t, "go1.90.2", map[string]string{"go/README": "x"})
		}, "valid Go binary"},
		{"traversal", func() ToolchainRelease {
			return fake.addArchive(t, "go1.90.3", map[string]string{"../evil": "x"})
		}, ""},
		{"missing archive", func() ToolchainRelease {
			return ToolchainRelease{Version: "go1.90.4", Filename: "missing.zip", SHA256: "abc"}
		}, "404"},
		{"too large", func() ToolchainRelease {
			return ToolchainRelease{Version: "go1.90.5", Filename: "huge.zip", SHA256: "abc", Size: maxToolchainArchive + 1}
		}, "limit"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			events := &recordedEvents{}
			installer := NewToolchainInstaller(events.emit)
			root := t.TempDir()
			if err := installer.ConfigureRoot(root); err != nil {
				t.Fatal(err)
			}
			release := test.release()
			_, done := startInstall(t, installer, release)
			result := waitInstall(t, done)
			if result.err == nil || !strings.Contains(result.err.Error(), test.want) {
				t.Fatalf("err = %v, want %q", result.err, test.want)
			}
			waitStatus(t, events, "failed")
			if _, err := os.Stat(filepath.Join(root, release.Version)); !os.IsNotExist(err) {
				t.Fatal("a failed installation must not leave the version folder")
			}
		})
	}
}

func TestToolchainInstallCancelAndSingleInstallAtATime(t *testing.T) {
	fake := newFakeGoDownloads(t)
	fake.block = make(chan struct{})
	defer close(fake.block)
	release := fake.addArchive(t, "go1.91.0", map[string]string{"go/bin/" + GoExecutableName(): "x"})
	other := fake.addArchive(t, "go1.91.1", map[string]string{"go/bin/" + GoExecutableName(): "x"})
	events := &recordedEvents{}
	installer := NewToolchainInstaller(events.emit)
	if err := installer.ConfigureRoot(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	state, done := startInstall(t, installer, release)
	if _, err := installer.Start(InstallToolchainRequest{Version: other.Version, Confirmed: true}, other, func(string, error) {}); err == nil || !strings.Contains(err.Error(), "already in progress") {
		t.Fatalf("err = %v, want in progress", err)
	}
	if err := installer.Cancel("unknown"); err == nil {
		t.Fatal("cancelling an unknown installation must fail")
	}
	if err := installer.Cancel(state.ID); err != nil {
		t.Fatal(err)
	}
	if result := waitInstall(t, done); result.err == nil {
		t.Fatal("a cancelled installation must report an error")
	}
	waitStatus(t, events, "cancelled")

	// Shutdown cancels a running installation and waits for it.
	_, done = startInstall(t, installer, other)
	installer.Shutdown()
	if result := waitInstall(t, done); result.err == nil {
		t.Fatal("shutdown must cancel the installation")
	}
}

func TestToolchainInstallerValidation(t *testing.T) {
	installer := NewToolchainInstaller(nil)
	valid := ToolchainRelease{Version: "go1.92.0", Filename: "go.zip", SHA256: "abc"}
	request := InstallToolchainRequest{Version: "go1.92.0", Confirmed: true}
	noop := func(string, error) {}
	cases := []struct {
		name    string
		request InstallToolchainRequest
		release ToolchainRelease
		want    string
	}{
		{"not confirmed", InstallToolchainRequest{Version: "go1.92.0"}, valid, "confirmation"},
		{"bad version", InstallToolchainRequest{Version: "1.92", Confirmed: true}, ToolchainRelease{Version: "1.92", Filename: "go.zip", SHA256: "abc"}, "invalid Go version"},
		{"version mismatch", InstallToolchainRequest{Version: "go1.92.1", Confirmed: true}, valid, "invalid Go version"},
		{"path in filename", request, ToolchainRelease{Version: "go1.92.0", Filename: "../go.zip", SHA256: "abc"}, "metadata"},
		{"no checksum", request, ToolchainRelease{Version: "go1.92.0", Filename: "go.zip"}, "metadata"},
		{"no root", request, valid, "not configured"},
	}
	for _, test := range cases {
		if _, err := installer.Start(test.request, test.release, noop); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Fatalf("%s: err = %v, want %q", test.name, err, test.want)
		}
	}
	if _, err := installer.ListInstalled(); err == nil {
		t.Fatal("ListInstalled without root must fail")
	}
	if err := installer.Remove("go1.92.0", true); err == nil {
		t.Fatal("Remove without root must fail")
	}
	if err := installer.ConfigureRoot(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := installer.Remove("../etc", true); err == nil || !strings.Contains(err.Error(), "invalid Go version") {
		t.Fatalf("err = %v", err)
	}

	versions := map[string]bool{"go1.22.0": true, "go1.23rc1": true, "go1.21beta2": true, "go2.0": false, "go1.2x": false, "go1." + strings.Repeat("1", 40): false}
	for version, want := range versions {
		if got := validGoVersion(version); got != want {
			t.Fatalf("validGoVersion(%q) = %v", version, got)
		}
	}
	log := []string{}
	for index := range 25 {
		log = appendInstallLog(log, fmt.Sprint(index))
	}
	if len(log) != 20 || log[0] != "5" || log[19] != "24" {
		t.Fatalf("log not trimmed to the last 20 lines: %v", log)
	}
}

func TestToolchainDownloadClientRestrictsRedirects(t *testing.T) {
	client := toolchainDownloadClient()
	redirect := func(raw string, hops int) error {
		target, _ := url.Parse(raw)
		return client.CheckRedirect(&http.Request{URL: target}, make([]*http.Request, hops))
	}
	if err := redirect("https://dl.google.com/go/x.zip", 1); err != nil {
		t.Fatalf("dl.google.com must be allowed: %v", err)
	}
	if err := redirect("https://GO.dev/dl/", 1); err != nil {
		t.Fatalf("go.dev must be allowed: %v", err)
	}
	if err := redirect("https://evil.example/x.zip", 1); err == nil {
		t.Fatal("foreign host must be refused")
	}
	if err := redirect("https://go.dev/dl/", 6); err == nil {
		t.Fatal("too many redirects must be refused")
	}
}
