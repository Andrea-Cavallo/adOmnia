package client

// P5.7 on arm64. The target runs under QEMU emulation on an x86-64 host. The file is deliberately not named
// *_arm64_test.go: Go would then build it only for GOARCH=arm64, and the desktop here is amd64.
//
//	wails3 task remote-ssh:fixture-arm64
//	ADOMNIA_REMOTE_SSH_FIXTURE=1 ADOMNIA_REMOTE_SSH_FIXTURE_ARM64=1 go test -count=1 -run ARM64 -v ./internal/remotessh/client/
//
// It proves the arm64 helper really runs on an arm64 server: the bundled binary is transferred, its digest
// matches the manifest, it is an aarch64 ELF, and files, Quick Open, save and a terminal work through it.
// A real Raspberry Pi is still a separate run (same commands, port 22 of the Pi).

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

var targetARM64 = target{"remote-ssh-target-arm64-1", Profile{ID: "fixture-arm64", Host: "127.0.0.1", User: "dev", Port: 2224}}

func TestFixtureARM64Server(t *testing.T) {
	key, helpers := fixture(t)
	if os.Getenv("ADOMNIA_REMOTE_SSH_FIXTURE_ARM64") != "1" {
		t.Skip("set ADOMNIA_REMOTE_SSH_FIXTURE_ARM64=1 with the arm64 target up (wails3 task remote-ssh:fixture-arm64)")
	}
	// The arm64 target only starts with the compose profile `arm64`, so a plain fixture-up leaves it down.
	// Say so here: without the check the test fails on a refused connection to port 2224.
	running, err := exec.Command("docker", "inspect", "-f", "{{.State.Running}}", targetARM64.container).Output()
	state := strings.TrimSpace(string(running))
	if err != nil {
		state = err.Error()
	}
	if state != "true" {
		t.Fatalf("the arm64 target is not running (%s): start it with `wails3 task remote-ssh:fixture-arm64`", state)
	}
	m := trusted(t, key, helpers, targetARM64)
	id := m.Statuses()[0].ConnectionID
	defer func() { m.Disconnect(id); waitNoHelper(t, targetARM64) }()
	ctx := t.Context()

	// The helper that was installed is the arm64 one: e_machine 183 (0xb7) in the ELF header, and its digest
	// is the one the desktop verified before sending it.
	// The helper of this build, at the path its digest gives it (an older build with the same version
	// string can still be there from an earlier run, so a plain `ls | head -1` would prove nothing).
	bundle, err := helpers.For("arm64")
	if err != nil {
		t.Fatal(err)
	}
	installed := dockerExec(t, targetARM64, `set -e; f=~/`+bundle.InstallDir()+`/adomnia-remote
	od -An -tu1 -j18 -N1 "$f" | tr -d ' '; sha256sum "$f" | cut -d' ' -f1; "$f" --version
	pgrep -f "$f" > /dev/null && echo serving`)
	fields := strings.Fields(installed)
	if len(fields) < 5 || fields[0] != "183" {
		t.Fatalf("installed helper is not an aarch64 ELF, or is not the one serving this connection: %q", installed)
	}
	if fields[1] != bundle.SHA256 {
		t.Fatalf("installed digest %s, bundled %s", fields[1], bundle.SHA256)
	}
	if !strings.HasPrefix(strings.Join(fields[2:4], " "), "adomnia-remote ") || fields[len(fields)-1] != "serving" {
		t.Fatalf("--version on the server = %q", installed)
	}

	s := openShells(t, m, "/home/dev/project")
	if _, err := m.Invoke(ctx, "ListDirectory", []any{s.session, "", false}); err != nil {
		t.Fatal(err)
	}
	found, err := m.Invoke(ctx, "QuickOpen", []any{s.session, "target", 10})
	if err != nil {
		t.Fatal(err)
	}
	if results, _ := found.([]any); len(results) == 0 {
		t.Fatalf("quick open on arm64 = %v", found)
	}
	opened, err := m.Invoke(ctx, "OpenDocument", []any{s.session, "internal/greet/target.go"})
	if err != nil {
		t.Fatal(err)
	}
	o := opened.(map[string]any)
	edited := strings.Replace(o["content"].(string), `"arm64"`, `"arm64-saved"`, 1)
	if edited == o["content"].(string) {
		edited = o["content"].(string) + "// arm64-saved\n"
	}
	if _, err := m.Invoke(ctx, "SaveDocument", []any{s.session, o["document"].(map[string]any)["id"], edited, o["diskToken"], false}); err != nil {
		t.Fatal(err)
	}
	if got := dockerExec(t, targetARM64, "cat ~/project/internal/greet/target.go"); !strings.Contains(got, "arm64-saved") {
		t.Fatalf("server content = %q", got)
	}

	// A terminal on the server: the PTY, the login shell and the event stream of the arm64 helper.
	s.invoke("SetToolAuthorization", s.session, true)
	shell := s.open("")
	s.run(shell, "uname -m", "aarch64")
	s.invoke("CloseTerminal", shell)
}
