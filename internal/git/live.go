package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

// Discover repositories without traversing links, build products or dependency trees.
func LiveRepos(root string) []string {
	var repos []string
	left := 1500
	var visit func(string, int)
	visit = func(path string, depth int) {
		if left <= 0 || depth > 4 || len(repos) >= 64 {
			return
		}
		left--
		if fi, err := os.Lstat(filepath.Join(path, ".git")); err == nil && fi.Mode()&os.ModeSymlink == 0 {
			repos = append(repos, path)
		}
		entries, _ := os.ReadDir(path)
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			switch e.Name() {
			case "node_modules", "target", "dist", "vendor", "build", "out", "__pycache__":
				continue
			}
			visit(filepath.Join(path, e.Name()), depth+1)
		}
	}
	visit(root, 0)
	return repos
}

type LiveUpdate struct {
	Branch   string
	Base     string
	Head     string
	Author   string
	Subject  string
	Files    []string
	Overlap  []string
	Diverged bool
	New      bool
	Current  bool
}
type LiveResult struct {
	Refs    map[string]string
	Updates []LiveUpdate
	Host    string
}

var liveHash = regexp.MustCompile("^[0-9a-f]{40}([0-9a-f]{24})?$")

// Background checks must not prompt for credentials, run hooks or fetch submodules.
func liveGit(ctx context.Context, repo string, limit int64, args ...string) (string, error) {
	cmd := procutil.CommandContext(ctx, "git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false", "-c", "credential.interactive=false", "-c", "protocol.ext.allow=never"}, args...)...)
	cmd.Dir = repo
	cmd.Env = append(gitEnviron(), "GCM_INTERACTIVE=Never", "GIT_SSH_COMMAND=ssh -o BatchMode=yes", "GIT_ASKPASS=", "SSH_ASKPASS_REQUIRE=never")
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err = cmd.Start(); err != nil {
		return "", err
	}
	out, readErr := io.ReadAll(io.LimitReader(pipe, limit+1))
	if int64(len(out)) > limit || readErr != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return "", errors.New("Git activity output too large or unreadable")
	}
	if err = cmd.Wait(); err != nil {
		return "", fmt.Errorf("git %s failed: %w", args[0], err)
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}
func liveRefs(ctx context.Context, repo string) (map[string]string, error) {
	raw, err := liveGit(ctx, repo, 4<<20, "for-each-ref", "--format=%(objectname) %(refname:strip=3)", "refs/remotes/origin/")
	if err != nil {
		return nil, err
	}
	refs := map[string]string{}
	for line := range strings.SplitSeq(raw, "\n") {
		sha, name, ok := strings.Cut(line, " ")
		if ok && name != "HEAD" {
			refs[name] = sha
		}
	}
	return refs, nil
}

// liveDirtyFiles lists the files with uncommitted or untracked changes.
func liveDirtyFiles(ctx context.Context, repo string) (map[string]bool, error) {
	dirty := map[string]bool{}
	for _, args := range [][]string{{"diff", "--no-ext-diff", "--no-renames", "--name-only", "-z", "HEAD", "--"}, {"ls-files", "--others", "--exclude-standard", "-z"}} {
		raw, err := liveGit(ctx, repo, 4<<20, args...)
		if err != nil {
			return nil, err
		}
		for file := range strings.SplitSeq(raw, "\x00") {
			dirty[file] = true
		}
	}
	return dirty, nil
}

// addFiles records the NUL-separated changed files and those that are also dirty locally.
func (u *LiveUpdate) addFiles(files string, dirty map[string]bool) {
	for file := range strings.SplitSeq(files, "\x00") {
		if file == "" {
			continue
		}
		u.Files = append(u.Files, file)
		if dirty[file] {
			u.Overlap = append(u.Overlap, file)
		}
	}
}

