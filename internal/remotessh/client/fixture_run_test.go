package client

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type runEvents struct {
	t      *testing.T
	events chan map[string]any
	output map[string]string
}

// wait returns the payload of the first event of that type about that run, collecting output on the way.
func (r *runEvents) wait(kind, id string, accept func(map[string]any) bool) map[string]any {
	r.t.Helper()
	deadline := time.After(time.Minute)
	for {
		select {
		case event := <-r.events:
			resource, _ := event["resourceId"].(string)
			payload, _ := event["payload"].(map[string]any)
			if event["type"] == "run.output" {
				text, _ := payload["text"].(string)
				r.output[resource] += text
			}
			if event["type"] == kind && (id == "" || resource == id) && (accept == nil || accept(payload)) {
				return payload
			}
		case <-deadline:
			r.t.Fatalf("no %s for %s; output %q", kind, id, r.output[id])
		}
	}
}

func finishedTests(payload map[string]any) bool { return payload["status"] != "running" }

// withoutDesktopGo removes every folder with a Go toolchain from PATH: nothing can fall back to it.
func withoutDesktopGo(t *testing.T) {
	t.Helper()
	dirs := slices.DeleteFunc(filepath.SplitList(os.Getenv("PATH")), func(dir string) bool {
		for _, name := range []string{"go", "go.exe"} {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				return true
			}
		}
		return false
	})
	t.Setenv("PATH", strings.Join(dirs, string(os.PathListSeparator)))
	if path, err := exec.LookPath("go"); err == nil {
		t.Fatalf("Go is still on the desktop PATH: %s", path)
	}
}

// checkTestRuns runs a single test, a package and a suite of the p26 project.
func checkTestRuns(t *testing.T, s *shells, r *runEvents) {
	t.Helper()
	for _, test := range []struct{ name, pattern, want string }{
		{"^TestOne$", "./calc", "finished"},
		{"", "./calc", "failed"},
		{"", "./...", "failed"},
	} {
		started := s.invoke("StartTests", map[string]any{"sessionId": s.session, "workingDirectory": "", "packages": []string{test.pattern}, "run": test.name}).(map[string]any)
		done := r.wait("tests.updated", started["runId"].(string), finishedTests)
		t.Logf("tests %q %s: %v %v", test.name, test.pattern, done["status"], done["summary"])
		if done["status"] != test.want {
			t.Fatalf("tests %q %s = %v", test.name, test.pattern, done)
		}
	}
}

