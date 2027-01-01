package git

import (
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func covGitDivergedTrackingRepo(t *testing.T) string {
	t.Helper()
	work := newRepo(t)
	commit(t, work, "base.txt", "base\n", "base")
	bare := filepath.Join(t.TempDir(), "origin.git")
	if _, err := runGit("", "init", "--bare", "-b", "main", bare); err != nil {
		t.Fatalf("init bare origin: %v", err)
	}
	if err := AddRemote(work, "origin", bare); err != nil {
		t.Fatalf("add origin: %v", err)
	}
	if _, err := runGit(work, "push", "-u", "origin", "main"); err != nil {
		t.Fatalf("push upstream: %v", err)
	}
	commit(t, work, "local.txt", "local\n", "local")

	other := filepath.Join(t.TempDir(), "other")
	if _, err := runGit("", "clone", "-q", bare, other); err != nil {
		t.Fatalf("clone other: %v", err)
	}
	if err := ConfigureUser(other, "Other", "other@example.com"); err != nil {
		t.Fatalf("configure other: %v", err)
	}
	commit(t, other, "remote.txt", "remote\n", "remote")
	if _, err := runGit(other, "push", "-q", "origin", "main"); err != nil {
		t.Fatalf("push other: %v", err)
	}
	if err := Fetch(work); err != nil {
		t.Fatalf("fetch work: %v", err)
	}
	resetRepositoryCache()
	return work
}

func TestCovGitTrackingDivergenceStatus(t *testing.T) {
	repo := covGitDivergedTrackingRepo(t)
	status, err := GetStatus(repo)
	if err != nil {
		t.Fatalf("GetStatus: %v", err)
	}
	if status.AheadCount != 1 || status.BehindCount != 1 {
		t.Fatalf("status divergence = ahead %d behind %d, want 1/1", status.AheadCount, status.BehindCount)
	}

	state, err := InspectState(repo)
	if err != nil {
		t.Fatalf("InspectState: %v", err)
	}
	if !state.Published || state.AheadCount != 1 || state.BehindCount != 1 {
		t.Fatalf("InspectState divergence = %#v, want published ahead 1 behind 1", state)
	}

	first, err := BranchState(repo)
	if err != nil {
		t.Fatalf("BranchState first read: %v", err)
	}
	second, err := BranchState(repo)
	if err != nil {
		t.Fatalf("BranchState cached read: %v", err)
	}
	if first.Head == "" || second.Head != first.Head || second.Status.AheadCount != 1 || second.Status.BehindCount != 1 {
		t.Fatalf("BranchState cached reads = %#v then %#v", first, second)
	}
}

func covGitConflictedRepo(t *testing.T) string {
	t.Helper()
	repo := newRepo(t)
	commit(t, repo, "conflict.txt", "base\n", "base")
	if _, err := runGit(repo, "checkout", "-b", "side"); err != nil {
		t.Fatalf("create side: %v", err)
	}
	commit(t, repo, "conflict.txt", "side\n", "side")
	if _, err := runGit(repo, "checkout", "main"); err != nil {
		t.Fatalf("checkout main: %v", err)
	}
	commit(t, repo, "conflict.txt", "main\n", "main")
	if _, err := runGit(repo, "merge", "side"); err == nil {
		t.Fatal("merge must conflict")
	}
	resetRepositoryCache()
	return repo
}

func TestCovGitResultBuildersReportConflicts(t *testing.T) {
	repo := covGitConflictedRepo(t)
	state, err := InspectState(repo)
	if err != nil {
		t.Fatalf("InspectState: %v", err)
	}
	if state.Operation != "merge" || len(state.ConflictedFiles) != 1 || state.ConflictedFiles[0] != "conflict.txt" {
		t.Fatalf("conflict state = %#v", state)
	}

	succeeded := ok(repo, "git merge", "", "")
	if succeeded.Success || succeeded.Code != CodeConflict || len(succeeded.Conflicts) != 1 || succeeded.Error == "" {
		t.Fatalf("ok() with conflicts = %#v", succeeded)
	}
	failed := fail(repo, "git merge", "", "", "", "")
	if failed.Success || failed.Code != CodeConflict || len(failed.Conflicts) != 1 || failed.Error != "git operation failed" {
		t.Fatalf("fail() with conflicts = %#v", failed)
	}
}

func TestCovGitRepositoryCacheExpirationAndBound(t *testing.T) {
	var expiring repositoryCache
	expiredAt := time.Now().Add(-2 * repositoryCacheTTL)
	expiring.trees = map[string]cachedValue[workingTree]{
		"expired": {value: workingTree{branch: "old"}, storedAt: expiredAt},
	}
	expiring.states = map[string]cachedValue[cachedRepository]{
		"expired": {value: cachedRepository{head: "old"}, storedAt: expiredAt},
	}
	if _, ok := expiring.tree("expired"); ok {
		t.Fatal("expired working tree must not be returned")
	}
	if _, ok := expiring.state("expired"); ok {
		t.Fatal("expired repository state must not be returned")
	}

	var bounded repositoryCache
	for i := 0; i < maxCachedRepositories; i++ {
		bounded.storeState("key-"+strconv.Itoa(i), cachedRepository{head: "head"})
	}
	if len(bounded.states) != maxCachedRepositories {
		t.Fatalf("cache size = %d, want %d", len(bounded.states), maxCachedRepositories)
	}
	bounded.storeState("overflow", cachedRepository{head: "new"})
	if len(bounded.states) != 1 {
		t.Fatalf("cache size after overflow = %d, want 1", len(bounded.states))
	}
	if _, ok := bounded.state("key-0"); ok {
		t.Fatal("overflow must clear older entries")
	}
	if state, ok := bounded.state("overflow"); !ok || state.head != "new" {
		t.Fatalf("overflow entry = %#v, %v", state, ok)
	}
}
