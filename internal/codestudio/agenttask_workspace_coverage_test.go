package codestudio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/git"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/agenttask"
)

func TestAgentTaskWorkspaceCoveragePureHelpers(t *testing.T) {
	if got := workspaceBranch("task-abc123"); got != "adomnia/abc123" {
		t.Fatalf("workspaceBranch task = %q", got)
	}
	if got := workspaceBranch("task-1234567890abcdef"); got != "adomnia/1234567890ab" {
		t.Fatalf("workspaceBranch long = %q", got)
	}
	if got := workspaceBranch(""); !strings.HasPrefix(got, "adomnia/task-") {
		t.Fatalf("workspaceBranch empty = %q", got)
	}
	rootPath := filepath.Join(string(os.PathSeparator), "a", "b")
	if !withinRoot(rootPath, filepath.Join(rootPath, "c")) || !withinRoot(rootPath, rootPath) || withinRoot(rootPath, rootPath+"c") || withinRoot(rootPath, filepath.Join(filepath.Dir(rootPath), "c")) {
		t.Fatal("withinRoot mismatch")
	}
	if got := firstText("", "  ", " value "); got != "value" {
		t.Fatalf("firstText = %q", got)
	}
	if got := firstText("", "  "); got != "" {
		t.Fatalf("firstText empty = %q", got)
	}
	if values := nonNil(nil); values == nil || len(values) != 0 {
		t.Fatalf("nonNil(nil) = %#v", values)
	}
	if values := nonNil([]string{"a"}); len(values) != 1 || values[0] != "a" {
		t.Fatalf("nonNil = %v", values)
	}
}

func TestAgentTaskWorkspaceCoverageProviderValidation(t *testing.T) {
	provider := NewGitWorkspaceProvider(filepath.Join(t.TempDir(), "worktrees"))
	if _, err := provider.Create(agenttask.WorkspaceRequest{TaskID: "task-a", RepoRoot: t.TempDir(), BaseRef: "HEAD"}); err == nil || !strings.Contains(err.Error(), "not a Git repository") {
		t.Fatalf("non-git create = %v", err)
	}
	if err := provider.Remove(agenttask.Workspace{Path: "  "}); err == nil || !strings.Contains(err.Error(), "path is required") {
		t.Fatalf("remove empty path = %v", err)
	}
	if _, _, err := provider.Commit(agenttask.Workspace{Path: filepath.Join(t.TempDir(), "missing")}, "msg"); err == nil || !strings.Contains(err.Error(), "commit the step") {
		t.Fatalf("commit missing = %v", err)
	}
	if _, err := provider.Compare(agenttask.Workspace{Path: filepath.Join(t.TempDir(), "missing"), BaseSHA: "x"}); err == nil || !strings.Contains(err.Error(), "read the workspace changes") {
		t.Fatalf("compare missing = %v", err)
	}
	if _, err := provider.Integrate(agenttask.Workspace{Path: filepath.Join(t.TempDir(), "missing"), BaseSHA: "x"}, false); err == nil || !strings.Contains(err.Error(), "read the workspace changes") {
		t.Fatalf("integrate missing = %v", err)
	}
	if _, _, err := provider.Fingerprint(filepath.Join(t.TempDir(), "missing"), ""); err == nil {
		t.Fatal("fingerprint missing succeeded")
	}
}

