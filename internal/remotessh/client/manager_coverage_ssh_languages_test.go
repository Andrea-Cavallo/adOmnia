package client

import (
	"encoding/json/jsontext"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

func TestSSHLanguagesConnectionIdentityIncludesTheVerifiedHostKey(t *testing.T) {
	effective := Effective{User: "dev", HostName: "example.test", Port: 2222}
	key := HostKey{Fingerprint: "SHA256:first"}
	id := connectionID(effective, key)
	if len(id) != 12 || id != connectionID(effective, key) {
		t.Fatalf("connection id = %q", id)
	}
	if hostKeyTarget(effective) != "dev@example.test:2222" {
		t.Fatalf("host key target = %q", hostKeyTarget(effective))
	}
	for _, other := range []struct {
		effective Effective
		key       HostKey
	}{
		{effective, HostKey{Fingerprint: "SHA256:second"}},
		{Effective{User: "root", HostName: "example.test", Port: 2222}, key},
		{Effective{User: "dev", HostName: "other.test", Port: 2222}, key},
		{Effective{User: "dev", HostName: "example.test", Port: 2223}, key},
	} {
		if connectionID(other.effective, other.key) == id {
			t.Errorf("identity collision for %+v %+v", other.effective, other.key)
		}
	}
}

func TestSSHLanguagesHostKeyCacheIsScopedAndRevocable(t *testing.T) {
	manager := NewManager(nil, nil, nil)
	effective := Effective{User: "dev", HostName: "example.test", Port: 2222}
	if _, ok := manager.cachedHostKey(effective); ok {
		t.Fatal("empty cache returned a key")
	}
	key := HostKey{Fingerprint: "SHA256:first"}
	manager.cacheHostKey(effective, key)
	if got, ok := manager.cachedHostKey(effective); !ok || got.Fingerprint != key.Fingerprint {
		t.Fatalf("cached key = %+v, %v", got, ok)
	}
	other := effective
	other.Port = 2223
	if _, ok := manager.cachedHostKey(other); ok {
		t.Fatal("key leaked to another port")
	}
	manager.forgetHostKey(effective)
	if _, ok := manager.cachedHostKey(effective); ok {
		t.Fatal("forgotten key is still cached")
	}
}

func TestSSHLanguagesForwardEventDropsStaleAndUnknownSessions(t *testing.T) {
	var events []map[string]any
	manager := NewManager(nil, nil, func(name string, payload any) {
		if name == "code-studio:event" {
			events = append(events, payload.(map[string]any))
		}
	})
	session := &remoteSession{
		remoteID:  "remote",
		docs:      map[string]remoteDocument{},
		terminals: map[string]remoteTerminal{},
		runs:      map[string]string{},
		work:      map[string]remoteWork{},
	}
	manager.conns["conn"] = &entry{conn: &Conn{generation: 2}, sessions: map[string]*remoteSession{"ssh~conn~session": session}}
	frame := func(sessionID, state string) protocol.Frame {
		payload := `{"type":"lsp.status","sessionId":"` + sessionID + `","resourceId":"","payload":{"sessionId":"` + sessionID + `","language":"go","state":"` + state + `"}}`
		return protocol.Frame{Payload: jsontext.Value(payload)}
	}

	manager.forwardEvent("conn", 1, frame("remote", "running"))
	manager.forwardEvent("conn", 2, frame("unknown", "running"))
	if len(events) != 0 || len(session.servers) != 0 {
		t.Fatalf("stale or unknown event leaked: %v, servers = %v", events, session.servers)
	}

	manager.forwardEvent("conn", 2, frame("remote", "running"))
	if len(events) != 1 || !session.servers["go"] {
		t.Fatalf("running event = %v, servers = %v", events, session.servers)
	}
	if events[0]["sessionId"] != "ssh~conn~session" {
		t.Fatalf("event session was not rewritten: %v", events[0])
	}
	payload := events[0]["payload"].(map[string]any)
	if payload["sessionId"] != "ssh~conn~session" || payload["language"] != "go" {
		t.Fatalf("event payload = %v", payload)
	}

	manager.forwardEvent("conn", 2, frame("remote", "stopped"))
	if len(events) != 2 {
		t.Fatalf("stopped event was not emitted: %v", events)
	}
	if _, ok := session.servers["go"]; ok {
		t.Fatal("stopped language server is still tracked")
	}
}

func TestSSHLanguagesManagerStatusesAreSortedAndUnknownIsClosed(t *testing.T) {
	manager := NewManager(nil, nil, nil)
	for id, roots := range map[string][]string{"b": {"/b"}, "a": {"/z", "/a"}} {
		logs := &LogRing{}
		logs.Add("diagnostic")
		sessions := map[string]*remoteSession{}
		for _, root := range roots {
			sessions["ssh~"+id+root] = &remoteSession{root: root}
		}
		manager.conns[id] = &entry{status: Status{ConnectionID: id}, logs: logs, sessions: sessions}
	}
	statuses := manager.Statuses()
	if len(statuses) != 2 || statuses[0].ConnectionID != "a" || statuses[1].ConnectionID != "b" {
		t.Fatalf("statuses = %+v", statuses)
	}
	if got := strings.Join(statuses[0].Roots, ","); got != "/a,/z" {
		t.Fatalf("roots = %q", got)
	}
	if !strings.Contains(manager.Logs("a"), "diagnostic") || manager.Logs("missing") != "" {
		t.Fatalf("logs = %q", manager.Logs("a"))
	}
	if got := manager.status("missing"); got.State != StateClosed || got.ConnectionID != "missing" {
		t.Fatalf("missing status = %+v", got)
	}
}

func TestSSHLanguagesManagerRejectsAnExpiredHostKeyToken(t *testing.T) {
	manager := NewManager(nil, nil, nil)
	_, err := manager.AcceptHostKey(t.Context(), "expired")
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != CodeHostKeyUnknown {
		t.Fatalf("expired token = %v", err)
	}
}

func TestSSHLanguagesManagerBrowseUsesTheRemoteHelper(t *testing.T) {
	manager, _ := localHelper(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
	listing, err := manager.Browse(t.Context(), "conn", dir, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if listing.Total != 1 || len(listing.Entries) != 1 || listing.Entries[0].Name != "file.txt" {
		t.Fatalf("listing = %+v", listing)
	}
}
