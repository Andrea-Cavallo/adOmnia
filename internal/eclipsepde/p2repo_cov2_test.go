package eclipsepde

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ulikunitz/xz"
)

type cov2P2Fetcher struct {
	data map[string][]byte
	errs map[string]error
}

func (f cov2P2Fetcher) fetch(_ context.Context, location string, limit int64) ([]byte, error) {
	if err := f.errs[location]; err != nil {
		return nil, err
	}
	data, ok := f.data[location]
	if !ok {
		return nil, errP2NotFound
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("too large")
	}
	return append([]byte(nil), data...), nil
}

func (f cov2P2Fetcher) download(ctx context.Context, location string, limit int64, destination io.Writer) error {
	data, err := f.fetch(ctx, location, limit)
	if err != nil {
		return err
	}
	_, err = destination.Write(data)
	return err
}

func cov2XZ(t *testing.T, text string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer, err := xz.NewWriter(&buffer)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func cov2ZipBytes(t *testing.T, entry, text string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	writer, err := archive.Create(entry)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

type cov2FailWriter struct{}

func (cov2FailWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestCov2P2HTTPFetcherDownloadOverHTTPAndFile(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write([]byte("hello"))
		case "/missing":
			http.NotFound(w, r)
		case "/broken":
			http.Error(w, "nope", http.StatusInternalServerError)
		case "/big":
			_, _ = w.Write([]byte(strings.Repeat("x", 200)))
		}
	}))
	defer server.Close()
	fetcher := p2HTTPFetcher{client: server.Client()}
	ctx := context.Background()

	data, err := fetcher.fetch(ctx, server.URL+"/ok", 100)
	if err != nil || string(data) != "hello" {
		t.Fatalf("fetch = %q %v", data, err)
	}
	if _, err := fetcher.fetch(ctx, server.URL+"/missing", 100); !errors.Is(err, errP2NotFound) {
		t.Fatalf("404 error = %v", err)
	}
	if _, err := fetcher.fetch(ctx, server.URL+"/broken", 100); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("500 error = %v", err)
	}
	if _, err := fetcher.fetch(ctx, server.URL+"/big", 10); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("oversize error = %v", err)
	}
	if err := fetcher.download(ctx, "ftp://example.test/x", 100, io.Discard); err == nil || !strings.Contains(err.Error(), "only http, https and file") {
		t.Fatalf("unsupported scheme error = %v", err)
	}
	if err := fetcher.download(ctx, "http://[::1", 100, io.Discard); err == nil {
		t.Fatal("invalid URL must fail")
	}
	// file URL served from disk.
	file := filepath.Join(t.TempDir(), "data.txt")
	writeText(t, file, "from disk")
	fileURL := "file://" + filepath.ToSlash(file)
	if data, err := fetcher.fetch(ctx, fileURL, 100); err != nil || string(data) != "from disk" {
		t.Fatalf("file fetch = %q %v", data, err)
	}
	if _, err := fetcher.fetch(ctx, "file://"+filepath.ToSlash(filepath.Join(t.TempDir(), "missing")), 100); !errors.Is(err, errP2NotFound) {
		t.Fatalf("missing file error = %v", err)
	}
	// A directory under a file URL fails on read, not as not-found.
	if err := fetcher.download(ctx, "file://"+filepath.ToSlash(t.TempDir()), 100, io.Discard); err == nil {
		t.Fatal("reading a directory must fail")
	}
}

func TestCov2P2CopyBoundedAndLimited(t *testing.T) {
	if err := copyBounded(io.Discard, strings.NewReader("12345"), 5, "x"); err != nil {
		t.Fatalf("exact limit is fine: %v", err)
	}
	if err := copyBounded(io.Discard, strings.NewReader("123456"), 5, "x"); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("over limit error = %v", err)
	}
	if err := copyBounded(cov2FailWriter{}, strings.NewReader("x"), 5, "x"); err == nil {
		t.Fatal("writer error must propagate")
	}
	if err := copyLimited(filepath.Join(t.TempDir(), "nope"), 5, io.Discard); !errors.Is(err, errP2NotFound) {
		t.Fatalf("missing file = %v", err)
	}
	file := filepath.Join(t.TempDir(), "f.txt")
	writeText(t, file, "abc")
	var out bytes.Buffer
	if err := copyLimited(file, 10, &out); err != nil || out.String() != "abc" {
		t.Fatalf("copyLimited = %q %v", out.String(), err)
	}
}

