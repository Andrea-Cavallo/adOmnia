package client

import (
	"encoding/json/v2"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/sdk"
)

func openSSHLanguagesTrustedSession(t *testing.T, manager *Manager, root string) *remoteSession {
	t.Helper()
	raw, err := manager.call(t.Context(), "conn", "OpenProject", root)
	if err != nil {
		t.Fatal(err)
	}
	var opened struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &opened); err != nil {
		t.Fatal(err)
	}
	if opened.ID == "" {
		t.Fatalf("OpenProject returned %s", raw)
	}
	if _, err := manager.call(t.Context(), "conn", "SetToolAuthorization", opened.ID, true); err != nil {
		t.Fatal(err)
	}
	session := &remoteSession{
		root:      root,
		remoteID:  opened.ID,
		docs:      map[string]remoteDocument{},
		terminals: map[string]remoteTerminal{},
		trusted:   true,
		runs:      map[string]string{},
		work:      map[string]remoteWork{},
	}
	manager.mu.Lock()
	manager.conns["conn"].sessions[tunnelSession] = session
	manager.mu.Unlock()
	return session
}

func TestSSHLanguagesServerToolsRequireAnOpenRemoteSession(t *testing.T) {
	t.Setenv("PATH", os.Getenv("PATH")) // the in-process helper adopts the PATH of a login shell: undo it
	manager, _ := localHelper(t)
	for _, test := range []struct {
		sessionID string
		code      string
	}{{"local", CodeUnsupported}, {"ssh~conn~missing", CodeDisconnected}} {
		_, err := manager.ServerTools(t.Context(), test.sessionID)
		var apiErr *Error
		if !errors.As(err, &apiErr) || apiErr.Code != test.code {
			t.Errorf("ServerTools(%q) = %v", test.sessionID, err)
		}
	}

	openSSHLanguagesTrustedSession(t, manager, t.TempDir())
	tools, err := manager.ServerTools(t.Context(), tunnelSession)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 4 {
		t.Fatalf("tools = %+v", tools)
	}
}

func TestSSHLanguagesSetServerToolPersistsAndRollsBack(t *testing.T) {
	t.Setenv("PATH", os.Getenv("PATH"))
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	gitPath, err = filepath.Abs(gitPath)
	if err != nil {
		t.Fatal(err)
	}
	manager, _ := localHelper(t)
	manager.Store = NewStore(t.TempDir())
	session := openSSHLanguagesTrustedSession(t, manager, t.TempDir())
	if err := manager.pushTools(t.Context(), "conn", session.remoteID); err != nil {
		t.Fatal(err)
	}
	if err := manager.Store.SetToolOverrides("conn", map[string]string{"git": gitPath}); err != nil {
		t.Fatal(err)
	}
	if err := manager.pushTools(t.Context(), "conn", session.remoteID); err != nil {
		t.Fatal(err)
	}

	if _, err := manager.SetServerTool(t.Context(), tunnelSession, "git", gitPath); err != nil {
		t.Fatal(err)
	}
	saved, err := manager.Store.ToolOverrides("conn")
	if err != nil || saved["git"] != gitPath {
		t.Fatalf("saved overrides = %v, %v", saved, err)
	}

	missing := filepath.Join(t.TempDir(), sdk.ExecutableName("git"))
	_, err = manager.SetServerTool(t.Context(), tunnelSession, "git", missing)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != CodeInvalidTool {
		t.Fatalf("missing tool = %v", err)
	}
	saved, err = manager.Store.ToolOverrides("conn")
	if err != nil || saved["git"] != gitPath {
		t.Fatalf("rollback overrides = %v, %v", saved, err)
	}

	if _, err := manager.SetServerTool(t.Context(), tunnelSession, "git", " "); err != nil {
		t.Fatal(err)
	}
	saved, err = manager.Store.ToolOverrides("conn")
	if err != nil || len(saved) != 0 {
		t.Fatalf("cleared overrides = %v, %v", saved, err)
	}
}
