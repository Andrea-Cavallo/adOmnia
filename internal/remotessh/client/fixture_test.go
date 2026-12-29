package client

// Integration tests against test/remote-ssh (wails3 task remote-ssh:fixture-up, then
// wails3 task remote-ssh:build). Run with ADOMNIA_REMOTE_SSH_FIXTURE=1.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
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
	m.KnownHostsFile = filepath.Join(t.TempDir(), "with space", "known_hosts")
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
	defer m.Disconnect(ready.Status.ConnectionID) // a failed check below must not leave the helper to the next test
	lines, _ := os.ReadFile(m.KnownHostsFile)
	// ssh-keygen -F also finds the line when ssh_config hashes host names (HashKnownHosts, the Debian/Ubuntu default).
	found, err := exec.Command("ssh-keygen", "-F", "[127.0.0.1]:2222", "-f", m.KnownHostsFile).Output()
	if n := strings.Count(strings.TrimSpace(string(lines)), "\n") + 1; n != 1 || err != nil || len(found) == 0 {
		t.Fatalf("known_hosts = %q (ssh-keygen -F: %v)", lines, err)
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
	e, ok := errors.AsType[*Error](err)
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
	// Again on the same Manager: the first attempt cached the probed key, so this one skips the probe.
	// The message must still name the key the server presents, which means asking the server again.
	if len(m.hostKeys) != 1 {
		t.Fatalf("the probed key was not cached: %v", m.hostKeys)
	}
	_, err = m.Connect(t.Context(), targetA.with(key))
	again, ok := errors.AsType[*Error](err)
	if !ok || again.Code != CodeHostKeyChanged || again.Detail != e.Detail {
		t.Fatalf("cached retry: err = %v, want the same host_key_changed detail %q", err, e.Detail)
	}
	after, _ = os.ReadFile(m.KnownHostsFile)
	if !bytes.Equal(after, original) {
		t.Fatalf("known_hosts modified by the cached retry: %q", after)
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
	if runtime.GOOS != "windows" {
		out, _ := exec.Command("pgrep", "-x", "ssh").Output() // no match exits 1 with empty output: count 0
		return len(strings.Fields(string(out)))
	}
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
				switch phase {
				case StateInstalling:
					time.AfterFunc(400*time.Millisecond, cancel) // mid-transfer: kills a running ssh
				case StateReady:
					go func() {
						for _, st := range m.Statuses() {
							m.Cancel(st.ConnectionID)
						}
					}()
				default:
					cancel()
				}
			}
			result, err := m.Connect(ctx, targetA.with(key))
			if phase != StateReady {
				if e, ok := errors.AsType[*Error](err); !ok || e.Code != CodeCancelled {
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
	// Reconnect: the new helper assigns new document ids, but open tabs keep theirs and still save.
	if _, err := m.Reconnect(ctx, byPort[2222]); err != nil {
		t.Fatal(err)
	}
	saved, err = m.Invoke(ctx, "SaveDocument", []any{sessions[2222], docID, edited + "# after\r\n", saved.(map[string]any)["diskToken"].(string), false})
	if err != nil {
		t.Fatalf("save after reconnect: %v", err)
	}
	if got := saved.(map[string]any)["document"].(map[string]any)["id"]; got != docID {
		t.Fatalf("document id changed after reconnect: %v", got)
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
	// The desktop asks for active runs before it closes a project: a refusal here blocks Disconnect.
	if active, err := m.Invoke(ctx, "HasActiveRuns", []any{sessions[2222]}); err != nil || active != false {
		t.Fatalf("HasActiveRuns = %v, %v", active, err)
	}
	if _, err := m.Invoke(ctx, "CloseSession", []any{sessions[2222]}); err != nil {
		t.Fatal(err)
	}
	for _, id := range byPort {
		m.Disconnect(id)
	}
	waitNoHelper(t, targetA)
	waitNoHelper(t, targetB)
}

// FS-03: explorer ops run on the server and never write outside the root: traversal, external
// symlinks (live and dangling) and a folder swapped for an external symlink while creates run.
func TestFixtureExplorerOpsStayInsideRootFS03(t *testing.T) {
	key, helpers := fixture(t)
	m := trusted(t, key, helpers, targetA)
	ctx := t.Context()
	id := m.Statuses()[0].ConnectionID
	dockerExec(t, targetA, `rm -rf /tmp/outside /tmp/outside2 ~/project/fs03 && mkdir -p /tmp/outside /tmp/outside2 ~/project/fs03 && echo keep > /tmp/outside/keep.txt`)
	session, err := m.OpenFolder(ctx, id, "/home/dev/project")
	if err != nil {
		t.Fatal(err)
	}
	sid := session["id"].(string)
	call := func(method string, args ...any) error {
		_, err := m.Invoke(ctx, method, append([]any{sid}, args...))
		return err
	}
	ok := func(method string, args ...any) {
		t.Helper()
		if err := call(method, args...); err != nil {
			t.Fatalf("%s %v: %v", method, args, err)
		}
	}
	refused := func(method string, args ...any) {
		t.Helper()
		if err := call(method, args...); err == nil {
			t.Fatalf("%s %v escaped the root", method, args)
		}
	}

	// Everyday ops, verified on the server.
	ok("CreateDirectory", "fs03/pkg/sub")
	ok("CreateFiles", []map[string]any{{"relativePath": "fs03/pkg/a.txt", "content": "hello"}})
	ok("MovePath", "fs03/pkg/a.txt", "fs03/pkg/sub/b.txt")
	ok("DuplicatePath", "fs03/pkg/sub", "fs03/pkg/copy")
	ok("DeletePath", "fs03/pkg/sub")
	if got := dockerExec(t, targetA, "cd ~/project/fs03 && find pkg | sort | tr '\\n' ' '; cat pkg/copy/b.txt"); got != "pkg pkg/copy pkg/copy/b.txt hello" {
		t.Fatalf("server tree = %q", got)
	}
	// Binary files are refused, texts over the editor limit open read-only.
	dockerExec(t, targetA, `cd ~/project/fs03 && printf '\377\376\000' > bin.dat && head -c 17000000 /dev/zero | tr '\0' a > big.txt`)
	if _, err := m.Invoke(ctx, "OpenDocument", []any{sid, "fs03/bin.dat"}); err == nil || !strings.Contains(err.Error(), "not a UTF-8") {
		t.Fatalf("open bin.dat: %v", err)
	}
	large, err := m.Invoke(ctx, "OpenDocument", []any{sid, "fs03/big.txt"})
	if err != nil {
		t.Fatalf("open big.txt: %v", err)
	}
	if document := large.(map[string]any)["document"].(map[string]any); document["readOnly"] != true || document["language"] != "large-text" {
		t.Fatalf("big.txt opened as %v", document)
	}

	// Traversal and absolute paths.
	refused("CreateFiles", []map[string]any{{"relativePath": "../escape.txt", "content": "x"}})
	refused("CreateDirectory", "/tmp/outside/abs")
	refused("MovePath", "fs03/pkg/copy/b.txt", "../../escape.txt")
	refused("DeletePath", "../../../tmp/outside/keep.txt")
	refused("DeletePath", "")

	// External symlinks: live folder and dangling target.
	dockerExec(t, targetA, `cd ~/project/fs03 && ln -s /tmp/outside ext && ln -s /tmp/missing dang`)
	refused("CreateFiles", []map[string]any{{"relativePath": "fs03/ext/f.txt", "content": "x"}})
	refused("MovePath", "fs03/pkg/copy/b.txt", "fs03/ext/b.txt")
	refused("DuplicatePath", "fs03/pkg/copy", "fs03/ext/copy")
	refused("CreateDirectory", "fs03/dang/x")
	refused("CreateFiles", []map[string]any{{"relativePath": "fs03/dang/f.txt", "content": "x"}})
	ok("DeletePath", "fs03/ext") // removes the link, never the target

	// Concurrent rename: "race" is atomically retargeted (rename of a symlink over a symlink, never
	// absent) between a folder inside the root and /tmp/outside2, while creates run through it.
	dockerExec(t, targetA, `cd ~/project/fs03 && mkdir race.real && ln -s race.real race`)
	swap := exec.Command("docker", "exec", "-u", "dev", targetA.container, "sh", "-c",
		`cd ~/project/fs03 && in=race.real && end=$(($(date +%s)+6)); while [ $(date +%s) -lt $end ]; do ln -sfn /tmp/outside2 race.tmp && mv -T race.tmp race; ln -sfn "$in" race.tmp && mv -T race.tmp race; done`)
	if err := swap.Start(); err != nil {
		t.Fatal(err)
	}
	swapped := make(chan struct{})
	go func() { _ = swap.Wait(); close(swapped) }()
	created, refusedCount := 0, 0
	for i := 0; ; i++ {
		select {
		case <-swapped:
		default:
			if call("CreateFiles", []map[string]any{{"relativePath": fmt.Sprintf("fs03/race/f%d.txt", i), "content": "x"}}) == nil {
				created++
			} else {
				refusedCount++
			}
			_ = call("CreateDirectory", fmt.Sprintf("fs03/race/d%d", i))
			continue
		}
		break
	}
	if got := dockerExec(t, targetA, "ls -A /tmp/outside2 /tmp/missing 2>/dev/null | tr '\\n' ' '; cat /tmp/outside/keep.txt"); got != "/tmp/outside2: keep" {
		t.Fatalf("write escaped the root during the race: %q", got)
	}
	if created == 0 || refusedCount == 0 {
		t.Fatalf("race not exercised: %d created, %d refused", created, refusedCount)
	}
	t.Logf("race: %d creates inside the root, %d refused while the folder was an external symlink, 0 outside", created, refusedCount)

	dockerExec(t, targetA, "rm -rf ~/project/fs03 /tmp/outside /tmp/outside2")
	m.Disconnect(id)
	waitNoHelper(t, targetA)
}

// remoteEvents opens root on a trusted connection and returns its session id and event stream.
func remoteEvents(t *testing.T, m *Manager, root string) (string, chan map[string]any) {
	t.Helper()
	events := make(chan map[string]any, 4096)
	m.emit = func(name string, payload any) {
		if event, ok := payload.(map[string]any); ok && name == "code-studio:event" {
			events <- event
		}
	}
	session, err := m.OpenFolder(t.Context(), m.Statuses()[0].ConnectionID, root)
	if err != nil {
		t.Fatal(err)
	}
	return session["id"].(string), events
}

func waitEvent(t *testing.T, events chan map[string]any, match func(map[string]any) bool) map[string]any {
	t.Helper()
	timeout := time.After(15 * time.Second)
	for {
		select {
		case event := <-events:
			if match(event) {
				return event
			}
		case <-timeout:
			t.Fatal("event not received")
		}
	}
}

// FS-02: external edits are reported and never overwritten, a connection cut during a save leaves
// the old or the new file (never a mix) and the desktop can tell which, a full disk changes nothing.
func TestFixtureExternalChangesCutAndFullDiskFS02(t *testing.T) {
	key, helpers := fixture(t)
	m := trusted(t, key, helpers, targetA)
	ctx, id := t.Context(), m.Statuses()[0].ConnectionID
	defer m.Disconnect(id)
	dockerExec(t, targetA, `rm -rf ~/fs02 /dev/shm/fs02 && mkdir -p ~/fs02/sub /dev/shm/fs02 && echo one > ~/fs02/a.txt && echo small > /dev/shm/fs02/a.txt`)
	sid, events := remoteEvents(t, m, "/home/dev/fs02")
	invoke := func(method string, args ...any) (map[string]any, error) {
		result, err := m.Invoke(ctx, method, append([]any{sid}, args...))
		out, _ := result.(map[string]any)
		return out, err
	}
	open := func() (string, string) {
		t.Helper()
		doc, err := invoke("OpenDocument", "a.txt")
		if err != nil {
			t.Fatal(err)
		}
		return doc["document"].(map[string]any)["id"].(string), doc["diskToken"].(string)
	}
	docID, token := open()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if status, err := invoke("WatcherStatus"); err == nil && status["directories"].(float64) >= 2 {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("watcher not ready: %v %v", status, err)
		}
	}

	// External edit: debounced event, then the check returns the server text.
	dockerExec(t, targetA, `cd ~/fs02 && echo two > a.txt && echo three >> a.txt`)
	waitEvent(t, events, func(e map[string]any) bool {
		return e["type"] == "files.changed" && e["sessionId"] == sid && strings.Contains(fmt.Sprint(e["payload"]), "relativePath:a.txt")
	})
	if state, err := invoke("CheckDocument", docID, token); err != nil || state["changed"] != true || state["content"] != "two\nthree\n" {
		t.Fatalf("check = %v, %v", state, err)
	}
	if _, err := invoke("SaveDocument", docID, "mine", token, false); err == nil {
		t.Fatal("stale save accepted")
	}
	// A burst beyond the batch limit arrives as an overflow: the desktop re-checks everything.
	dockerExec(t, targetA, `cd ~/fs02/sub && seq 1 3000 | xargs touch`)
	waitEvent(t, events, func(e map[string]any) bool {
		payload, _ := e["payload"].(map[string]any)
		return e["type"] == "files.changed" && payload["overflow"] == true
	})

	// Connection cut at growing delays into a 4 MiB save, spread over twice the time of a whole one.
	landed, lost := 0, 0
	_, token = open()
	previous := strings.Repeat("measure\n", 512<<10)
	begin := time.Now()
	uncut, err := invoke("SaveDocument", docID, previous, token, false)
	if err != nil {
		t.Fatal(err)
	}
	step := time.Since(begin) * 2 / 11
	token = uncut["diskToken"].(string)
	for i := range 12 {
		content := strings.Repeat(fmt.Sprintf("%07d\n", i), 512<<10)
		m.mu.Lock()
		conn := m.conns[id].conn
		m.mu.Unlock()
		time.AfterFunc(time.Duration(i)*step, conn.kill)
		_, saveErr := invoke("SaveDocument", docID, content, token, false)
		<-conn.Done()
		for deadline := time.Now().Add(5 * time.Second); m.status(id).State != StateFailed && time.Now().Before(deadline); {
			time.Sleep(10 * time.Millisecond)
		}
		waitNoHelper(t, targetA)
		if _, err := m.Reconnect(ctx, id); err != nil {
			t.Fatal(err)
		}
		state, err := invoke("CheckDocument", docID, token)
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case state["changed"] == true && state["content"] == content:
			landed++
			previous = content
		case state["changed"] == false && saveErr != nil:
			lost++
		default:
			t.Fatalf("cut %d: save err %v, changed %v, %d bytes on the server", i, saveErr, state["changed"], len(fmt.Sprint(state["content"])))
		}
		token = state["diskToken"].(string)
	}
	if got := dockerExec(t, targetA, "wc -c < ~/fs02/a.txt"); got != fmt.Sprint(len(previous)) {
		t.Fatalf("server has %s bytes, want %d", got, len(previous))
	}
	if landed == 0 || lost == 0 {
		t.Fatalf("cut not exercised on both sides: %d landed, %d lost", landed, lost)
	}
	t.Logf("cut during save: %d landed, %d not delivered, 0 partial", landed, lost)

	// Full disk (/dev/shm is a 64 MiB tmpfs).
	sid, _ = remoteEvents(t, m, "/dev/shm/fs02")
	docID, token = open()
	dockerExec(t, targetA, `dd if=/dev/zero of=/dev/shm/fill bs=64k 2>/dev/null; true`)
	defer dockerExec(t, targetA, `rm -rf /dev/shm/fill /dev/shm/fs02 ~/fs02`)
	if _, err := invoke("SaveDocument", docID, strings.Repeat("x", 1<<20), token, false); err == nil || !strings.Contains(err.Error(), "disk is full") {
		t.Fatalf("full disk: %v", err)
	}
	if got := dockerExec(t, targetA, "cat /dev/shm/fs02/a.txt; ls -A /dev/shm/fs02"); got != "small\na.txt" {
		t.Fatalf("full disk changed the folder: %q", got)
	}
	dockerExec(t, targetA, "rm /dev/shm/fill")
	if _, err := invoke("SaveDocument", docID, "after\n", token, false); err != nil {
		t.Fatalf("save after freeing space: %v", err)
	}
	m.Disconnect(id)
	waitNoHelper(t, targetA)
}

// P2.3: Find in Files on 10,000 files, measured from the desktop side of the connection.
func TestFixtureSearch10kFiles(t *testing.T) {
	key, helpers := fixture(t)
	m := trusted(t, key, helpers, targetA)
	id := m.Statuses()[0].ConnectionID
	defer m.Disconnect(id)
	dockerExec(t, targetA, `rm -rf ~/big10k && mkdir -p ~/big10k/ignored && cd ~/big10k && echo '/ignored/' > .gitignore && echo rare-needle > ignored/x.txt &&
awk 'BEGIN { for (i = 0; i < 10000; i++) { d = sprintf("d%02d", i % 100); if (i < 100) system("mkdir -p " d); f = sprintf("%s/f%05d.txt", d, i); for (l = 0; l < 60; l++) print "line " l " of some ordinary project text in file " i > f; if (i % 100 == 0) print "rare-needle" > f; close(f) } }'`)
	defer dockerExec(t, targetA, "rm -rf ~/big10k")
	sid, events := remoteEvents(t, m, "/home/dev/big10k")
	start := func(pattern string) string {
		t.Helper()
		job, err := m.Invoke(t.Context(), "StartProjectSearch", []any{map[string]any{"sessionId": sid, "pattern": pattern, "regex": true, "include": []any{}, "exclude": []any{}}})
		if err != nil {
			t.Fatal(err)
		}
		return job.(map[string]any)["id"].(string)
	}
	of := func(job string, kinds ...string) func(map[string]any) bool {
		return func(e map[string]any) bool {
			return e["resourceId"] == job && e["sessionId"] == sid && slices.Contains(kinds, e["type"].(string))
		}
	}
	const runs = 20
	var first, total, cancelled, listing []time.Duration
	for range runs {
		begin := time.Now()
		job := start("rare-needle")
		waitEvent(t, events, of(job, "search.matches"))
		first = append(first, time.Since(begin))
		done := waitEvent(t, events, of(job, "search.done"))["payload"].(map[string]any)
		total = append(total, time.Since(begin))
		if done["matches"] != float64(100) || done["truncated"] != false {
			t.Fatalf("done = %v (the ignored folder must not match)", done)
		}

		job = start("(o[a-z ]+)+zzz") // reads every file, finds nothing
		begin = time.Now()
		if _, err := m.Invoke(t.Context(), "ListDirectory", []any{sid, "d00", false}); err != nil {
			t.Fatal(err)
		}
		listing = append(listing, time.Since(begin))
		begin = time.Now()
		if _, err := m.Invoke(t.Context(), "CancelProjectSearch", []any{sid, job}); err != nil {
			t.Fatal(err)
		}
		cancelled = append(cancelled, time.Since(begin))
		quiet := time.After(100 * time.Millisecond)
	drain:
		for {
			select {
			case event := <-events:
				if of(job, "search.done", "search.error")(event) {
					t.Fatalf("cancelled search finished: %v", event)
				}
			case <-quiet:
				break drain
			}
		}
	}
	// The result cap holds.
	job := start("ordinary")
	if done := waitEvent(t, events, of(job, "search.done"))["payload"].(map[string]any); done["matches"] != float64(2000) || done["truncated"] != true {
		t.Fatalf("capped search = %v", done)
	}
	for name, samples := range map[string][]time.Duration{"first result": first, "complete": total, "cancel": cancelled, "listing during a search": listing} {
		slices.Sort(samples)
		t.Logf("%-24s median %v  p95 %v", name, samples[runs/2].Round(100*time.Microsecond), samples[runs*95/100-1].Round(100*time.Microsecond))
	}
	m.Disconnect(id)
	waitNoHelper(t, targetA)
}

// TestFixturePrivacyNoSourceCacheP54 proves the P5.4 claim about this computer: a remote session that
// lists, opens, searches and saves files leaves no byte of the server's source in what the desktop stores.
// Quick Open is part of it: its file index is built in the helper, not cached here.
func TestFixturePrivacyNoSourceCacheP54(t *testing.T) {
	key, helpers := fixture(t)
	m := trusted(t, key, helpers, targetA)
	store := t.TempDir()
	m.Store = NewStore(store)
	id := m.Statuses()[0].ConnectionID
	defer m.Disconnect(id)
	ctx := t.Context()
	const marker = "p54-secret-source-marker"
	const edited = "p54-secret-edited-marker"
	dockerExec(t, targetA, `rm -rf ~/p54 && mkdir -p ~/p54 && printf 'package main\n// `+marker+`\n' > ~/p54/p54_only.go`)
	defer dockerExec(t, targetA, "rm -rf ~/p54")
	sid, _ := remoteEvents(t, m, "/home/dev/p54")

	// Trust, run configurations and breakpoints are the things the desktop does keep for a remote folder.
	if _, err := m.Invoke(ctx, "SetToolAuthorization", []any{sid, true}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Invoke(ctx, "SetBreakpoints", []any{sid, "p54_only.go", []any{2}}); err != nil {
		t.Fatal(err)
	}
	opened, err := m.Invoke(ctx, "OpenDocument", []any{sid, "p54_only.go"})
	if err != nil {
		t.Fatal(err)
	}
	o := opened.(map[string]any)
	if !strings.Contains(o["content"].(string), marker) {
		t.Fatalf("content = %q", o["content"])
	}
	// Quick Open answers from the server: the index lives in the helper.
	found, err := m.Invoke(ctx, "QuickOpen", []any{sid, "p54_only", 10})
	if err != nil {
		t.Fatal(err)
	}
	results, _ := found.([]any)
	if len(results) != 1 || results[0].(map[string]any)["relativePath"] != "p54_only.go" {
		t.Fatalf("quick open = %v", found)
	}
	content := strings.Replace(o["content"].(string), marker, edited, 1)
	if _, err := m.Invoke(ctx, "SaveDocument", []any{sid, o["document"].(map[string]any)["id"], content, o["diskToken"], false}); err != nil {
		t.Fatal(err)
	}
	if got := dockerExec(t, targetA, "cat ~/p54/p54_only.go"); !strings.Contains(got, edited) {
		t.Fatalf("server content = %q", got)
	}
	// Local history and recovery are never offered for a remote session, so no method can have written
	// either marker; what the desktop keeps is paths and settings only.
	var kept []string
	if err := filepath.WalkDir(store, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		kept = append(kept, filepath.Base(path))
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, secret := range []string{marker, edited, "package main"} {
			if bytes.Contains(data, []byte(secret)) {
				t.Errorf("%s contains the source of the server (%q)", path, secret)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	slices.Sort(kept)
	t.Logf("desktop store after the session: %v", kept)
	if !slices.Contains(kept, "trusted.json") || !slices.Contains(kept, "breakpoints.json") {
		t.Fatalf("the session was not persisted at all, the check proves nothing: %v", kept)
	}
}