func TestAgentTaskWorkspaceCoverageCreateErrors(t *testing.T) {
	root := initRepoWithCommit(t)
	parent := filepath.Join(t.TempDir(), "worktrees")
	provider := NewGitWorkspaceProvider(parent)

	if _, err := provider.Create(agenttask.WorkspaceRequest{TaskID: "task-bad-ref", RepoRoot: root, BaseRef: "no-such-ref"}); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("bad base ref = %v", err)
	}

	// Existing target folder is refused.
	existing := filepath.Join(parent, "task-exists")
	if err := os.MkdirAll(existing, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Create(agenttask.WorkspaceRequest{TaskID: "task-exists", RepoRoot: root, BaseRef: "HEAD"}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("existing workspace path = %v", err)
	}

	// Local changes without any tracked changes.
	if _, err := provider.Create(agenttask.WorkspaceRequest{TaskID: "task-clean", RepoRoot: root, BaseRef: "HEAD", IncludeLocalChanges: true}); err == nil || !strings.Contains(err.Error(), "no uncommitted changes") {
		t.Fatalf("include local without changes = %v", err)
	}

	// Local changes relative to a non-HEAD commit.
	head, err := git.GetCommitMeta(root, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n// change\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := git.CommitAll(root, "second"); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Create(agenttask.WorkspaceRequest{TaskID: "task-old", RepoRoot: root, BaseRef: head.FullHash, IncludeLocalChanges: true}); err == nil || !strings.Contains(err.Error(), "start the workspace from HEAD") {
		t.Fatalf("include local from old commit = %v", err)
	}

	// Workspace path outside managed root via a task ID containing traversal.
	if _, err := provider.Create(agenttask.WorkspaceRequest{TaskID: "../escape", RepoRoot: root, BaseRef: "HEAD"}); err == nil || !strings.Contains(err.Error(), "outside the managed directory") {
		t.Fatalf("escaping task id = %v", err)
	}

	// Policy source that is a directory fails the copy and cleans up the worktree.
	if err := os.MkdirAll(filepath.Join(root, ".adomnia", "ai-policy.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Create(agenttask.WorkspaceRequest{TaskID: "task-policy-dir", RepoRoot: root, BaseRef: "HEAD"}); err == nil || !strings.Contains(err.Error(), "read the project AI policy") {
		t.Fatalf("policy directory = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Join(root, ".adomnia")) })
}

func TestAgentTaskWorkspaceCoverageInspectRemovePolicy(t *testing.T) {
	provider := NewGitWorkspaceProvider(t.TempDir())
	if state, notice := provider.Inspect(agenttask.Workspace{Path: filepath.Join(t.TempDir(), "missing"), State: agenttask.WorkspaceReady}); state != agenttask.WorkspaceMissing || !strings.Contains(notice, "no longer exists") {
		t.Fatalf("inspect missing = %s %q", state, notice)
	}
	folder := t.TempDir()
	if state, notice := provider.Inspect(agenttask.Workspace{Path: folder, Repository: t.TempDir(), State: agenttask.WorkspaceReady}); state != agenttask.WorkspaceReady || !strings.Contains(notice, "could not be read") {
		t.Fatalf("inspect non-repo = %s %q", state, notice)
	}

	root := initRepoWithCommit(t)
	storage := filepath.Join(t.TempDir(), "worktrees")
	realProvider := NewGitWorkspaceProvider(storage)
	workspace, err := realProvider.Create(agenttask.WorkspaceRequest{TaskID: "task-inspect", RepoRoot: root, BaseRef: "HEAD"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = git.RemoveWorktree(root, workspace.Path, true) })
	// A folder that exists but is not listed as a worktree is missing.
	stranger := filepath.Join(t.TempDir(), "not-a-worktree")
	if err := os.MkdirAll(stranger, 0o700); err != nil {
		t.Fatal(err)
	}
	if state, notice := realProvider.Inspect(agenttask.Workspace{Path: stranger, Repository: root, State: agenttask.WorkspaceReady}); state != agenttask.WorkspaceMissing || !strings.Contains(notice, "no longer a worktree") {
		t.Fatalf("inspect stranger = %s %q", state, notice)
	}

	// removeMirroredPolicy removes an identical untracked mirror and keeps a modified one.
	if err := os.MkdirAll(filepath.Join(root, ".adomnia"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".adomnia", "ai-policy.json"), []byte(`{"ai":"off"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	mirror := filepath.Join(workspace.Path, ".adomnia", "ai-policy.json")
	if err := os.MkdirAll(filepath.Dir(mirror), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mirror, []byte(`{"ai":"off"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	removeMirroredPolicy(workspace)
	if _, err := os.Stat(mirror); !os.IsNotExist(err) {
		t.Fatalf("identical mirror was not removed: %v", err)
	}
	if err := os.WriteFile(mirror, []byte(`{"ai":"local-only"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	removeMirroredPolicy(workspace)
	if _, err := os.Stat(mirror); err != nil {
		t.Fatalf("modified mirror was removed: %v", err)
	}

	// Compare and Integrate with no changes at all.
	comparison, err := realProvider.Compare(workspace)
	if err != nil || len(comparison.ChangedFiles) != 0 {
		t.Fatalf("compare clean = %+v, %v", comparison, err)
	}
	if _, err := realProvider.Integrate(workspace, false); err == nil || !strings.Contains(err.Error(), "no changes to integrate") {
		t.Fatalf("integrate clean = %v", err)
	}
	if _, _, err := realProvider.Fingerprint(workspace.Path, "  "); err != nil {
		t.Fatalf("fingerprint empty base ref = %v", err)
	}
}

func TestAgentTaskWorkspaceCoverageCopyPolicy(t *testing.T) {
	repo := t.TempDir()
	worktree := t.TempDir()
	if err := copyProjectAIPolicy(repo, worktree); err != nil {
		t.Fatalf("missing policy = %v", err)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".adomnia"), 0o700); err != nil {
		t.Fatal(err)
	}
	policy := filepath.Join(repo, ".adomnia", "ai-policy.json")
	if err := os.WriteFile(policy, []byte(`{"ai":"off"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := copyProjectAIPolicy(repo, worktree); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(worktree, ".adomnia", "ai-policy.json")
	if data, err := os.ReadFile(target); err != nil || string(data) != `{"ai":"off"}` {
		t.Fatalf("copied policy = %q, %v", data, err)
	}
	// Identical target short-circuits.
	if err := copyProjectAIPolicy(repo, worktree); err != nil {
		t.Fatal(err)
	}
	// Different policy is overwritten.
	if err := os.WriteFile(policy, []byte(`{"ai":"local-only"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := copyProjectAIPolicy(repo, worktree); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(target); string(data) != `{"ai":"local-only"}` {
		t.Fatalf("updated policy = %q", data)
	}
	// A file where the .adomnia folder should be makes MkdirAll fail.
	blocked := t.TempDir()
	if err := os.WriteFile(filepath.Join(blocked, ".adomnia"), []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := copyProjectAIPolicy(repo, blocked); err == nil || !strings.Contains(err.Error(), "copy the project AI policy") {
		t.Fatalf("blocked policy copy = %v", err)
	}
	// Policy source as directory fails.
	badRepo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(badRepo, ".adomnia", "ai-policy.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := copyProjectAIPolicy(badRepo, t.TempDir()); err == nil || !strings.Contains(err.Error(), "read the project AI policy") {
		t.Fatalf("directory policy = %v", err)
	}
}

func TestAgentTaskWorkspaceCoverageTrustHelpers(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if service.worktreeTrusted(t.TempDir()) {
		t.Fatal("no worktree root configured must not be trusted")
	}
	root := filepath.Join(t.TempDir(), "worktrees")
	service.SetAgentWorktreeRoot(root)
	if service.worktreeTrusted(root) {
		t.Fatal("the worktree root itself is not a task worktree")
	}
	if service.worktreeTrusted(filepath.Join(t.TempDir(), "outside")) {
		t.Fatal("outside folder trusted")
	}
	if service.worktreeTrusted(filepath.Join(root, "task-1")) {
		t.Fatal("non-repository worktree trusted")
	}
	if service.isTrusted(root) {
		t.Fatal("worktree trust must never be persisted")
	}
}
