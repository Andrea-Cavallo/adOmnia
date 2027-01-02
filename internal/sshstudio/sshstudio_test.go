package sshstudio

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/terminal"
	"github.com/Andrea-Cavallo/adOmnia/internal/sshcore"
	"github.com/Andrea-Cavallo/adOmnia/internal/sshcore/sshtest"
	"golang.org/x/crypto/ssh"
)

const profile = "p1"

func target(s *sshtest.Server) sshcore.Target {
	return sshcore.Target{Host: "127.0.0.1", Port: s.Port(), User: "dev", Password: "secret", HostKey: ssh.FingerprintSHA256(s.ECDSA.PublicKey())}
}

func connected(t *testing.T) (*Manager, *sshtest.Server) {
	t.Helper()
	server := sshtest.Start(t, nil)
	m, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m.Ask = func(context.Context, sshcore.Question) (string, bool) { return "", false }
	if err := m.Connect(profile, "test", target(server), false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Disconnect(profile) })
	return m, server
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out: %s", what)
}

func slash(path string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path // the SFTP test server names Windows drives this way
	}
	return path
}

// Two terminals, one sign-in; a lost network ends both and is reported.
func TestTerminalsShareTheConnection(t *testing.T) {
	m, server := connected(t)
	terminals := terminal.NewTerminalManager()
	var mu sync.Mutex
	output, exits := map[terminal.TerminalID]string{}, map[terminal.TerminalID]terminal.TerminalSession{}
	terminals.SetEventSink(func(event string, session terminal.TerminalSession, payload any) {
		mu.Lock()
		defer mu.Unlock()
		if out, ok := payload.(terminal.TerminalOutput); ok {
			output[session.ID] += out.Data
		}
		if event == "terminal.exited" {
			exits[session.ID] = session
		}
	})
	m.Attach = func(owner, name string, remote terminal.Remote) (terminal.TerminalSession, error) {
		return terminals.Attach(terminal.SessionID(owner), name, remote)
	}
	first, err := m.OpenTerminal(profile, "one")
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.OpenTerminal(profile, "two")
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(terminals.Write(first.ID, "perché"), terminals.Resize(first.ID, 101, 33)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "output and size", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return output[first.ID] == "perché" && server.Size() == [2]uint32{101, 33}
	})
	if err := terminals.Write(first.ID, "exit\r"); err != nil {
		t.Fatal(err)
	}
	exited := func(id terminal.TerminalID) func() bool {
		return func() bool { mu.Lock(); defer mu.Unlock(); return exits[id].Status != "" }
	}
	eventually(t, "exit", exited(first.ID))
	if code := exits[first.ID].ExitCode; code == nil || *code != 3 {
		t.Fatalf("exit = %+v", exits[first.ID])
	}
	if server.Count() != 1 {
		t.Fatalf("%d sign-ins", server.Count())
	}
	server.DropAll()
	eventually(t, "lost terminal", exited(second.ID))
	eventually(t, "lost connection", func() bool { c := m.State().Connections[0]; return c.State == Closed && c.Error != "" })
}

func wait(t *testing.T, m *Manager, want string) Transfer {
	t.Helper()
	var last Transfer
	eventually(t, "transfer "+want, func() bool {
		all := m.State().Transfers
		last = all[len(all)-1]
		return last.State == Done || last.State == Failed || last.State == Cancelled
	})
	if last.State != want {
		t.Fatalf("transfer = %+v, want %s", last, want)
	}
	return last
}

func leftovers(t *testing.T, dir string) int {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(dir, ".adomnia-*"))
	if err != nil {
		t.Fatal(err)
	}
	return len(found)
}

// A copy cut half way, whose last block was written with holes, continues and ends identical to the original.
func TestTransfersResumeAfterALostConnection(t *testing.T) {
	m, server := connected(t)
	content := make([]byte, 10*blockSize+12345)
	_, _ = rand.Read(content)
	for _, upload := range []bool{true, false} {
		t.Run(fmt.Sprint("upload=", upload), func(t *testing.T) {
			from, to := t.TempDir(), t.TempDir()
			source := filepath.Join(from, "big.bin")
			if err := os.WriteFile(source, content, 0o600); err != nil {
				t.Fatal(err)
			}
			info, _ := os.Stat(source)
			name := source
			if !upload {
				name = slash(source)
			}
			partial := append([]byte{}, content[:3*blockSize+1000]...)
			clear(partial[3*blockSize : 3*blockSize+500]) // the hole
			if err := os.WriteFile(filepath.Join(to, partName(name, info.Size(), info.ModTime())), partial, 0o600); err != nil {
				t.Fatal(err)
			}
			server.DropAll()
			eventually(t, "closed", func() bool { return m.State().Connections[0].State == Closed })
			if err := m.Connect(profile, "test", target(server), false); err != nil {
				t.Fatal(err)
			}
			var err error
			if upload {
				err = m.Upload(profile, []string{source}, slash(to))
			} else {
				err = m.Download(profile, []string{name}, to)
			}
			if err != nil {
				t.Fatal(err)
			}
			wait(t, m, Done)
			if got, err := os.ReadFile(filepath.Join(to, "big.bin")); err != nil || !bytes.Equal(got, content) {
				t.Fatalf("copy differs: %d bytes, %v", len(got), err)
			}
			if leftovers(t, to) != 0 {
				t.Fatal("an unfinished file was left")
			}
		})
	}
}