func TestCov2P2RepositoryURLAndChildURL(t *testing.T) {
	if got := repositoryURL("  https://example.test/repo/  "); got != "https://example.test/repo" {
		t.Fatalf("trimmed = %q", got)
	}
	absDir := t.TempDir()
	if got := repositoryURL(absDir + string(filepath.Separator)); got != "file://"+filepath.ToSlash(filepath.Clean(absDir)) {
		t.Fatalf("local path = %q", got)
	}
	if got := repositoryURL("file:/tmp/repo/"); got != "file:///tmp/repo" {
		t.Fatalf("file: form = %q", got)
	}
	if got := repositoryURL("file:///tmp/repo/"); got != "file:///tmp/repo" {
		t.Fatalf("file:// form = %q", got)
	}

	cases := []struct{ parent, child, want string }{
		{"https://example.test/repo", "https://other.test/x/", "https://other.test/x"},
		{"https://example.test/repo", "file:/tmp/x/", "file:///tmp/x"},
		{"https://example.test/repo", "child", "https://example.test/repo/child"},
		{"https://example.test/repo", "../other", "https://example.test/other"},
		{"https://example.test/repo", "%zz", "https://example.test/repo/%zz"},
		{"http://[::1", "child", "http://[::1/child"},
	}
	for _, tc := range cases {
		if got := childURL(tc.parent, tc.child); got != tc.want {
			t.Errorf("childURL(%q,%q) = %q, want %q", tc.parent, tc.child, got, tc.want)
		}
	}
}

func TestCov2P2XMLDecoders(t *testing.T) {
	if _, err := xmlFromXZ([]byte("not xz"), "x"); err == nil || !strings.Contains(err.Error(), "not valid xz") {
		t.Fatalf("invalid xz error = %v", err)
	}
	compressed := cov2XZ(t, "<repository/>")
	if data, err := xmlFromXZ(compressed, "x"); err != nil || string(data) != "<repository/>" {
		t.Fatalf("xz = %q %v", data, err)
	}
	if _, err := xmlFromJar([]byte("not zip"), "x.xml"); err == nil || !strings.Contains(err.Error(), "not a valid jar") {
		t.Fatalf("invalid jar error = %v", err)
	}
	jar := cov2ZipBytes(t, "content.xml", "<x/>")
	if data, err := xmlFromJar(jar, "content.xml"); err != nil || string(data) != "<x/>" {
		t.Fatalf("jar = %q %v", data, err)
	}
	if _, err := xmlFromJar(cov2ZipBytes(t, "other.xml", "x"), "content.xml"); err == nil || !strings.Contains(err.Error(), "not found in its jar") {
		t.Fatalf("missing entry error = %v", err)
	}
}

