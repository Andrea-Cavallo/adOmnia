package client

import (
	"encoding/json/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const gitRoot = "/home/dev/git01"

// withoutDesktopGit removes every folder with a git executable from PATH: nothing can fall back to it.
func withoutDesktopGit(t *testing.T) { withoutDesktopTools(t, "git") }

// withoutDesktopTools removes from PATH every folder that holds one of names, then links back from a folder of
// its own the tools the tests and the client still need (ssh, ssh-keygen, docker): on Linux git and go share
// /usr/bin with them, on Windows they live apart and nothing needs linking.
func withoutDesktopTools(t *testing.T, names ...string) {
	t.Helper()
	keep := map[string]string{}
	for _, tool := range []string{"ssh", "ssh-keygen", "docker"} {
		if path, err := exec.LookPath(tool); err == nil {
			keep[tool] = path
		}
	}
	dirs := slices.DeleteFunc(filepath.SplitList(os.Getenv("PATH")), func(dir string) bool {
		for _, name := range names {
			for _, file := range []string{name, name + ".exe"} {
				if _, err := os.Stat(filepath.Join(dir, file)); err == nil {
					return true
				}
			}
		}
		return false
	})
	t.Setenv("PATH", strings.Join(dirs, string(os.PathListSeparator)))
	links := ""
	for tool, path := range keep {
		if now, err := exec.LookPath(tool); err == nil && now == path {
			continue
		}
		if links == "" {
			links = t.TempDir()
		}
		if err := os.Symlink(path, filepath.Join(links, filepath.Base(path))); err != nil {
			t.Fatalf("link %s back on PATH: %v", tool, err)
		}
	}
	if links != "" {
		t.Setenv("PATH", links+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	for _, name := range names {
		if path, err := exec.LookPath(name); err == nil {
			t.Fatalf("%s is still on the desktop PATH: %s", name, path)
		}
	}
}

// repo calls one operation of the Git panel.
func (s *shells) repo(operation string, args ...any) any {
	s.t.Helper()
	return s.invoke("RepoGit", s.session, gitRoot, operation, append([]any{}, args...))
}

func (s *shells) status() map[string]any {
	s.t.Helper()
	return s.invoke("VCSStatus", s.session).(map[string]any)
}

func (s *shells) fails(want, method string, args ...any) {
	s.t.Helper()
	if _, err := s.m.Invoke(s.t.Context(), method, args); err == nil || !strings.Contains(err.Error(), want) {
		s.t.Fatalf("%s error = %v, want %q", method, err, want)
	}
}

const gitSetup = `rm -rf ~/git01 ~/git01.git ~/git01-other ~/git01-pushes && git init -q --bare -b main ~/git01.git &&
printf '#!/bin/sh\necho push >> ~/git01-pushes\nsleep "$(cat ~/git01.git/delay 2>/dev/null || echo 0)"\n' > ~/git01.git/hooks/pre-receive &&
chmod +x ~/git01.git/hooks/pre-receive && git clone -q ~/git01.git ~/git01 2>/dev/null && cd ~/git01 &&
git config user.name server && git config user.email server@fixture && printf 'one\ntwo\nthree\n' > a.txt && printf 'b\n' > b.txt &&
git add . && git commit -qm seed && git push -q -u origin main && git clone -q ~/git01.git ~/git01-other && cd ~/git01-other &&
git config user.name other && git config user.email other@fixture`

// GIT-01: the Git panel on the server against a bare repository, with no Git on the desktop.
func TestFixtureGIT01CommitPushAndLostConnection(t *testing.T) {
	key, helpers := fixture(t)
	withoutDesktopGit(t)
	server := func(script string) string { t.Helper(); return dockerExec(t, targetA, script) }
	server(gitSetup)
	m := trusted(t, key, helpers, targetA)
	id := m.Statuses()[0].ConnectionID
	t.Cleanup(func() {
		m.Disconnect(id)
		waitNoHelper(t, targetA)
		dockerExec(t, targetA, "rm -rf ~/git01 ~/git01.git ~/git01-other ~/git01-pushes")
	})
	s := openShells(t, m, gitRoot)
	if status := s.status(); status["available"] != false || !strings.Contains(status["reason"].(string), "Trust") {
		t.Fatalf("untrusted status = %v", status)
	}
	s.invoke("SetToolAuthorization", s.session, true)
	if status := s.status(); status["branch"] != "main" || status["repoRoot"] != gitRoot || len(status["changes"].([]any)) != 0 {
		t.Fatalf("status = %v", status)
	}
	checkLocalGit(t, s, server)
	checkRemoteGit(t, s, server)
	checkLostPush(t, s, id, server)

	// Credentials missing on the server: an error at once, no prompt, no agent lent by the desktop.
	server(`git -C ~/git01 config core.sshCommand 'ssh -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null' && git -C ~/git01 remote set-url origin ssh://dev@localhost/home/dev/git01.git`)
	started := time.Now()
	s.fails("Permission denied (publickey)", "VCSPush", s.session)
	if elapsed := time.Since(started); elapsed > 10*time.Second {
		t.Fatalf("waited %s for credentials", elapsed)
	}
	if env := server(`for p in $(pgrep -f '[a]domnia-remote'); do tr '\0' '\n' < /proc/$p/environ; done`); env == "" || strings.Contains(env, "SSH_AUTH_SOCK") {
		t.Fatalf("helper environment: %q", env)
	}
}

// checkLocalGit covers diff, stage, unstage, branch, commit, revert and merge.
func checkLocalGit(t *testing.T, s *shells, server func(string) string) {
	t.Helper()
	staged := func() string { return server("cd ~/git01 && git diff --cached --name-only") }
	server("printf 'one\\nTWO\\nthree\\n' > ~/git01/a.txt; echo x >> ~/git01/b.txt")
	if diff := s.repo("FileDiff", "a.txt", false).(string); !strings.Contains(diff, "+TWO") {
		t.Fatalf("diff = %q", diff)
	}
	s.invoke("VCSStage", s.session, []string{"a.txt"}, true)
	if got := staged(); got != "a.txt" {
		t.Fatalf("staged = %q", got)
	}
	s.repo("UnstageFile", "a.txt")
	if got := staged(); got != "" {
		t.Fatalf("still staged = %q", got)
	}
	s.repo("CreateAndCheckoutBranch", "topic")
	s.invoke("VCSCommitFiles", s.session, "only a", []string{"a.txt"})
	if log := server("cd ~/git01 && git log -1 --format='%an %s' --name-only topic && git status --porcelain"); log != "server only a\n\na.txt\n M b.txt" {
		t.Fatalf("commit = %q", log)
	}
	s.invoke("VCSRevert", s.session, []string{"b.txt"})
	s.invoke("VCSCheckout", s.session, "main")
	s.repo("MergeBranch", "topic")
	s.repo("DeleteLocalBranch", "topic", false)
}

// checkRemoteGit covers push, fetch, pull, a refused push and a conflict solved from the desktop.
func checkRemoteGit(t *testing.T, s *shells, server func(string) string) {
	t.Helper()
	other := func(text string) {
		server("cd ~/git01-other && git pull -q --rebase && echo " + text + " > b.txt && git commit -qam other && git push -q")
	}
	s.invoke("VCSPush", s.session)
	other("B")
	s.repo("Fetch")
	if status := s.status(); status["behind"] != float64(1) || status["ahead"] != float64(0) {
		t.Fatalf("after fetch = %v", status)
	}
	s.invoke("VCSPull", s.session)
	var overview struct {
		Commits []struct {
			Message string `json:"message"`
		} `json:"commits"`
	}
	if err := json.Unmarshal([]byte(s.repo("Overview", 10).(string)), &overview); err != nil || len(overview.Commits) != 3 || overview.Commits[0].Message != "other" {
		t.Fatalf("overview = %+v %v", overview, err)
	}
	// The Hub shows the last commit of the open project.
	if log := s.repo("Log", 1).(string); !strings.HasPrefix(log, "[") || !strings.Contains(log, " other (") {
		t.Fatalf("log = %s", log)
	}

	other("theirs")
	server("echo ours > ~/git01/b.txt")
	s.invoke("VCSCommitFiles", s.session, "ours", []string{"b.txt"})
	s.fails("rejected", "VCSPush", s.session)
	s.fails("could not apply", "VCSPull", s.session)
	if status := s.status(); status["conflicts"] != float64(1) {
		t.Fatalf("conflict = %v", status)
	}
	if versions := s.repo("GetConflictFileVersions", "b.txt").(string); !strings.Contains(versions, `"ours":"theirs\n"`) || !strings.Contains(versions, `"theirs":"ours\n"`) {
		t.Fatalf("versions = %s", versions)
	}
	s.repo("SaveConflictResolution", "b.txt", "both\n")
	if result := s.repo("ContinueOperation").(string); !strings.Contains(result, `"success":true`) {
		t.Fatalf("continue = %s", result)
	}
}

// checkLostPush cuts the connection while the bare repository is receiving: git ends on the server, once,
// and nothing pushes again.
func checkLostPush(t *testing.T, s *shells, id string, server func(string) string) {
	t.Helper()
	pushes := func() string { return server("wc -l < ~/git01-pushes") }
	before := pushes()
	server("echo 4 > ~/git01.git/delay")
	lost := make(chan error, 1)
	go func() { _, err := s.m.Invoke(t.Context(), "VCSPush", []any{s.session}); lost <- err }()
	s.until("push reached the bare repository", func() bool { return pushes() != before })
	s.m.mu.Lock()
	conn := s.m.conns[id].conn
	s.m.mu.Unlock()
	conn.kill()
	if err := <-lost; err == nil || !strings.Contains(err.Error(), "It may have finished") {
		t.Fatalf("lost push = %v", err)
	}
	after := pushes()
	if _, err := s.m.Reconnect(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	s.until("the interrupted push finished on the server", func() bool { return s.status()["ahead"] == float64(0) })
	time.Sleep(time.Second)
	if pushes() != after || server("git -C ~/git01.git rev-parse main") != server("git -C ~/git01 rev-parse main") {
		t.Fatalf("pushes %s -> %s, bare %s", after, pushes(), server("git -C ~/git01.git log --oneline main"))
	}
	s.invoke("VCSPush", s.session) // the user's own retry: the remote is up to date, nothing is sent
	if pushes() != after || server("git -C ~/git01.git log --format=%s main | grep -c '^ours$'") != "1" {
		t.Fatalf("duplicated: %s", server("git -C ~/git01.git log --oneline main"))
	}
}
