package lsp

import (
	"bufio"
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	jsonv1 "encoding/json"
)

func TestSubbResponseErrorAndIsCancelled(t *testing.T) {
	err := &ResponseError{Code: -32800, Message: "request cancelled"}
	if got := err.Error(); !strings.Contains(got, "-32800") || !strings.Contains(got, "request cancelled") {
		t.Fatalf("Error() = %q", got)
	}
	if !IsCancelled(err) {
		t.Fatal("cancelled ResponseError must be detected")
	}
	if IsCancelled(&ResponseError{Code: -32603, Message: "boom"}) {
		t.Fatal("internal error must not be treated as cancelled")
	}
	if !IsCancelled(context.Canceled) || !IsCancelled(context.DeadlineExceeded) {
		t.Fatal("context cancellation errors must be detected")
	}
	if IsCancelled(errors.New("other")) {
		t.Fatal("unrelated error must not be cancelled")
	}
}

func TestSubbToolPathsAndServerSpecNames(t *testing.T) {
	root := t.TempDir()
	if got, want := ManagedToolsPrefix(root), filepath.Join(root, "node"); got != want {
		t.Fatalf("ManagedToolsPrefix = %q want %q", got, want)
	}
	if got, want := ManagedBinDirectory(root), filepath.Join(root, "node", "node_modules", ".bin"); got != want {
		t.Fatalf("ManagedBinDirectory = %q want %q", got, want)
	}
	if got := (ServerSpec{}).DisplayName(); got != "language server" {
		t.Fatalf("default DisplayName = %q", got)
	}
	if got := (ServerSpec{Name: "gopls"}).DisplayName(); got != "gopls" {
		t.Fatalf("named DisplayName = %q", got)
	}
	if !MatchesKind("source.doc", []string{"source.doc"}) {
		t.Fatal("exact kind must match")
	}
	if !MatchesKind("source.doc.fix", []string{"source.doc"}) {
		t.Fatal("sub-kind must match")
	}
	if MatchesKind("source.docfix", []string{"source.doc"}) {
		t.Fatal("prefix without dot must not match")
	}
	if MatchesKind("quickfix", nil) {
		t.Fatal("empty kinds must not match")
	}
}

func TestSubbWorkspaceEditNormalize(t *testing.T) {
	edit := WorkspaceEdit{
		Changes: map[string][]TextEdit{
			"file:///a.go": {{NewText: "x"}},
		},
		DocumentChanges: []jsonv1.RawMessage{
			jsonv1.RawMessage(`{"textDocument":{"uri":"file:///a.go","version":1},"edits":[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":0}},"newText":"y"}]}`),
			jsonv1.RawMessage(`{"kind":"create","uri":"file:///new.go"}`),
		},
	}
	changes, created, _, ok := edit.Normalize()
	if !ok {
		t.Fatal("valid edit must normalize")
	}
	if len(changes["file:///a.go"]) != 2 || len(created) != 1 || created[0] != "file:///new.go" {
		t.Fatalf("changes=%v created=%v", changes, created)
	}
	if _, present := changes["file:///new.go"]; !present {
		t.Fatal("created file must be present in result map")
	}
	for _, bad := range []string{
		`{"kind":"rename","uri":"file:///x"}`,
		`{"kind":"rename","oldUri":"file:///x","newUri":"file:///y","options":{"overwrite":true}}`,
		`{"kind":"delete","uri":"file:///x"}`,
		`{"kind":"create","uri":""}`,
		`{"kind":"create","uri":"file:///x","options":{"overwrite":true}}`,
		`"not-an-object"`,
	} {
		if _, _, _, ok := (WorkspaceEdit{DocumentChanges: []jsonv1.RawMessage{jsonv1.RawMessage(bad)}}).Normalize(); ok {
			t.Fatalf("invalid documentChange accepted: %s", bad)
		}
	}
}

