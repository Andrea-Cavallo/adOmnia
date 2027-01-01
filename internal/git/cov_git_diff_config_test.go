package git

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCovGitDiffArgumentAndNameStatusEdges(t *testing.T) {
	argTests := []struct {
		name     string
		refA     string
		refB     string
		expected []string
	}{
		{name: "two dot range", refA: " A..B ", expected: []string{"A..B"}},
		{name: "three dot range", refA: " A...B ", expected: []string{"A...B"}},
		{name: "single ref", refA: " HEAD ", expected: []string{"HEAD"}},
		{name: "trimmed pair", refA: " A ", refB: " B ", expected: []string{"A", "B"}},
	}
	for _, test := range argTests {
		t.Run(test.name, func(t *testing.T) {
			if got := diffArgs(test.refA, test.refB); !reflect.DeepEqual(got, test.expected) {
				t.Fatalf("diffArgs(%q, %q) = %v, want %v", test.refA, test.refB, got, test.expected)
			}
		})
	}

	output := strings.Join([]string{
		"M\talpha.txt",
		"A\tnew.txt",
		"D\tgone.txt",
		"R100\told.txt\trenamed.txt",
		"C075\tsource.txt\tcopy.txt",
		"M",
		"",
	}, "\n")
	want := []ChangedFile{
		{Status: "M", Path: "alpha.txt"},
		{Status: "A", Path: "new.txt"},
		{Status: "D", Path: "gone.txt"},
		{Status: "R", Path: "renamed.txt", OldPath: "old.txt"},
		{Status: "C", Path: "copy.txt", OldPath: "source.txt"},
	}
	if got := parseNameStatus(output); !reflect.DeepEqual(got, want) {
		t.Fatalf("parseNameStatus() = %#v, want %#v", got, want)
	}
}

func TestCovGitHunkAndCommitParserEdges(t *testing.T) {
	hunkTests := []struct {
		name string
		diff string
		want []LineRange
	}{
		{name: "default count", diff: "@@ -1 +2 @@\n", want: []LineRange{{Start: 2, End: 2}}},
		{name: "explicit count", diff: "@@ -1,2 +3,2 @@\n", want: []LineRange{{Start: 3, End: 4}}},
		{name: "deletion", diff: "@@ -4 +8,0 @@\n", want: []LineRange{{Start: 8, End: 9, Deletion: true}}},
		{name: "malformed", diff: "@@ -a +b @@\nnoise\n", want: []LineRange{}},
	}
	for _, test := range hunkTests {
		t.Run(test.name, func(t *testing.T) {
			if got := parseHunkRanges(test.diff); !reflect.DeepEqual(got, test.want) {
				t.Fatalf("parseHunkRanges() = %#v, want %#v", got, test.want)
			}
		})
	}

	fullHash := "abcdef1234567890abcdef1234567890abcdef12"
	parentHash := "0123456789abcdef0123456789abcdef01234567"
	root := strings.Join([]string{"abc1234", fullHash, "", "Root", "2026-01-02", "root subject", ""}, "\x1f")
	child := strings.Join([]string{"def5678", "1234567890abcdef1234567890abcdef12345678", parentHash, "Child", "2026-01-03", "child subject", "HEAD -> main, tag: v1"}, "\x1f")
	commits := parseCommitLog(root + "\n" + child + "\nmalformed")
	if len(commits) != 2 {
		t.Fatalf("parseCommitLog returned %d commits, want 2: %#v", len(commits), commits)
	}
	if len(commits[0].Parents) != 0 || commits[0].FullHash != fullHash || len(commits[0].Decorations) != 0 {
		t.Fatalf("root commit parsed incorrectly: %#v", commits[0])
	}
	if !reflect.DeepEqual(commits[1].Parents, []string{"0123456"}) || !reflect.DeepEqual(commits[1].Decorations, []string{"HEAD -> main", "tag: v1"}) {
		t.Fatalf("child commit parsed incorrectly: %#v", commits[1])
	}
}

func TestCovGitOptionLikeRefValidation(t *testing.T) {
	repo := newRepo(t)
	tests := []struct {
		name string
		call func() error
	}{
		{name: "push", call: func() error { return Push(repo, "-bad") }},
		{name: "pull", call: func() error { return Pull(repo, "-bad") }},
		{name: "stash drop", call: func() error { return StashDrop(repo, "-bad") }},
		{name: "create tag ref", call: func() error { return CreateTag(repo, "v1", "-bad") }},
		{name: "compare first ref", call: func() error { _, err := CompareRefs(repo, "-bad", "HEAD"); return err }},
		{name: "compare second ref", call: func() error { _, err := CompareRefs(repo, "HEAD", "-bad"); return err }},
		{name: "file diff first ref", call: func() error { _, err := GetFileDiff(repo, "-bad", "HEAD", "a.txt"); return err }},
		{name: "file diff second ref", call: func() error { _, err := GetFileDiff(repo, "HEAD", "-bad", "a.txt"); return err }},
		{name: "file at commit", call: func() error { _, err := FileAtCommit(repo, "-bad", "a.txt"); return err }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.call(); err == nil || !strings.Contains(err.Error(), "must not start with '-'") {
				t.Fatalf("option-like ref error = %v", err)
			}
		})
	}
}

