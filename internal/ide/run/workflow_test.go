package run

import (
	"errors"
	"maps"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// stepRecorder starts helper processes for Chain/Compound and records which steps ran.
type stepRecorder struct {
	t         *testing.T
	processes *ProcessManager
	mu        sync.Mutex
	started   []string
}

func (r *stepRecorder) step(name, mode string, phase Phase) Step {
	return Step{Name: name, Phase: phase, Start: func() (Execution, error) {
		r.mu.Lock()
		r.started = append(r.started, name)
		r.mu.Unlock()
		return r.processes.Start(helperSpec(r.t, mode))
	}}
}

func (r *stepRecorder) names() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.started)
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached in time")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestChainRunsTasksInOrder(t *testing.T) {
	processes, _ := newManager(t)
	recorder := &stepRecorder{t: t, processes: processes}
	steps := []Step{recorder.step("migrate", "echo", Pre), recorder.step("api", "echo", Main), recorder.step("report", "echo", Post)}
	first, err := steps[0].Start()
	if err != nil {
		t.Fatal(err)
	}
	Chain(processes, first, steps)
	if got := recorder.names(); !slices.Equal(got, []string{"migrate", "api", "report"}) {
		t.Fatalf("started = %v", got)
	}
}

func TestChainStopsAfterAFailedTask(t *testing.T) {
	processes, recorded := newManager(t)
	recorder := &stepRecorder{t: t, processes: processes}
	steps := []Step{recorder.step("migrate", "fail", Pre), recorder.step("api", "echo", Main)}
	first, err := steps[0].Start()
	if err != nil {
		t.Fatal(err)
	}
	Chain(processes, first, steps)
	if got := recorder.names(); !slices.Equal(got, []string{"migrate"}) {
		t.Fatalf("started = %v", got)
	}
	waitFor(t, func() bool { return strings.Contains(recorded.text(first.ID, "stderr"), `"migrate" non riuscito`) })
}

func TestChainReportsAStartFailure(t *testing.T) {
	processes, recorded := newManager(t)
	recorder := &stepRecorder{t: t, processes: processes}
	broken := Step{Name: "api", Phase: Main, Start: func() (Execution, error) { return Execution{}, errors.New("no binary") }}
	steps := []Step{recorder.step("migrate", "echo", Pre), broken}
	first, _ := steps[0].Start()
	Chain(processes, first, steps)
	waitFor(t, func() bool {
		return strings.Contains(recorded.text(first.ID, "stderr"), `Avvio di "api" fallito: no binary`)
	})
}

func TestChainDoesNotContinueAfterAStoppedRun(t *testing.T) {
	processes, _ := newManager(t)
	recorder := &stepRecorder{t: t, processes: processes}
	steps := []Step{recorder.step("api", "wait", Main), recorder.step("report", "echo", Post)}
	first, _ := steps[0].Start()
	go func() {
		time.Sleep(200 * time.Millisecond)
		_ = processes.Stop(first.ID)
	}()
	Chain(processes, first, steps)
	if got := recorder.names(); !slices.Equal(got, []string{"api"}) {
		t.Fatalf("started = %v", got)
	}
}

func TestCompoundStartsEveryStep(t *testing.T) {
	processes, recorded := newManager(t)
	recorder := &stepRecorder{t: t, processes: processes}
	broken := Step{Name: "docs", Start: func() (Execution, error) { return Execution{}, errors.New("missing") }}
	first, err := Compound(processes, "stack", []Step{broken, recorder.step("api", "echo", Main), recorder.step("web", "echo", Main)})
	if err != nil {
		t.Fatal(err)
	}
	if got := recorder.names(); !slices.Equal(got, []string{"api", "web"}) {
		t.Fatalf("started = %v", got)
	}
	waitFor(t, func() bool { return strings.Contains(recorded.text(first.ID, "stderr"), "non partite docs: missing") })

	if _, err := Compound(processes, "empty", []Step{broken}); err == nil || !strings.Contains(err.Error(), "docs: missing") {
		t.Fatalf("all failed: err = %v", err)
	}
}

