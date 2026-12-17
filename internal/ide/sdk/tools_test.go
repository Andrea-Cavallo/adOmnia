package sdk

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestExecutableName(t *testing.T) {
	got := ExecutableName("gopls")
	want := "gopls"
	if runtime.GOOS == "windows" {
		want = "gopls.exe"
	}
	if got != want {
		t.Fatalf("ExecutableName = %q, want %q", got, want)
	}
}

func writeExecutable(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, ExecutableName(name))
	if err := os.WriteFile(path, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestToolSearchCandidatesOrder(t *testing.T) {
	managed, gopath := t.TempDir(), t.TempDir()
	search := ToolSearch{
		Names:      []string{"golangci-lint", "staticcheck"},
		Custom:     "/custom/lint",
		ManagedDir: managed,
		Dirs:       []ToolDir{{Path: gopath, Source: "GOPATH"}},
		LookPath: func(name string) (string, error) {
			if name == "staticcheck" {
				return "/usr/bin/staticcheck", nil
			}
			return "", errors.New("not found")
		},
	}
	got := search.Candidates()
	want := []ToolCandidate{
		{Binary: "/custom/lint", Source: SourceCustom},
		{Name: "golangci-lint", Binary: filepath.Join(managed, ExecutableName("golangci-lint")), Source: SourceManaged},
		{Name: "golangci-lint", Binary: filepath.Join(gopath, ExecutableName("golangci-lint")), Source: "GOPATH"},
		{Name: "staticcheck", Binary: filepath.Join(managed, ExecutableName("staticcheck")), Source: SourceManaged},
		{Name: "staticcheck", Binary: filepath.Join(gopath, ExecutableName("staticcheck")), Source: "GOPATH"},
		{Name: "staticcheck", Binary: "/usr/bin/staticcheck", Source: SourcePath},
	}
	if len(got) != len(want) {
		t.Fatalf("Candidates = %+v", got)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Errorf("candidate %d = %+v, want %+v", index, got[index], want[index])
		}
	}
}

func TestToolSearchCandidatesDefaultsToExecLookPath(t *testing.T) {
	dir := t.TempDir()
	binary := writeExecutable(t, dir, "adomnia-sdk-fake-tool")
	t.Setenv("PATH", dir)
	got := ToolSearch{Names: []string{"adomnia-sdk-fake-tool"}}.Candidates()
	if len(got) != 1 || got[0].Source != SourcePath || !strings.EqualFold(filepath.Clean(got[0].Binary), filepath.Clean(binary)) {
		t.Fatalf("Candidates = %+v, want the PATH binary %s", got, binary)
	}
}

func TestLocate(t *testing.T) {
	dir := t.TempDir()
	present := writeExecutable(t, dir, "present")
	failing := writeExecutable(t, dir, "failing")
	missing := filepath.Join(dir, "missing")

	t.Run("first existing candidate with its version", func(t *testing.T) {
		calls := 0
		result, found := Locate([]ToolCandidate{{Binary: missing, Source: SourcePath}, {Name: "present", Binary: present, Source: SourceManaged}}, "custom missing", func(c ToolCandidate) (string, error) {
			calls++
			return "v1.2.3 " + c.Name, nil
		})
		if !found || !result.Available || result.Version != "v1.2.3 present" || result.Binary != present {
			t.Fatalf("Locate = %+v, %v", result, found)
		}
		// The version is cached per binary stamp: a second lookup does not run the tool again.
		if _, _ = Locate([]ToolCandidate{{Name: "present", Binary: present}}, "", func(ToolCandidate) (string, error) {
			calls++
			return "other", nil
		}); calls != 1 {
			t.Fatalf("version queried %d times, want 1 (cached)", calls)
		}
	})
	t.Run("missing custom binary stops the search", func(t *testing.T) {
		result, found := Locate([]ToolCandidate{{Binary: missing, Source: SourceCustom}, {Binary: present}}, "custom missing", nil)
		if !found || result.Available || result.Error != "custom missing" {
			t.Fatalf("Locate = %+v, %v", result, found)
		}
	})
	t.Run("version error is reported", func(t *testing.T) {
		result, found := Locate([]ToolCandidate{{Binary: failing}}, "", func(ToolCandidate) (string, error) { return "", errors.New("broken tool") })
		if !found || result.Available || result.Error != "broken tool" {
			t.Fatalf("Locate = %+v, %v", result, found)
		}
	})
	t.Run("nothing exists", func(t *testing.T) {
		if result, found := Locate([]ToolCandidate{{Binary: missing}, {Binary: dir}}, "", nil); found {
			t.Fatalf("Locate = %+v, want not found", result)
		}
	})
}