func TestCovGitRemoteAndTagValidation(t *testing.T) {
	repo := newRepo(t)
	tests := []struct {
		name    string
		call    func() error
		wantErr string
	}{
		{name: "remote name", call: func() error { return AddRemote(repo, "bad/name", "https://example.com/x.git") }, wantErr: "invalid remote name"},
		{name: "remote option", call: func() error { return AddRemote(repo, "origin", "-bad") }, wantErr: "must not start with '-'"},
		{name: "remote ext transport", call: func() error { return AddRemote(repo, "origin", "ext::disabled") }, wantErr: "ext::"},
		{name: "tag name", call: func() error { return CreateTag(repo, "bad tag", "") }, wantErr: "invalid tag name"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.call(); err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("validation error = %v, want text %q", err, test.wantErr)
			}
		})
	}
}

func TestCovGitInitRejectsInvalidInitialBranch(t *testing.T) {
	gitAvailable(t)
	repoPath := filepath.Join(t.TempDir(), "repo")
	if err := Init(Config{RepoPath: repoPath, Branch: "bad name"}); err == nil {
		t.Fatal("Init with an invalid initial branch must fail")
	}
}

func TestCovGitLocalBinaryCompare(t *testing.T) {
	repo := newRepo(t)
	base := commit(t, repo, "binary.dat", "\x00\x01\x02", "base")
	commit(t, repo, "binary.dat", "\x00\x01\x03\xff", "change")

	result, err := CompareCommits(repo, base, "HEAD")
	if err != nil {
		t.Fatalf("CompareCommits(binary): %v", err)
	}
	if len(result.Files) != 1 || result.Files[0].Status != "M" || result.Files[0].Path != "binary.dat" {
		t.Fatalf("binary compare files = %#v", result.Files)
	}
	if result.Additions != 0 || result.Deletions != 0 {
		t.Fatalf("binary numstat counts = +%d/-%d, want zero", result.Additions, result.Deletions)
	}
}

func TestCovGitChangedLinesForDeletedFile(t *testing.T) {
	repo := newRepo(t)
	commit(t, repo, "delete.txt", "one\ntwo\n", "base")
	if err := os.Remove(filepath.Join(repo, "delete.txt")); err != nil {
		t.Fatal(err)
	}

	ranges, err := ChangedLines(repo, "delete.txt")
	if err != nil {
		t.Fatalf("ChangedLines(deleted file): %v", err)
	}
	if len(ranges) != 1 || !ranges[0].Deletion || ranges[0].End != ranges[0].Start+1 {
		t.Fatalf("deleted file ranges = %#v, want one deletion span", ranges)
	}
}

func TestCovGitSnapshotAndRestoreFailures(t *testing.T) {
	nonRepo := t.TempDir()
	if result := RestoreFileFromCommit(nonRepo, "HEAD", "a.txt"); result.Success || result.Code != CodeError || result.Error == "" {
		t.Fatalf("RestoreFileFromCommit(non-repo) = %#v", result)
	}

	writeFile(t, filepath.Join(nonRepo, "a.txt"), "content\n")
	invalidGitDir := filepath.Join(t.TempDir(), "gitdir")
	writeFile(t, invalidGitDir, "not a git directory\n")
	// An invalid GIT_DIR makes diff exit 128 after the file reads, not Git's no-index exit 1.
	t.Setenv("GIT_DIR", invalidGitDir)
	if _, err := GetWorkingTreeFileSnapshot(nonRepo, "a.txt", ""); err == nil || !strings.Contains(err.Error(), "git diff working file") {
		t.Fatalf("GetWorkingTreeFileSnapshot(invalid git dir) error = %v", err)
	}
}

func TestCovGitPushAccountHostNormalization(t *testing.T) {
	tests := []struct {
		name    string
		account HostAccount
		want    string
	}{
		{name: "github default", account: HostAccount{Provider: " GitHub "}, want: "github.com"},
		{name: "gitlab default", account: HostAccount{Provider: "gitlab"}, want: "gitlab.com"},
		{name: "bitbucket default", account: HostAccount{Provider: "bitbucket"}, want: "bitbucket.org"},
		{name: "azure default", account: HostAccount{Provider: "azure"}, want: "dev.azure.com"},
		{name: "unknown default", account: HostAccount{Provider: "unknown"}, want: ""},
		{name: "base URL host", account: HostAccount{Provider: "github", BaseURL: "https://Git.Example.COM./api/"}, want: "git.example.com"},
		{name: "explicit pattern", account: HostAccount{Provider: "github", HostPattern: " Git.Example.COM. ", BaseURL: "https://ignored.example"}, want: "git.example.com"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := pushAccountHost(test.account); got != test.want {
				t.Fatalf("pushAccountHost() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestCovGitValidatePushOriginRejectsMalformedURL(t *testing.T) {
	gitAvailable(t)
	repo := repoWithOrigin(t, "https://%")
	err := validatePushOrigin(repo, HostAccount{Provider: "github", HostPattern: "github.com"})
	if err == nil || !strings.Contains(err.Error(), "cannot parse origin remote") {
		t.Fatalf("validatePushOrigin(malformed URL) error = %v", err)
	}
}

func TestCovGitGitExecutableLookupFailures(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := FileAtCommit(t.TempDir(), "HEAD", "a.txt"); err == nil || !strings.Contains(err.Error(), "git show file") {
		t.Fatalf("FileAtCommit without git error = %v", err)
	}
	if _, err := GetWorkingTreeFileSnapshot(t.TempDir(), "a.txt", ""); err == nil || !strings.Contains(err.Error(), "git show file") {
		t.Fatalf("GetWorkingTreeFileSnapshot without git error = %v", err)
	}
}
