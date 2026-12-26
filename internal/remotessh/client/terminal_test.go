package client

import "testing"

func TestTrustIsPerConnectionAndRoot(t *testing.T) {
	store := NewStore(t.TempDir())
	for _, root := range []string{"/srv/a", "/srv/b", "/srv/a"} {
		if err := store.SetTrusted("host1", root, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SetTrusted("host1", "/srv/a", false); err != nil {
		t.Fatal(err)
	}
	if store.Trusted("host1", "/srv/a") || !store.Trusted("host1", "/srv/b") || store.Trusted("host2", "/srv/b") {
		t.Fatal("trust leaked between roots or hosts, or a revoke did not hold")
	}
}

func TestLostConnectionEndsTerminalsOnce(t *testing.T) {
	const session = "ssh~conn~sess"
	var events []map[string]any
	m := NewManager(nil, Helpers{}, func(_ string, payload any) { events = append(events, payload.(map[string]any)) })
	remote := &remoteSession{remoteID: "r1", docs: map[string]remoteDocument{}, terminals: map[string]remoteTerminal{}, runs: map[string]string{}}
	remote.noteTerminal(session, "terminal.opened", "term-1")
	remote.noteTerminal(session, "terminal.opened", "term-2")
	remote.noteTerminal(session, "terminal.exited", "term-2")
	m.conns["conn"] = &entry{logs: &LogRing{}, sessions: map[string]*remoteSession{session: remote}}
	m.endServerWork("conn")
	m.endServerWork("conn")
	if len(events) != 2 || events[1]["type"] != "terminal.exited" || events[1]["resourceId"] != session+"~term-1" {
		t.Fatalf("events = %v", events)
	}
	if _, err := m.Invoke(t.Context(), "WriteTerminal", []any{session + "~term-1", "x"}); err == nil {
		t.Fatal("write to a dead terminal accepted")
	}
	if _, err := m.Invoke(t.Context(), "CloseTerminal", []any{session + "~term-1"}); err != nil {
		t.Fatalf("closing a dead terminal: %v", err)
	}
}
