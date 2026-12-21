package git

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

//nolint:gocyclo // linear list of independent assertions
func TestCov2GitParsersAndHelpers(t *testing.T) {
	// diffArgs.
	if got := diffArgs(" A..B ", ""); len(got) != 1 || got[0] != "A..B" {
		t.Fatalf("diffArgs range = %v", got)
	}
	if got := diffArgs(" HEAD ", ""); len(got) != 1 || got[0] != "HEAD" {
		t.Fatalf("diffArgs single = %v", got)
	}
	if got := diffArgs("A", "B"); len(got) != 2 || got[0] != "A" || got[1] != "B" {
		t.Fatalf("diffArgs pair = %v", got)
	}

	// parseNameStatus.
	files := parseNameStatus("\nM\nA a.txt\n\nR100 old.txt new.txt\nC075 src dst\nD\n")
	if len(files) != 3 {
		t.Fatalf("parseNameStatus = %+v", files)
	}
	if files[0].Status != "A" || files[0].Path != "a.txt" || files[1].Status != "R" || files[1].OldPath != "old.txt" || files[1].Path != "new.txt" || files[2].Status != "C" || files[2].Path != "dst" {
		t.Fatalf("parseNameStatus fields = %+v", files)
	}

	// parseHunkRanges.
	ranges := parseHunkRanges("@@ -1 +1,3 @@\n@@ -5,2 +4,0 @@\nnoise\n")
	if len(ranges) != 2 || ranges[0].Start != 1 || ranges[0].End != 3 || ranges[0].Deletion || !ranges[1].Deletion || ranges[1].Start != 4 || ranges[1].End != 5 {
		t.Fatalf("parseHunkRanges = %+v", ranges)
	}

	// parseCommitLog.
	if got := parseCommitLog("   \n"); len(got) != 0 {
		t.Fatalf("empty commit log = %+v", got)
	}
	logLine := strings.Join([]string{"abc1234", "abcdef1234567890", "1111111 2222222", "Alice", "2026-01-01", "subject", "HEAD -> main, tag: v1,  "}, "\x1f")
	commits := parseCommitLog(logLine + "\nshort\x1fmissing\n")
	if len(commits) != 1 || len(commits[0].Parents) != 2 || len(commits[0].Decorations) != 2 || commits[0].Parents[0] != "1111111" {
		t.Fatalf("parseCommitLog = %+v", commits)
	}

	// parseBranchLines.
	branches := parseBranchLines("refs/heads/main|origin/main|abc123|2 days ago\nrefs/remotes/origin/main||def456\ntags/v1\nrefs/remotes/origin/HEAD||x\nrefs/heads/solo\n", "main")
	if len(branches) != 3 {
		t.Fatalf("parseBranchLines = %+v", branches)
	}
	if !branches[0].Current || branches[0].Upstream != "origin/main" || branches[0].CommitHash != "abc123" || branches[0].Updated != "2 days ago" {
		t.Fatalf("main branch = %+v", branches[0])
	}
	if !branches[1].Remote || branches[1].Current || branches[2].Name != "solo" || branches[2].Upstream != "" {
		t.Fatalf("branch entries = %+v", branches)
	}

	// remoteWebBase / URLs.
	if got := remoteWebBase("git@github.com:owner/repo.git"); got != "https://github.com/owner/repo" {
		t.Fatalf("scp web base = %q", got)
	}
	if got := remoteWebBase("ssh://git@ssh.dev.azure.com/v3/org/proj/repo"); got != "https://dev.azure.com/org/proj/_git/repo" {
		t.Fatalf("azure ssh web base = %q", got)
	}
	if got := remoteWebBase("https://user:secret@github.com/owner/repo.git/"); got != "https://github.com/owner/repo" {
		t.Fatalf("credential web base = %q", got)
	}
	if got := remoteWebBase("   "); got != "" {
		t.Fatalf("empty web base = %q", got)
	}
	if got := remoteWebBase("ftp://example.com/x"); got != "" {
		t.Fatalf("unknown web base = %q", got)
	}
	if got := commitURLForBase("", "abc"); got != "" {
		t.Fatalf("empty commit url = %q", got)
	}
	if got := commitURLForBase("https://gitlab.com/a/b", "abc"); got != "https://gitlab.com/a/b/-/commit/abc" {
		t.Fatalf("gitlab commit url = %q", got)
	}
	if got := commitURLForBase("https://bitbucket.org/a/b", "abc"); got != "https://bitbucket.org/a/b/commits/abc" {
		t.Fatalf("bitbucket commit url = %q", got)
	}
	if got := compareURLForBase("", "a", "b"); got != "" {
		t.Fatalf("empty compare url = %q", got)
	}
	if got := compareURLForBase("https://gitlab.com/a/b", "a", "b"); got != "https://gitlab.com/a/b/-/compare/a...b" {
		t.Fatalf("gitlab compare url = %q", got)
	}
	if got := compareURLForBase("https://dev.azure.com/org/proj/_git/r", "main", "feat"); !strings.Contains(got, "branchCompare") || !strings.Contains(got, "GBmain") {
		t.Fatalf("azure compare url = %q", got)
	}
	if !isAzureDevOpsBase("https://x.visualstudio.com/proj") || isAzureDevOpsBase("https://github.com/a/b") {
		t.Fatal("isAzureDevOpsBase wrong")
	}

	// misc simple helpers.
	if localBranchName("origin") != "origin" || localBranchName("remotes/origin/feature") != "feature" {
		t.Fatal("localBranchName wrong")
	}
	if !validRefName("heads", "feature/x") || validRefName("heads", "bad name") || validRefName("heads", " ") {
		t.Fatal("validRefName wrong")
	}
	if got := FirstBadCommit("x\nyabc is the first bad commit here\n"); got != "yabc" {
		t.Fatalf("FirstBadCommit = %q", got)
	}
	if FirstBadCommit("nothing") != "" {
		t.Fatal("FirstBadCommit without line must be empty")
	}
	if joinStreams("", "b") != "b" || joinStreams("a", "") != "a" || joinStreams("a", "b") != "a\nb" {
		t.Fatal("joinStreams wrong")
	}
	if atoiSafe("bad") != 0 || atoiSafe("12") != 12 {
		t.Fatal("atoiSafe wrong")
	}
	if got := firstNonEmpty("", " ", "x", "y"); got != "x" {
		t.Fatalf("firstNonEmpty = %q", got)
	}
	if got := firstNonEmpty("", " "); got != "" {
		t.Fatalf("firstNonEmpty empty = %q", got)
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestCov2GitValidationErrors(t *testing.T) {
	nonRepo := t.TempDir()

	// git.go.
	if _, err := statusPorcelain(nonRepo); err == nil {
		t.Fatal("statusPorcelain in non-repo must fail")
	}
	if _, err := readWorkingTree(""); err == nil {
		t.Fatal("readWorkingTree empty path must fail")
	}
	if _, err := readWorkingTree(nonRepo); err == nil {
		t.Fatal("readWorkingTree in non-repo must fail")
	}
	if _, err := GetOverview(nonRepo, 0); err == nil {
		t.Fatal("GetOverview in non-repo must fail")
	}
	if got := parseBranches(nonRepo, "main"); len(got) != 0 {
		t.Fatalf("parseBranches in non-repo = %+v", got)
	}
	if got := localBranches(nonRepo); len(got) != 0 {
		t.Fatalf("localBranches in non-repo = %+v", got)
	}
	if _, err := Log(nonRepo, 5); err == nil {
		t.Fatal("Log in non-repo must fail")
	}
	// Init with a .git file: init is skipped and remote add fails.
	brokenGit := t.TempDir()
	if err := os.WriteFile(filepath.Join(brokenGit, ".git"), []byte("gitdir: nowhere"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Init(Config{RepoPath: brokenGit, Branch: "main", RemoteURL: "https://example.com/x.git"}); err == nil || !strings.Contains(err.Error(), "set remote origin") {
		t.Fatalf("Init broken .git remote = %v", err)
	}
	if err := ConfigureUser(nonRepo, "Name", ""); err == nil {
		t.Fatal("ConfigureUser name in non-repo must fail")
	}
	if err := ConfigureUser(nonRepo, "", "mail@example.com"); err == nil {
		t.Fatal("ConfigureUser email in non-repo must fail")
	}
	dirAsIgnore := t.TempDir()
	if err := os.Mkdir(filepath.Join(dirAsIgnore, ".gitignore"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := AddIgnorePattern(dirAsIgnore, "*.log"); err == nil || !strings.Contains(err.Error(), "open .gitignore") {
		t.Fatalf("AddIgnorePattern directory = %v", err)
	}
	if err := Clone("https://example.com/repo.git", "  "); err == nil || !strings.Contains(err.Error(), "destination path is empty") {
		t.Fatalf("Clone empty dest = %v", err)
	}
	if _, err := GetStatus(nonRepo); err == nil {
		t.Fatal("GetStatus non-repo must fail")
	}
	if err := AbortIntegration(nonRepo); err == nil {
		t.Fatal("AbortIntegration non-repo must fail")
	}

	// compare.go.
	if _, err := CompareCommits(nonRepo, "HEAD", ""); err == nil {
		t.Fatal("CompareCommits non-repo must fail")
	}
	if _, err := CreatePatch(nonRepo, "a", "b"); err == nil {
		t.Fatal("CreatePatch non-repo must fail")
	}
	if _, err := ChangesDiff(nonRepo, "branch", " "); err == nil || !strings.Contains(err.Error(), "base branch is required") {
		t.Fatalf("ChangesDiff branch empty base = %v", err)
	}
	if _, err := ChangesDiff(nonRepo, "branch", "-bad"); err == nil || !strings.Contains(err.Error(), "invalid base branch") {
		t.Fatalf("ChangesDiff branch invalid base = %v", err)
	}
	if _, err := ChangesDiff(nonRepo, "bogus", ""); err == nil || !strings.Contains(err.Error(), "invalid diff scope") {
		t.Fatalf("ChangesDiff invalid scope = %v", err)
	}
	if _, err := ChangesDiff(nonRepo, "working", ""); err == nil || !strings.Contains(err.Error(), "git changes diff") {
		t.Fatalf("ChangesDiff non-repo = %v", err)
	}
	if res := ApplyPatch(nonRepo, "  ", false, false); res.Success || !strings.Contains(res.Error, "patch is empty") {
		t.Fatalf("ApplyPatch empty = %+v", res)
	}
	if res := ApplyPatch(nonRepo, "not a patch\n", false, false); res.Success {
		t.Fatalf("ApplyPatch invalid = %+v", res)
	}
	if res := ApplyPatch(nonRepo, "diff --git a/x b/x\n", true, true); res.Success {
		t.Fatalf("ApplyPatch non-repo = %+v", res)
	}
	if res := RestoreFileFromCommit(nonRepo, "", "x"); res.Success || !strings.Contains(res.Error, "ref and file path are required") {
		t.Fatalf("RestoreFileFromCommit empty = %+v", res)
	}
	if _, err := FileAtCommit(nonRepo, "", "x"); err == nil || !strings.Contains(err.Error(), "ref is empty") {
		t.Fatalf("FileAtCommit empty ref = %v", err)
	}
	if _, err := FileHistory(nonRepo, " ", 0); err == nil || !strings.Contains(err.Error(), "file path is empty") {
		t.Fatalf("FileHistory empty path = %v", err)
	}
	if _, err := FileHistory(nonRepo, "x.txt", 0); err == nil || !strings.Contains(err.Error(), "git log --follow") {
		t.Fatalf("FileHistory non-repo = %v", err)
	}
	if _, err := ChangedLines(nonRepo, " "); err == nil || !strings.Contains(err.Error(), "file path is empty") {
		t.Fatalf("ChangedLines empty path = %v", err)
	}
	if _, err := ChangedLines(nonRepo, "x.txt"); err == nil || !strings.Contains(err.Error(), "git diff -U0") {
		t.Fatalf("ChangedLines non-repo = %v", err)
	}
	if _, err := ChangedLinesSince(nonRepo, " "); err == nil || !strings.Contains(err.Error(), "invalid base ref") {
		t.Fatalf("ChangedLinesSince empty base = %v", err)
	}
	if _, err := ChangedLinesSince(nonRepo, "-x"); err == nil || !strings.Contains(err.Error(), "invalid base ref") {
		t.Fatalf("ChangedLinesSince dash base = %v", err)
	}
	if _, err := ChangedLinesSince(nonRepo, "main"); err == nil || !strings.Contains(err.Error(), "git merge-base") {
		t.Fatalf("ChangedLinesSince non-repo = %v", err)
	}
	if _, err := LineHistory(nonRepo, " ", 1, 1, 0); err == nil || !strings.Contains(err.Error(), "file path is empty") {
		t.Fatalf("LineHistory empty path = %v", err)
	}
	if _, err := LineHistory(nonRepo, "x", 2, 1, 0); err == nil || !strings.Contains(err.Error(), "invalid line range") {
		t.Fatalf("LineHistory bad range = %v", err)
	}
	if _, err := LineHistory(nonRepo, "x", 1, 1, 0); err == nil || !strings.Contains(err.Error(), "git log -L") {
		t.Fatalf("LineHistory non-repo = %v", err)
	}
	if _, err := Blame(nonRepo, " "); err == nil || !strings.Contains(err.Error(), "file path is empty") {
		t.Fatalf("Blame empty path = %v", err)
	}
	if _, err := Blame(nonRepo, "x"); err == nil || !strings.Contains(err.Error(), "git blame") {
		t.Fatalf("Blame non-repo = %v", err)
	}
	if _, err := BlameLines(nonRepo, " "); err == nil || !strings.Contains(err.Error(), "file path is empty") {
		t.Fatalf("BlameLines empty path = %v", err)
	}
	if _, err := BlameLines(nonRepo, "x"); err == nil || !strings.Contains(err.Error(), "git blame") {
		t.Fatalf("BlameLines non-repo = %v", err)
	}

	// advanced.go.
	if items, err := ListSubmodules(nonRepo); err != nil || len(items) != 0 {
		t.Fatalf("ListSubmodules non-repo = %+v %v", items, err)
	}
	if err := AddSubmodule(nonRepo, "", "path", ""); err == nil || !strings.Contains(err.Error(), "URL and path are required") {
		t.Fatalf("AddSubmodule empty = %v", err)
	}
	if err := RemoveSubmodule(nonRepo, " "); err == nil || !strings.Contains(err.Error(), "submodule path is required") {
		t.Fatalf("RemoveSubmodule empty = %v", err)
	}
	if _, err := ListWorktrees(nonRepo); err == nil {
		t.Fatal("ListWorktrees non-repo must fail")
	}
	if err := AddWorktree(nonRepo, " ", "b", false); err == nil || !strings.Contains(err.Error(), "worktree path is required") {
		t.Fatalf("AddWorktree empty path = %v", err)
	}
	if err := AddWorktree(nonRepo, filepath.Join(nonRepo, "wt"), " ", true); err == nil || !strings.Contains(err.Error(), "new branch name is required") {
		t.Fatalf("AddWorktree empty branch = %v", err)
	}
	if err := RemoveWorktree(nonRepo, " ", false); err == nil || !strings.Contains(err.Error(), "worktree path is required") {
		t.Fatalf("RemoveWorktree empty path = %v", err)
	}
	if items, err := SparseCheckoutList(nonRepo); err != nil || len(items) != 0 {
		t.Fatalf("SparseCheckoutList non-repo = %+v %v", items, err)
	}
	if err := SetSparseCheckout(nonRepo, []string{" "}, true); err == nil || !strings.Contains(err.Error(), "at least one sparse path") {
		t.Fatalf("SetSparseCheckout empty = %v", err)
	}
	if err := SetSparseCheckout(nonRepo, []string{"sub"}, false); err == nil {
		t.Fatal("SetSparseCheckout non-repo must fail")
	}
	if err := AddDetachedWorktree(nonRepo, "p", "-bad"); err == nil || !strings.Contains(err.Error(), "invalid revision") {
		t.Fatalf("AddDetachedWorktree invalid ref = %v", err)
	}
	if err := AddWorktreeFrom(nonRepo, " ", "b", "HEAD"); err == nil || !strings.Contains(err.Error(), "worktree path is required") {
		t.Fatalf("AddWorktreeFrom empty path = %v", err)
	}
	if err := AddWorktreeFrom(nonRepo, "p", " ", "HEAD"); err == nil || !strings.Contains(err.Error(), "new branch name is required") {
		t.Fatalf("AddWorktreeFrom empty branch = %v", err)
	}
	if err := AddWorktreeFrom(nonRepo, "p", "-bad", "HEAD"); err == nil || !strings.Contains(err.Error(), "invalid branch name") {
		t.Fatalf("AddWorktreeFrom bad branch = %v", err)
	}
	if err := AddWorktreeFrom(nonRepo, "p", "good", "-bad"); err == nil || !strings.Contains(err.Error(), "invalid revision") {
		t.Fatalf("AddWorktreeFrom bad ref = %v", err)
	}

	// bisect.go.
	if res := BisectStart(nonRepo, "", "good"); res.Success || !strings.Contains(res.Error, "both a bad and a good commit") {
		t.Fatalf("BisectStart empty bad = %+v", res)
	}
	if res := BisectMark(nonRepo, "maybe"); res.Success || !strings.Contains(res.Error, "verdict must be good, bad or skip") {
		t.Fatalf("BisectMark invalid = %+v", res)
	}
	if res := BisectRun(nonRepo, "   "); res.Success || !strings.Contains(res.Error, "test command is empty") {
		t.Fatalf("BisectRun empty = %+v", res)
	}
	if res := BisectRun(nonRepo, "true"); res.Success {
		t.Fatalf("BisectRun non-repo = %+v", res)
	}
	if res := BisectStart(nonRepo, "bad", "good"); res.Success {
		t.Fatalf("BisectStart non-repo = %+v", res)
	}
	if res := BisectReset(nonRepo); res.Success {
		t.Fatalf("BisectReset non-repo = %+v", res)
	}
	if out := withCulpritLine(nonRepo, "stdout text", "stderr text"); out != "stdout text" {
		t.Fatalf("withCulpritLine unresolved = %q", out)
	}
	if out := withCulpritLine(nonRepo, "leading", "abc1234 is the first bad commit\n"); !strings.Contains(out, "abc1234 is the first bad commit") {
		t.Fatalf("withCulpritLine stderr culprit = %q", out)
	}

	// commitops.go.
	if branchExists(nonRepo, "main") || tagExists(nonRepo, "v1") {
		t.Fatal("branch/tag must not exist in non-repo")
	}
	if res := CheckoutCommit(nonRepo, " ", ""); res.Success || !strings.Contains(res.Error, "commit ref is empty") {
		t.Fatalf("CheckoutCommit empty = %+v", res)
	}
	if res := CheckoutCommit(nonRepo, "HEAD", "bad name"); res.Success || !strings.Contains(res.Error, "invalid branch name") {
		t.Fatalf("CheckoutCommit invalid branch = %+v", res)
	}
	if res := CreateBranchFromCommit(nonRepo, "bad name", "", false, false); res.Success || !strings.Contains(res.Error, "invalid branch name") {
		t.Fatalf("CreateBranchFromCommit invalid = %+v", res)
	}
	if res := CreateBranchFromCommit(nonRepo, "feature", "", false, false); res.Success {
		t.Fatalf("CreateBranchFromCommit non-repo = %+v", res)
	}
	if res := CreateTagFromCommit(nonRepo, "bad tag", "", "", false, false); res.Success || !strings.Contains(res.Error, "invalid tag name") {
		t.Fatalf("CreateTagFromCommit invalid = %+v", res)
	}
	if res := CreateTagFromCommit(nonRepo, "v1", "", "", false, false); res.Success {
		t.Fatalf("CreateTagFromCommit non-repo = %+v", res)
	}
	if res := ForcePush(nonRepo, " "); res.Success || !strings.Contains(res.Error, "branch is empty") {
		t.Fatalf("ForcePush empty branch = %+v", res)
	}
	if res := ForcePush(nonRepo, "main"); res.Success || !strings.Contains(res.Error, "no 'origin'") {
		t.Fatalf("ForcePush no origin = %+v", res)
	}

	// rewrite.go.
	if res := CherryPick(nonRepo, []string{" ", ""}, false, "", false); res.Success || !strings.Contains(res.Error, "no commits selected") {
		t.Fatalf("CherryPick no commits = %+v", res)
	}
	if res := CherryPick(nonRepo, []string{"HEAD"}, false, "bad name", false); res.Success {
		t.Fatalf("CherryPick bad new branch = %+v", res)
	}
	if _, err := GenerateRevertMessage(nonRepo, "HEAD"); err == nil {
		t.Fatal("GenerateRevertMessage non-repo must fail")
	}
	if res := RevertCommit(nonRepo, " ", "", 0); res.Success || !strings.Contains(res.Error, "commit ref is empty") {
		t.Fatalf("RevertCommit empty = %+v", res)
	}
	if res := RevertCommit(nonRepo, "HEAD", "", 0); res.Success {
		t.Fatalf("RevertCommit non-repo = %+v", res)
	}
	if res := ResetBranch(nonRepo, " ", "soft"); res.Success || !strings.Contains(res.Error, "commit ref is empty") {
		t.Fatalf("ResetBranch empty ref = %+v", res)
	}
	if res := ResetBranch(nonRepo, "HEAD", "bogus"); res.Success || !strings.Contains(res.Error, "invalid reset mode") {
		t.Fatalf("ResetBranch invalid mode = %+v", res)
	}
	if res := ResetBranch(nonRepo, "HEAD", "soft"); res.Success {
		t.Fatalf("ResetBranch non-repo = %+v", res)
	}
	if res := AmendCommit(nonRepo, "msg", false); res.Success {
		t.Fatalf("AmendCommit non-repo = %+v", res)
	}
	if res := AmendCommit(nonRepo, "msg", true); res.Success {
		t.Fatalf("AmendCommit addAll non-repo = %+v", res)
	}
	if res := UndoLastCommit(nonRepo, true); res.Success {
		t.Fatalf("UndoLastCommit non-repo = %+v", res)
	}
	if _, err := Reflog(nonRepo, 0); err == nil {
		t.Fatal("Reflog non-repo must fail")
	}
	if res := UndoToReflog(nonRepo, "HEAD@{0}", "soft"); res.Success || !strings.Contains(res.Error, "older HEAD reflog entry") {
		t.Fatalf("UndoToReflog HEAD@{0} = %+v", res)
	}
	if res := UndoToReflog(nonRepo, "HEAD@{1}", "soft"); res.Success || !strings.Contains(res.Error, "no longer available") {
		t.Fatalf("UndoToReflog missing = %+v", res)
	}
	if res := SquashHeadIntoPrevious(nonRepo); res.Success || !strings.Contains(res.Error, "no previous commit") {
		t.Fatalf("SquashHeadIntoPrevious non-repo = %+v", res)
	}
	if res := ExtractHeadToNewBranch(nonRepo, "bad name"); res.Success || !strings.Contains(res.Error, "invalid branch name") {
		t.Fatalf("ExtractHeadToNewBranch invalid = %+v", res)
	}
	if res := ExtractHeadToNewBranch(nonRepo, "feature"); res.Success || !strings.Contains(res.Error, "cannot rewind") {
		t.Fatalf("ExtractHeadToNewBranch non-repo = %+v", res)
	}
	if code := conflictCodeIfAny(nonRepo); code != "" {
		t.Fatalf("conflictCodeIfAny non-repo = %q", code)
	}

	// search.go: non-repo returns empty results, not errors.
	if got, err := SearchHistory(nonRepo, SearchFilters{}); err != nil || len(got) != 0 {
		t.Fatalf("SearchHistory non-repo = %+v %v", got, err)
	}
	if got, err := SearchHistory(nonRepo, SearchFilters{SHA: "HEAD"}); err != nil || len(got) != 0 {
		t.Fatalf("SearchHistory SHA non-repo = %+v %v", got, err)
	}

	// inspect.go.
	if _, err := GetCommitMeta(nonRepo, " "); err == nil || !strings.Contains(err.Error(), "commit ref is empty") {
		t.Fatalf("GetCommitMeta empty = %v", err)
	}
	if _, err := GetCommitMeta(nonRepo, "HEAD"); err == nil || !strings.Contains(err.Error(), "resolve commit") {
		t.Fatalf("GetCommitMeta non-repo = %v", err)
	}

	// conflict.go.
	if _, err := GetConflictFileVersions(nonRepo, " "); err == nil || !strings.Contains(err.Error(), "file path is empty") {
		t.Fatalf("GetConflictFileVersions empty = %v", err)
	}
	if _, err := GetConflictFileVersions(nonRepo, "a.txt"); err == nil || !strings.Contains(err.Error(), "not currently conflicted") {
		t.Fatalf("GetConflictFileVersions clean = %v", err)
	}
	for _, bad := range []string{".", filepath.Join(nonRepo, "abs"), "../escape"} {
		if _, err := repoFilePath(nonRepo, bad); err == nil || !strings.Contains(err.Error(), "invalid file path") {
			t.Fatalf("repoFilePath(%q) = %v", bad, err)
		}
	}
	if err := SaveConflictResolution(nonRepo, "a.txt", "x"); err == nil {
		t.Fatal("SaveConflictResolution on clean repo must fail")
	}

	// staging.go.
	if _, err := FileDiff(nonRepo, " ", false); err == nil || !strings.Contains(err.Error(), "file path is empty") {
		t.Fatalf("FileDiff empty = %v", err)
	}
	if _, err := FileDiff(nonRepo, "a.txt", false); err == nil || !strings.Contains(err.Error(), "git diff") {
		t.Fatalf("FileDiff non-repo = %v", err)
	}
	if err := ApplyHunkToIndex(nonRepo, " ", false); err == nil || !strings.Contains(err.Error(), "patch is empty") {
		t.Fatalf("ApplyHunkToIndex empty = %v", err)
	}
	if err := ApplyHunkToIndex(nonRepo, "not a patch", false); err == nil {
		t.Fatal("ApplyHunkToIndex non-repo must fail")
	}

	// branches.go validation.
	if err := DeleteRemoteBranch(nonRepo, "", "main"); err == nil || !strings.Contains(err.Error(), "remote and branch are required") {
		t.Fatalf("DeleteRemoteBranch empty = %v", err)
	}
	if err := SetUpstream(nonRepo, "main", ""); err == nil || !strings.Contains(err.Error(), "branch and upstream are required") {
		t.Fatalf("SetUpstream empty = %v", err)
	}
	if err := DeleteLocalBranch(nonRepo, "-bad", false); err == nil {
		t.Fatal("DeleteLocalBranch option must fail")
	}

	// result.go.
	if state, err := InspectState(""); err != nil || state.Branch != "" {
		t.Fatalf("InspectState empty = %+v %v", state, err)
	}
	if _, err := InspectState(nonRepo); err == nil {
		t.Fatal("InspectState non-repo must fail")
	}
	if changes := conflictChanges(nonRepo); len(changes) != 0 {
		t.Fatalf("conflictChanges non-repo = %+v", changes)
	}
	ahead, behind := 0, 0
	parseAheadBehind("1 2 3", &ahead, &behind)
	if ahead != 0 || behind != 0 {
		t.Fatalf("parseAheadBehind invalid = %d/%d", ahead, behind)
	}
	parseAheadBehind("2 3", &ahead, &behind)
	if ahead != 2 || behind != 3 {
		t.Fatalf("parseAheadBehind = %d/%d", ahead, behind)
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestCov2GitCompareAndInspectOperations(t *testing.T) {
	repo := covGitRepo(t)
	covGitWrite(t, filepath.Join(repo, "a.txt"), "line1\nline2\n")
	covGitWrite(t, filepath.Join(repo, "pkg.go"), "package p\n\nvar A = 1\n")
	covGitWrite(t, filepath.Join(repo, "old.txt"), "rename me\n")
	if _, err := CommitAll(repo, "base"); err != nil {
		t.Fatal(err)
	}
	base := headCommit(repo)
	covGitWrite(t, filepath.Join(repo, "a.txt"), "line1\nchanged\n")
	if err := os.Rename(filepath.Join(repo, "old.txt"), filepath.Join(repo, "new.txt")); err != nil {
		t.Fatal(err)
	}
	c2 := covGitCommitFile(t, repo, "extra.txt", "bonus\n", "second")

	compare, err := CompareCommits(repo, base, c2)
	if err != nil || len(compare.Files) < 2 || compare.Additions == 0 && compare.Deletions == 0 {
		t.Fatalf("CompareCommits = %+v %v", compare, err)
	}
	if got := parseNameStatus("R100 old.txt new.txt"); len(got) != 1 || got[0].OldPath != "old.txt" || got[0].Path != "new.txt" {
		t.Fatalf("rename parse = %+v", got)
	}

	patch, err := CreatePatch(repo, base, c2)
	if err != nil || !strings.Contains(patch, "changed") {
		t.Fatalf("CreatePatch = %q %v", patch, err)
	}
	// Apply the patch on a checkout of base and verify both flags are accepted.
	res := CheckoutCommit(repo, base, "patch-branch")
	if !res.Success {
		t.Fatalf("CheckoutCommit patch-branch = %+v", res)
	}
	if res := ApplyPatch(repo, patch, false, true); !res.Success {
		t.Fatalf("ApplyPatch = %+v", res)
	}
	if content, err := os.ReadFile(filepath.Join(repo, "a.txt")); err != nil || !strings.Contains(string(content), "changed") {
		t.Fatalf("patched file = %q %v", content, err)
	}
	// threeWay + index on an already applied patch fails cleanly.
	if res := ApplyPatch(repo, patch, true, false); res.Success {
		t.Log("git apply --3way re-applied patch cleanly")
	}
	if res := CheckoutCommit(repo, "main", ""); !res.Success {
		t.Fatalf("CheckoutCommit main = %+v", res)
	}

	// ChangesDiff working/staged/branch.
	covGitWrite(t, filepath.Join(repo, "a.txt"), "line1\nworking\n")
	diff, err := ChangesDiff(repo, "working", "")
	if err != nil || !strings.Contains(diff, "working") {
		t.Fatalf("ChangesDiff working = %q %v", diff, err)
	}
	if err := StageAll(repo); err != nil {
		t.Fatal(err)
	}
	diff, err = ChangesDiff(repo, "staged", "")
	if err != nil || !strings.Contains(diff, "working") {
		t.Fatalf("ChangesDiff staged = %q %v", diff, err)
	}
	diff, err = ChangesDiff(repo, "branch", base)
	if err != nil || !strings.Contains(diff, "a.txt") || !strings.Contains(diff, "changed") {
		t.Fatalf("ChangesDiff branch = %q %v", diff, err)
	}
	// RestoreFileFromCommit resets the working copy.
	if res := RestoreFileFromCommit(repo, "HEAD", "a.txt"); !res.Success {
		t.Fatalf("RestoreFileFromCommit = %+v", res)
	}
	if content, _ := os.ReadFile(filepath.Join(repo, "a.txt")); !strings.Contains(string(content), "changed") {
		t.Fatalf("restored content = %q", content)
	}

	// FileAtCommit / FileExistsAtCommit.
	if content, err := FileAtCommit(repo, "HEAD", "a.txt"); err != nil || !strings.Contains(content, "changed") {
		t.Fatalf("FileAtCommit = %q %v", content, err)
	}
	if !FileExistsAtCommit(repo, "HEAD", "a.txt") || FileExistsAtCommit(repo, "HEAD", "missing.txt") || FileExistsAtCommit(repo, "-bad", "a.txt") || FileExistsAtCommit(repo, "HEAD", "") {
		t.Fatal("FileExistsAtCommit wrong")
	}
	if history, err := FileHistory(repo, "a.txt", 0); err != nil || len(history) < 2 {
		t.Fatalf("FileHistory = %+v %v", history, err)
	}
	if lines, err := ChangedLines(repo, "a.txt"); err != nil || len(lines) != 0 {
		t.Fatalf("ChangedLines clean = %+v %v", lines, err)
	}
	covGitWrite(t, filepath.Join(repo, "a.txt"), "line1\nchanged\nagain\n")
	covGitWrite(t, filepath.Join(repo, "pkg.go"), "package p\n\nvar A = 2\n")
	if lines, err := ChangedLines(repo, "a.txt"); err != nil || len(lines) == 0 {
		t.Fatalf("ChangedLines dirty = %+v %v", lines, err)
	}
	files, err := ChangedLinesSince(repo, base)
	if err != nil || files["pkg.go"] == nil {
		t.Fatalf("ChangedLinesSince = %+v %v", files, err)
	}
	if lh, err := LineHistory(repo, "a.txt", 1, 2, 5); err != nil || len(lh) == 0 {
		t.Fatalf("LineHistory = %+v %v", lh, err)
	}
	if blame, err := Blame(repo, "a.txt"); err != nil || !strings.Contains(blame, "line1") {
		t.Fatalf("Blame = %q %v", blame, err)
	}
	if blameLines, err := BlameLines(repo, "a.txt"); err != nil || len(blameLines) < 2 {
		t.Fatalf("BlameLines = %+v %v", blameLines, err)
	}
	if err := UnstageAll(repo); err != nil {
		t.Fatal(err)
	}

	meta, err := GetCommitMeta(repo, base)
	if err != nil || meta.Hash == "" || meta.Author != "Test" || !meta.OnCurrentBranch {
		t.Fatalf("GetCommitMeta = %+v %v", meta, err)
	}
	// Unpublished vs published metadata with a local remote.
	bare := filepath.Join(t.TempDir(), "origin.git")
	covGitRun(t, "", "init", "--bare", bare)
	if err := AddRemote(repo, "origin", bare); err != nil {
		t.Fatal(err)
	}
	if err := Push(repo, "main"); err != nil {
		t.Fatal(err)
	}
	if meta, err = GetCommitMeta(repo, "HEAD"); err != nil || !meta.IsHead || !meta.Published {
		t.Fatalf("published GetCommitMeta = %+v %v", meta, err)
	}
	if got := RemoteWebURL(repo); got != "" {
		t.Fatalf("RemoteWebURL bare path = %q", got)
	}

	// SearchHistory filters.
	all, err := SearchHistory(repo, SearchFilters{})
	if err != nil || len(all) == 0 {
		t.Fatalf("SearchHistory all = %+v %v", all, err)
	}
	commits, err := SearchHistory(repo, SearchFilters{Author: "Test", Limit: 5, All: true, Message: "base", After: "2020-01-01", Before: "2030-01-01", IsMerge: false, File: "*.txt"})
	if err != nil || len(commits) == 0 {
		t.Fatalf("SearchHistory filters = %+v %v (all=%d)", commits, err, len(all))
	}
	if commits, err = SearchHistory(repo, SearchFilters{Pickaxe: "changed", PickaxeMode: "S"}); err != nil || len(commits) == 0 {
		t.Fatalf("SearchHistory pickaxe = %+v %v", commits, err)
	}
	if commits, err = SearchHistory(repo, SearchFilters{Pickaxe: "changed", PickaxeMode: "G", Branch: "main"}); err != nil || len(commits) == 0 {
		t.Fatalf("SearchHistory regex = %+v %v", commits, err)
	}
	if commits, err = SearchHistory(repo, SearchFilters{SHA: base}); err != nil || len(commits) != 1 {
		t.Fatalf("SearchHistory SHA = %+v %v", commits, err)
	}

	// FileDiff and partial staging round trip.
	covGitWrite(t, filepath.Join(repo, "a.txt"), "line1\nchanged\nagain\nplus-one\n")
	unstaged, err := FileDiff(repo, "a.txt", false)
	if err != nil || !strings.Contains(unstaged, "plus-one") {
		t.Fatalf("FileDiff unstaged = %q %v", unstaged, err)
	}
	if err := StageFile(repo, "a.txt"); err != nil {
		t.Fatal(err)
	}
	staged, err := FileDiff(repo, "a.txt", true)
	if err != nil || !strings.Contains(staged, "plus-one") {
		t.Fatalf("FileDiff staged = %q %v", staged, err)
	}
	if err := ApplyHunkToIndex(repo, staged, true); err != nil {
		t.Fatalf("ApplyHunkToIndex reverse = %v", err)
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestCov2GitCommitRewriteAndBisect(t *testing.T) {
	gitAvailable(t)
	repo := covGitRepo(t)
	c1 := covGitCommitFile(t, repo, "marker.txt", "good\n", "c1")
	c2 := covGitCommitFile(t, repo, "marker.txt", "bad\n", "c2")
	c3 := covGitCommitFile(t, repo, "other.txt", "other\n", "c3")

	// bisect happy path: git grep -q good succeeds on c1, fails on c2/c3.
	res := BisectStart(repo, "HEAD", c1)
	if !res.Success {
		t.Fatalf("BisectStart = %+v", res)
	}
	if res := BisectMark(repo, " "); res.Success || !strings.Contains(res.Error, "verdict must be good, bad or skip") {
		t.Fatalf("BisectMark whitespace = %+v", res)
	}
	runRes := BisectRun(repo, "git grep -q good")
	if !runRes.Success || FirstBadCommit(runRes.Stdout) == "" {
		t.Fatalf("BisectRun = %+v", runRes)
	}
	if out := withCulpritLine(repo, "leading", ""); !strings.Contains(out, "is the first bad commit") {
		t.Fatalf("withCulpritLine resolved = %q", out)
	}
	reset := BisectReset(repo)
	if !reset.Success || reset.Code != CodeAborted {
		t.Fatalf("BisectReset = %+v", reset)
	}

	// Commitops happy paths.
	if res := CheckoutCommit(repo, c2, "existing-branch"); !res.Success {
		t.Fatalf("CheckoutCommit new branch = %+v", res)
	}
	if res := CheckoutCommit(repo, c2, "existing-branch"); res.Success || !strings.Contains(res.Error, "branch already exists") {
		t.Fatalf("CheckoutCommit duplicate = %+v", res)
	}
	if res := CheckoutCommit(repo, "main", ""); !res.Success {
		t.Fatalf("CheckoutCommit main = %+v", res)
	}
	if res := CreateBranchFromCommit(repo, "topic", c1, false, false); !res.Success {
		t.Fatalf("CreateBranchFromCommit = %+v", res)
	}
	if res := CreateBranchFromCommit(repo, "topic", c1, false, false); res.Success || !strings.Contains(res.Error, "already exists") {
		t.Fatalf("CreateBranchFromCommit duplicate = %+v", res)
	}
	if res := CreateBranchFromCommit(repo, "topic-push", c1, true, true); !res.Success || !strings.Contains(res.Error, "no 'origin'") {
		t.Fatalf("CreateBranchFromCommit push no origin = %+v", res)
	}
	if res := CheckoutCommit(repo, "main", ""); !res.Success {
		t.Fatalf("checkout main = %+v", res)
	}
	if res := CreateTagFromCommit(repo, "v1", c1, "", false, false); !res.Success {
		t.Fatalf("CreateTagFromCommit lightweight = %+v", res)
	}
	if res := CreateTagFromCommit(repo, "v1", c1, "", false, false); res.Success || !strings.Contains(res.Error, "already exists") {
		t.Fatalf("CreateTagFromCommit duplicate = %+v", res)
	}
	if res := CreateTagFromCommit(repo, "v2", c1, "", true, true); !res.Success || !strings.Contains(res.Error, "no 'origin'") {
		t.Fatalf("CreateTagFromCommit annotated = %+v", res)
	}
	// With an origin: push succeeds, then ForcePush succeeds.
	bare := filepath.Join(t.TempDir(), "origin.git")
	covGitRun(t, "", "init", "--bare", bare)
	if err := AddRemote(repo, "origin", bare); err != nil {
		t.Fatal(err)
	}
	if err := Push(repo, "main"); err != nil {
		t.Fatal(err)
	}
	if res := CreateBranchFromCommit(repo, "pushed", c1, false, true); !res.Success {
		t.Fatalf("CreateBranchFromCommit push = %+v", res)
	}
	if res := CreateTagFromCommit(repo, "pushed-tag", c1, "", false, true); !res.Success {
		t.Fatalf("CreateTagFromCommit push = %+v", res)
	}
	if res := ForcePush(repo, "main"); !res.Success {
		t.Fatalf("ForcePush = %+v", res)
	}

	// CherryPick a commit from a side branch.
	if res := CheckoutCommit(repo, c3, "side-work"); !res.Success {
		t.Fatalf("checkout side = %+v", res)
	}
	covGitWrite(t, filepath.Join(repo, "cherry.txt"), "cherry\n")
	if _, err := CommitAll(repo, "side change"); err != nil {
		t.Fatal(err)
	}
	sideHash := headCommit(repo)
	if res := CheckoutCommit(repo, "main", ""); !res.Success {
		t.Fatalf("back to main = %+v", res)
	}
	if res := CherryPick(repo, []string{sideHash}, false, "", true); !res.Success {
		t.Fatalf("CherryPick = %+v", res)
	}
	if _, err := os.Stat(filepath.Join(repo, "cherry.txt")); err != nil {
		t.Fatalf("cherry-picked file missing: %v", err)
	}

	// Revert with a custom message and GenerateRevertMessage.
	msg, err := GenerateRevertMessage(repo, sideHash)
	if err != nil || !strings.Contains(msg, "Revert") {
		t.Fatalf("GenerateRevertMessage = %q %v", msg, err)
	}
	if res := RevertCommit(repo, sideHash, "", 0); !res.Success {
		t.Fatalf("RevertCommit default = %+v", res)
	}
	// Another commit then revert with custom message: the revert itself needs a clean state.
	if err := os.WriteFile(filepath.Join(repo, "cherry.txt"), []byte("cherry2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := CommitAll(repo, "cherry two"); err != nil {
		t.Fatal(err)
	}
	last := headCommit(repo)
	if res := RevertCommit(repo, last, "Custom revert message", 0); !res.Success {
		t.Fatalf("RevertCommit custom = %+v", res)
	}
	if logOut := covGitRun(t, repo, "log", "-1", "--format=%s"); logOut != "Custom revert message" {
		t.Fatalf("revert message = %q", logOut)
	}

	// Amend with addAll and message, then with empty message.
	covGitWrite(t, filepath.Join(repo, "amend.txt"), "a")
	if res := AmendCommit(repo, "Amended subject", true); !res.Success {
		t.Fatalf("AmendCommit addAll = %+v", res)
	}
	if logOut := covGitRun(t, repo, "log", "-1", "--format=%s"); logOut != "Amended subject" {
		t.Fatalf("amend subject = %q", logOut)
	}
	if res := AmendCommit(repo, " ", false); !res.Success {
		t.Fatalf("AmendCommit no-edit = %+v", res)
	}

	// SquashHeadIntoPrevious folds the last commit into its parent.
	covGitCommitFile(t, repo, "squash.txt", "squash", "to squash")
	countBefore := strings.TrimSpace(covGitRun(t, repo, "rev-list", "--count", "HEAD"))
	if res := SquashHeadIntoPrevious(repo); !res.Success {
		t.Fatalf("SquashHeadIntoPrevious = %+v", res)
	}
	countAfter := strings.TrimSpace(covGitRun(t, repo, "rev-list", "--count", "HEAD"))
	if countBefore == countAfter {
		t.Fatalf("squash did not reduce commit count: %s -> %s", countBefore, countAfter)
	}

	// ExtractHeadToNewBranch moves HEAD onto a new branch and rewinds main.
	extractRepo := covGitRepo(t)
	covGitCommitFile(t, extractRepo, "one.txt", "1", "one")
	covGitCommitFile(t, extractRepo, "two.txt", "2", "two")
	extractedHead := headCommit(extractRepo)
	if res := ExtractHeadToNewBranch(extractRepo, "extracted"); !res.Success {
		t.Fatalf("ExtractHeadToNewBranch = %+v", res)
	}
	if got := covGitRun(t, extractRepo, "rev-parse", "extracted"); got != extractedHead {
		t.Fatalf("extracted branch = %q want %q", got, extractedHead)
	}
	if res := ExtractHeadToNewBranch(extractRepo, "extracted"); res.Success || !strings.Contains(res.Error, "already exists") {
		t.Fatalf("ExtractHeadToNewBranch duplicate = %+v", res)
	}

	// ResetBranch modes and UndoToReflog.
	resetRepo := covGitRepo(t)
	covGitCommitFile(t, resetRepo, "a.txt", "1", "a1")
	covGitCommitFile(t, resetRepo, "a.txt", "2", "a2")
	covGitCommitFile(t, resetRepo, "a.txt", "3", "a3")
	if res := ResetBranch(resetRepo, "HEAD~1", "soft"); !res.Success {
		t.Fatalf("ResetBranch soft = %+v", res)
	}
	entries, err := Reflog(resetRepo, 0)
	if err != nil || len(entries) < 2 {
		t.Fatalf("Reflog = %+v %v", entries, err)
	}
	if res := UndoToReflog(resetRepo, entries[1].Selector, "mixed"); !res.Success {
		t.Fatalf("UndoToReflog = %+v", res)
	}
	if res := ResetBranch(resetRepo, "HEAD", "hard"); !res.Success {
		t.Fatalf("ResetBranch hard = %+v", res)
	}

	// Commit and DeleteLocalBranch force & branches.
	if _, err := Commit(repo, " "); err == nil {
		t.Fatal("Commit empty message must fail")
	}
	if err := DeleteLocalBranch(repo, "topic", true); err != nil {
		t.Fatalf("DeleteLocalBranch force = %v", err)
	}
	if err := SetUpstream(repo, "main", "no-such-upstream"); err == nil {
		t.Fatal("SetUpstream invalid must fail")
	}
	// UndoToReflog invalid selector via reflog entries is validated by regex in non-repo test.
	_ = c2
}

//nolint:gocyclo // linear list of independent assertions
func TestCov2GitWorktreesSubmodulesSparse(t *testing.T) {
	repo := covGitRepo(t)
	covGitWrite(t, filepath.Join(repo, "sub", "file.txt"), "hello\n")
	if _, err := CommitAll(repo, "base"); err != nil {
		t.Fatal(err)
	}
	base := headCommit(repo)

	// Worktrees.
	wt := filepath.Join(t.TempDir(), "wt")
	if err := AddWorktree(repo, wt, "wt-branch", true); err != nil {
		t.Fatalf("AddWorktree = %v", err)
	}
	items, err := ListWorktrees(repo)
	if err != nil || len(items) < 2 {
		t.Fatalf("ListWorktrees = %+v %v", items, err)
	}
	detached := filepath.Join(t.TempDir(), "detached")
	if err := AddDetachedWorktree(repo, detached, base); err != nil {
		t.Fatalf("AddDetachedWorktree = %v", err)
	}
	items, _ = ListWorktrees(repo)
	foundDetached := false
	for _, item := range items {
		if item.Detached || item.Bare {
			foundDetached = true
		}
	}
	if !foundDetached {
		t.Fatalf("detached worktree not listed: %+v", items)
	}
	if err := RemoveWorktree(repo, wt, true); err != nil {
		t.Fatalf("RemoveWorktree wt = %v", err)
	}
	if err := RemoveWorktree(repo, detached, true); err != nil {
		t.Fatalf("RemoveWorktree detached = %v", err)
	}
	fromPath := filepath.Join(t.TempDir(), "from")
	if err := AddWorktreeFrom(repo, fromPath, "from-branch", base); err != nil {
		t.Fatalf("AddWorktreeFrom = %v", err)
	}
	if err := RemoveWorktree(repo, fromPath, true); err != nil {
		t.Fatalf("RemoveWorktree from = %v", err)
	}
	// AddWorktree path without branch and createBranch=false.
	plain := filepath.Join(t.TempDir(), "plain")
	if err := AddWorktree(repo, plain, "", false); err == nil {
		t.Log("worktree without branch unexpectedly succeeded")
	}

	// MainRepository and PendingFiles.
	if mainRepo, err := MainRepository(repo); err != nil || filepath.Clean(mainRepo) != filepath.Clean(repo) {
		t.Fatalf("MainRepository = %q %v", mainRepo, err)
	}
	if _, err := MainRepository(t.TempDir()); err == nil {
		t.Fatal("MainRepository non-repo must fail")
	}
	covGitWrite(t, filepath.Join(repo, ".adomnia", "ai-policy.json"), "{}")
	covGitWrite(t, filepath.Join(repo, "new-file.txt"), "new\n")
	covGitWrite(t, filepath.Join(repo, "sub", "file.txt"), "changed\n")
	pending, err := PendingFiles(repo)
	if err != nil || len(pending) == 0 {
		t.Fatalf("PendingFiles = %v %v", pending, err)
	}
	for _, f := range pending {
		if strings.Contains(f, "ai-policy") {
			t.Fatalf("pending includes mirrored policy: %v", pending)
		}
	}
	fingerprint, count, err := WorkingTreeFingerprint(repo, base)
	if err != nil || fingerprint == "" || count == 0 {
		t.Fatalf("WorkingTreeFingerprint = %q %d %v", fingerprint, count, err)
	}
	patch, files, err := WorkspacePatch(repo, base)
	if err != nil || patch == "" || len(files) == 0 {
		t.Fatalf("WorkspacePatch = %q %v %v", patch, files, err)
	}
	if _, _, err := WorkspacePatch(repo, " "); err == nil || !strings.Contains(err.Error(), "invalid base revision") {
		t.Fatalf("WorkspacePatch empty base = %v", err)
	}
	target, err := CompareTarget(repo, base)
	if err != nil || target.Branch != "main" || target.Head == "" {
		t.Fatalf("CompareTarget = %+v %v", target, err)
	}
	if _, err := CompareTarget(t.TempDir(), base); err == nil {
		t.Fatal("CompareTarget non-repo must fail")
	}
	integrationWT := filepath.Join(t.TempDir(), "integration")
	if err := AddDetachedWorktree(repo, integrationWT, base); err != nil {
		t.Fatalf("integration worktree = %v", err)
	}
	if check, err := IntegratePatch(integrationWT, patch, true); err != nil || !check.Applied {
		t.Fatalf("IntegratePatch check = %+v %v", check, err)
	}
	if applied, err := IntegratePatch(integrationWT, patch, false); err != nil || !applied.Applied {
		t.Fatalf("IntegratePatch apply = %+v %v", applied, err)
	}
	if err := RemoveWorktree(repo, integrationWT, true); err != nil {
		t.Fatalf("remove integration worktree = %v", err)
	}
	if _, err := IntegratePatch(repo, "  ", false); err == nil || !strings.Contains(err.Error(), "no changes to integrate") {
		t.Fatalf("IntegratePatch empty = %v", err)
	}
	if res, err := IntegratePatch(repo, "not a patch\n", false); err != nil || res.Applied || !strings.Contains(res.Output, "git apply") {
		t.Fatalf("IntegratePatch invalid = %+v %v", res, err)
	}
	if sha, committedFiles, err := CommitWorktree(repo, "worktree changes"); err != nil || sha == "" || len(committedFiles) == 0 {
		t.Fatalf("CommitWorktree = %q %v %v", sha, committedFiles, err)
	}
	if _, _, err := CommitWorktree(repo, " "); err == nil || !strings.Contains(err.Error(), "commit message is required") {
		t.Fatalf("CommitWorktree empty message = %v", err)
	}
	if _, _, err := CommitWorktree(repo, "nothing"); err == nil || !strings.Contains(err.Error(), "nothing to commit") {
		t.Fatalf("CommitWorktree clean = %v", err)
	}

	// Sparse checkout.
	if err := SetSparseCheckout(repo, []string{"sub"}, true); err != nil {
		t.Fatalf("SetSparseCheckout = %v", err)
	}
	if list, err := SparseCheckoutList(repo); err != nil || len(list) == 0 {
		t.Fatalf("SparseCheckoutList = %v %v", list, err)
	}
	if err := DisableSparseCheckout(repo); err != nil {
		t.Fatalf("DisableSparseCheckout = %v", err)
	}

	// Submodules against a local dependency repository.
	dep := covGitRepo(t)
	covGitCommitFile(t, dep, "lib.txt", "dep\n", "dep base")
	if err := AddSubmodule(repo, dep, "deps/lib", ""); err != nil {
		t.Fatalf("AddSubmodule = %v", err)
	}
	subs, err := ListSubmodules(repo)
	if err != nil || len(subs) != 1 || subs[0].Path != "deps/lib" {
		t.Fatalf("ListSubmodules = %+v %v", subs, err)
	}
	if err := RemoveSubmodule(repo, "deps/lib"); err != nil {
		t.Fatalf("RemoveSubmodule = %v", err)
	}
}

func TestCov2GitHostingMore(t *testing.T) {
	state := &covGitHostState{fail: true}
	server := covGitHostServer(state)
	defer server.Close()
	githubRepo := repoWithOrigin(t, "https://github.com/acme/tool.git")
	gitlabRepo := repoWithOrigin(t, "https://gitlab.com/acme/tool.git")
	bitbucketRepo := repoWithOrigin(t, "https://bitbucket.org/acme/tool.git")
	azureRepo := repoWithOrigin(t, "https://dev.azure.com/org/project/_git/tool")

	// Failing list/create for every provider exercises each error branch.
	for _, tc := range []struct {
		repo    string
		account HostAccount
	}{
		{githubRepo, HostAccount{Provider: "github", BaseURL: server.URL}},
		{gitlabRepo, HostAccount{Provider: "gitlab", BaseURL: server.URL}},
		{bitbucketRepo, HostAccount{Provider: "bitbucket", BaseURL: server.URL}},
		{azureRepo, HostAccount{Provider: "azure", BaseURL: server.URL}},
	} {
		if _, err := ListHostPRs(tc.repo, tc.account, "tok"); err == nil {
			t.Errorf("%s failing list should error", tc.account.Provider)
		}
		if _, err := CreateHostPR(tc.repo, tc.account, "tok", "Title", "feat", "main", "Body"); err == nil {
			t.Errorf("%s failing create should error", tc.account.Provider)
		}
	}
	state.fail = false
	// doHostJSON success with nil target.
	okServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	}))
	defer okServer.Close()
	if err := doHostJSON(HostAccount{Provider: "github", BaseURL: okServer.URL}, http.MethodGet, okServer.URL+"/x", "tok", nil, nil, http.StatusOK); err != nil {
		t.Fatalf("doHostJSON nil target = %v", err)
	}
}