func TestCompoundWaitsForTheReadyGate(t *testing.T) {
	processes, recorded := newManager(t)
	recorder := &stepRecorder{t: t, processes: processes}
	release := make(chan struct{})
	backend := recorder.step("backend", "wait", Main)
	backend.Ready = func(alive func() bool) error {
		<-release
		if !alive() {
			return errors.New("backend died")
		}
		return nil
	}
	first, err := Compound(processes, "stack", []Step{backend, recorder.step("frontend", "echo", Main)})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if got := recorder.names(); !slices.Equal(got, []string{"backend"}) {
		t.Fatalf("the frontend started before the backend was ready: %v", got)
	}
	close(release)
	waitFor(t, func() bool { return len(recorder.names()) == 2 })
	waitFor(t, func() bool { return strings.Contains(recorded.text(first.ID, "stderr"), "stack: backend ready.") })
	// Il backend resta in attesa: va fermato prima che la TempDir venga rimossa (su Windows è bloccata finché vive).
	if err := processes.Stop(first.ID); err != nil {
		t.Fatal(err)
	}
	if !processes.WaitStopped(first.ID, 10*time.Second) {
		t.Fatal("backend still running")
	}
}

func TestCompoundSkipsTheRestWhenTheGateFails(t *testing.T) {
	processes, recorded := newManager(t)
	recorder := &stepRecorder{t: t, processes: processes}
	backend := recorder.step("backend", "echo", Main)
	backend.Ready = func(func() bool) error { return errors.New("port closed") }
	first, err := Compound(processes, "stack", []Step{backend, recorder.step("frontend", "echo", Main)})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		return strings.Contains(recorded.text(first.ID, "stderr"), "backend not ready: port closed")
	})
	if got := recorder.names(); !slices.Equal(got, []string{"backend"}) {
		t.Fatalf("started = %v", got)
	}
}

func TestWaitPortAndPortAvailable(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	alive := func() bool { return true }
	if err := WaitPort(port, 5*time.Second, alive); err != nil {
		t.Fatalf("open port: %v", err)
	}
	if err := PortAvailable(port); err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("PortAvailable on a busy port: %v", err)
	}
	_ = listener.Close()
	if err := PortAvailable(port); err != nil {
		t.Fatalf("PortAvailable on a free port: %v", err)
	}
	if err := WaitPort(port, 5*time.Second, func() bool { return false }); err == nil || !strings.Contains(err.Error(), "stopped") {
		t.Fatalf("dead process: %v", err)
	}
	if err := WaitPort(port, 400*time.Millisecond, alive); err == nil || !strings.Contains(err.Error(), "did not open") {
		t.Fatalf("timeout: %v", err)
	}
}

