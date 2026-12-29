package copilot

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

// Split so the repository never contains a contiguous credential-shaped string:
// GitHub push protection treats test fixtures as leaked secrets otherwise.
const (
	fakeAWSKey   = "AKIA" + "IOSFODNN7EXAMPLE"
	fakeJWTValue = "ey" + "JhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U"
)

// The Copilot language server is a cloud service: unsaved buffers must never
// carry a recognizable token, even when the file itself is allowed.
func TestDocumentBuffersAreRedactedBeforeSync(t *testing.T) {
	root := t.TempDir()
	manager := NewManager(NewSettingsStore(t.TempDir()), NewInstaller(t.TempDir()))
	uri := lsp.FileURI(root + "/main.go")
	text := "package main\n\nconst awsKey = \"" + fakeAWSKey + "\"\nvar jwt = \"" + fakeJWTValue + "\"\n"
	manager.DocumentOpened(OpenedDocument{ID: "doc-1", URI: uri, Root: root, RootName: "demo", RelativePath: "main.go", LanguageID: "go", Text: text})

	tracked := manager.documents[uri]
	if tracked == nil {
		t.Fatal("document not tracked")
	}
	if strings.Contains(tracked.redactedText(), fakeAWSKey) || strings.Contains(tracked.redactedText(), fakeJWTValue[:20]) {
		t.Fatalf("secret reached the synchronized buffer: %q", tracked.redactedText())
	}
	if len(tracked.redactedText()) != len(text) || strings.Count(tracked.redactedText(), "\n") != strings.Count(text, "\n") {
		t.Fatalf("mask changed positions: %q", tracked.redactedText())
	}

	changed := "package main\n\nconst password = \"another-secret-value\"\n"
	manager.DocumentChanged("doc-1", 2, changed)
	tracked = manager.documents[uri]
	if strings.Contains(tracked.redactedText(), "another-secret-value") {
		t.Fatalf("changed buffer leaked a secret: %q", tracked.redactedText())
	}
}

// Without activation every AI service must stay idle: no resolver, no process.
func TestDisabledManagerDoesNotStart(t *testing.T) {
	manager := NewManager(NewSettingsStore(t.TempDir()), NewInstaller(t.TempDir()))
	if manager.Settings().Enabled {
		t.Fatal("Copilot is enabled by default")
	}
	if err := manager.Start(); err != nil {
		t.Fatal(err)
	}
	if manager.current != nil {
		t.Fatal("disabled Copilot started a process")
	}
	if manager.Status().State != StateDisabled {
		t.Fatalf("unexpected state: %s", manager.Status().State)
	}
}

// Enabled Copilot still waits for a Code Studio project: no workspace, no process (PERF-5.1).
func TestEnabledManagerWaitsForWorkspace(t *testing.T) {
	manager := NewManager(NewSettingsStore(t.TempDir()), NewInstaller(t.TempDir()))
	manager.settings.Enabled = true
	if err := manager.Start(); err != nil {
		t.Fatal(err)
	}
	if manager.current != nil || manager.launching {
		t.Fatal("Copilot started without an active workspace")
	}
}

// Every way a buffer reaches the server (opened before the start, opened after it, changed) masks it.
func TestServerNeverReceivesSecrets(t *testing.T) {
	root := t.TempDir()
	manager := newFakeManager(t, DefaultProfile())
	manager.root = root
	text := "package main\n\nconst awsKey = \"" + fakeAWSKey + "\"\n"
	open := func(name string) {
		manager.DocumentOpened(OpenedDocument{ID: name, URI: lsp.FileURI(filepath.Join(root, name)), Root: root, RootName: "demo", RelativePath: name, LanguageID: "go", Text: text})
	}
	open("before.go")
	if err := manager.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return manager.Status().State == StateReady }, "copilot ready")
	open("after.go")
	manager.DocumentChanged("after.go", 2, text+"// changed\n")
	received := func() string { return strings.Join(manager.Log(), "\n") }
	waitFor(t, func() bool { return strings.Count(received(), "MASKED") == 3 || strings.Contains(received(), "LEAKED") }, "three masked buffers")
	if strings.Contains(received(), "LEAKED") {
		t.Fatalf("a secret reached the server:\n%s", received())
	}
}