// RUN-01: build, run, tests, stop and lost connection with the toolchain on the server only. Downloads Go.
func TestFixtureRUN01BuildRunTestOnTheServer(t *testing.T) {
	key, helpers := fixture(t)
	if os.Getenv("ADOMNIA_REMOTE_SSH_FIXTURE_NET") != "1" {
		t.Skip("set ADOMNIA_REMOTE_SSH_FIXTURE_NET=1 to download on the fixture")
	}
	withoutDesktopGo(t)
	dockerExec(t, targetB, `rm -rf ~/p26 && mkdir -p ~/p26/slow ~/p26/broken ~/p26/app ~/p26/calc && cd ~/p26 &&
printf 'module p26\n\ngo 1.24\n' > go.mod &&
printf 'package main\n\nimport "fmt"\n\nfunc main() { var s string; fmt.Scanln(&s); fmt.Println("hello", s) }\n' > app/main.go &&
printf 'package main\n\nimport ("fmt"; "os/exec"; "time")\n\nfunc main() { _ = exec.Command("sleep", "4242").Start(); fmt.Println("up"); time.Sleep(time.Hour) }\n' > slow/main.go &&
printf 'package main\n\nfunc main() {\n\tundefinedCall()\n}\n' > broken/main.go &&
printf 'package calc\n\nimport "testing"\n\nfunc TestOne(t *testing.T) {}\nfunc TestTwo(t *testing.T) { t.Fatal("wrong") }\n' > calc/calc_test.go`)
	m := trusted(t, key, helpers, targetB)
	m.Store = NewStore(t.TempDir())
	id := m.Statuses()[0].ConnectionID
	t.Cleanup(func() {
		m.Disconnect(id)
		waitNoHelper(t, targetB)
		dockerExec(t, targetB, "pkill sleep; chmod -R u+w ~/go 2>/dev/null; rm -rf ~/p26 ~/go ~/.cache/go-build ~/.adomnia-server/toolchains")
	})
	s := openShells(t, m, "/home/dev/p26")
	r := &runEvents{t: t, events: make(chan map[string]any, 4096), output: map[string]string{}}
	m.emit = func(name string, payload any) {
		if event, ok := payload.(map[string]any); ok && name == "code-studio:event" {
			r.events <- event
		}
	}
	s.invoke("SetToolAuthorization", s.session, true)
	releases := s.invoke("ListToolchainReleases", s.session).([]any)
	stable := slices.IndexFunc(releases, func(item any) bool { return item.(map[string]any)["stable"] == true })
	s.invoke("InstallToolchain", map[string]any{"sessionId": s.session, "version": releases[stable].(map[string]any)["version"], "confirmed": true, "activate": false})
	installed := r.wait("toolchain.install.progress", "", func(p map[string]any) bool { return p["status"] == "installed" || p["status"] == "failed" })
	if _, err := m.SetServerTool(t.Context(), s.session, "go", installed["goBinary"].(string)); err != nil {
		t.Fatal(err)
	}
	start := func(kind, target string, extra map[string]any) string {
		t.Helper()
		request := map[string]any{"sessionId": s.session, "kind": kind, "target": target, "workingDirectory": ""}
		maps.Copy(request, extra)
		run := s.invoke("StartRun", request).(map[string]any)
		if run["sessionId"] != s.session || !strings.HasPrefix(run["id"].(string), s.session+"~") {
			t.Fatalf("run = %v", run)
		}
		return run["id"].(string)
	}

	// Build: a Linux executable on the server.
	build := start("build", "./app", map[string]any{"goArguments": []string{"-o", "app.bin"}})
	if done := r.wait("run.finished", build, nil); done["status"] != "exited" || done["durationMillis"] == nil {
		t.Fatalf("build = %v %q", done, r.output[build])
	}
	if magic := dockerExec(t, targetB, "head -c 4 ~/p26/app.bin | od -An -c"); !strings.Contains(magic, "E   L   F") {
		t.Fatalf("artifact = %q", magic)
	}

	// Run with console input.
	run := start("run", "./app", nil)
	s.invoke("WriteRunInput", run, "server\n")
	if done := r.wait("run.finished", run, nil); done["status"] != "exited" || !strings.Contains(r.output[run], "hello server") {
		t.Fatalf("run = %v %q", done, r.output[run])
	}

	// A compile error names the remote file.
	broken := start("build", "./broken", map[string]any{"goArguments": []string{"-o", "broken.bin"}})
	if done := r.wait("run.finished", broken, nil); done["status"] != "failed" || !strings.Contains(r.output[broken], "broken/main.go:4:2") {
		t.Fatalf("broken = %v %q", done, r.output[broken])
	}

	opened := s.invoke("OpenDocument", s.session, "/home/dev/p26/broken/main.go").(map[string]any)["document"].(map[string]any)
	if opened["relativePath"] != "broken/main.go" || opened["sessionId"] != s.session {
		t.Fatalf("error location opens %v", opened)
	}

	// Single test, package, suite.
	checkTestRuns(t, s, r)

	// Stop ends the program and its child, not the other run.
	first, second := start("run", "./slow", nil), start("run", "./slow", nil)
	for _, slow := range []string{first, second} {
		if !strings.Contains(r.output[slow], "up") { // maybe collected while waiting for the other one
			r.wait("run.output", slow, func(map[string]any) bool { return strings.Contains(r.output[slow], "up") })
		}
	}
	sleeping := func() string { return dockerExec(t, targetB, "pgrep -c -f '[s]leep 4242' || true") }
	if got := sleeping(); got != "2" {
		t.Fatalf("children = %s", got)
	}
	s.invoke("StopRun", first)
	if done := r.wait("run.finished", first, nil); done["status"] != "stopped" {
		t.Fatalf("stopped = %v", done)
	}
	if got := sleeping(); got != "1" {
		t.Fatalf("children after stop = %s", got)
	}

	// A second hop from the server is refused.
	if _, err := m.Invoke(t.Context(), "StartRun", []any{map[string]any{"sessionId": s.session, "kind": "build", "target": ".", "remote": map[string]any{"kind": "ssh", "name": "other"}}}); err == nil || !strings.Contains(err.Error(), "This server") {
		t.Fatalf("remote target: %v", err)
	}

	// Lost connection: the run is reported as failed and nothing is left; configurations come back with their id.
	saved := s.invoke("SaveRunConfiguration", s.session, map[string]any{"name": "app", "kind": "package", "target": "./app", "workingDirectory": "",
		"environment": []any{map[string]any{"key": "TOKEN", "value": "hidden", "secret": true}}}).(map[string]any)
	m.mu.Lock()
	conn := m.conns[id].conn
	m.mu.Unlock()
	conn.kill()
	if done := r.wait("run.finished", second, nil); done["status"] != "failed" || done["error"] != connectionLost {
		t.Fatalf("lost = %v", done)
	}
	waitNoHelper(t, targetB)
	if got := sleeping(); got != "0" {
		t.Fatalf("children after a lost connection = %s", got)
	}
	if _, err := m.Reconnect(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Invoke(t.Context(), "ForgetRun", []any{second}); err != nil {
		t.Fatal(err)
	}
	configs := s.invoke("ListRunConfigurations", s.session).([]any)
	if len(configs) != 1 || configs[0].(map[string]any)["id"] != saved["id"] {
		t.Fatalf("configurations = %v", configs)
	}
	if file, err := os.ReadFile(filepath.Join(m.Store.dir, "run-configurations.json")); err != nil || strings.Contains(string(file), "hidden") {
		t.Fatalf("secret stored: %v", err)
	}
}