func TestParseEnvFile(t *testing.T) {
	data := "\xEF\xBB\xBF# comment\n\nexport A=1\nB = \"two\\nlines \\\"q\\\" \\\\\"\nC='single $x'\nD=value # trailing\nE=\n"
	got, err := ParseEnvFile([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"A": "1", "B": "two\nlines \"q\" \\", "C": "single $x", "D": "value", "E": ""}
	if !maps.Equal(got, want) {
		t.Fatalf("ParseEnvFile = %#v\nwant %#v", got, want)
	}
	for _, bad := range []string{"NOEQUALS", "1BAD=x", "=x"} {
		if _, err := ParseEnvFile([]byte(bad)); err == nil || !strings.Contains(err.Error(), "line 1") {
			t.Errorf("ParseEnvFile(%q) err = %v", bad, err)
		}
	}
}

func TestLoadEnvFileStaysInTheProject(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "svc/.env", "PORT=9000\n")
	writeProjectFile(t, root, "big.env", strings.Repeat("A=1\n", maxEnvFileSize/4+1))
	if err := os.Mkdir(filepath.Join(root, "dir.env"), 0o755); err != nil {
		t.Fatal(err)
	}
	working := filepath.Join(root, "svc")
	if got, err := LoadEnvFile(root, working, ".env"); err != nil || got["PORT"] != "9000" {
		t.Fatalf("relative: %v, %v", got, err)
	}
	if got, err := LoadEnvFile(root, working, filepath.Join(working, ".env")); err != nil || got["PORT"] != "9000" {
		t.Fatalf("absolute inside: %v, %v", got, err)
	}
	for name, path := range map[string]string{"outside": "../../x.env", "missing": "none.env", "directory": "../dir.env", "too large": "../big.env"} {
		if _, err := LoadEnvFile(root, working, path); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestApplyParameters(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, ".env", "FROM_FILE=file\nEXPLICIT=file\n")
	env := map[string]string{"EXPLICIT": "user"}
	if err := ApplyParameters(root, root, Configuration{EnvFile: ".env"}, env); err != nil {
		t.Fatal(err)
	}
	if env["FROM_FILE"] != "file" || env["EXPLICIT"] != "user" {
		t.Fatalf("explicit values must win over the env file: %v", env)
	}
	if err := ApplyParameters(root, root, Configuration{EnvFile: "missing.env"}, env); err == nil {
		t.Fatal("a missing env file must fail")
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := ApplyParameters(root, root, Configuration{Port: port}, env); err == nil {
		t.Fatal("a busy port must fail before the start")
	}
	_ = listener.Close()
	if err := ApplyParameters(root, root, Configuration{Port: port}, env); err != nil || env["PORT"] == "" {
		t.Fatalf("free port: %v, env %v", err, env)
	}
}

func TestNormalizeParameters(t *testing.T) {
	got, err := NormalizeParameters(Configuration{ID: "me", EnvFile: "  .env ", PreRun: []string{" a ", "", "a", "b"}, PostRun: []string{"c"}})
	if err != nil || got.EnvFile != ".env" || !slices.Equal(got.PreRun, []string{"a", "b"}) || !slices.Equal(got.PostRun, []string{"c"}) {
		t.Fatalf("NormalizeParameters = %+v, %v", got, err)
	}
	many := make([]string, 11)
	for index := range many {
		many[index] = string(rune('a' + index))
	}
	if _, err := NormalizeTaskIDs("", many, "prima"); err == nil {
		t.Fatal("more than 10 tasks accepted")
	}
}

func TestNormalizeCommandConfiguration(t *testing.T) {
	cases := []struct {
		name    string
		in      Configuration
		wantErr bool
		check   func(Configuration) bool
	}{
		{"command", Configuration{Kind: "command", Target: " npm ", Files: []string{"x"}, Compound: []string{"a"}}, false, func(c Configuration) bool {
			return c.Target == "npm" && c.Files == nil && c.Compound == nil
		}},
		{"empty command", Configuration{Kind: "command"}, true, nil},
		{"flag as command", Configuration{Kind: "command", Target: "-rf"}, true, nil},
		{"compound", Configuration{ID: "me", Kind: "compound", Target: "x", Compound: []string{" a ", "me", "b", "a", ""}, PreRun: []string{"a", "seed"}, PostRun: []string{"z"}}, false, func(c Configuration) bool {
			return c.Target == "" && slices.Equal(c.Compound, []string{"a", "b"}) && slices.Equal(c.PreRun, []string{"seed"}) && c.PostRun == nil
		}},
		{"compound too small", Configuration{Kind: "compound", Compound: []string{"a"}}, true, nil},
		{"compound too large", Configuration{Kind: "compound", Compound: strings.Split("a b c d e f g h i j k", " ")}, true, nil},
	}
	for _, tc := range cases {
		got, err := NormalizeCommandConfiguration(tc.in)
		if (err != nil) != tc.wantErr || (tc.check != nil && !tc.check(got)) {
			t.Errorf("%s: %+v, %v", tc.name, got, err)
		}
	}
}

func TestCommandResolvesProjectAndPathExecutables(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "scripts/seed.sh", "#!/bin/sh\n")
	spec, err := Command(root, root, "scripts/seed.sh", []string{"--fast", "two words"})
	if err != nil {
		t.Fatal(err)
	}
	if spec.Executable != filepath.Join(root, "scripts", "seed.sh") || spec.DisplayCommand != `scripts/seed.sh --fast "two words"` || spec.WorkingDirectory != root {
		t.Fatalf("spec = %+v", spec)
	}
	for name, target := range map[string]string{"missing": "scripts/none.sh", "directory": "scripts/", "outside": "../x.sh"} {
		if _, err := Command(root, root, target, nil); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(self))
	if got, err := ResolveCommandExecutable(root, root, filepath.Base(self)); err != nil || !strings.EqualFold(got, self) {
		t.Fatalf("PATH lookup = %q, %v", got, err)
	}
	if _, err := ResolveCommandExecutable(root, root, "adomnia-no-such-tool"); err == nil || !strings.Contains(err.Error(), "not found in PATH") {
		t.Fatalf("missing tool: %v", err)
	}
}

func TestCheckBatchSafe(t *testing.T) {
	err := CheckBatchSafe(`C:\tools\npm.cmd`, []string{"test", "a&calc"})
	if runtime.GOOS != "windows" {
		if err != nil {
			t.Fatalf("only Windows re-reads batch arguments: %v", err)
		}
		return
	}
	if err == nil || !strings.Contains(err.Error(), "npm.cmd") {
		t.Fatalf("unsafe argument accepted: %v", err)
	}
	for _, call := range []struct {
		binary string
		args   []string
	}{{`C:\tools\npm.cmd`, []string{"test", "--watch=false"}}, {`C:\tools\node.exe`, []string{"a&b"}}} {
		if err := CheckBatchSafe(call.binary, call.args); err != nil {
			t.Errorf("CheckBatchSafe(%s, %v) = %v", call.binary, call.args, err)
		}
	}
}