func TestCov2P2ReadRepositoryFileVariants(t *testing.T) {
	ctx := context.Background()
	repo := "https://example.test/repo"
	jar := cov2ZipBytes(t, "content.xml", "<from-jar/>")
	// jar first
	f := cov2P2Fetcher{data: map[string][]byte{
		repo + "/content.jar":    jar,
		repo + "/content.xml.xz": cov2XZ(t, "<from-xz/>"),
		repo + "/content.xml":    []byte("<from-xml/>"),
	}}
	data, err := readRepositoryFile(ctx, f, repo, "content")
	if err != nil || string(data) != "<from-jar/>" {
		t.Fatalf("jar = %q %v", data, err)
	}
	// jar missing -> xz
	delete(f.data, repo+"/content.jar")
	data, err = readRepositoryFile(ctx, f, repo, "content")
	if err != nil || string(data) != "<from-xz/>" {
		t.Fatalf("xz = %q %v", data, err)
	}
	// jar and xz missing -> xml
	delete(f.data, repo+"/content.xml.xz")
	data, err = readRepositoryFile(ctx, f, repo, "content")
	if err != nil || string(data) != "<from-xml/>" {
		t.Fatalf("xml = %q %v", data, err)
	}
	// jar invalid (non-not-found error propagates)
	badJar := cov2P2Fetcher{data: map[string][]byte{repo + "/content.jar": []byte("bad")}}
	if _, err := readRepositoryFile(ctx, badJar, repo, "content"); err == nil || !strings.Contains(err.Error(), "not a valid jar") {
		t.Fatalf("bad jar error = %v", err)
	}
	// xz invalid propagates
	badXZ := cov2P2Fetcher{data: map[string][]byte{repo + "/content.xml.xz": []byte("bad")}}
	if _, err := readRepositoryFile(ctx, badXZ, repo, "content"); err == nil || !strings.Contains(err.Error(), "not valid xz") {
		t.Fatalf("bad xz error = %v", err)
	}
	// transport error other than not found propagates at each variant
	boom := errors.New("boom")
	for _, key := range []string{"/content.jar", "/content.xml.xz", "/content.xml"} {
		fail := cov2P2Fetcher{
			data: map[string][]byte{
				repo + "/content.jar":    jar,
				repo + "/content.xml.xz": cov2XZ(t, "<x/>"),
				repo + "/content.xml":    []byte("<x/>"),
			},
			errs: map[string]error{repo + key: boom},
		}
		if key != "/content.jar" {
			delete(fail.data, repo+"/content.jar")
		}
		if key == "/content.xml" {
			delete(fail.data, repo+"/content.xml.xz")
		}
		if _, err := readRepositoryFile(ctx, fail, repo, "content"); !errors.Is(err, boom) {
			t.Fatalf("error for %s = %v", key, err)
		}
	}
	// nothing there -> errP2NotFound
	if _, err := readRepositoryFile(ctx, cov2P2Fetcher{}, repo, "content"); !errors.Is(err, errP2NotFound) {
		t.Fatalf("missing repo error = %v", err)
	}
}

func TestCov2P2CompositeChildren(t *testing.T) {
	if _, _, err := compositeChildren([]byte("<broken")); err == nil {
		t.Fatal("malformed composite must fail")
	}
	children, atomic, err := compositeChildren([]byte(`<repository>
<properties><property name="p2.atomic.composite.loading" value="TRUE"/></properties>
<children><child location="a"/><child location=""/><child location="b"/></children>
</repository>`))
	if err != nil || !atomic || strings.Join(children, ",") != "a,b" {
		t.Fatalf("children=%v atomic=%v err=%v", children, atomic, err)
	}
	children, atomic, err = compositeChildren([]byte(`<repository><properties><property name="p2.atomic.composite.loading" value="false"/></properties><children><child location="c"/></children></repository>`))
	if err != nil || atomic || strings.Join(children, ",") != "c" {
		t.Fatalf("children=%v atomic=%v err=%v", children, atomic, err)
	}
}

