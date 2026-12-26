package client

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh"
)

func toolNamed(t *testing.T, tools remotessh.ServerTools, name string) remotessh.ServerTool {
	t.Helper()
	i := slices.IndexFunc(tools.Tools, func(tool remotessh.ServerTool) bool { return tool.Name == name })
	if i < 0 {
		t.Fatalf("%s missing from %+v", name, tools)
	}
	return tools.Tools[i]
}

func serverTools(t *testing.T, s *shells) remotessh.ServerTools {
	t.Helper()
	tools, err := s.m.ServerTools(t.Context(), s.session)
	if err != nil {
		t.Fatal(err)
	}
	return tools
}

// RUN-02: Go missing on the server and present on the desktop is an explicit remote error, with no fallback.
func TestFixtureRUN02MissingGoIsARemoteError(t *testing.T) {
	key, helpers := fixture(t)
	local, err := exec.LookPath("go")
	if err != nil {
		t.Fatal("this test needs Go on the desktop")
	}
	if got := dockerExec(t, targetB, "bash -lic 'command -v go' 2>/dev/null || echo none"); got != "none" {
		t.Skipf("target b has Go (%s): run wails3 task remote-ssh:fixture-up", got)
	}
	m := trusted(t, key, helpers, targetB)
	t.Cleanup(func() { m.Disconnect(m.Statuses()[0].ConnectionID) })
	s := openShells(t, m, "/home/dev/project")
	if _, err := m.ServerTools(t.Context(), s.session); err == nil || !strings.Contains(err.Error(), "trust") {
		t.Fatalf("detection in an untrusted folder: %v", err)
	}
	s.invoke("SetToolAuthorization", s.session, true)
	tools := serverTools(t, s)
	golang := toolNamed(t, tools, "go")
	if golang.Available || golang.Binary != "" || golang.Error != "go is not installed on the server." || !slices.Contains(golang.Searched, "/usr/bin") {
		t.Fatalf("go = %+v (desktop has %s)", golang, local)
	}
	if git := toolNamed(t, tools, "git"); !git.Available || git.Binary != "/usr/bin/git" || git.Version == "" {
		t.Fatalf("git = %+v", git)
	}
	for _, method := range []string{"InstallGopls", "InstallDelve"} {
		if _, err := m.Invoke(t.Context(), method, []any{s.session, true}); err == nil || !strings.Contains(err.Error(), "Go SDK is needed") {
			t.Fatalf("%s without Go: %v", method, err)
		}
	}
	if _, err := m.Invoke(t.Context(), "StartRun", []any{map[string]any{"sessionId": s.session, "kind": "build"}}); err == nil {
		t.Fatal("StartRun ran somewhere")
	}
	if runs := s.invoke("ListRuns", s.session).([]any); len(runs) != 0 {
		t.Fatalf("runs = %v", runs)
	}
	t.Logf("RUN-02 ok: %s", golang.Error)
}

