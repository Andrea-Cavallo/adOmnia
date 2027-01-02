package milk

import (
	"context"
	jsonv1 "encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCovMilkReadTextFileValidatesPathsAndFileTypes(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "ok.txt"), []byte("plain text"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "binary.dat"), []byte{'a', 0, 'b'}, 0o600); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(NewSettingsStore(t.TempDir()))
	manager.rootBySession["session"] = root
	manager.rootBySession["missing-root"] = filepath.Join(root, "absent")
	handler := &handler{manager: manager}

	for _, tc := range []struct {
		name    string
		request string
		want    string
	}{
		{name: "malformed request", request: `{`, want: "invalid fs/read_text_file request"},
		{name: "negative line", request: `{"sessionId":"session","path":"ok.txt","line":-1}`, want: "must not be negative"},
		{name: "negative limit", request: `{"sessionId":"session","path":"ok.txt","limit":-1}`, want: "must not be negative"},
		{name: "unavailable root", request: `{"sessionId":"missing-root","path":"ok.txt"}`, want: "project root is not available"},
		{name: "empty path", request: `{"sessionId":"session","path":"  "}`, want: "file path is required"},
		{name: "missing file", request: `{"sessionId":"session","path":"missing.txt"}`, want: "path leaves the project through a symlink"},
		{name: "directory", request: `{"sessionId":"session","path":"."}`, want: "not a regular readable file"},
		{name: "binary file", request: `{"sessionId":"session","path":"binary.dat"}`, want: "binary file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := handler.readTextFile(context.Background(), jsonv1.RawMessage(tc.request)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("readTextFile() error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestCovMilkReadTextFileReportsLineRangePastEOF(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "lines.txt"), []byte("one\ntwo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(NewSettingsStore(t.TempDir()))
	manager.rootBySession["session"] = root
	handler := &handler{manager: manager}

	result, err := handler.readTextFile(context.Background(), jsonv1.RawMessage(`{"sessionId":"session","path":"lines.txt","line":20,"limit":2}`))
	if err != nil {
		t.Fatal(err)
	}
	response := result.(map[string]any)
	if response["content"] != "" {
		t.Fatalf("content = %q, want empty slice past EOF", response["content"])
	}
	meta := response["_meta"].(map[string]any)["adomnia"].(map[string]bool)
	if !meta["truncated"] {
		t.Fatal("line range past EOF was not reported as truncated")
	}
}

func TestCovMilkSelectFileLinesEnforcesDefaultLineCap(t *testing.T) {
	text := strings.Repeat("line\n", maxACPReadLines+1)
	selected, truncated := selectFileLines(text, 1, 0)
	if !truncated {
		t.Fatal("default line cap did not report truncation")
	}
	if got := strings.Count(selected, "\n"); got != maxACPReadLines {
		t.Fatalf("selected %d lines, want %d", got, maxACPReadLines)
	}

	selected, truncated = selectFileLines("one\ntwo\n", 20, 1)
	if selected != "" || !truncated {
		t.Fatalf("selectFileLines() past EOF = %q, %v", selected, truncated)
	}
}
