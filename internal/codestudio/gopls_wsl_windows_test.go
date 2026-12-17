package codestudio

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Set ADOMNIA_TEST_WSL_ROOT to a writable WSL UNC directory with Go and gopls in the distro.
func TestWSLGopls(t *testing.T) {
	base := os.Getenv("ADOMNIA_TEST_WSL_ROOT")
	if base == "" {
		t.Skip("set ADOMNIA_TEST_WSL_ROOT")
	}
	root, err := os.MkdirTemp(base, "Go project #356 ")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	if err := os.Mkdir(filepath.Join(root, "local"), 0700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"go.mod":            "module example.test/wsl\n\ngo 1.18\n\nrequire example.test/local v0.0.0\nreplace example.test/local => ./local\n",
		"main.go":           "package main\nimport \"example.test/local\"\nfunc main(){ platform(); local.Check() }\n",
		"native_linux.go":   "//go:build linux\n\npackage main\nfunc platform(){}\n",
		"local/go.mod":      "module example.test/local\n\ngo 1.18\n",
		"local/check.go":    "package local\nfunc Check(){}\n",
		"native_windows.go": "package main\nfunc platform(){}\n",
	}
	if os.Getenv("ADOMNIA_TEST_WSL_CGO") == "1" {
		files["bridge.go"] = "package main\nvar _ = nativeValue()\n"
		files["native_cgo.go"] = "//go:build linux && cgo\n\npackage main\n/* static int value(void) { return 7; } */\nimport \"C\"\nfunc nativeValue() int {return int(C.value())}\n"
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
	}
	recorder := &eventRecorder{}
	service := NewService(&memoryStore{}, recorder.record)
	defer service.Shutdown()
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.StartLanguageServer(id, LanguageServerSettings{}); err == nil {
		t.Fatal("untrusted launch")
	}
	if _, err = service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	info, err := service.DetectGopls(id)
	if os.Getenv("ADOMNIA_TEST_WSL_MISSING") == "1" {
		if err != nil || info.Available || info.Source != "wsl" || !strings.Contains(info.Error, "gopls missing") {
			t.Fatalf("missing server: %+v %v", info, err)
		}
		if _, err = service.StartLanguageServer(id, LanguageServerSettings{}); err == nil {
			t.Fatal("unexpected fallback to Windows")
		}
		return
	}
	if err != nil || !info.Available || info.Source != "wsl" {
		t.Fatalf("detect: %+v %v", info, err)
	}
	t.Logf("Linux gopls: %+v", info)
	if _, err = service.StartLanguageServer(id, LanguageServerSettings{}); err != nil {
		t.Fatal(err)
	}
	doc, err := service.OpenDocument(id, "main.go")
	if err != nil {
		t.Fatal(err)
	}
	key := string(doc.Document.ID)
	line, col := positionOf(t, doc.Content, "platform", 1)
	locs, err := service.Locations(context.Background(), id, key, "definition", line, col)
	if err != nil || len(locs) != 1 || locs[0].RelativePath != "native_linux.go" {
		logs, _ := service.LanguageServerLog(id)
		t.Fatalf("definition: %+v %v %v", locs, err, logs)
	}
	if _, err = service.RestartLanguageServer(id, LanguageServerSettings{}); err != nil {
		t.Fatal(err)
	}
	line, col = positionOf(t, doc.Content, "Check", 1)
	locs, err = service.Locations(context.Background(), id, key, "definition", line, col)
	if err != nil || len(locs) != 1 || locs[0].RelativePath != "local/check.go" {
		t.Fatalf("local module after restart: %+v %v", locs, err)
	}
	if os.Getenv("ADOMNIA_TEST_WSL_CGO") == "1" {
		cdoc, err := service.OpenDocument(id, "bridge.go")
		if err != nil {
			t.Fatal(err)
		}
		line, col = positionOf(t, cdoc.Content, "nativeValue", 1)
		locs, err = service.Locations(context.Background(), id, string(cdoc.Document.ID), "definition", line, col)
		if err != nil || len(locs) != 1 || locs[0].RelativePath != "native_cgo.go" {
			t.Fatalf("cgo definition: %+v %v", locs, err)
		}
	}
	if err = service.UpdateDocumentBuffer(id, key, 2, strings.Replace(doc.Content, "platform", "missingSymbol", 1)); err != nil {
		t.Fatal(err)
	}
	recorder.waitFor(t, 30*time.Second, func(event EventEnvelope) bool {
		r, ok := event.Payload.(DiagnosticsReport)
		return ok && r.RelativePath == "main.go" && r.DocumentID == doc.Document.ID && len(r.Diagnostics) > 0 && strings.Contains(r.Diagnostics[0].Message, "missingSymbol")
	})
	if err = service.StopLanguageServer(id); err != nil {
		t.Fatal(err)
	}
}
