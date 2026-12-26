package client

// SSH-03 (P5.2): ssh config alias, encrypted key, password, agent and bastion, with the questions of ssh
// answered through the askpass channel.

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

const signInSecret = "correct horse 42"

// signInDesk is a desktop whose user answers the questions of ssh with a script.
type signInDesk struct {
	*Manager
	dir    string
	mu     sync.Mutex
	asked  []Prompt
	events strings.Builder
	answer func(Prompt) (string, bool)
}

func newSignInDesk(t *testing.T, helpers Helpers, config string) *signInDesk {
	t.Helper()
	d := &signInDesk{dir: t.TempDir()}
	d.answer = func(p Prompt) (string, bool) {
		if p.Kind == PromptConfirm {
			return "yes", true
		}
		return signInSecret, true
	}
	d.Manager = NewManager(NewStore(filepath.Join(d.dir, "store")), helpers, func(name string, payload any) {
		raw, _ := json.Marshal(payload) // desktop events always encode
		d.mu.Lock()
		d.events.WriteString(name + string(raw) + "\n")
		prompt, ok := payload.(Prompt)
		if ok {
			d.asked = append(d.asked, prompt)
		}
		d.mu.Unlock()
		if ok {
			text, accepted := d.answer(prompt)
			_ = d.AnswerPrompt(prompt.ID, text, accepted) // the channel is buffered
		}
	})
	t.Cleanup(func() {
		for _, s := range d.Statuses() {
			d.Disconnect(s.ConnectionID)
		}
	})
	d.KnownHostsFile = filepath.Join(d.dir, "known_hosts")
	d.ConfigFile = filepath.ToSlash(filepath.Join(d.dir, "config")) // the ssh of ProxyJump gets it through a shell
	config = strings.ReplaceAll(config, "$DIR", filepath.ToSlash(d.dir))
	if err := os.WriteFile(d.ConfigFile, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	return d
}

func (d *signInDesk) takeAsked() []Prompt {
	d.mu.Lock()
	defer d.mu.Unlock()
	asked := d.asked
	d.asked = nil
	return asked
}

// signInTo connects for the first time, accepting the key of the server.
func (d *signInDesk) signInTo(t *testing.T, p Profile) (first, second []Prompt) {
	t.Helper()
	result, err := d.Connect(t.Context(), p)
	if err != nil || result.HostKeyPrompt == nil {
		t.Fatalf("first contact: %+v %v", result, err)
	}
	first = d.takeAsked()
	if result, err = d.AcceptHostKey(t.Context(), result.PromptToken); err != nil || result.Status.State != StateReady {
		t.Fatalf("sign-in: %+v %v\n%s", result, err, d.Logs(result.Status.ConnectionID))
	}
	return first, d.takeAsked()
}

// noSecret checks everything the desktop wrote, logged or emitted.
func (d *signInDesk) noSecret(t *testing.T) {
	t.Helper()
	var all strings.Builder
	for _, s := range d.Statuses() {
		all.WriteString(d.LogReport(s.ConnectionID))
		d.Disconnect(s.ConnectionID)
	}
	d.mu.Lock()
	all.WriteString(d.events.String())
	d.mu.Unlock()
	err := filepath.WalkDir(d.dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		all.Write(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(all.String(), signInSecret) {
		t.Fatal("the secret is in a log, an event or a file")
	}
}

// encryptedKey authorizes a new key with a passphrase on both targets.
func encryptedKey(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "id_enc")
	if out, err := exec.Command(mustOpenSSH(t).Keygen, "-q", "-t", "ed25519", "-N", signInSecret, "-C", "adomnia-p52", "-f", path).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v %s", err, out)
	}
	public, err := os.ReadFile(path + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	for _, tg := range []target{targetA, targetB} {
		dockerExec(t, tg, "echo "+quote(strings.TrimSpace(string(public)))+" >> ~/.ssh/authorized_keys")
		t.Cleanup(func() { dockerExec(t, tg, "sed -i /adomnia-p52/d ~/.ssh/authorized_keys") })
	}
	return filepath.ToSlash(path)
}

func hostEntry(name, host string, port int, extra string) string {
	return fmt.Sprintf("Host %s\n  HostName %s\n  Port %d\n  User dev\n  IdentitiesOnly yes\n%s\n", name, host, port, extra)
}

func TestFixtureSSH03AliasWithEncryptedKey(t *testing.T) {
	_, helpers := fixture(t)
	key := encryptedKey(t)
	d := newSignInDesk(t, helpers, hostEntry("p52", "127.0.0.1", 2222, "  IdentityFile \""+key+"\""))
	right := d.answer
	d.answer = func(p Prompt) (string, bool) {
		if !p.Retry {
			return "wrong", true
		}
		return right(p)
	}
	first, second := d.signInTo(t, Profile{ID: "alias", Alias: "p52"})
	if len(first) != 0 {
		t.Fatalf("asked %+v before the server key was accepted", first)
	}
	if len(second) != 2 || second[0].Retry || !second[1].Retry || second[0].Kind != PromptSecret || !strings.Contains(second[0].Text, "passphrase") || second[0].Host != "p52" {
		t.Fatalf("asked %+v, want the passphrase, then once more after the wrong one", second)
	}
	id := d.Statuses()[0].ConnectionID

	d.answer = func(Prompt) (string, bool) { return "", false }
	baseline := localSSHCount(t)
	if _, err := d.Reconnect(t.Context(), id); errorCode(err) != CodeCancelled {
		t.Fatalf("refused question: %v", err)
	}
	if got := localSSHCount(t); got > baseline {
		t.Fatalf("ssh left running after a refused question (%d > %d)", got, baseline)
	}
	d.takeAsked()
	d.answer = func(Prompt) (string, bool) { return "always wrong", true }
	if _, err := d.Reconnect(t.Context(), id); errorCode(err) != CodeAuth {
		t.Fatalf("wrong passphrase: %v", err)
	}
	if asked := d.takeAsked(); len(asked) != 3 {
		t.Fatalf("asked %d times, want 3", len(asked))
	}
	d.noSecret(t)
	waitNoHelper(t, targetA)
}

// The inner server is reached only through target b, and one of its sshd accepts only a password.
func TestFixtureSSH03BastionAndPassword(t *testing.T) {
	_, helpers := fixture(t)
	key := encryptedKey(t)
	root := func(script string) {
		if out, err := exec.Command("docker", "exec", targetA.container, "sh", "-c", script).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", script, err, out)
		}
	}
	root("echo 'dev:" + signInSecret + "' | chpasswd; /usr/sbin/sshd -p 2200 -o PasswordAuthentication=yes -o PubkeyAuthentication=no")
	t.Cleanup(func() { root("pkill -f '[s]shd -p 2200'; usermod -p '*' dev") })
	identity := "  IdentityFile \"" + key + "\"\n"
	config := hostEntry("p52-bastion", "127.0.0.1", 2223, identity+"  UserKnownHostsFile \"$DIR/bastion_hosts\"\n  StrictHostKeyChecking ask") +
		hostEntry("p52-inner", "target-a", 22, identity+"  ProxyJump p52-bastion") +
		hostEntry("p52-password", "target-a", 2200, "  ProxyJump p52-bastion")
	d := newSignInDesk(t, helpers, config)

	first, second := d.signInTo(t, Profile{ID: "inner", Alias: "p52-inner"})
	if len(first) != 2 || first[0].Kind != PromptConfirm || !strings.Contains(first[0].Text, "SHA256:") || !strings.Contains(first[1].Text, "passphrase") {
		t.Fatalf("first contact asked %+v, want the key of the bastion and the passphrase", first)
	}
	if len(second) != 1 {
		t.Fatalf("one passphrase for bastion and server was asked %d times: %+v", len(second), second)
	}
	if hello := dockerExec(t, targetA, "pgrep -c -f '[a]domnia-remote'"); hello == "0" {
		t.Fatal("the helper does not run on the inner server")
	}

	// ssh already knows this host key from the other port, so nothing is asked about it.
	if result, err := d.Connect(t.Context(), Profile{ID: "password", Alias: "p52-password"}); err != nil || result.Status.State != StateReady {
		t.Fatalf("password: %+v %v", result, err)
	}
	second = d.takeAsked()
	if len(second) != 2 || !strings.Contains(second[1].Text, "password") {
		t.Fatalf("asked %+v, want the passphrase of the bastion and the password", second)
	}

	// The key of the bastion changes: blocked, and the message names the bastion.
	id := ""
	for _, s := range d.Statuses() {
		if s.ProfileID == "inner" {
			id = s.ConnectionID
		}
	}
	other := dockerExec(t, targetA, "cut -d' ' -f1,2 /etc/ssh/ssh_host_ed25519_key.pub")
	if err := os.WriteFile(filepath.Join(d.dir, "bastion_hosts"), []byte("[127.0.0.1]:2223 "+other+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Reconnect(t.Context(), id); errorCode(err) != CodeHostKeyChanged || !strings.Contains(err.Error(), "2223") {
		t.Fatalf("changed bastion key: %v", err)
	}
	d.noSecret(t)
	waitNoHelper(t, targetA)
}

func TestFixtureSSH03AgentAsksNothing(t *testing.T) {
	key, helpers := fixture(t)
	bin := filepath.Dir(mustOpenSSH(t).SSH)
	agent := func(name string, args ...string) string {
		out, err := exec.Command(filepath.Join(bin, name), args...).CombinedOutput()
		if err != nil {
			t.Skipf("NOT RUN: %s: %v %s (the ssh-agent of Windows is a service: start it, or put the ssh of Git first on PATH)", name, err, out)
		}
		return string(out)
	}
	if os.Getenv("SSH_AUTH_SOCK") == "" {
		variables := regexp.MustCompile(`(SSH_AUTH_SOCK|SSH_AGENT_PID)=([^;]+);`).FindAllStringSubmatch(agent("ssh-agent", "-s"), -1)
		if len(variables) != 2 {
			t.Skip("NOT RUN: ssh-agent printed no socket")
		}
		for _, v := range variables {
			t.Setenv(v[1], v[2])
		}
		t.Cleanup(func() { agent("ssh-agent", "-k") })
	}
	agent("ssh-add", key)
	t.Cleanup(func() { agent("ssh-add", "-d", key) })
	d := newSignInDesk(t, helpers, "Host p52-agent\n  HostName 127.0.0.1\n  Port 2222\n  User dev\n  IdentityFile none\n  ForwardAgent yes\n")
	if first, second := d.signInTo(t, Profile{ID: "agent", Alias: "p52-agent"}); len(first)+len(second) != 0 {
		t.Fatalf("asked %+v %+v", first, second)
	}
	if got := dockerExec(t, targetA, "tr '\\0' '\\n' < /proc/$(pgrep -n -f '[a]domnia-remote')/environ | grep -c SSH_AUTH_SOCK || true"); got != "0" {
		t.Fatal("the agent was forwarded although the desktop turns it off")
	}
	d.noSecret(t)
	waitNoHelper(t, targetA)
}

func errorCode(err error) string {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Code
	}
	return ""
}
