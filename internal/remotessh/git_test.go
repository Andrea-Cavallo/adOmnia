package remotessh

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

func call(t *testing.T, d *Dispatcher, method string, args ...any) (string, error) {
	t.Helper()
	raw := make([]jsontext.Value, len(args))
	for i, arg := range args {
		var err error
		if raw[i], err = json.Marshal(arg); err != nil {
			t.Fatal(err)
		}
	}
	payload, err := json.Marshal(protocol.Call{Args: raw})
	if err != nil {
		t.Fatal(err)
	}
	result, err := d.Invoke(t.Context(), method, payload)
	return string(result), err
}

func TestGitNeedsTrustAndARepositoryOfTheProject(t *testing.T) {
	t.Setenv("SHELL", "")
	project, other := t.TempDir(), t.TempDir()
	for _, dir := range []string{project, other} {
		if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
			t.Fatalf("git init: %v %s", err, out)
		}
	}
	service := codestudio.NewService(&MemoryStore{}, nil)
	defer service.Shutdown()
	session, err := service.OpenProject(project)
	if err != nil {
		t.Fatal(err)
	}
	id, d := string(session.ID), NewDispatcher(service)

	if status, err := call(t, d, "VCSStatus", id); err != nil || !strings.Contains(status, gitNeedsTrust) || !strings.Contains(status, `"available":false`) {
		t.Fatalf("untrusted status = %s %v", status, err)
	}
	for method, args := range map[string][]any{
		"VCSPush": {id}, "VCSStage": {id, []string{"a"}, true}, "RepoGit": {id, project, "Fetch", []any{}},
	} {
		if _, err := call(t, d, method, args...); err == nil || err.Error() != gitNeedsTrust {
			t.Fatalf("untrusted %s: %v", method, err)
		}
	}
	if _, err := call(t, d, "SetToolAuthorization", id, true); err != nil {
		t.Fatal(err)
	}
	roots, err := service.VCSRepositories(id)
	if err != nil || len(roots) != 1 {
		t.Fatalf("repositories = %v %v", roots, err)
	}
	if _, err := call(t, d, "RepoGit", id, other, "Overview", []any{10}); err == nil || !strings.Contains(err.Error(), "not part of the project") {
		t.Fatalf("foreign repository: %v", err)
	}
	var failure *protocol.Failure
	if _, err := call(t, d, "RepoGit", id, roots[0], "HostPush", []any{"{}", "token", "main"}); !errors.As(err, &failure) || failure.Code != "unsupported" {
		t.Fatalf("token operation: %v", err)
	}
	// Same shapes as the GitSync binding: JSON text for structures, nothing for the rest.
	for operation, want := range map[string]string{"GetRepoState": `"{\"branch\"`, "AbortOperation": `"{\"success\":false`} {
		if got, err := call(t, d, "RepoGit", id, roots[0], operation, []any{}); err != nil || !strings.HasPrefix(got, want) {
			t.Fatalf("%s = %s %v", operation, got, err)
		}
	}
	if got, err := call(t, d, "RepoGit", id, roots[0], "CreateAndCheckoutBranch", []any{"topic"}); err != nil || got != "null" {
		t.Fatalf("branch = %s %v", got, err)
	}
}
