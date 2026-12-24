package client

// P5.7 on a real Linux VM — a server that is not the Docker fixture: its own kernel, its own distribution,
// its own sshd configuration, reached by the desktop's real OpenSSH client. Any machine works; it was run
// against WSL2 Ubuntu 22.04 (a Hyper-V VM) and the same commands fit a Raspberry Pi or a cloud instance.
//
//	ADOMNIA_REMOTE_SSH_FIXTURE=1 ADOMNIA_REMOTE_SSH_VM=1 \
//	ADOMNIA_REMOTE_SSH_VM_USER=<user> ADOMNIA_REMOTE_SSH_VM_PORT=2225 \
//	go test -count=1 -run VMServer -v ./internal/remotessh/client/
//
// Host defaults to 127.0.0.1 and the key to the fixture key, so a local VM needs only user and port.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// vmTarget is the server under test and how to reach it for the checks the Manager cannot make itself.
type vmTarget struct {
	profile    Profile
	key        string
	knownHosts string
}

func vmFromEnv(t *testing.T, key string) vmTarget {
	t.Helper()
	port, err := strconv.Atoi(orDefault(os.Getenv("ADOMNIA_REMOTE_SSH_VM_PORT"), "2225"))
	if err != nil {
		t.Fatalf("ADOMNIA_REMOTE_SSH_VM_PORT: %v", err)
	}
	user := os.Getenv("ADOMNIA_REMOTE_SSH_VM_USER")
	if user == "" {
		t.Fatal("set ADOMNIA_REMOTE_SSH_VM_USER to the account on the VM")
	}
	return vmTarget{
		profile:    Profile{ID: "vm-p57", Host: orDefault(os.Getenv("ADOMNIA_REMOTE_SSH_VM_HOST"), "127.0.0.1"), User: user, Port: port, IdentityFile: orDefault(os.Getenv("ADOMNIA_REMOTE_SSH_VM_KEY"), key)},
		key:        orDefault(os.Getenv("ADOMNIA_REMOTE_SSH_VM_KEY"), key),
		knownHosts: filepath.Join(t.TempDir(), "known_hosts"),
	}
}

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// exec runs a POSIX sh script on the VM with the desktop's own ssh, the way a person would check by hand.
func (v vmTarget) exec(t *testing.T, script string) string {
	t.Helper()
	out, err := exec.Command("ssh",
		"-o", "StrictHostKeyChecking=accept-new", "-o", "BatchMode=yes",
		"-o", "UserKnownHostsFile="+v.knownHosts,
		"-i", v.key, "-p", strconv.Itoa(v.profile.Port),
		v.profile.User+"@"+v.profile.Host, "sh -c "+quote(script)).CombinedOutput()
	if err != nil {
		t.Fatalf("ssh %q: %v\n%s", script, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (v vmTarget) waitNoHelper(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if left := v.exec(t, "pgrep -a -f '[a]domnia-remote' || true"); left == "" {
			return
		} else if time.Now().After(deadline) {
			t.Fatalf("helper still running on the VM: %s", left)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func TestFixtureVMServer(t *testing.T) {
	key, helpers := fixture(t)
	if os.Getenv("ADOMNIA_REMOTE_SSH_VM") != "1" {
		t.Skip("set ADOMNIA_REMOTE_SSH_VM=1 with a reachable Linux VM (see the header of this file)")
	}
	vm := vmFromEnv(t, key)
	const project = "adomnia-p57"
	vm.exec(t, `rm -rf ~/`+project+` && mkdir -p ~/`+project+`/cmd ~/`+project+`/internal/greet &&
cd ~/`+project+` && printf 'module p57\n\ngo 1.24\n' > go.mod &&
printf 'package main\n\nfunc main() { println("p57") }\n' > cmd/main.go &&
printf 'package greet\n\nconst Target = "vm"\n' > internal/greet/target.go`)
	defer vm.exec(t, "rm -rf ~/"+project)

	m := NewManager(nil, helpers, nil)
	m.KnownHostsFile = filepath.Join(t.TempDir(), "known_hosts")
	first, err := m.Connect(t.Context(), vm.profile)
	if err != nil || first.HostKeyPrompt == nil {
		t.Fatalf("first connect to the VM: %+v %v", first, err)
	}
	if _, err := m.AcceptHostKey(t.Context(), first.PromptToken); err != nil {
		t.Fatal(err)
	}
	id := m.Statuses()[0].ConnectionID
	defer func() { m.Disconnect(id); vm.waitNoHelper(t) }()
	ctx := t.Context()

	platform := m.Statuses()[0].Platform
	if platform.OS != "Linux" || platform.Arch != "amd64" {
		t.Fatalf("the VM reports %+v, this test wants a 64-bit x86 Linux", platform)
	}
	// The helper serving this connection is the bundled amd64 one: ELF e_machine 62, manifest digest.
	bundle, err := helpers.For("amd64")
	if err != nil {
		t.Fatal(err)
	}
	installed := vm.exec(t, `set -e; f=$HOME/`+bundle.InstallDir()+`/adomnia-remote
od -An -tu1 -j18 -N1 "$f" | tr -d ' '; sha256sum "$f" | cut -d' ' -f1; "$f" --version
pgrep -f "$f" > /dev/null && echo serving`)
	fields := strings.Fields(installed)
	if len(fields) < 5 || fields[0] != "62" {
		t.Fatalf("installed helper is not an x86-64 ELF, or is not the one serving this connection: %q", installed)
	}
	if fields[1] != bundle.SHA256 {
		t.Fatalf("installed digest %s, bundled %s", fields[1], bundle.SHA256)
	}
	if !strings.HasPrefix(strings.Join(fields[2:4], " "), "adomnia-remote ") || fields[len(fields)-1] != "serving" {
		t.Fatalf("--version on the VM = %q", installed)
	}

	s := openShells(t, m, platform.Home+"/"+project)
	if _, err := m.Invoke(ctx, "ListDirectory", []any{s.session, "", false}); err != nil {
		t.Fatal(err)
	}
	found, err := m.Invoke(ctx, "QuickOpen", []any{s.session, "target", 10})
	if err != nil {
		t.Fatal(err)
	}
	if results, _ := found.([]any); len(results) == 0 {
		t.Fatalf("quick open on the VM = %v", found)
	}
	opened, err := m.Invoke(ctx, "OpenDocument", []any{s.session, "internal/greet/target.go"})
	if err != nil {
		t.Fatal(err)
	}
	o := opened.(map[string]any)
	edited := strings.Replace(o["content"].(string), `"vm"`, `"vm-saved"`, 1)
	if _, err := m.Invoke(ctx, "SaveDocument", []any{s.session, o["document"].(map[string]any)["id"], edited, o["diskToken"], false}); err != nil {
		t.Fatal(err)
	}
	if got := vm.exec(t, "cat ~/"+project+"/internal/greet/target.go"); !strings.Contains(got, "vm-saved") {
		t.Fatalf("VM content = %q", got)
	}

	// A terminal on the VM: the PTY, the login shell and the event stream, outside Docker.
	s.invoke("SetToolAuthorization", s.session, true)
	shell := s.open("")
	s.run(shell, "uname -m", "x86_64")
	s.invoke("CloseTerminal", shell)
	t.Logf("VM ok: %s", vm.exec(t, "uname -sr; . /etc/os-release 2>/dev/null && echo $PRETTY_NAME"))
}
