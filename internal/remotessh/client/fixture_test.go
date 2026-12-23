package client

// Integration tests against test/remote-ssh (wails3 task remote-ssh:fixture-up, then
// wails3 task remote-ssh:build). Run with ADOMNIA_REMOTE_SSH_FIXTURE=1.

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type target struct {
	container string
	profile   Profile
}

var (
	targetA = target{"remote-ssh-target-a-1", Profile{ID: "fixture-a", Host: "127.0.0.1", User: "dev", Port: 2222}}
	targetB = target{"remote-ssh-target-b-1", Profile{ID: "fixture-b", Host: "127.0.0.1", User: "dev", Port: 2223}}
)

func fixture(t *testing.T) (string, Helpers) {
	t.Helper()
	if os.Getenv("ADOMNIA_REMOTE_SSH_FIXTURE") != "1" {
		t.Skip("set ADOMNIA_REMOTE_SSH_FIXTURE=1 with the docker fixture up")
	}
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(root, "test", "remote-ssh", "keys", "id_ed25519")
	if _, err := os.Stat(key); err != nil {
		t.Fatalf("fixture key missing: run wails3 task remote-ssh:fixture-up (%v)", err)
	}
	return key, Helpers{Dir: filepath.Join(root, "bin", "remote-ssh")}
}

func (tg target) with(key string) Profile {
	p := tg.profile
	p.IdentityFile = key
	return p
}

// dockerExec runs a shell command inside the target container as dev.
func dockerExec(t *testing.T, tg target, script string) string {
	t.Helper()
	out, err := exec.Command("docker", "exec", "-u", "dev", tg.container, "sh", "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("docker exec %q: %v\n%s", script, err, out)
	}
	return strings.TrimSpace(string(out))
}

func helperProcesses(t *testing.T, tg target) string {
	t.Helper()
	out, _ := exec.Command("docker", "exec", tg.container, "sh", "-c", "pgrep -a -f '[a]domnia-remote' || true").CombinedOutput()
	return strings.TrimSpace(string(out))
}

