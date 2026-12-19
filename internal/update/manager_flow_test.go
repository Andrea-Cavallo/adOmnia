package update

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
)

const testReleaseBase = "https://github.com/Andrea-Cavallo/adOmnia/releases/download/v1.1.0/"

// zipOf costruisce un archivio in memoria con le voci indicate (nome -> contenuto).
func zipOf(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, body := range entries {
		f, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func setOffline(t *testing.T) {
	t.Helper()
	if _, err := netpolicy.Save(netpolicy.Settings{Offline: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := netpolicy.Save(netpolicy.Settings{}); err != nil {
			t.Error(err)
		}
	})
}

func useKey(t *testing.T, key string) {
	t.Helper()
	old := PublicKey
	PublicKey = key
	t.Cleanup(func() { PublicKey = old })
}

func respond(status int, body []byte) (*http.Response, error) {
	return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(body)), Header: make(http.Header)}, nil
}

func memoryClient(fn func(*http.Request) (*http.Response, error)) func(time.Duration) *http.Client {
	return func(time.Duration) *http.Client { return &http.Client{Transport: memoryTransport(fn)} }
}

// githubFake devia il trasporto di default (clonato da netpolicy.Client) verso un server TLS locale.
func githubFake(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	roots := srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	old := http.DefaultTransport
	http.DefaultTransport = &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, srv.Listener.Addr().String())
		},
		TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: "example.com", MinVersion: tls.VersionTLS12},
	}
	t.Cleanup(func() { http.DefaultTransport = old })
}

