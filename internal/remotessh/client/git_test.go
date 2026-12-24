package client

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestGitOutcomeOnlyForChangesInFlight(t *testing.T) {
	stage := []any{"ssh~c~s", "/repo", "StageFile", []any{"a"}}
	for _, lost := range []error{gitOutcome("VCSPush", nil, errLost), gitOutcome("RepoGit", stage, errLost)} {
		if !strings.Contains(lost.Error(), "It may have finished") {
			t.Fatalf("lost change = %v", lost)
		}
	}
	notSent := &Error{Code: CodeDisconnected, Message: "not active"}
	if got := gitOutcome("VCSPush", nil, notSent); !errors.Is(got, notSent) {
		t.Fatalf("never sent = %v", got)
	}
	overview := []any{"ssh~c~s", "/repo", "Overview", []any{10}}
	for _, kept := range []error{gitOutcome("VCSStatus", nil, errLost), gitOutcome("RepoGit", overview, errLost), gitOutcome("SaveDocument", nil, errLost)} {
		if !errors.Is(kept, errLost) {
			t.Fatalf("reads and other methods keep their error: %v", kept)
		}
	}
}

func TestTokenOperationsNeverReachTheWire(t *testing.T) {
	m := NewManager(nil, Helpers{}, nil)
	_, err := m.Invoke(t.Context(), "RepoGit", []any{"ssh~c~s", "/repo", "HostPush", []any{"{}", "token", "main"}})
	var failure *Error
	if !errors.As(err, &failure) || failure.Code != CodeUnsupported {
		t.Fatalf("HostPush = %v", err)
	}
}

func TestAgentIsNeverForwarded(t *testing.T) {
	if args := (&Transport{}).commonArgs(Profile{Host: "h"}); !slices.Contains(args, "ForwardAgent=no") {
		t.Fatalf("args = %v", args)
	}
}
