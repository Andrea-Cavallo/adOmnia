package codestudio

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func csc2Git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	full := append([]string{"-c", "user.email=test@example.com", "-c", "user.name=Test", "-c", "commit.gpgsign=false", "-c", "core.autocrlf=false"}, args...)
	command := exec.Command("git", full...)
	command.Dir = dir
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, output)
	}
	return string(output)
}

func csc2InitRepo(t *testing.T, root string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	csc2Git(t, root, "init")
	csc2Write(t, root, "file.txt", "line one\nline two\n")
	csc2Write(t, root, "app/main.txt", "app line\n")
	csc2Git(t, root, "add", "file.txt", "app/main.txt")
	csc2Git(t, root, "commit", "-m", "initial")
}

func TestCsc2VCSGuardsAndMissingGit(t *testing.T) {
	// No git on PATH: repositoryRoot reports a clear error.
	root := t.TempDir()
	if _, err := exec.LookPath("git"); err == nil {
		originalPath := os.Getenv("PATH")
		t.Setenv("PATH", t.TempDir())
		if _, err := repositoryRoot(root); err == nil || !strings.Contains(err.Error(), "git is not installed") {
			t.Fatalf("repositoryRoot without git = %v", err)
		}
		t.Setenv("PATH", originalPath)
	}

	if got := githubAuthor("123+dependabot[bot]@users.noreply.github.com"); got != "id:123" {
		t.Fatalf("bot with id = %q", got)
	}
	if got := githubAuthor("dependabot[bot]@users.noreply.github.com"); got != "" {
		t.Fatalf("bot without id = %q", got)
	}
	if got := githubAuthor("plain-login@users.noreply.github.com"); got != "login:plain-login" {
		t.Fatalf("login = %q", got)
	}
	if got := githubAuthor("someone@example.com"); got != "" {
		t.Fatalf("personal email = %q", got)
	}

	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	nonRepo, err := service.OpenProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	nonRepoID := string(nonRepo.ID)
	if status, err := service.VCSStatus(nonRepoID); err != nil || status.Available || status.Reason == "" {
		t.Fatalf("non-repo status = %+v, %v", status, err)
	}

	if _, err := service.VCSFileAtRevision("missing", "file.txt", "HEAD"); err == nil {
		t.Fatal("VCSFileAtRevision missing session")
	}
	if _, err := service.VCSFileHistory("missing", "file.txt"); err == nil {
		t.Fatal("VCSFileHistory missing session")
	}
	if _, err := service.VCSLineHistory("missing", "file.txt", 1, 2); err == nil {
		t.Fatal("VCSLineHistory missing session")
	}
	if _, err := service.VCSPatchLines("missing", "HEAD"); err == nil {
		t.Fatal("VCSPatchLines missing session")
	}
	if _, err := service.VCSBlame("missing", "file.txt"); err == nil {
		t.Fatal("VCSBlame missing session")
	}
	if _, err := service.VCSCommitFiles("missing", "msg", []string{"file.txt"}); err == nil {
		t.Fatal("VCSCommitFiles missing session")
	}
	if err := service.VCSCheckout("missing", "main"); err == nil {
		t.Fatal("VCSCheckout missing session")
	}
	if err := service.VCSStage("missing", []string{"file.txt"}, true); err == nil {
		t.Fatal("VCSStage missing session")
	}
	if err := service.VCSRevert("missing", []string{"file.txt"}); err == nil {
		t.Fatal("VCSRevert missing session")
	}
	if err := service.VCSPull("missing"); err == nil {
		t.Fatal("VCSPull missing session")
	}
	if err := service.VCSPush("missing"); err == nil {
		t.Fatal("VCSPush missing session")
	}

	for name, call := range map[string]func() error{
		"fileAtRevision": func() error { _, err := service.VCSFileAtRevision(nonRepoID, "file.txt", "HEAD"); return err },
		"fileHistory":    func() error { _, err := service.VCSFileHistory(nonRepoID, "file.txt"); return err },
		"lineHistory":    func() error { _, err := service.VCSLineHistory(nonRepoID, "file.txt", 1, 2); return err },
		"patchLines":     func() error { _, err := service.VCSPatchLines(nonRepoID, "HEAD"); return err },
		"blame":          func() error { _, err := service.VCSBlame(nonRepoID, "file.txt"); return err },
		"commit":         func() error { _, err := service.VCSCommitFiles(nonRepoID, "m", []string{"file.txt"}); return err },
		"checkout":       func() error { return service.VCSCheckout(nonRepoID, "main") },
		"stage":          func() error { return service.VCSStage(nonRepoID, []string{"file.txt"}, true) },
		"revert":         func() error { return service.VCSRevert(nonRepoID, []string{"file.txt"}) },
		"pull":           func() error { return service.VCSPull(nonRepoID) },
		"push":           func() error { return service.VCSPush(nonRepoID) },
	} {
		if err := call(); err == nil || !strings.Contains(err.Error(), "not in a Git repository") {
			t.Errorf("non-repo %s = %v", name, err)
		}
	}
}