func TestPackageCheckReadsReleaseList(t *testing.T) {
	if info, err := Check("dev"); err != nil || !info.IsDev {
		t.Fatalf("dev: %+v %v", info, err)
	}
	cases := []struct {
		name    string
		status  int
		body    string
		errPart string
		latest  string
	}{
		{name: "server error", status: 503, errPart: "503"},
		{name: "bad json", status: 200, body: "{", errPart: "parse"},
		{name: "empty", status: 200, body: "[]", errPart: "no published release"},
		{name: "ok", status: 200, body: `[{"tag_name":"v1.2.0","html_url":"u","body":"notes"},{"tag_name":"v1.3.0-rc.1","prerelease":true}]`, latest: "v1.2.0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			githubFake(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-GitHub-Api-Version") == "" {
					t.Error("missing API version header")
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			info, err := Check("v1.0.0")
			if tc.errPart != "" {
				if err == nil || !strings.Contains(err.Error(), tc.errPart) {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err != nil || info.LatestVersion != tc.latest || !info.UpdateAvailable || info.ReleaseNotes != "notes" {
				t.Fatalf("info = %+v err = %v", info, err)
			}
		})
	}
	t.Run("offline", func(t *testing.T) {
		setOffline(t)
		if _, err := Check("v1.0.0"); !errors.Is(err, netpolicy.ErrOffline) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestManagerCheckOutcomes(t *testing.T) {
	list := `[{"tag_name":"v1.1.0","html_url":"https://x","body":"n","assets":[{"name":"update-manifest.json"}]}]`
	cases := []struct {
		name    string
		status  int
		body    string
		phase   string
		failed  bool
		errText string
	}{
		{name: "error status", status: 500, phase: "error", failed: true},
		{name: "bad json", status: 200, body: "nope", phase: "error", failed: true},
		{name: "current", status: 200, body: `[{"tag_name":"v0.9.0","assets":[{"name":"update-manifest.json"}]}]`, phase: "current"},
		{name: "available", status: 200, body: list, phase: "available"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := NewManager(t.TempDir(), "v1.0.0")
			m.client = memoryClient(func(*http.Request) (*http.Response, error) { return respond(tc.status, []byte(tc.body)) })
			s, err := m.Check("stable", true)
			if (err != nil) != tc.failed || s.Phase != tc.phase {
				t.Fatalf("state = %+v err = %v", s, err)
			}
		})
	}
	t.Run("offline", func(t *testing.T) {
		setOffline(t)
		s, err := NewManager(t.TempDir(), "v1.0.0").Check("beta", true)
		if err == nil || s.Error != "Offline mode: updates paused" {
			t.Fatalf("state = %+v err = %v", s, err)
		}
	})
	t.Run("failed version and prepared", func(t *testing.T) {
		m := NewManager(t.TempDir(), "v1.0.0")
		m.client = memoryClient(func(*http.Request) (*http.Response, error) { return respond(200, []byte(list)) })
		m.failedVersion = "v1.1.0"
		s, err := m.Check("stable", false)
		if err != nil || !strings.Contains(s.Error, "Previous update failed") {
			t.Fatalf("state = %+v err = %v", s, err)
		}
		m.prepared = "stage"
		if s, _ = m.Check("stable", false); s.Phase != "ready" {
			t.Fatalf("prepared download must stay ready: %+v", s)
		}
		m.busy = true
		if s, _ = m.Check("stable", true); s.Phase != "ready" {
			t.Fatalf("busy check must return the current state: %+v", s)
		}
	})
}

func TestDownloadGuards(t *testing.T) {
	_, key := signedFixture(t, Manifest{Version: "v1.1.0"})
	useKey(t, key)
	m := NewManager(t.TempDir(), "v1.0.0")
	if _, err := m.Download(); err == nil {
		t.Fatal("download without a selected release accepted")
	}
	m.selected = release{Tag: "v1.1.0"}
	m.install = Install{Kind: InstallManaged, Reason: "managed by the system"}
	if _, err := m.Download(); err == nil || err.Error() != "managed by the system" {
		t.Fatalf("managed install err = %v", err)
	}
	m.prepared = "stage"
	if _, err := m.Download(); err != nil {
		t.Fatalf("prepared download err = %v", err)
	}
	m.busy = true
	if _, err := m.Download(); err == nil {
		t.Fatal("busy download accepted")
	}
	m.Cancel() // no download in flight: a no-op
}

func TestDownloadFailures(t *testing.T) {
	pkg := zipOf(t, map[string]string{"adomnia": "app"})
	sum := sha256.Sum256(pkg)
	asset := Asset{OS: runtime.GOOS, Arch: runtime.GOARCH, URL: testReleaseBase + "pkg.zip", Size: int64(len(pkg)), SHA256: hex.EncodeToString(sum[:])}
	good, key := signedFixture(t, Manifest{Version: "v1.1.0", Assets: []Asset{asset}})
	useKey(t, key)
	notZip := []byte("not a zip archive")
	notZipSum := sha256.Sum256(notZip)
	notZipAsset := asset
	notZipAsset.Size, notZipAsset.SHA256 = int64(len(notZip)), hex.EncodeToString(notZipSum[:])

	cases := []struct {
		name        string
		manifestURL string
		manifest    func() (int, []byte)
		pkg         func() (int, []byte)
		errPart     string
	}{
		{name: "untrusted manifest url", manifestURL: "https://evil.test/m", errPart: "untrusted"},
		{name: "manifest 404", manifest: func() (int, []byte) { return 404, nil }, errPart: "404"},
		{name: "manifest too large", manifest: func() (int, []byte) { return 200, bytes.Repeat([]byte("x"), 1<<20+2) }, errPart: "too large"},
		{name: "bad signature", manifest: func() (int, []byte) { return 200, []byte(`{"payload":"","signature":""}`) }, errPart: "signature"},
		{name: "version mismatch", manifest: func() (int, []byte) {
			raw := resign(t, Manifest{Version: "v1.2.0", Assets: []Asset{asset}})
			return 200, raw
		}, errPart: "version mismatch"},
		{name: "no platform asset", manifest: func() (int, []byte) {
			return 200, resign(t, Manifest{Version: "v1.1.0"})
		}, errPart: "No valid update package"},
		{name: "package status", pkg: func() (int, []byte) { return 500, nil }, errPart: "download failed: 500"},
		{name: "package short", pkg: func() (int, []byte) { return 200, pkg[:10] }, errPart: "checksum"},
		{name: "package not a zip", manifest: func() (int, []byte) {
			return 200, resign(t, Manifest{Version: "v1.1.0", Assets: []Asset{notZipAsset}})
		}, pkg: func() (int, []byte) { return 200, notZip }, errPart: "zip"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			PublicKey = key // resign may have replaced it in a previous case
			m := NewManager(t.TempDir(), "v1.0.0")
			m.client = memoryClient(func(r *http.Request) (*http.Response, error) {
				if strings.HasSuffix(r.URL.Path, "pkg.zip") {
					if tc.pkg != nil {
						return respond(tc.pkg())
					}
					return respond(200, pkg)
				}
				if tc.manifest != nil {
					return respond(tc.manifest())
				}
				return respond(200, good)
			})
			manifestURL := tc.manifestURL
			if manifestURL == "" {
				manifestURL = testReleaseBase + "update-manifest.json"
			}
			err := m.download(context.Background(), release{Tag: "v1.1.0", Assets: []releaseAsset{{Name: "update-manifest.json", URL: manifestURL}}})
			if err == nil || !strings.Contains(err.Error(), tc.errPart) {
				t.Fatalf("err = %v, want %q", err, tc.errPart)
			}
		})
	}
}

func TestDownloadCancelReturnsToAvailable(t *testing.T) {
	pkg := zipOf(t, map[string]string{"adomnia": "app"})
	sum := sha256.Sum256(pkg)
	asset := Asset{OS: runtime.GOOS, Arch: runtime.GOARCH, URL: testReleaseBase + "pkg.zip", Size: int64(len(pkg)), SHA256: hex.EncodeToString(sum[:])}
	raw, key := signedFixture(t, Manifest{Version: "v1.1.0", Assets: []Asset{asset}})
	useKey(t, key)
	m := NewManager(t.TempDir(), "v1.0.0")
	m.selected = release{Tag: "v1.1.0", Assets: []releaseAsset{{Name: "update-manifest.json", URL: testReleaseBase + "m.json"}}}
	reached := make(chan struct{})
	m.client = memoryClient(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "pkg.zip") {
			close(reached)
			<-r.Context().Done()
			return nil, r.Context().Err()
		}
		return respond(200, raw)
	})
	if _, err := m.Download(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-reached:
	case <-time.After(10 * time.Second):
		t.Fatal("package request never started")
	}
	m.Cancel()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if s := m.Status(); s.Phase == "available" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("state after cancel = %+v", m.Status())
}

