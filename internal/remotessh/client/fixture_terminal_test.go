package client

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// shells records terminal events the way the desktop terminal bus does.
type shells struct {
	t       *testing.T
	m       *Manager
	session string
	mu      sync.Mutex
	output  map[string]*strings.Builder
	exits   map[string]map[string]any
}

func openShells(t *testing.T, m *Manager, root string) *shells {
	t.Helper()
	s := &shells{t: t, m: m, output: map[string]*strings.Builder{}, exits: map[string]map[string]any{}}
	m.emit = func(name string, payload any) {
		event, ok := payload.(map[string]any)
		if !ok || name != "code-studio:event" {
			return
		}
		id, _ := event["resourceId"].(string)
		data, _ := event["payload"].(map[string]any)
		s.mu.Lock()
		defer s.mu.Unlock()
		switch event["type"] {
		case "terminal.output":
			if s.output[id] == nil {
				s.output[id] = &strings.Builder{}
			}
			s.output[id].WriteString(data["data"].(string))
		case "terminal.exited":
			s.exits[id] = data
		}
	}
	s.openFolder(root)
	return s
}

// openFolder opens another session with the same listener: replacing m.emit would race with a closing connection.
func (s *shells) openFolder(root string) {
	s.t.Helper()
	session, err := s.m.OpenFolder(s.t.Context(), s.m.Statuses()[0].ConnectionID, root)
	if err != nil {
		s.t.Fatal(err)
	}
	s.session = session["id"].(string)
}

func (s *shells) invoke(method string, args ...any) any {
	s.t.Helper()
	result, err := s.m.Invoke(s.t.Context(), method, args)
	if err != nil {
		s.t.Fatalf("%s: %v", method, err)
	}
	return result
}

func (s *shells) open(dir string) string {
	s.t.Helper()
	opened := s.invoke("OpenTerminal", map[string]any{"sessionId": s.session, "name": "", "workingDirectory": dir, "columns": 100, "rows": 30}).(map[string]any)
	id := opened["id"].(string)
	if !strings.HasPrefix(id, s.session+"~term-") || opened["sessionId"] != s.session {
		s.t.Fatalf("opened = %v", opened)
	}
	return id
}

func (s *shells) text(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.output[id] == nil {
		return ""
	}
	return s.output[id].String()
}

func (s *shells) exit(id string) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exits[id]
}

func (s *shells) until(what string, ok func() bool) {
	s.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			s.mu.Lock()
			defer s.mu.Unlock()
			for id, out := range s.output {
				text := out.String()
				s.t.Logf("%s: %q", id, text[max(0, len(text)-600):])
			}
			s.t.Fatalf("timeout: %s", what)
		}
	}
}

// run types a line and waits for want. The text typed must not contain want: the shell echoes it.
func (s *shells) run(id, line, want string) {
	s.t.Helper()
	from := len(s.text(id))
	s.invoke("WriteTerminal", id, line+"\r")
	s.until(line, func() bool { return strings.Contains(s.text(id)[from:], want) })
}

func processes(t *testing.T, tg target, pattern string) string {
	t.Helper()
	out, _ := exec.Command("docker", "exec", tg.container, "sh", "-c", "pgrep -f '"+pattern+"' | wc -l").CombinedOutput()
	return strings.TrimSpace(string(out))
}

func (s *shells) alive(tg target, want string, patterns ...string) {
	s.t.Helper()
	for _, pattern := range patterns {
		s.until(fmt.Sprintf("%s processes of %q, have %s", want, pattern, processes(s.t, tg, pattern)), func() bool { return processes(s.t, tg, pattern) == want })
	}
}