func waitNoHelper(t *testing.T, tg target) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for helperProcesses(t, tg) != "" {
		if time.Now().After(deadline) {
			t.Fatalf("helper still running on %s: %s", tg.container, helperProcesses(t, tg))
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// trusted returns a manager whose private known_hosts already trusts tg (via the SSH-01 flow).
func trusted(t *testing.T, key string, helpers Helpers, targets ...target) *Manager {
	t.Helper()
	m := NewManager(nil, helpers, nil)
	m.KnownHostsFile = filepath.Join(t.TempDir(), "known_hosts")
	for _, tg := range targets {
		first, err := m.Connect(t.Context(), tg.with(key))
		if err != nil || first.HostKeyPrompt == nil {
			t.Fatalf("first connect to %s: %+v %v", tg.container, first, err)
		}
		if _, err := m.AcceptHostKey(t.Context(), first.PromptToken); err != nil {
			t.Fatal(err)
		}
	}
	return m
}

func TestFixtureSSH01UnknownHostPromptsThenConnects(t *testing.T) {
	key, helpers := fixture(t)
	m := NewManager(nil, helpers, nil)
	m.KnownHostsFile = filepath.Join(t.TempDir(), "known_hosts")
	first, err := m.Connect(t.Context(), targetA.with(key))
	if err != nil {
		t.Fatal(err)
	}
	prompt := first.HostKeyPrompt
	if prompt == nil || !strings.HasPrefix(prompt.Fingerprint, "SHA256:") || prompt.Algorithm == "" || prompt.Port != 2222 || prompt.Host != "127.0.0.1" {
		t.Fatalf("prompt = %+v", prompt)
	}
	if _, err := os.Stat(m.KnownHostsFile); !os.IsNotExist(err) {
		t.Fatal("known_hosts written before the user confirmed")
	}
	want := dockerExec(t, targetA, "ssh-keygen -l -E sha256 -f /etc/ssh/ssh_host_ed25519_key.pub | cut -d' ' -f2")
	if prompt.Fingerprint != want {
		t.Fatalf("fingerprint %s, server has %s", prompt.Fingerprint, want)
	}
	ready, err := m.AcceptHostKey(t.Context(), first.PromptToken)
	if err != nil || ready.Status.State != StateReady {
		t.Fatalf("after accept: %+v %v\n%s", ready, err, m.Logs(first.Status.ConnectionID))
	}
	lines, _ := os.ReadFile(m.KnownHostsFile)
	if n := strings.Count(strings.TrimSpace(string(lines)), "\n") + 1; n != 1 || !strings.Contains(string(lines), "[127.0.0.1]:2222") {
		t.Fatalf("known_hosts = %q", lines)
	}
	if _, err := m.AcceptHostKey(t.Context(), first.PromptToken); err == nil {
		t.Fatal("prompt token reusable")
	}
	t.Logf("SSH-01 ok: %s %s, helper %s", prompt.Algorithm, prompt.Fingerprint, ready.Status.Helper)
	m.Disconnect(ready.Status.ConnectionID)
	waitNoHelper(t, targetA)
}

func TestFixtureSSH02ChangedKeyBlocksBeforeHelper(t *testing.T) {
	key, helpers := fixture(t)
	waitNoHelper(t, targetA)
	m := NewManager(nil, helpers, nil)
	m.KnownHostsFile = filepath.Join(t.TempDir(), "known_hosts")
	// Target B's real key recorded under target A's name: exactly what a swapped server looks like.
	other := dockerExec(t, targetB, "cut -d' ' -f1,2 /etc/ssh/ssh_host_ed25519_key.pub")
	original := []byte("[127.0.0.1]:2222 " + other + "\n")
	if err := os.WriteFile(m.KnownHostsFile, original, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := m.Connect(t.Context(), targetA.with(key))
	e, ok := err.(*Error)
	if !ok || e.Code != CodeHostKeyChanged || !strings.Contains(e.Detail, "SHA256:") {
		t.Fatalf("err = %v, want host_key_changed with presented fingerprint", err)
	}
	after, _ := os.ReadFile(m.KnownHostsFile)
	if !bytes.Equal(after, original) {
		t.Fatalf("known_hosts modified: %q", after)
	}
	if procs := helperProcesses(t, targetA); procs != "" {
		t.Fatalf("helper started despite changed key: %s", procs)
	}
	t.Logf("SSH-02 ok: %s", e.Message)
}

func TestFixtureInstallReusedAndKilledTransferLeavesNoBinary(t *testing.T) {
	key, helpers := fixture(t)
	m := trusted(t, key, helpers, targetA)
	statuses := m.Statuses()
	platform := statuses[0].Platform
	bundle, err := helpers.For(platform.Arch)
	if err != nil {
		t.Fatal(err)
	}
	path := HelperPath(platform, bundle)
	before := dockerExec(t, targetA, "stat -c %i:%Y "+quote(path))
	m.Disconnect(statuses[0].ConnectionID)

	again := NewManager(nil, helpers, nil)
	again.KnownHostsFile = m.KnownHostsFile
	var installed bool
	again.StateHook = func(s State) { installed = installed || s == StateInstalling }
	result, err := again.Connect(t.Context(), targetA.with(key))
	if err != nil || result.Status.State != StateReady {
		t.Fatalf("second connect: %+v %v", result, err)
	}
	if after := dockerExec(t, targetA, "stat -c %i:%Y "+quote(path)); after != before {
		t.Fatalf("helper reinstalled on the second connection: %s → %s", before, after)
	}
	again.Disconnect(result.Status.ConnectionID)

	// Killed transfer: a fresh build directory, ssh killed mid-stream.
	killed := bundle
	killed.Version = "killtest" + newID()[:6]
	tr := &Transport{OpenSSH: mustOpenSSH(t), KnownHostsFile: m.KnownHostsFile}
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	if err := tr.Install(ctx, targetA.with(key), killed); err == nil {
		t.Fatal("killed transfer reported success")
	}
	dir := platform.Home + "/" + killed.InstallDir()
	time.Sleep(2 * time.Second) // let the remote shell notice EOF and clean up
	if got := dockerExec(t, targetA, "ls -A "+quote(dir)+" 2>/dev/null; test ! -e "+quote(dir+"/adomnia-remote")+" && echo no-binary"); !strings.HasSuffix(got, "no-binary") {
		t.Fatalf("killed transfer left a usable binary: %s", got)
	}
	if got := dockerExec(t, targetA, "find "+quote(dir)+" -type f -perm -u+x 2>/dev/null | wc -l"); got != "0" {
		t.Fatalf("killed transfer left an executable file (%s)", got)
	}
	dockerExec(t, targetA, "rm -rf "+quote(dir))
}

func mustOpenSSH(t *testing.T) OpenSSH {
	t.Helper()
	o, err := DetectOpenSSH(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func localSSHCount(t *testing.T) int {
	t.Helper()
	out, _ := exec.Command("tasklist", "/FI", "IMAGENAME eq ssh.exe", "/NH").Output()
	return strings.Count(strings.ToLower(string(out)), "ssh.exe")
}

func TestFixtureCancelDuringEachPhaseLeavesNoProcess(t *testing.T) {
	key, helpers := fixture(t)
	base := trusted(t, key, helpers, targetA)
	for _, s := range base.Statuses() {
		base.Disconnect(s.ConnectionID)
	}
	waitNoHelper(t, targetA)
	baseline := localSSHCount(t)
	for _, phase := range []State{StateConnecting, StateAuthenticating, StateInstalling, StateNegotiating, StateReady} {
		t.Run(string(phase), func(t *testing.T) {
			if phase == StateInstalling {
				dockerExec(t, targetA, "rm -rf ~/.adomnia-server") // force a real 60 MB transfer to cancel
			}
			m := NewManager(nil, helpers, nil)
			m.KnownHostsFile = base.KnownHostsFile
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			m.StateHook = func(s State) {
				if s != phase {
					return
				}
				if phase == StateInstalling {
					time.AfterFunc(400*time.Millisecond, cancel) // mid-transfer: kills a running ssh
				} else if phase == StateReady {
					go func() {
						for _, st := range m.Statuses() {
							m.Cancel(st.ConnectionID)
						}
					}()
				} else {
					cancel()
				}
			}
			result, err := m.Connect(ctx, targetA.with(key))
			if phase != StateReady {
				if e, ok := err.(*Error); !ok || e.Code != CodeCancelled {
					t.Fatalf("err = %v (state %s), want cancelled", err, result.Status.State)
				}
			}
			waitNoHelper(t, targetA)
			deadline := time.Now().Add(5 * time.Second)
			for localSSHCount(t) > baseline {
				if time.Now().After(deadline) {
					t.Fatalf("ssh.exe left running after cancel in %s", phase)
				}
				time.Sleep(100 * time.Millisecond)
			}
		})
	}
}

func TestFixtureTwoTargetsSamePathAreDistinctAndSaveFS01(t *testing.T) {
	key, helpers := fixture(t)
	m := trusted(t, key, helpers, targetA, targetB)
	statuses := m.Statuses()
	if len(statuses) != 2 || statuses[0].ConnectionID == statuses[1].ConnectionID {
		t.Fatalf("statuses = %+v", statuses)
	}
	ctx := t.Context()
	byPort := map[int]string{}
	for _, s := range statuses {
		byPort[s.HostKey.Port] = s.ConnectionID
	}
	sessions := map[int]string{}
	for port, id := range byPort {
		listing, err := m.Browse(ctx, id, "", 0, 50)
		if err != nil || listing.Path != "/home/dev" {
			t.Fatalf("browse home: %+v %v", listing, err)
		}
		session, err := m.OpenFolder(ctx, id, "/home/dev/project")
		if err != nil {
			t.Fatal(err)
		}
		sessions[port] = session["id"].(string)
	}
	if sessions[2222] == sessions[2223] {
		t.Fatal("same path on two hosts produced one session")
	}
	for port, want := range map[int]string{2222: `"a"`, 2223: `"b"`} {
		doc, err := m.Invoke(ctx, "OpenDocument", []any{sessions[port], "internal/greet/target.go"})
		if err != nil {
			t.Fatal(err)
		}
		d := doc.(map[string]any)
		if !strings.Contains(d["content"].(string), want) || !strings.HasPrefix(d["document"].(map[string]any)["uri"].(string), URIScheme+byPort[port]+"/home/dev/project/") {
			t.Fatalf("port %d document = %v", port, d["document"])
		}
	}

	// FS-01: edit and save from the desktop, verify directly on the server.
	dockerExec(t, targetA, `cd ~/project && printf '#!/bin/sh\r\necho one\r\n' > run.sh && chmod 755 run.sh`)
	opened, err := m.Invoke(ctx, "OpenDocument", []any{sessions[2222], "run.sh"})
	if err != nil {
		t.Fatal(err)
	}
	o := opened.(map[string]any)
	docID, token := o["document"].(map[string]any)["id"].(string), o["diskToken"].(string)
	edited := strings.Replace(o["content"].(string), "one", "two file:///kept", 1)
	saved, err := m.Invoke(ctx, "SaveDocument", []any{sessions[2222], docID, edited, token, false})
	if err != nil {
		t.Fatal(err)
	}
	if got := dockerExec(t, targetA, "od -c ~/project/run.sh | head -2 | tr -s ' '; stat -c %a ~/project/run.sh"); !strings.Contains(got, `\r \n`) || !strings.HasSuffix(got, "755") {
		t.Fatalf("line endings or exec bit lost: %s", got)
	}
	if got := dockerExec(t, targetA, "cat ~/project/run.sh | tr -d '\\r'"); got != "#!/bin/sh\necho two file:///kept" {
		t.Fatalf("server content = %q", got)
	}
	// External change → stale revision is refused, never silently overwritten.
	dockerExec(t, targetA, "echo external >> ~/project/run.sh")
	_, err = m.Invoke(ctx, "SaveDocument", []any{sessions[2222], docID, "lost", saved.(map[string]any)["diskToken"].(string), false})
	if err == nil || !strings.Contains(err.Error(), "modified externally") {
		t.Fatalf("stale save err = %v", err)
	}
	if got := dockerExec(t, targetA, "tail -1 ~/project/run.sh"); got != "external" {
		t.Fatalf("external change overwritten: %q", got)
	}
	if got := dockerExec(t, targetB, "test -e ~/project/run.sh && echo leaked || echo isolated"); got != "isolated" {
		t.Fatal("save on target A reached target B")
	}
	dockerExec(t, targetA, "rm -f ~/project/run.sh")
	if _, err := m.Invoke(ctx, "StartRun", []any{map[string]any{"sessionId": sessions[2222]}}); err == nil {
		t.Fatal("unlisted method ran")
	}
	for _, id := range byPort {
		m.Disconnect(id)
	}
	waitNoHelper(t, targetA)
	waitNoHelper(t, targetB)
}
