package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// porcelain returns `git status --porcelain` so assertions do not depend on the status cache.
func porcelain(t *testing.T, dir string) string {
	t.Helper()
	out, err := runGit(dir, "status", "--porcelain")
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	return out
}

func headSubject(t *testing.T, dir string) string {
	t.Helper()
	out, err := runGit(dir, "log", "-1", "--format=%s")
	if err != nil {
		t.Fatalf("log: %v", err)
	}
	return out
}

func mustSucceed(t *testing.T, what string, res OpResult) {
	t.Helper()
	if !res.Success {
		t.Fatalf("%s failed: %s / %s", what, res.Error, res.Stderr)
	}
}

func TestFileOperations_StageUnstageRestoreMoveRemove(t *testing.T) {
	dir := newRepo(t)
	commit(t, dir, "a.txt", "one\n", "init")

	writeFile(t, filepath.Join(dir, "a.txt"), "two\n")
	if err := StageFile(dir, "a.txt"); err != nil {
		t.Fatalf("StageFile: %v", err)
	}
	if staged, _ := runGit(dir, "diff", "--cached", "--name-only"); staged != "a.txt" {
		t.Fatalf("expected a.txt staged, got %q", staged)
	}
	if err := UnstageFile(dir, "a.txt"); err != nil {
		t.Fatalf("UnstageFile: %v", err)
	}
	if staged, _ := runGit(dir, "diff", "--cached", "--name-only"); staged != "" {
		t.Fatalf("expected nothing staged, got %q", staged)
	}
	if changed, _ := runGit(dir, "diff", "--name-only"); changed != "a.txt" {
		t.Fatalf("expected a.txt modified, got %q", changed)
	}
	if err := RestoreFile(dir, "a.txt"); err != nil {
		t.Fatalf("RestoreFile: %v", err)
	}
	if got := porcelain(t, dir); got != "" {
		t.Fatalf("expected clean tree after restore, got %q", got)
	}

	if err := MoveFile(dir, "a.txt", "b.txt"); err != nil {
		t.Fatalf("MoveFile: %v", err)
	}
	if got := porcelain(t, dir); !strings.Contains(got, "a.txt -> b.txt") {
		t.Fatalf("expected staged rename, got %q", got)
	}
	if err := RemoveFile(dir, "b.txt"); err == nil {
		// b.txt has staged changes compared with HEAD: git rm must refuse without --force.
		t.Fatalf("RemoveFile of a staged rename should fail")
	}
	if _, err := runGit(dir, "commit", "-m", "rename"); err != nil {
		t.Fatalf("commit rename: %v", err)
	}
	if err := RemoveFile(dir, "b.txt"); err != nil {
		t.Fatalf("RemoveFile: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "b.txt")); !os.IsNotExist(err) {
		t.Fatalf("b.txt should be gone, stat err=%v", err)
	}
}

func TestFileOperations_RejectEmptyPaths(t *testing.T) {
	checks := map[string]error{
		"stage":    StageFile("x", ""),
		"unstage":  UnstageFile("x", ""),
		"restore":  RestoreFile("x", ""),
		"remove":   RemoveFile("x", ""),
		"move":     MoveFile("x", "a", ""),
		"conflict": CheckoutConflictSide("x", "", "ours"),
		"side":     CheckoutConflictSide("x", "a", "mine"),
		"reset":    ResetHard("x", " "),
		"tag":      CreateTag("x", " ", "HEAD"),
		"deltag":   DeleteTag("x", ""),
		"remote":   RemoveRemote("x", " "),
		"ignore":   AddIgnorePattern("x", " "),
	}
	for name, err := range checks {
		if err == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}
	if _, err := Show("x", ""); err == nil {
		t.Error("Show: expected a validation error")
	}
}

func TestTagsShowAndResetHard(t *testing.T) {
	dir := newRepo(t)
	first := commit(t, dir, "a.txt", "1\n", "first")
	commit(t, dir, "a.txt", "2\n", "second")

	if err := CreateTag(dir, "v1", first); err != nil {
		t.Fatalf("CreateTag: %v", err)
	}
	if err := CreateTag(dir, "head-tag", ""); err != nil {
		t.Fatalf("CreateTag at HEAD: %v", err)
	}
	shown, err := Show(dir, "v1")
	if err != nil || !strings.Contains(shown, "first") {
		t.Fatalf("Show v1 = %q, %v", shown, err)
	}
	if err := DeleteTag(dir, "head-tag"); err != nil {
		t.Fatalf("DeleteTag: %v", err)
	}
	if tags, _ := runGit(dir, "tag"); tags != "v1" {
		t.Fatalf("tags = %q, want only v1", tags)
	}

	writeFile(t, filepath.Join(dir, "a.txt"), "dirty\n")
	if err := ResetHard(dir, "v1"); err != nil {
		t.Fatalf("ResetHard: %v", err)
	}
	if got := headSubject(t, dir); got != "first" {
		t.Fatalf("HEAD after reset = %q", got)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(data) != "1\n" {
		t.Fatalf("working tree not reset: %q", data)
	}
}

func TestStashPopAndDrop(t *testing.T) {
	dir := newRepo(t)
	commit(t, dir, "a.txt", "base\n", "init")

	writeFile(t, filepath.Join(dir, "a.txt"), "work\n")
	if err := Stash(dir); err != nil {
		t.Fatalf("Stash: %v", err)
	}
	if got := porcelain(t, dir); got != "" {
		t.Fatalf("tree should be clean after stash, got %q", got)
	}
	if err := StashPop(dir); err != nil {
		t.Fatalf("StashPop: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(data) != "work\n" {
		t.Fatalf("stash pop did not restore the change: %q", data)
	}

	if err := Stash(dir); err != nil {
		t.Fatalf("Stash again: %v", err)
	}
	if err := StashDrop(dir, ""); err != nil {
		t.Fatalf("StashDrop: %v", err)
	}
	if list, _ := runGit(dir, "stash", "list"); list != "" {
		t.Fatalf("stash list should be empty, got %q", list)
	}
	if err := StashDrop(dir, "stash@{0}"); err == nil {
		t.Fatal("dropping a missing stash should fail")
	}
}

func TestAddIgnorePatternAppends(t *testing.T) {
	dir := newRepo(t)
	for _, pattern := range []string{"*.log", "dist/"} {
		if err := AddIgnorePattern(dir, pattern); err != nil {
			t.Fatalf("AddIgnorePattern(%q): %v", pattern, err)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		t.Fatalf("read .gitignore: %v", err)
	}
	if string(data) != "*.log\ndist/\n" {
		t.Fatalf(".gitignore = %q", data)
	}
	if err := AddIgnorePattern(filepath.Join(dir, "missing", "dir"), "x"); err == nil {
		t.Fatal("expected an error when .gitignore cannot be opened")
	}
}

func TestCompareRefsAndFileDiffs(t *testing.T) {
	dir := newRepo(t)
	first := commit(t, dir, "a.txt", "line\n", "first")
	writeFile(t, filepath.Join(dir, "b.txt"), "new\n")
	if _, err := runGit(dir, "mv", "a.txt", "renamed.txt"); err != nil {
		t.Fatalf("mv: %v", err)
	}
	if _, err := runGit(dir, "add", "."); err != nil {
		t.Fatalf("add: %v", err)
	}
	if _, err := runGit(dir, "commit", "-m", "second"); err != nil {
		t.Fatalf("commit: %v", err)
	}

	files, err := CompareRefs(dir, first, "HEAD")
	if err != nil {
		t.Fatalf("CompareRefs: %v", err)
	}
	byPath := map[string]ChangedFile{}
	for _, f := range files {
		byPath[f.Path] = f
	}
	if f := byPath["renamed.txt"]; f.Status != "R" || f.OldPath != "a.txt" {
		t.Fatalf("rename not reported: %+v", files)
	}
	if byPath["b.txt"].Status != "A" {
		t.Fatalf("added file not reported: %+v", files)
	}
	if _, err := CompareRefs(dir, "nope", "HEAD"); err == nil {
		t.Fatal("CompareRefs with an unknown ref should fail")
	}

	diff, err := GetFileDiff(dir, first, "HEAD", "b.txt")
	if err != nil || !strings.Contains(diff, "+new") {
		t.Fatalf("GetFileDiff = %q, %v", diff, err)
	}
	if _, err := GetFileDiff(dir, "nope", "HEAD", "b.txt"); err == nil {
		t.Fatal("GetFileDiff with an unknown ref should fail")
	}

	writeFile(t, filepath.Join(dir, "b.txt"), "changed\n")
	snap, err := GetWorkingTreeFileSnapshot(dir, "b.txt", "")
	if err != nil {
		t.Fatalf("GetWorkingTreeFileSnapshot: %v", err)
	}
	if snap.OldContent != "new\n" || snap.NewContent != "changed\n" || !strings.Contains(snap.Diff, "+changed") {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if _, err := GetWorkingTreeFileSnapshot(dir, "../outside.txt", ""); err == nil {
		t.Fatal("a path outside the repository must be rejected")
	}
}

func TestFileHistoryBlameAndChangedLines(t *testing.T) {
	dir := newRepo(t)
	first := commit(t, dir, "a.txt", "one\ntwo\nthree\n", "first")
	commit(t, dir, "a.txt", "one\nTWO\nthree\n", "second")

	if !FileExistsAtCommit(dir, first, "a.txt") {
		t.Fatal("a.txt should exist at the first commit")
	}
	if FileExistsAtCommit(dir, first, "missing.txt") || FileExistsAtCommit(dir, "-x", "a.txt") || FileExistsAtCommit(dir, "", "a.txt") {
		t.Fatal("FileExistsAtCommit must reject missing paths and option-like refs")
	}

	history, err := FileHistory(dir, "a.txt", 0)
	if err != nil || len(history) != 2 {
		t.Fatalf("FileHistory = %d entries, %v", len(history), err)
	}
	if _, err := FileHistory(dir, " ", 5); err == nil {
		t.Fatal("FileHistory must reject an empty path")
	}

	blame, err := Blame(dir, "a.txt")
	if err != nil || strings.Count(blame, "\n") != 2 {
		t.Fatalf("Blame = %q, %v", blame, err)
	}
	if _, err := Blame(dir, "missing.txt"); err == nil {
		t.Fatal("Blame of a missing file should fail")
	}
	if _, err := Blame(dir, ""); err == nil {
		t.Fatal("Blame must reject an empty path")
	}

	writeFile(t, filepath.Join(dir, "a.txt"), "one\nTWO\nthree\nfour\n")
	ranges, err := ChangedLines(dir, "a.txt")
	if err != nil || len(ranges) != 1 || ranges[0].Start != 4 || ranges[0].End != 4 {
		t.Fatalf("ChangedLines = %+v, %v", ranges, err)
	}
	if _, err := ChangedLines(dir, ""); err == nil {
		t.Fatal("ChangedLines must reject an empty path")
	}
}

func TestRewriteHistory_AmendUndoSquashExtract(t *testing.T) {
	dir := newRepo(t)
	commit(t, dir, "a.txt", "1\n", "first")
	commit(t, dir, "b.txt", "2\n", "second")

	writeFile(t, filepath.Join(dir, "c.txt"), "3\n")
	mustSucceed(t, "amend", AmendCommit(dir, "second (amended)", true))
	if got := headSubject(t, dir); got != "second (amended)" {
		t.Fatalf("subject after amend = %q", got)
	}
	mustSucceed(t, "amend keep message", AmendCommit(dir, "", false))
	if got := headSubject(t, dir); got != "second (amended)" {
		t.Fatalf("amend with an empty message must keep it, got %q", got)
	}

	mustSucceed(t, "undo keep staged", UndoLastCommit(dir, true))
	if got := porcelain(t, dir); !strings.Contains(got, "A  b.txt") {
		t.Fatalf("soft undo should keep changes staged, got %q", got)
	}
	if _, err := runGit(dir, "commit", "-m", "again"); err != nil {
		t.Fatalf("recommit: %v", err)
	}
	mustSucceed(t, "undo unstaged", UndoLastCommit(dir, false))
	if got := porcelain(t, dir); !strings.Contains(got, "?? b.txt") {
		t.Fatalf("mixed undo should leave changes unstaged, got %q", got)
	}

	commit(t, dir, "b.txt", "2\n", "second")
	commit(t, dir, "d.txt", "4\n", "third")
	mustSucceed(t, "squash", SquashHeadIntoPrevious(dir))
	if got := headSubject(t, dir); got != "second" {
		t.Fatalf("squash must keep the parent message, got %q", got)
	}

	commit(t, dir, "e.txt", "5\n", "feature work")
	mustSucceed(t, "extract", ExtractHeadToNewBranch(dir, "feature"))
	if got := headSubject(t, dir); got != "second" {
		t.Fatalf("main should be rewound, HEAD = %q", got)
	}
	if out, _ := runGit(dir, "log", "-1", "--format=%s", "feature"); out != "feature work" {
		t.Fatalf("feature branch should keep the commit, got %q", out)
	}
	if res := ExtractHeadToNewBranch(dir, "feature"); res.Success {
		t.Fatal("extracting onto an existing branch must fail")
	}
	if res := ExtractHeadToNewBranch(dir, "bad..name"); res.Success {
		t.Fatal("an invalid branch name must be rejected")
	}
}

func TestRewriteHistory_RootCommitGuards(t *testing.T) {
	dir := newRepo(t)
	commit(t, dir, "a.txt", "1\n", "root")
	if res := SquashHeadIntoPrevious(dir); res.Success {
		t.Fatal("squash of the root commit must fail")
	}
	if res := ExtractHeadToNewBranch(dir, "topic"); res.Success {
		t.Fatal("extracting the root commit must fail")
	}
	if res := UndoLastCommit(dir, true); res.Success {
		t.Fatal("undo of the root commit must fail")
	}
}

// conflictedCherryPick leaves dir in the middle of a cherry-pick that conflicts on shared.txt.
func conflictedCherryPick(t *testing.T) (string, string) {
	t.Helper()
	dir := newRepo(t)
	commit(t, dir, "shared.txt", "base\n", "c1")
	mustSucceed(t, "branch", CreateBranchFromCommit(dir, "other", "", true, false))
	pick := commit(t, dir, "shared.txt", "other\n", "other change")
	if _, err := runGit(dir, "checkout", "main"); err != nil {
		t.Fatalf("checkout main: %v", err)
	}
	commit(t, dir, "shared.txt", "main\n", "main change")
	if res := CherryPick(dir, []string{pick}, false, "", false); res.Code != CodeConflict {
		t.Fatalf("expected a conflict, got %+v", res)
	}
	return dir, pick
}

func TestSequencer_ContinueAfterResolvingConflict(t *testing.T) {
	dir, _ := conflictedCherryPick(t)

	if res := ContinueOperation(dir); res.Code != CodeConflict {
		t.Fatalf("continue with unresolved conflicts must be refused, got %+v", res)
	}
	if err := CheckoutConflictSide(dir, "shared.txt", "theirs"); err != nil {
		t.Fatalf("CheckoutConflictSide: %v", err)
	}
	if err := StageFile(dir, "shared.txt"); err != nil {
		t.Fatalf("StageFile: %v", err)
	}
	mustSucceed(t, "continue", ContinueOperation(dir))
	if data, _ := os.ReadFile(filepath.Join(dir, "shared.txt")); string(data) != "other\n" {
		t.Fatalf("theirs side not kept: %q", data)
	}
	if res := ContinueOperation(dir); res.Success {
		t.Fatal("continue without an operation in progress must fail")
	}
}

func TestSequencer_SkipConflictingCommit(t *testing.T) {
	dir, _ := conflictedCherryPick(t)
	mustSucceed(t, "skip", SkipOperation(dir))
	if got := headSubject(t, dir); got != "main change" {
		t.Fatalf("skip should leave main untouched, HEAD = %q", got)
	}
	if res := SkipOperation(dir); res.Success {
		t.Fatal("skip without an operation in progress must fail")
	}
}

func TestAbortIntegration_MergeConflict(t *testing.T) {
	dir := newRepo(t)
	commit(t, dir, "shared.txt", "base\n", "c1")
	mustSucceed(t, "branch", CreateBranchFromCommit(dir, "other", "", true, false))
	commit(t, dir, "shared.txt", "other\n", "other change")
	if _, err := runGit(dir, "checkout", "main"); err != nil {
		t.Fatalf("checkout main: %v", err)
	}
	commit(t, dir, "shared.txt", "main\n", "main change")

	if err := MergeBranch(dir, "other"); err == nil {
		t.Fatal("expected a merge conflict")
	}
	if err := CheckoutConflictSide(dir, "shared.txt", "ours"); err != nil {
		t.Fatalf("CheckoutConflictSide ours: %v", err)
	}
	if err := AbortIntegration(dir); err != nil {
		t.Fatalf("AbortIntegration: %v", err)
	}
	if got := porcelain(t, dir); got != "" {
		t.Fatalf("tree should be clean after abort, got %q", got)
	}
	if err := AbortIntegration(dir); err == nil {
		t.Fatal("abort without a merge or rebase must fail")
	}
}

func TestRebaseOnto(t *testing.T) {
	dir := newRepo(t)
	commit(t, dir, "a.txt", "1\n", "base")
	mustSucceed(t, "branch", CreateBranchFromCommit(dir, "topic", "", true, false))
	commit(t, dir, "topic.txt", "t\n", "topic work")
	if _, err := runGit(dir, "checkout", "main"); err != nil {
		t.Fatalf("checkout main: %v", err)
	}
	commit(t, dir, "main.txt", "m\n", "main work")
	if _, err := runGit(dir, "checkout", "topic"); err != nil {
		t.Fatalf("checkout topic: %v", err)
	}

	mustSucceed(t, "rebase", RebaseOnto(dir, "main"))
	if out, _ := runGit(dir, "log", "--format=%s"); out != "topic work\nmain work\nbase" {
		t.Fatalf("history after rebase = %q", out)
	}
	if res := RebaseOnto(dir, " "); res.Success {
		t.Fatal("an empty target must be rejected")
	}
	if res := RebaseOnto(dir, "missing"); res.Success {
		t.Fatal("an unknown target must fail")
	}
}

func TestBisectRun_FindsCulprit(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("needs a POSIX shell")
	}
	dir := newRepo(t)
	good := commit(t, dir, "v.txt", "pass\n", "c1")
	commit(t, dir, "v.txt", "pass 2\n", "c2")
	bad := commit(t, dir, "v.txt", "fail\n", "c3")
	commit(t, dir, "v.txt", "fail 2\n", "c4")
	script := filepath.Join(t.TempDir(), "check.sh")
	writeFile(t, script, "#!/bin/sh\ngrep -q pass v.txt\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatalf("chmod: %v", err)
	}

	mustSucceed(t, "bisect start", BisectStart(dir, "HEAD", good))
	res := BisectRun(dir, script)
	mustSucceed(t, "bisect run", res)
	// The Bisect panel reads the culprit from stdout, whatever the git version prints.
	if got := FirstBadCommit(res.Stdout); got == "" || !strings.HasPrefix(bad, got) {
		t.Fatalf("culprit = %q, want %s\nstdout: %s\nstderr: %s", got, bad, res.Stdout, res.Stderr)
	}
	// Versions that keep the verdict out of stdout: it comes from stderr or from refs/bisect/bad.
	if got := FirstBadCommit(withCulpritLine(dir, "", "")); got != bad {
		t.Fatalf("culprit from refs/bisect/bad = %q, want %s", got, bad)
	}
	if got := FirstBadCommit(withCulpritLine(dir, "Bisecting", "abc123 is the first bad commit")); got != "abc123" {
		t.Fatalf("culprit from stderr = %q", got)
	}
	if res := BisectRun(dir, "  "); res.Success {
		t.Fatal("an empty test command must be rejected")
	}
	BisectReset(dir)
}

func TestAddDetachedWorktree(t *testing.T) {
	dir := newRepo(t)
	first := commit(t, dir, "a.txt", "1\n", "first")
	commit(t, dir, "a.txt", "2\n", "second")

	wt := filepath.Join(t.TempDir(), "wt")
	if err := AddDetachedWorktree(dir, wt, first); err != nil {
		t.Fatalf("AddDetachedWorktree: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(wt, "a.txt")); string(data) != "1\n" {
		t.Fatalf("worktree content = %q", data)
	}
	for _, ref := range []string{"", "-x", "a b"} {
		if err := AddDetachedWorktree(dir, wt+"2", ref); err == nil {
			t.Fatalf("ref %q must be rejected", ref)
		}
	}
	if err := RemoveWorktree(dir, wt, true); err != nil {
		t.Fatalf("RemoveWorktree: %v", err)
	}
}

// newRemotePair returns a working repo whose origin is a local bare repository.
func newRemotePair(t *testing.T) (work, bare string) {
	t.Helper()
	work = newRepo(t)
	commit(t, work, "a.txt", "1\n", "first")
	bare = filepath.Join(t.TempDir(), "origin.git")
	if _, err := runGit("", "init", "--bare", "-b", "main", bare); err != nil {
		t.Fatalf("init bare: %v", err)
	}
	if err := AddRemote(work, "origin", bare); err != nil {
		t.Fatalf("AddRemote: %v", err)
	}
	if err := Push(work, "main"); err != nil {
		t.Fatalf("Push: %v", err)
	}
	return work, bare
}

func TestRemoteWorkflow_FetchPullForcePushAndTracking(t *testing.T) {
	work, bare := newRemotePair(t)

	// A second clone pushes a commit that the first one pulls.
	other := filepath.Join(t.TempDir(), "other")
	if _, err := runGit("", "clone", "-q", bare, other); err != nil {
		t.Fatalf("clone: %v", err)
	}
	if err := ConfigureUser(other, "Other", "o@example.com"); err != nil {
		t.Fatalf("ConfigureUser: %v", err)
	}
	commit(t, other, "b.txt", "2\n", "from other")
	if _, err := runGit(other, "push", "-q", "origin", "main"); err != nil {
		t.Fatalf("push from other: %v", err)
	}
	if _, err := runGit(other, "push", "-q", "origin", "main:feature"); err != nil {
		t.Fatalf("push feature: %v", err)
	}

	if err := Fetch(work); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if err := Pull(work, ""); err != nil {
		t.Fatalf("Pull: %v", err)
	}
	if got := headSubject(t, work); got != "from other" {
		t.Fatalf("HEAD after pull = %q", got)
	}

	if err := CheckoutRemoteBranch(work, "remotes/origin/feature"); err != nil {
		t.Fatalf("CheckoutRemoteBranch: %v", err)
	}
	if branch, _ := runGit(work, "rev-parse", "--abbrev-ref", "HEAD"); branch != "feature" {
		t.Fatalf("current branch = %q", branch)
	}
	if _, err := runGit(work, "checkout", "-q", "main"); err != nil {
		t.Fatalf("checkout main: %v", err)
	}
	// The local branch exists now: a second checkout switches to it.
	if err := CheckoutRemoteBranch(work, "origin/feature"); err != nil {
		t.Fatalf("CheckoutRemoteBranch existing: %v", err)
	}
	if err := CheckoutRemoteBranch(work, " "); err == nil {
		t.Fatal("an empty remote branch must be rejected")
	}
	if _, err := runGit(work, "checkout", "-q", "main"); err != nil {
		t.Fatalf("checkout main: %v", err)
	}

	mustSucceed(t, "amend", AmendCommit(work, "rewritten", false))
	mustSucceed(t, "force push", ForcePush(work, "main"))
	if out, _ := runGit(bare, "log", "-1", "--format=%s", "main"); out != "rewritten" {
		t.Fatalf("origin main = %q", out)
	}
	if res := ForcePush(work, " "); res.Success {
		t.Fatal("an empty branch must be rejected")
	}

	if err := RemoveRemote(work, "origin"); err != nil {
		t.Fatalf("RemoveRemote: %v", err)
	}
	if res := ForcePush(work, "main"); res.Success || !strings.Contains(res.Error, "origin") {
		t.Fatalf("force push without origin must explain why, got %+v", res)
	}
}

func TestCloneRejectsInvalidInput(t *testing.T) {
	if err := Clone("--upload-pack=x", t.TempDir()); err == nil {
		t.Fatal("option-like URLs must be rejected")
	}
	if err := Clone("https://example.invalid/repo.git", " "); err == nil {
		t.Fatal("an empty destination must be rejected")
	}
}

func TestWebURLsFromOrigin(t *testing.T) {
	dir := newRepo(t)
	if RemoteWebURL(dir) != "" || CompareWebURL(dir, "a", "b") != "" {
		t.Fatal("a repository without origin has no web URL")
	}
	if err := AddRemote(dir, "origin", "git@github.com:acme/app.git"); err != nil {
		t.Fatalf("AddRemote: %v", err)
	}
	if got := RemoteWebURL(dir); got != "https://github.com/acme/app" {
		t.Fatalf("RemoteWebURL = %q", got)
	}
	if got := CompareWebURL(dir, "main", "topic"); got != "https://github.com/acme/app/compare/main...topic" {
		t.Fatalf("CompareWebURL = %q", got)
	}
}

func TestSmallHelpers(t *testing.T) {
	if got := localBranchName("remotes/origin/feat/x"); got != "feat/x" {
		t.Fatalf("localBranchName = %q", got)
	}
	if got := joinStreams(" a ", ""); got != "a" {
		t.Fatalf("joinStreams = %q", got)
	}
	if got := joinStreams("", "b"); got != "b" {
		t.Fatalf("joinStreams = %q", got)
	}
	if got := joinStreams("a", "b"); got != "a\nb" {
		t.Fatalf("joinStreams = %q", got)
	}
	var ahead, behind int
	parseAheadBehind("3\t5", &ahead, &behind)
	if ahead != 3 || behind != 5 {
		t.Fatalf("parseAheadBehind = %d/%d", ahead, behind)
	}
	parseAheadBehind("garbage", &ahead, &behind)
	if ahead != 3 || behind != 5 {
		t.Fatal("malformed input must leave the counters untouched")
	}
}