func LivePoll(repo string, previous map[string]string) (LiveResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var result LiveResult
	before, err := liveRefs(ctx, repo)
	if err != nil {
		return result, err
	}
	origin, err := liveGit(ctx, repo, 8192, "remote", "get-url", "origin")
	if err != nil {
		return LiveResult{Refs: before}, nil
	}
	result.Host, _ = liveProvider(origin)
	if _, err = liveGit(ctx, repo, 4096, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--no-recurse-submodules", "--no-auto-maintenance", "origin", "+refs/heads/*:refs/remotes/origin/*"); err != nil {
		return result, err
	}
	InvalidateRepository(repo)
	result.Refs, err = liveRefs(ctx, repo)
	if err != nil {
		return result, err
	}
	branch, _ := liveGit(ctx, repo, 4096, "symbolic-ref", "--short", "HEAD")
	upstream, _ := liveGit(ctx, repo, 4096, "rev-parse", "--abbrev-ref", "@{upstream}")
	if name, ok := strings.CutPrefix(upstream, "origin/"); ok {
		branch = name
	} else if upstream != "" {
		branch = ""
	}
	head, _ := liveGit(ctx, repo, 128, "rev-parse", "--verify", "HEAD")
	first := previous == nil
	if first {
		previous = before
	}
	var dirty map[string]bool
	for name, tip := range result.Refs {
		old := previous[name]
		current := name == branch
		if old == tip && (!first || !current) {
			continue
		}
		isNew := old == "" && (!first || len(before) > 0)
		if first && !current && !isNew && old == "" {
			continue
		}
		if !isNew && head == tip {
			continue
		}
		if first && current && !isNew {
			old = head
		}
		if !liveHash.MatchString(old) {
			old = head
		}
		if !liveHash.MatchString(old) {
			continue
		}
		if !isNew && head != "" {
			if _, e := liveGit(ctx, repo, 32, "merge-base", "--is-ancestor", tip, head); e == nil {
				continue
			}
		}
		base, e := liveGit(ctx, repo, 128, "merge-base", old, tip)
		if e != nil {
			base = old
		}
		if base == tip && old != tip {
			base = old
		}
		update := LiveUpdate{Branch: name, Base: base, Head: tip, New: isNew, Current: current}
		if current && head != "" {
			ancestor, _ := liveGit(ctx, repo, 128, "merge-base", head, tip)
			update.Diverged = ancestor != head && ancestor != tip
		}
		meta, e := liveGit(ctx, repo, 65536, "show", "-s", "--format=%an%x00%s", tip)
		if e != nil {
			return result, e
		}
		update.Author, update.Subject, _ = strings.Cut(meta, "\x00")
		files, e := liveGit(ctx, repo, 4<<20, "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--name-only", "-z", base, tip, "--")
		if e != nil {
			return result, e
		}
		if dirty == nil {
			if dirty, e = liveDirtyFiles(ctx, repo); e != nil {
				return result, e
			}
		}
		update.addFiles(files, dirty)
		result.Updates = append(result.Updates, update)
	}
	return result, nil
}

func LiveDetails(repo, base, head string) (string, error) {
	if !liveHash.MatchString(base) || !liveHash.MatchString(head) {
		return "", errors.New("invalid commit")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	commits, err := liveGit(ctx, repo, 256<<10, "log", "-100", "--format=%h  %an  %s", base+".."+head, "--")
	if err != nil {
		return "", err
	}
	diff, err := liveGit(ctx, repo, 2<<20, "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--stat", "--patch", base, head, "--")
	if err != nil {
		return commits + "\n\nDiff unavailable or exceeds 2 MiB", nil
	}
	return commits + "\n\n" + diff, nil
}

// Only integrate the reviewed upstream tip, never rebase, stash or change branches.
func LivePull(repo, branch, head string) error {
	if !liveHash.MatchString(head) {
		return errors.New("invalid commit")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	current, err := liveGit(ctx, repo, 4096, "symbolic-ref", "--short", "HEAD")
	if err != nil {
		return err
	}
	upstream, _ := liveGit(ctx, repo, 4096, "rev-parse", "--abbrev-ref", "@{upstream}")
	if upstream == "" {
		upstream = "origin/" + current
	}
	refs, err := liveRefs(ctx, repo)
	if err != nil || upstream != "origin/"+branch || refs[branch] != head {
		return errors.New("branch changed, refresh Git activity")
	}
	status, err := liveGit(ctx, repo, 65536, "status", "--porcelain")
	if err != nil || status != "" {
		return errors.New("commit or stash local changes before pulling")
	}
	_, err = liveGit(ctx, repo, 65536, "merge", "--ff-only", head)
	InvalidateRepository(repo)
	return err
}