func TestResolveExecutable(t *testing.T) {
	dir := t.TempDir()
	binary := writeExecutable(t, dir, "adomnia-sdk-resolve")
	got, err := ResolveExecutable(" "+binary+" ", "Fake")
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(got) {
		t.Fatalf("ResolveExecutable = %q, want an absolute path", got)
	}
	if _, err := ResolveExecutable(filepath.Join(dir, "nope"), "Fake"); err == nil || !strings.Contains(err.Error(), "Fake") {
		t.Fatalf("missing binary: err = %v", err)
	}
}

func TestBinaryStampChangesWithTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tool")
	if BinaryStamp(path) != "" {
		t.Fatal("a missing file has no stamp")
	}
	if err := os.WriteFile(path, []byte("v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	first := BinaryStamp(path)
	if err := os.WriteFile(path, []byte("version 2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if first == "" || first == BinaryStamp(path) {
		t.Fatalf("stamp must change when the binary is replaced: %q", first)
	}
}

func TestQueryRunsTheBinaryWithEnvironment(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	output, err := Query(t.Context(), "Self", self, t.TempDir(), map[string]string{"ADOMNIA_SDK_QUERY": "1"}, "-test.run=^$")
	if err != nil || !strings.Contains(output, "PASS") {
		t.Fatalf("Query = %q, %v", output, err)
	}
	if _, err := Query(t.Context(), "Self", self, t.TempDir(), nil, "-test.run=["); err == nil || !strings.Contains(err.Error(), "Self") {
		t.Fatalf("failing query: err = %v", err)
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Query(canceled, "Self", self, t.TempDir(), nil, "-test.run=^$"); err == nil || !strings.Contains(err.Error(), "scaduto") {
		t.Fatalf("expired query: err = %v", err)
	}
}

func TestDownloadVerifiesChecksumAndLimit(t *testing.T) {
	payload := bytes.Repeat([]byte("adomnia"), 1000)
	sum := sha256.Sum256(payload)
	checksum := hex.EncodeToString(sum[:])
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write(payload)
		case "/chunked":
			// No Content-Length: only the streaming limit can stop it.
			w.(http.Flusher).Flush()
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	dir := t.TempDir()

	var progress []int64
	destination := filepath.Join(dir, "ok.zip")
	if err := Download(t.Context(), server.Client(), "Go", server.URL+"/ok", destination, strings.ToUpper(checksum), 1<<20, func(n int64) { progress = append(progress, n) }); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(destination); !bytes.Equal(data, payload) {
		t.Fatal("downloaded content differs")
	}
	if len(progress) == 0 || progress[len(progress)-1] != int64(len(payload)) {
		t.Fatalf("progress must end with the full size: %v", progress)
	}

	cases := []struct {
		name, path, checksum, want string
		limit                      int64
		existing                   bool
	}{
		{"bad checksum", "/ok", strings.Repeat("0", 64), "SHA-256", 1 << 20, false},
		{"HTTP error", "/missing", checksum, "HTTP 404", 1 << 20, false},
		{"declared too large", "/ok", checksum, "limit", 10, false},
		{"streamed too large", "/chunked", checksum, "limit", 10, false},
		{"never overwrites", "/ok", checksum, "", 1 << 20, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "archive")
			if tc.existing {
				if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			err := Download(t.Context(), server.Client(), "Go", server.URL+tc.path, target, tc.checksum, tc.limit, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if tc.existing {
				if data, _ := os.ReadFile(target); string(data) != "keep" {
					t.Fatal("an existing file was overwritten")
				}
			}
		})
	}
	if err := Download(t.Context(), server.Client(), "Go", "http://127.0.0.1:1/unreachable", filepath.Join(dir, "x"), checksum, 10, nil); err == nil {
		t.Fatal("an unreachable server must fail")
	}
	if err := Download(t.Context(), server.Client(), "Go", "::bad url", filepath.Join(dir, "y"), checksum, 10, nil); err == nil {
		t.Fatal("an invalid URL must fail")
	}
}

type tarEntry struct {
	header tar.Header
	body   string
}

func writeTar(t *testing.T, path string, entries ...tarEntry) {
	t.Helper()
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	writer := tar.NewWriter(gz)
	for _, entry := range entries {
		header := entry.header
		header.Size = int64(len(entry.body))
		if header.Typeflag != tar.TypeReg {
			header.Size = 0
		}
		header.ModTime = time.Unix(0, 0)
		if err := writer.WriteHeader(&header); err != nil {
			t.Fatal(err)
		}
		if header.Typeflag == tar.TypeReg {
			_, _ = writer.Write([]byte(entry.body))
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buffer.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestExtractTarGzip(t *testing.T) {
	base := t.TempDir()
	archive := filepath.Join(base, "jdk.tar.gz")
	writeTar(t, archive,
		tarEntry{header: tar.Header{Name: "./", Typeflag: tar.TypeDir, Mode: 0o755}},
		tarEntry{header: tar.Header{Name: "jdk/bin/", Typeflag: tar.TypeDir, Mode: 0o755}},
		tarEntry{header: tar.Header{Name: "jdk/bin/java", Typeflag: tar.TypeReg, Mode: 0o755}, body: "java"},
		tarEntry{header: tar.Header{Name: "jdk/release", Typeflag: tar.TypeReg, Mode: 0o644}, body: "JAVA_VERSION=21"},
	)
	destination := filepath.Join(base, "out")
	if err := ExtractArchive(t.Context(), "JDK", archive, destination, 1<<20); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(destination, "jdk", "release")); err != nil || string(data) != "JAVA_VERSION=21" {
		t.Fatalf("release = %q, %v", data, err)
	}

	for name, entries := range map[string][]tarEntry{
		"symlink":  {{header: tar.Header{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}}},
		"too big":  {{header: tar.Header{Name: "big", Typeflag: tar.TypeReg, Mode: 0o644}, body: strings.Repeat("x", 64)}},
		"escaping": {{header: tar.Header{Name: "../evil", Typeflag: tar.TypeReg, Mode: 0o644}, body: "x"}},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "bad.tar.gz")
			writeTar(t, path, entries...)
			if err := ExtractArchive(t.Context(), "JDK", path, filepath.Join(t.TempDir(), "out"), 16); err == nil {
				t.Fatal("expected the archive to be refused")
			}
		})
	}

	notGzip := filepath.Join(base, "plain.tar.gz")
	if err := os.WriteFile(notGzip, []byte("not gzip"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ExtractArchive(t.Context(), "JDK", notGzip, filepath.Join(base, "out2"), 1<<20); err == nil {
		t.Fatal("a corrupt gzip must fail")
	}
	if err := ExtractArchive(t.Context(), "JDK", filepath.Join(base, "missing.tar.gz"), filepath.Join(base, "out3"), 1<<20); err == nil {
		t.Fatal("a missing archive must fail")
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := ExtractArchive(canceled, "JDK", archive, filepath.Join(base, "out4"), 1<<20); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled extraction: err = %v", err)
	}
}

func TestExtractZipLimitsAndSpecialEntries(t *testing.T) {
	base := t.TempDir()
	if err := ExtractArchive(t.Context(), "SDK", filepath.Join(base, "sdk.rar"), filepath.Join(base, "x"), 1); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("unknown format: err = %v", err)
	}

	write := func(name string, build func(*zip.Writer)) string {
		path := filepath.Join(base, name)
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		writer := zip.NewWriter(file)
		build(writer)
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		_ = file.Close()
		return path
	}
	withDir := write("dirs.zip", func(w *zip.Writer) {
		_, _ = w.Create("./")
		_, _ = w.Create("sdk/")
		entry, _ := w.Create("sdk/VERSION")
		_, _ = entry.Write([]byte("go1.27"))
	})
	destination := filepath.Join(base, "dirs")
	if err := ExtractArchive(t.Context(), "SDK", withDir, destination, 1<<20); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(destination, "sdk")); err != nil || !info.IsDir() {
		t.Fatalf("directory entry not created: %v", err)
	}

	symlink := write("link.zip", func(w *zip.Writer) {
		header := &zip.FileHeader{Name: "link"}
		header.SetMode(os.ModeSymlink | 0o777)
		entry, _ := w.CreateHeader(header)
		_, _ = entry.Write([]byte("/etc/passwd"))
	})
	if err := ExtractArchive(t.Context(), "SDK", symlink, filepath.Join(base, "link"), 1<<20); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("symlink: err = %v", err)
	}

	bomb := write("bomb.zip", func(w *zip.Writer) {
		entry, _ := w.Create("big")
		_, _ = entry.Write(bytes.Repeat([]byte("0"), 4096))
	})
	if err := ExtractArchive(t.Context(), "SDK", bomb, filepath.Join(base, "bomb"), 100); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("bomb: err = %v", err)
	}

	corrupt := filepath.Join(base, "corrupt.zip")
	if err := os.WriteFile(corrupt, []byte("PK not really"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ExtractArchive(t.Context(), "SDK", corrupt, filepath.Join(base, "corrupt"), 100); err == nil {
		t.Fatal("a corrupt zip must fail")
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := ExtractArchive(canceled, "SDK", withDir, filepath.Join(base, "canceled"), 1<<20); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: err = %v", err)
	}
}