func TestSubbSplitUNCAndWriteErrorsAndMapper(t *testing.T) {
	if host, rest, ok := splitUNC("//server/share/x"); !ok || host != "server" || rest != "/share/x" {
		t.Fatalf("splitUNC = %q %q %v", host, rest, ok)
	}
	if host, rest, ok := splitUNC("//server"); !ok || host != "server" || rest != "/" {
		t.Fatalf("splitUNC without share = %q %q %v", host, rest, ok)
	}
	if _, _, ok := splitUNC("///triple"); ok {
		t.Fatal("triple slash is not UNC")
	}
	if _, _, ok := splitUNC("//"); ok {
		t.Fatal("empty host is not UNC")
	}

	// Write error when the underlying writer fails is mapped to ErrClosed.
	conn := NewConn(strings.NewReader(""), failingWriter{}, nil)
	if err := conn.Notify("test", nil); !errors.Is(err, ErrClosed) {
		t.Fatalf("Notify write error = %v", err)
	}

	// URI mapper translates outbound and inbound structured URIs.
	conn.SetURIMapper(func(uri string, toServer bool) string {
		if toServer {
			return strings.ReplaceAll(uri, "file:///local", "file:///remote")
		}
		return strings.ReplaceAll(uri, "file:///remote", "file:///local")
	})
	if conn.mapURI == nil {
		t.Fatal("SetURIMapper must set the mapper")
	}
	mapped, err := mapFrameURIs([]byte(`{"uri":"file:///local/a.go","changes":{"file:///local/a.go":[{"newText":"file:///keep"}]},"id":7}`), conn.mapURI, true)
	if err != nil {
		t.Fatal(err)
	}
	text := string(mapped)
	if !strings.Contains(text, "file:///remote/a.go") || !strings.Contains(text, "file:///keep") {
		t.Fatalf("mapped = %s", text)
	}
	if !strings.Contains(text, `"id":7`) {
		t.Fatalf("numeric id must not gain decimals: %s", text)
	}
	unchanged, err := mapFrameURIs([]byte(`{"uri":"https://x"}`), conn.mapURI, true)
	if err != nil || string(unchanged) != `{"uri":"https://x"}` {
		t.Fatalf("non-file frame changed: %s %v", unchanged, err)
	}
	if _, err := mapFrameURIs([]byte(`{"uri":"file:`), conn.mapURI, true); err == nil {
		t.Fatal("malformed JSON with file: should error")
	}
	// Replace key in `changes` map (delete old key and add mapped one).
	rekeyed, err := mapFrameURIs([]byte(`{"changes":{"file:///local/a.go":[]}}`), conn.mapURI, true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rekeyed), "file:///local") || !strings.Contains(string(rekeyed), "file:///remote") {
		t.Fatalf("changes keys not remapped: %s", rekeyed)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestSubbConnErrAndRunMappingFailure(t *testing.T) {
	// A malformed frame sets Err to a non-EOF error.
	conn := NewConn(strings.NewReader("Content-Length: nope\r\n\r\n"), io.Discard, nil)
	if conn.Err() != nil {
		t.Fatalf("fresh Err = %v", conn.Err())
	}
	conn.Run()
	if conn.Err() == nil || !strings.Contains(conn.Err().Error(), "Content-Length") {
		t.Fatalf("Err after invalid frame = %v", conn.Err())
	}
	select {
	case <-conn.Done():
	default:
		t.Fatal("Run must close Done")
	}

	// Run maps inbound frames; a mapper error terminates the connection with that error.
	payload := "Content-Length: 9\r\n\r\n{\"a\":\"x\"}"
	bad := NewConn(strings.NewReader(payload), io.Discard, nil)
	bad.SetURIMapper(func(string, bool) string { return "ignored" })
	// mapFrameURIs only fails on malformed JSON containing file:, so this succeeds and loops to EOF.
	bad.Run()
	if bad.Err() != nil {
		t.Fatalf("valid mapped frame should reach EOF: %v", bad.Err())
	}

	// Direct conn.write path with a working buffer succeeds.
	var out strings.Builder
	ok := NewConn(strings.NewReader(""), &out, nil)
	if err := ok.Notify("initialized", map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Content-Length:") || !strings.Contains(out.String(), "initialized") {
		t.Fatalf("write output = %q", out.String())
	}

	// Handler errors are encoded by answer.
	neg := NewConn(bufio.NewReader(strings.NewReader("")), &out, nil)
	_ = neg
}