func TestStopAndDismissRemoveTheUnfinishedFile(t *testing.T) {
	m, _ := connected(t)
	from, to := t.TempDir(), t.TempDir()
	source := filepath.Join(from, "big.bin")
	if err := os.WriteFile(source, make([]byte, 40*blockSize), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.Upload(profile, []string{source}, slash(to)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "first block", func() bool { return m.State().Transfers[0].Copied > 0 })
	m.StopTransfer(m.State().Transfers[0].ID)
	stopped := wait(t, m, Cancelled)
	if _, err := os.Stat(filepath.Join(to, "big.bin")); err == nil || leftovers(t, to) != 1 {
		t.Fatalf("after stop: %v, %d leftovers", err, leftovers(t, to))
	}
	m.DismissTransfer(stopped.ID)
	if leftovers(t, to) != 0 || len(m.State().Transfers) != 0 {
		t.Fatal("dismiss left something behind")
	}
}

func TestFolders(t *testing.T) {
	m, _ := connected(t)
	from, server, back := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(from, "site", "css"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(from, "site", "css", "a b.css"), []byte("body{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.Upload(profile, []string{filepath.Join(from, "site")}, slash(server)); err != nil {
		t.Fatal(err)
	}
	wait(t, m, Done)
	if err := m.Download(profile, []string{slash(server) + "/site"}, back); err != nil {
		t.Fatal(err)
	}
	wait(t, m, Done)
	if got, err := os.ReadFile(filepath.Join(back, "site", "css", "a b.css")); err != nil || string(got) != "body{}" {
		t.Fatalf("%q, %v", got, err)
	}
	listing, err := m.List(profile, slash(server))
	if err != nil || len(listing.Files) != 1 || !listing.Files[0].Dir {
		t.Fatalf("listing = %+v, %v", listing, err)
	}
	if err := m.Remove(profile, []string{"/"}); err == nil {
		t.Fatal("the root must be refused")
	}
	if err := m.Remove(profile, []string{slash(server) + "/site"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(server, "site")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("still there: %v", err)
	}
	for _, name := range []string{"..", "../x", "a/b", `a\b`} {
		if localName(name) == nil {
			t.Errorf("%q accepted as a local name", name)
		}
	}
}

func TestEditorDoesNotOverwriteNewerText(t *testing.T) {
	m, _ := connected(t)
	file := filepath.Join(t.TempDir(), "app.conf")
	if err := os.WriteFile(file, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	open, err := m.ReadText(profile, slash(file))
	if err != nil || open.Text != "one" {
		t.Fatalf("%+v, %v", open, err)
	}
	open.Text = "two"
	if open, err = m.WriteText(profile, open, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("someone else"), 0o600); err != nil {
		t.Fatal(err)
	}
	open.Text = "three"
	if _, err := m.WriteText(profile, open, false); !errors.Is(err, ErrChanged) {
		t.Fatalf("conflict = %v", err)
	}
	if got, _ := os.ReadFile(file); string(got) != "someone else" {
		t.Fatalf("overwritten: %q", got)
	}
	if _, err := m.WriteText(profile, open, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(file); string(got) != "three" || leftovers(t, filepath.Dir(file)) != 0 {
		t.Fatalf("forced: %q", got)
	}
}

func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func TestTunnels(t *testing.T) {
	m, _ := connected(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "hello") }))
	defer site.Close()
	service := strings.TrimPrefix(site.URL, "http://")
	for _, kind := range []string{KindLocal, KindRemote, KindSocks} {
		t.Run(kind, func(t *testing.T) {
			rule := Tunnel{ProfileID: profile, Kind: kind, Listen: freePort(t), Target: service}
			if err := m.SaveTunnel(rule); err != nil {
				t.Fatal(err)
			}
			tunnels := m.State().Tunnels
			saved := tunnels[len(tunnels)-1]
			if saved.Active {
				t.Fatal("a tunnel must not start by itself")
			}
			if err := m.StartTunnel(saved.ID); err != nil {
				t.Fatal(err)
			}
			transport, address := &http.Transport{DisableKeepAlives: true}, "http://"+rule.Listen
			if kind == KindSocks {
				transport.Proxy, address = http.ProxyURL(&url.URL{Scheme: "socks5", Host: rule.Listen}), site.URL
			}
			client := http.Client{Transport: transport, Timeout: 5 * time.Second}
			response, err := client.Get(address)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(response.Body)
			_ = response.Body.Close()
			if string(body) != "hello" {
				t.Fatalf("body = %q", body)
			}
		})
	}
	if err := m.SaveTunnel(Tunnel{ProfileID: profile, Kind: KindSocks, Listen: "0.0.0.0:1080"}); err == nil {
		t.Fatal("a public address needs an explicit choice")
	}
	m.Disconnect(profile)
	eventually(t, "tunnels closed", func() bool {
		for _, tunnel := range m.State().Tunnels {
			if tunnel.Active {
				return false
			}
		}
		return true
	})
	again, err := NewManager(filepath.Dir(m.file))
	if err != nil || len(again.State().Tunnels) != 3 {
		t.Fatalf("saved tunnels = %+v, %v", again.State().Tunnels, err)
	}
}