// resign firma un manifest con una chiave nuova e imposta quella come chiave pubblica del test.
func resign(t *testing.T, m Manifest) []byte {
	t.Helper()
	raw, key := signedFixture(t, m)
	PublicKey = key
	return raw
}

func TestUpdateClientRedirectPolicy(t *testing.T) {
	c := updateClient(time.Second)
	req := func(raw string) *http.Request {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Request{URL: u}
	}
	if err := c.CheckRedirect(req("https://objects.githubusercontent.com/x"), nil); err != nil {
		t.Fatalf("GitHub asset host rejected: %v", err)
	}
	for _, raw := range []string{"http://github.com/x", "https://evil.test/x", "https://u@github.com/x"} {
		if err := c.CheckRedirect(req(raw), nil); err == nil {
			t.Errorf("%s accepted", raw)
		}
	}
	if err := c.CheckRedirect(req("https://github.com/x"), make([]*http.Request, 5)); err == nil {
		t.Fatal("redirect loop accepted")
	}
}

func TestFetchBodyTransportError(t *testing.T) {
	m := NewManager(t.TempDir(), "v1.0.0")
	m.client = memoryClient(func(*http.Request) (*http.Response, error) { return nil, errors.New("dial refused") })
	if _, err := m.fetchBody(context.Background(), testReleaseBase+"x", 10); err == nil {
		t.Fatal("transport error ignored")
	}
	if _, err := m.fetch(true); err == nil {
		t.Fatal("release list transport error ignored")
	}
}

func TestCleanupCacheRemovesOnlyOldOwnedEntries(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-48 * time.Hour)
	for _, name := range []string{"verified-old", "download-old.zip", "notes.txt", "x.plan.json"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "verified-new"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	NewManager(dir, "v1.0.0")
	for name, keep := range map[string]bool{"verified-old": false, "download-old.zip": false, "x.plan.json": false, "notes.txt": true, "verified-new": true} {
		if _, err := os.Stat(filepath.Join(dir, name)); (err == nil) != keep {
			t.Errorf("%s: kept = %v, want %v", name, err == nil, keep)
		}
	}
	cleanupCache(filepath.Join(dir, "missing")) // a missing folder is not an error
}

func TestExtractPackageEdgeCases(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if err := extractPackage(write("bad.zip", []byte("nope")), filepath.Join(dir, "s1")); err == nil {
		t.Fatal("corrupt archive accepted")
	}
	archive := write("ok.zip", zipOf(t, map[string]string{"./": "", "sub/": "", "sub/file.txt": "hi"}))
	if err := extractPackage(archive, filepath.Join(dir, "s2")); err != nil {
		t.Fatal(err)
	}
	if got := content(t, filepath.Join(dir, "s2", "sub", "file.txt")); got != "hi" {
		t.Fatalf("file = %q", got)
	}
	// Extracting twice into the same stage must refuse to overwrite (O_EXCL).
	if err := extractPackage(archive, filepath.Join(dir, "s2")); err == nil {
		t.Fatal("existing file overwritten")
	}
}
