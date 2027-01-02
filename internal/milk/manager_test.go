package milk

import "testing"

func TestSessionsAreForgottenWithTheProcess(t *testing.T) {
	m := NewManager(NewSettingsStore(t.TempDir()))
	m.sessions["/a"], m.rootBySession["s1"] = "s1", "/a"
	m.sessions["/b"], m.rootBySession["s2"] = "s2", "/b"

	m.ResetSession("/a")
	if _, ok := m.sessions["/a"]; ok || m.rootBySession["s1"] != "" || m.sessions["/b"] != "s2" {
		t.Fatalf("ResetSession must drop only /a: %v %v", m.sessions, m.rootBySession)
	}

	m.forgetSessionsLocked()
	if len(m.sessions) != 0 || len(m.rootBySession) != 0 {
		t.Fatalf("a new milk process must not reuse old sessions: %v", m.sessions)
	}
}

func TestNegotiatedProtocolMustMatchRequestedVersion(t *testing.T) {
	agent := Agent{Name: "fixture", Protocol: 1}
	if err := validateNegotiatedProtocol(agent, 1); err != nil {
		t.Fatal(err)
	}
	if err := validateNegotiatedProtocol(agent, 2); err == nil {
		t.Fatal("expected an incompatible ACP version to be rejected")
	}
}

func TestPermissionWithoutMatchingOptionIsCancelled(t *testing.T) {
	if allow := binaryOptionID(nil, true); allow != "" {
		t.Fatalf("expected no invented option id, got %q", allow)
	}
	if deny := binaryOptionID(nil, false); deny != "" {
		t.Fatalf("expected no invented option id, got %q", deny)
	}
	outcome := permissionResponse("")["outcome"].(map[string]any)
	if outcome["outcome"] != "cancelled" {
		t.Fatalf("expected cancelled, got %v", outcome)
	}
}