func TestFixtureToolsFromLoginShellAndOverrides(t *testing.T) {
	key, helpers := fixture(t)
	dockerExec(t, targetA, `cp ~/.profile ~/.profile.orig && mkdir -p ~/p25/go/bin ~/p25/alt && cd ~/p25 &&
printf '#!/bin/sh\necho go version go1.27.5 linux/amd64\n' > go/bin/go &&
printf '#!/bin/sh\necho "Delve Debugger"\necho "Version: 9.9.9"\n' > alt/dlv &&
printf '#!/bin/sh\necho git version 9.8.7\n' > alt/git && chmod +x go/bin/go alt/dlv alt/git &&
echo 'echo welcome; export PATH="$HOME/p25/go/bin:$PATH" GOPROXY=off' >> ~/.profile`)
	t.Cleanup(func() { dockerExec(t, targetA, "mv ~/.profile.orig ~/.profile; rm -rf ~/p25") })
	m := trusted(t, key, helpers, targetA)
	m.Store = NewStore(t.TempDir())
	id := m.Statuses()[0].ConnectionID
	t.Cleanup(func() { m.Disconnect(id) })
	s := openShells(t, m, "/home/dev/project")
	s.invoke("SetToolAuthorization", s.session, true)
	if golang := toolNamed(t, serverTools(t, s), "go"); golang.Binary != "/home/dev/p25/go/bin/go" || golang.Version != "go1.27.5" {
		t.Fatalf("go from ~/.profile = %+v", golang)
	}

	if _, err := m.SetServerTool(t.Context(), s.session, "dlv", "/nope/dlv"); err == nil || !strings.Contains(err.Error(), "/nope/dlv does not exist on the server") {
		t.Fatalf("missing override: %v", err)
	}
	if dlv := toolNamed(t, serverTools(t, s), "dlv"); dlv.Override != "" {
		t.Fatalf("refused override kept: %+v", dlv)
	}
	for tool, path := range map[string]string{"dlv": "/home/dev/p25/alt/dlv", "git": "/home/dev/p25/alt/git"} {
		if _, err := m.SetServerTool(t.Context(), s.session, tool, path); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.Reconnect(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	tools := serverTools(t, s)
	if dlv, git := toolNamed(t, tools, "dlv"), toolNamed(t, tools, "git"); dlv.Version != "9.9.9" || dlv.Source != "custom" || git.Version != "9.8.7" {
		t.Fatalf("after reconnect dlv = %+v git = %+v", dlv, git)
	}

	// The chosen binary disappears: an error names it, nothing else takes its place.
	dockerExec(t, targetA, "rm ~/p25/alt/git")
	if git := toolNamed(t, serverTools(t, s), "git"); git.Available || !strings.Contains(git.Error, "/home/dev/p25/alt/git does not exist") {
		t.Fatalf("git fell back: %+v", git)
	}
	tools, err := m.SetServerTool(t.Context(), s.session, "git", "")
	if err != nil {
		t.Fatal(err)
	}
	if git := toolNamed(t, tools, "git"); git.Binary != "/usr/bin/git" || git.Override != "" {
		t.Fatalf("automatic git = %+v", git)
	}
}

// Downloads Go and Delve on target b: only with ADOMNIA_REMOTE_SSH_FIXTURE_NET=1.
func TestFixtureInstallGoAndDelveOnTheServer(t *testing.T) {
	key, helpers := fixture(t)
	if os.Getenv("ADOMNIA_REMOTE_SSH_FIXTURE_NET") != "1" {
		t.Skip("set ADOMNIA_REMOTE_SSH_FIXTURE_NET=1 to download on the fixture")
	}
	m := trusted(t, key, helpers, targetB)
	m.Store = NewStore(t.TempDir())
	t.Cleanup(func() {
		m.Disconnect(m.Statuses()[0].ConnectionID)
		waitNoHelper(t, targetB)
		dockerExec(t, targetB, "chmod -R u+w ~/go 2>/dev/null; rm -rf ~/go ~/.cache/go-build ~/.adomnia-server/toolchains ~/.adomnia-server/tools")
	})
	s := openShells(t, m, "/home/dev/project")
	done := make(chan map[string]any, 100)
	m.emit = func(_ string, payload any) {
		event, _ := payload.(map[string]any)
		state, _ := event["payload"].(map[string]any)
		if event["type"] == "run.finished" || (event["type"] == "toolchain.install.progress" && state["status"] != "downloading" && state["status"] != "extracting") {
			done <- state
		}
	}
	wait := func() map[string]any {
		t.Helper()
		select {
		case state := <-done:
			return state
		case <-time.After(4 * time.Minute):
			t.Fatal("install did not finish")
			return nil
		}
	}
	s.invoke("SetToolAuthorization", s.session, true)
	release := s.invoke("ListToolchainReleases", s.session).([]any)[0].(map[string]any)
	request := map[string]any{"sessionId": s.session, "version": release["version"], "confirmed": false, "activate": false}
	if _, err := m.Invoke(t.Context(), "InstallToolchain", []any{request}); err == nil {
		t.Fatal("installed without consent")
	}
	request["confirmed"] = true
	s.invoke("InstallToolchain", request)
	installed := wait()
	binary, _ := installed["goBinary"].(string)
	if installed["status"] != "installed" || !strings.HasPrefix(binary, "/home/dev/.adomnia-server/toolchains/") {
		t.Fatalf("installed = %v", installed)
	}
	if _, err := m.SetServerTool(t.Context(), s.session, "go", binary); err != nil {
		t.Fatal(err)
	}
	s.invoke("InstallDelve", s.session, true)
	if finished := wait(); finished["status"] != "exited" {
		t.Fatalf("dlv install = %v", finished)
	}
	dlv := toolNamed(t, serverTools(t, s), "dlv")
	if !dlv.Available || dlv.Source != "managed" {
		t.Fatalf("dlv = %+v", dlv)
	}
	t.Logf("installed %v and dlv %s", release["version"], dlv.Version)
}