// PTY-01: independent terminals on the server; only the interrupted process and its children die.
func TestFixtureTerminalsPTY01(t *testing.T) {
	key, helpers := fixture(t)
	m := trusted(t, key, helpers, targetA)
	m.Store = NewStore(filepath.Join(t.TempDir(), "store"))
	id := m.Statuses()[0].ConnectionID
	defer m.Disconnect(id)
	defer dockerExec(t, targetA, "rm -f ~/project/pty.txt ~/project/latin")
	s := openShells(t, m, "/home/dev/project")

	open := map[string]any{"sessionId": s.session, "name": "", "columns": 80, "rows": 24}
	if _, err := m.Invoke(t.Context(), "OpenTerminal", []any{open}); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("terminal opened in an untrusted project: %v", err)
	}
	s.invoke("SetToolAuthorization", s.session, true)
	if profiles := s.invoke("ListTerminalProfiles", s.session).([]any); profiles[0].(map[string]any)["shell"] != "/bin/bash" {
		t.Fatalf("profiles = %v", profiles)
	}
	open["workingDirectory"] = "../.."
	if _, err := m.Invoke(t.Context(), "OpenTerminal", []any{open}); err == nil {
		t.Fatal("terminal opened outside the root")
	}

	one, two := s.open(""), s.open("internal/greet")
	s.run(one, `echo "<$PWD|$TERM|$COLORTERM>"`, "</home/dev/project|xterm-256color|truecolor>")
	s.run(two, `echo "<$PWD>"`, "</home/dev/project/internal/greet>")
	s.run(one, `shopt -q login_shell && echo login""-shell`, "login-shell")
	s.run(one, `printf '\033[3%dm%s\033[0m\n' 1 red`, "\x1b[31mred\x1b[0m")
	s.run(one, `x='perché 漢字 🚀'; echo "<${#x}|$x>"`, "<11|perché 漢字 🚀>") // characters, not bytes
	s.run(one, `stty size | sed 's/^/size /'`, "size 30 100")
	s.invoke("ResizeTerminal", one, 132, 43)
	s.run(one, `stty size | sed 's/^/size /'`, "size 43 132")
	s.run(one, `printf 'a\377b\n' | tee latin; echo after""-bytes`, "after-bytes") // not UTF-8: replaced, never dropped
	if !strings.Contains(s.text(one), "a\uFFFDb") {
		t.Fatalf("invalid bytes lost: %q", s.text(one))
	}
	if renamed := s.invoke("RenameTerminal", one, "build").(map[string]any); renamed["name"] != "build" || renamed["id"] != one {
		t.Fatalf("renamed = %v", renamed)
	}
	if list := s.invoke("ListTerminals", s.session).([]any); len(list) != 2 {
		t.Fatalf("terminals = %v", list)
	}

	// Ctrl+C: the foreground job and its children, nothing else.
	s.run(two, "sleep 7003 & echo started\"\"-two", "started-two")
	s.invoke("WriteTerminal", one, "sh -c 'sleep 7001 | sleep 7002; true'\r")
	s.alive(targetA, "1", "^sleep 7001", "^sleep 7002", "^sleep 7003")
	begin := time.Now()
	s.invoke("WriteTerminal", one, "\x03")
	s.alive(targetA, "0", "^sleep 7001", "^sleep 7002")
	t.Logf("Ctrl+C to process gone (docker polling included): %v", time.Since(begin).Round(time.Millisecond))
	s.run(one, `echo "status <$?>"`, "status <130>")
	s.alive(targetA, "1", "^sleep 7003")
	if helperProcesses(t, targetA) == "" || s.exit(one) != nil || s.exit(two) != nil {
		t.Fatal("Ctrl+C reached the helper or a shell")
	}

	// Full-screen programs.
	s.invoke("WriteTerminal", one, "vi pty.txt\r")
	s.until("vim screen", func() bool { return strings.Contains(s.text(one), "\x1b[?1049h") })
	s.invoke("WriteTerminal", one, "iciao è\x1b")
	time.Sleep(300 * time.Millisecond) // lets vim tell Escape from the start of a key sequence
	s.invoke("WriteTerminal", one, ":wq\r")
	s.until("vim closed", func() bool { return strings.Contains(s.text(one), "\x1b[?1049l") })
	if got := dockerExec(t, targetA, "cat ~/project/pty.txt"); got != "ciao è" {
		t.Fatalf("vim wrote %q", got)
	}
	from := len(s.text(one))
	s.invoke("WriteTerminal", one, "htop\r")
	s.until("htop screen", func() bool { return strings.Contains(s.text(one)[from:], "Load average") })
	s.invoke("WriteTerminal", one, "q")
	s.until("htop closed", func() bool { return strings.Contains(s.text(one)[from:], "\x1b[?1049l") })

	// Closing a terminal ends its background job too; the other terminal goes on.
	s.run(one, "sleep 7004 & echo started\"\"-one", "started-one")
	s.alive(targetA, "1", "^sleep 7004")
	s.invoke("CloseTerminal", two)
	s.alive(targetA, "0", "^sleep 7003")
	s.alive(targetA, "1", "^sleep 7004")

	// Exit code, with the last output before the exit.
	s.invoke("WriteTerminal", one, "kill %1; seq 1 20000; echo last\"\"-words; exit 7\r")
	s.until("exit event", func() bool { return s.exit(one) != nil })
	if exited := s.exit(one); exited["exitCode"] != float64(7) || exited["id"] != one {
		t.Fatalf("exit = %v", exited)
	}
	if !strings.Contains(s.text(one), "19999\r\n20000\r\n") || !strings.HasSuffix(s.text(one), "last-words\r\nlogout\r\n") {
		text := s.text(one)
		t.Fatalf("the last output before the exit was lost: %q", text[len(text)-200:])
	}
	s.invoke("CloseTerminal", one)

	// Revoking trust closes what is open and is remembered.
	three := s.open("")
	s.invoke("SetToolAuthorization", s.session, false)
	s.until("closed by revoke", func() bool { return s.exit(three) != nil })
	if m.Store.Trusted(id, "/home/dev/project") {
		t.Fatal("revoked trust still stored")
	}
	m.Disconnect(id)
	waitNoHelper(t, targetA)
}