func TestCsc2VCSRepositoryOperationsEdgeCases(t *testing.T) {
	repo := t.TempDir()
	csc2InitRepo(t, repo)
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(repo)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	status, err := service.VCSStatus(id)
	if err != nil || !status.Available || status.RepoRoot == "" {
		t.Fatalf("status = %+v, %v", status, err)
	}
	content, err := service.VCSFileAtRevision(id, "file.txt", "HEAD")
	if err != nil || !strings.Contains(content, "line one") {
		t.Fatalf("file at HEAD = %q, %v", content, err)
	}
	if _, err := service.VCSFileAtRevision(id, "file.txt", ""); err == nil || !strings.Contains(err.Error(), "invalid revision") {
		t.Fatalf("empty revision = %v", err)
	}
	if _, err := service.VCSFileAtRevision(id, "file.txt", "-bad"); err == nil || !strings.Contains(err.Error(), "invalid revision") {
		t.Fatalf("dash revision = %v", err)
	}
	if _, err := service.VCSFileAtRevision(id, "../outside.txt", "HEAD"); err == nil {
		t.Fatal("outside file must be rejected")
	}
	if _, err := service.VCSCommitFiles(id, "msg", []string{"../outside.txt"}); err == nil {
		t.Fatal("commit outside file must be rejected")
	}
	if err := service.VCSCheckout(id, " "); err == nil || !strings.Contains(err.Error(), "invalid branch name") {
		t.Fatalf("empty branch = %v", err)
	}
	if err := service.VCSCheckout(id, "-b"); err == nil || !strings.Contains(err.Error(), "invalid branch name") {
		t.Fatalf("dash branch = %v", err)
	}
	if err := service.VCSCheckout(id, "no-such-branch"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing branch = %v", err)
	}
	if err := service.VCSStage(id, nil, true); err == nil || !strings.Contains(err.Error(), "no file selected") {
		t.Fatalf("empty stage = %v", err)
	}
	if err := service.VCSRevert(id, nil); err == nil || !strings.Contains(err.Error(), "no file selected") {
		t.Fatalf("empty revert = %v", err)
	}
	if err := service.VCSStage(id, []string{"../outside.txt"}, true); err == nil {
		t.Fatal("stage outside file must be rejected")
	}
	if err := service.VCSStage(id, []string{"missing-file.txt"}, true); err == nil {
		t.Fatal("staging a missing file must fail")
	}
	if err := service.VCSRevert(id, []string{"../outside.txt"}); err == nil {
		t.Fatal("revert outside file must be rejected")
	}
	if err := service.VCSRevert(id, []string{"missing-file.txt"}); err == nil {
		t.Fatal("reverting a missing untracked file must fail")
	}

	_ = filepath.Join(repo, "nested")
}

func TestCsc2VCSScopedProjectFiltersChanges(t *testing.T) {
	repo := t.TempDir()
	csc2InitRepo(t, repo)
	app := filepath.Join(repo, "app")
	csc2Write(t, repo, "file.txt", "changed outside project\n")
	csc2Write(t, app, "main.txt", "changed inside project\n")
	csc2Write(t, app, "new.txt", "untracked inside project\n")
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(app)
	if err != nil {
		t.Fatal(err)
	}
	status, err := service.VCSStatus(string(session.ID))
	if err != nil || !status.Available {
		t.Fatalf("status = %+v, %v", status, err)
	}
	found := map[string]VCSFileChange{}
	for _, change := range status.Changes {
		found[change.RelativePath] = change
	}
	if _, outside := found["file.txt"]; outside {
		t.Fatalf("a change outside the project folder must be excluded: %+v", status.Changes)
	}
	inside, ok := found["main.txt"]
	if !ok || inside.Untracked {
		t.Fatalf("tracked change = %+v (all %+v)", inside, status.Changes)
	}
	untracked, ok := found["new.txt"]
	if !ok || !untracked.Untracked {
		t.Fatalf("untracked change = %+v", untracked)
	}
}
