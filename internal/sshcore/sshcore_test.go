package sshcore

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/sshcore/sshtest"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// useConfig points ssh -G at a private config and known_hosts: the tests never read ~/.ssh.
func useConfig(t *testing.T, extra string, known ...string) string {
	t.Helper()
	dir := t.TempDir()
	hosts := filepath.Join(dir, "known_hosts")
	if err := os.WriteFile(hosts, []byte(strings.Join(known, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	text := extra + fmt.Sprintf("\nHost *\n  UserKnownHostsFile \"%s\"\n  GlobalKnownHostsFile none\n  IdentityAgent none\n  IdentityFile \"%s\"\n", filepath.ToSlash(hosts), filepath.ToSlash(filepath.Join(dir, "absent")))
	configFile = filepath.Join(dir, "config")
	t.Cleanup(func() { configFile = "" })
	if err := os.WriteFile(configFile, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return hosts
}

func line(s *sshtest.Server, key ssh.Signer) string {
	return knownhosts.Line([]string{s.Addr}, key.PublicKey())
}

func target(s *sshtest.Server) Target {
	return Target{Host: "127.0.0.1", Port: s.Port(), User: "dev", Password: "secret"}
}

func TestSilentServerFailsWithinTheTimeout(t *testing.T) {
	useConfig(t, "")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	to := Target{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, User: "dev", Password: "x"}
	started := time.Now()
	if _, err := Dial(t.Context(), to, 500*time.Millisecond, nil); err == nil || !strings.Contains(err.Error(), "did not answer") {
		t.Fatalf("silent server: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	if _, err := Dial(ctx, to, time.Minute, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancelled: %v", err)
	}
	if took := time.Since(started); took > 10*time.Second {
		t.Fatalf("took %s", took)
	}
}

func TestHostKeys(t *testing.T) {
	s := sshtest.Start(t, nil) // offers ECDSA and ed25519
	other := sshtest.Start(t, nil)
	cases := []struct {
		name, known, pinned, want string
	}{
		{"only ed25519 known", line(s, s.Ed25519), "", ""},
		{"only ECDSA known", line(s, s.ECDSA), "", ""},
		{"unknown", "", "", "unknown host key SHA256:"},
		{"changed", line(s, other.Ed25519), "", "has changed"},
		{"revoked", "@revoked " + line(s, s.Ed25519) + "\n" + line(s, s.Ed25519), "", "revoked"},
		{"wrong pin", line(s, s.Ed25519), "SHA256:nope", "does not match"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			useConfig(t, "", c.known)
			to := target(s)
			to.HostKey = c.pinned
			client, err := Dial(t.Context(), to, 5*time.Second, nil)
			if c.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				_ = client.Close()
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

// A confirmed key is saved, so the second connection asks nothing; a refusal saves nothing.
func TestUnknownKeyIsConfirmedOnce(t *testing.T) {
	s := sshtest.Start(t, nil)
	hosts := useConfig(t, "")
	refuse := func(context.Context, Question) (string, bool) { return "", false }
	if _, err := Dial(t.Context(), target(s), 5*time.Second, refuse); !errors.Is(err, ErrRefused) {
		t.Fatalf("refused: %v", err)
	}
	if data, _ := os.ReadFile(hosts); strings.TrimSpace(string(data)) != "" {
		t.Fatalf("a refused key was saved: %s", data)
	}
	asked := 0
	accept := func(_ context.Context, q Question) (string, bool) {
		if asked++; !q.Confirm || !strings.Contains(q.Text, "SHA256:") {
			t.Errorf("question = %+v", q)
		}
		return "yes", true
	}
	for range 2 {
		client, err := Dial(t.Context(), target(s), 5*time.Second, accept)
		if err != nil {
			t.Fatal(err)
		}
		_ = client.Close()
	}
	if asked != 1 {
		t.Fatalf("asked %d times", asked)
	}
}

// Each bastion checks its own key and asks its own questions; the time to answer does not count as a slow server.
func TestBastionWithOneTimeCode(t *testing.T) {
	bastion := sshtest.Start(t, func(s *sshtest.Server) { s.Password, s.Code = "gate", "123456" })
	inner := sshtest.Start(t, nil)
	useConfig(t, fmt.Sprintf("Host gate\n  HostName 127.0.0.1\n  Port %d\n  User dev\nHost app\n  HostName 127.0.0.1\n  Port %d\n  User dev\n  ProxyJump gate\n", bastion.Port(), inner.Port()),
		line(bastion, bastion.Ed25519), line(inner, inner.Ed25519))
	var asked []string
	ask := func(_ context.Context, q Question) (string, bool) {
		asked = append(asked, q.Text)
		time.Sleep(700 * time.Millisecond)
		switch {
		case strings.Contains(q.Text, "code"):
			return "123456", true
		case strings.HasSuffix(q.Host, fmt.Sprint(bastion.Port())):
			return "gate", true
		}
		return "secret", true
	}
	client, err := Dial(t.Context(), Target{Host: "app"}, 600*time.Millisecond, ask)
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 3 || bastion.Count() != 1 || inner.Count() != 1 {
		t.Fatalf("asked %q, logins %d and %d", asked, bastion.Count(), inner.Count())
	}
	bastion.DropAll()
	select {
	case <-client.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("a lost bastion must end the connection")
	}
}

func TestEncryptedKeyAsksItsPassphrase(t *testing.T) {
	_, private, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(private)
	block, err := ssh.MarshalPrivateKeyWithPassphrase(private, "", []byte("open"))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "id")
	if err := os.WriteFile(file, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	s := sshtest.Start(t, func(s *sshtest.Server) { s.Key = signer.PublicKey() })
	useConfig(t, "", line(s, s.Ed25519))
	to := Target{Host: "127.0.0.1", Port: s.Port(), User: "dev", IdentityFile: file}
	if _, err := Dial(t.Context(), to, 5*time.Second, nil); err == nil || !strings.Contains(err.Error(), "encrypted") {
		t.Fatalf("without a passphrase: %v", err)
	}
	answers := []string{"wrong", "open"}
	client, err := Dial(t.Context(), to, 5*time.Second, func(_ context.Context, q Question) (string, bool) {
		answer := answers[0]
		answers = answers[1:]
		if q.Retry != (answer == "open") {
			t.Errorf("question = %+v", q)
		}
		return answer, true
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = client.Close()
}

func TestWrongPasswordAndJumpTargets(t *testing.T) {
	s := sshtest.Start(t, nil)
	useConfig(t, "Host loop\n  ProxyJump loop\n", line(s, s.Ed25519))
	to := target(s)
	to.Password = "no"
	if _, err := Dial(t.Context(), to, 5*time.Second, nil); err == nil || !strings.Contains(err.Error(), "authentication failed") {
		t.Fatalf("wrong password: %v", err)
	}
	if _, err := Dial(t.Context(), Target{Host: "loop", User: "dev"}, time.Second, nil); err == nil || !strings.Contains(err.Error(), "loop") {
		t.Fatalf("loop: %v", err)
	}
	got, err := jumpTarget("first,ops@[::1]:2200")
	if err != nil || got.User != "ops" || got.Host != "::1" || got.Port != 2200 || got.jump != "first" {
		t.Fatalf("jump = %+v, %v", got, err)
	}
}