// A flood stays interruptible, a stuck write blocks nobody else, and a lost connection leaves no process.
func TestFixtureTerminalsFloodAndDisconnect(t *testing.T) {
	key, helpers := fixture(t)
	m := trusted(t, key, helpers, targetB)
	m.Store = NewStore(filepath.Join(t.TempDir(), "store"))
	id := m.Statuses()[0].ConnectionID
	defer m.Disconnect(id)
	s := openShells(t, m, "/home/dev/project")
	s.invoke("SetToolAuthorization", s.session, true)

	flood := s.open("")
	s.invoke("WriteTerminal", flood, "yes 7010\r")
	s.until("flood", func() bool { return len(s.text(flood)) > 4<<20 })
	begin := time.Now()
	s.invoke("ListDirectory", s.session, "", false)
	listing := time.Since(begin)
	begin = time.Now()
	s.invoke("WriteTerminal", flood, "\x03")
	s.run(flood, `echo "status <$?>"`, "status <130>")
	t.Logf("during `yes`: listing %v, Ctrl+C to prompt %v", listing.Round(time.Millisecond), time.Since(begin).Round(time.Millisecond))

	// Nobody reads this terminal's input: the write blocks on the server, everything else goes on.
	stuck := s.open("")
	s.run(stuck, "stty raw -echo; echo ready\"\"-raw; sleep 7011", "ready-raw")
	go func() { _, _ = m.Invoke(t.Context(), "WriteTerminal", []any{stuck, strings.Repeat("x", 1<<20)}) }()
	time.Sleep(300 * time.Millisecond)
	s.run(flood, "sleep 7012 & echo still\"\"-alive", "still-alive")
	s.invoke("WriteTerminal", flood, "yes 7013\r")
	s.alive(targetB, "1", "^sleep 7011", "^sleep 7012", "^yes 7013")

	m.mu.Lock()
	conn := m.conns[id].conn
	m.mu.Unlock()
	conn.kill() // the network goes away in the middle of all that
	s.until("exit events", func() bool { return s.exit(flood) != nil && s.exit(stuck) != nil })
	if !strings.HasSuffix(s.text(flood), "[connection to the server closed]\x1b[0m") {
		t.Fatal("no connection notice")
	}
	waitNoHelper(t, targetB)
	s.alive(targetB, "0", "^sleep 7011", "^sleep 7012", "^yes 7013")

	if _, err := m.Reconnect(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Invoke(t.Context(), "WriteTerminal", []any{flood, "x"}); err == nil || !strings.Contains(err.Error(), "ended with its connection") {
		t.Fatalf("write to a dead terminal: %v", err)
	}
	s.invoke("CloseTerminal", flood)
	s.run(s.open(""), "echo back\"\"-again", "back-again") // still trusted, on a new helper

	// Trust is remembered for this server and folder; closing the project ends its terminals.
	m.Disconnect(id)
	waitNoHelper(t, targetB)
	if _, err := m.Connect(t.Context(), targetB.with(key)); err != nil {
		t.Fatal(err)
	}
	s.openFolder("/home/dev/project")
	s.run(s.open(""), "sleep 7014 & echo re\"\"-opened", "re-opened")
	s.invoke("CloseSession", s.session)
	s.alive(targetB, "0", "^sleep 7014")
	m.Disconnect(id)
	waitNoHelper(t, targetB)
}