func TestCov2P2WalkSimpleAndComposite(t *testing.T) {
	ctx := context.Background()
	root := "https://example.test/repo"
	var visited []string
	simple := cov2P2Fetcher{data: map[string][]byte{
		root + "/content.xml": []byte("<simple/>"),
	}}
	problems, err := walkP2Repository(ctx, simple, root, "Content", func(repo string, data []byte) error {
		visited = append(visited, repo+":"+string(data))
		return nil
	})
	if err != nil || len(problems) != 0 || len(visited) != 1 || visited[0] != root+":<simple/>" {
		t.Fatalf("simple: visited=%v problems=%v err=%v", visited, problems, err)
	}

	// Visit callback error propagates.
	sentinel := errors.New("visit failed")
	if _, err := walkP2Repository(ctx, simple, root, "Content", func(string, []byte) error { return sentinel }); !errors.Is(err, sentinel) {
		t.Fatalf("visit error = %v", err)
	}

	// Composite with a relative child, non-atomic: missing child is skipped and recorded.
	comp := cov2P2Fetcher{data: map[string][]byte{
		root + "/compositeContent.xml": []byte(`<repository><children><child location="good"/><child location="missing"/></children></repository>`),
		root + "/good/content.xml":     []byte("<good/>"),
	}}
	visited = nil
	problems, err = walkP2Repository(ctx, comp, root, "Content", func(repo string, data []byte) error {
		visited = append(visited, repo+":"+string(data))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(visited) != 1 || visited[0] != root+"/good:<good/>" {
		t.Fatalf("visited = %v", visited)
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "skipped repository") || !strings.Contains(problems[0], "not a p2 repository") {
		t.Fatalf("problems = %v", problems)
	}

	// Atomic composite: missing child fails everything.
	atomic := cov2P2Fetcher{data: map[string][]byte{
		root + "/compositeContent.xml": []byte(`<repository><properties><property name="p2.atomic.composite.loading" value="true"/></properties><children><child location="missing"/></children></repository>`),
	}}
	if _, err := walkP2Repository(ctx, atomic, root, "Content", func(string, []byte) error { return nil }); err == nil || !strings.Contains(err.Error(), "not a p2 repository") {
		t.Fatalf("atomic error = %v", err)
	}

	// Malformed composite XML fails.
	badComp := cov2P2Fetcher{data: map[string][]byte{root + "/compositeContent.xml": []byte("<bad")}}
	if _, err := walkP2Repository(ctx, badComp, root, "Content", func(string, []byte) error { return nil }); err == nil {
		t.Fatal("malformed composite must fail")
	}

	// Transport error on composite fails.
	boom := errors.New("boom")
	failComp := cov2P2Fetcher{errs: map[string]error{root + "/compositeContent.jar": boom}}
	if _, err := walkP2Repository(ctx, failComp, root, "Content", func(string, []byte) error { return nil }); !errors.Is(err, boom) {
		t.Fatalf("composite transport error = %v", err)
	}

	// Complete miss names the repository error.
	if problems, err := walkP2Repository(ctx, cov2P2Fetcher{}, root, "Artifacts", func(string, []byte) error { return nil }); err == nil || len(problems) != 0 || !strings.Contains(err.Error(), "no artifacts.jar") {
		t.Fatalf("missing repo = %v %v", problems, err)
	}

	// Nested composites beyond maxP2CompositeDepth fail.
	deep := cov2P2Fetcher{data: map[string][]byte{}}
	base := root
	for i := 0; i <= maxP2CompositeDepth+1; i++ {
		next := fmt.Sprintf("c%d", i)
		deep.data[base+"/compositeContent.xml"] = []byte(`<repository><properties><property name="p2.atomic.composite.loading" value="true"/></properties><children><child location="` + next + `"/></children></repository>`)
		base = childURL(base, next)
	}
	if _, err := walkP2Repository(ctx, deep, root, "Content", func(string, []byte) error { return nil }); err == nil || !strings.Contains(err.Error(), "nested too deeply") {
		t.Fatalf("deep error = %v", err)
	}

	// Composite cycle does not loop forever (visited map).
	cycle := cov2P2Fetcher{data: map[string][]byte{
		root + "/compositeContent.xml": []byte(`<repository><children><child location="."/></children></repository>`),
	}}
	if _, err := walkP2Repository(ctx, cycle, root, "Content", func(string, []byte) error { return nil }); err != nil {
		t.Fatalf("cycle error = %v", err)
	}
}

func TestCov2P2HTTPFetcherLocalRepoWalk(t *testing.T) {
	// Exercise the real file-backed fetcher against a local composite repository.
	repo := writeFakeP2Repository(t, "")
	var seen []string
	problems, err := walkP2Repository(context.Background(), newP2Fetcher(), "file://"+filepath.ToSlash(repo), "Content", func(repository string, data []byte) error {
		seen = append(seen, repository)
		if !strings.Contains(string(data), "repository") {
			return errors.New("unexpected content")
		}
		return nil
	})
	if err != nil || len(problems) != 0 || len(seen) != 1 {
		t.Fatalf("seen=%v problems=%v err=%v", seen, problems, err)
	}
	// Remove the child's content so the walk reports a missing repository.
	child := filepath.Join(repo, "child")
	if err := os.Remove(filepath.Join(child, "content.jar")); err != nil {
		t.Fatal(err)
	}
	problems, err = walkP2Repository(context.Background(), newP2Fetcher(), "file://"+filepath.ToSlash(repo), "Content", func(string, []byte) error { return nil })
	if err != nil || len(problems) != 1 || !strings.Contains(problems[0], "not a p2 repository") {
		t.Fatalf("missing content problems=%v err=%v", problems, err)
	}
}
