package client

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSSHLanguagesShellQuotingKeepsSingleQuotesInsideTheCommand(t *testing.T) {
	for _, test := range []struct {
		value string
		want  string
	}{{"plain", `'plain'`}, {"", `''`}, {"a'b", `'a'\''b'`}} {
		if got := quote(test.value); got != test.want {
			t.Errorf("quote(%q) = %q, want %q", test.value, got, test.want)
		}
	}
	script := "printf '%s' \"a'b\""
	if got := shScript(script); got != "sh -c "+quote(script) {
		t.Fatalf("shScript() = %q", got)
	}
}

func TestSSHLanguagesAcceptHostKeyPreservesExistingLines(t *testing.T) {
	knownHosts := filepath.Join(t.TempDir(), "ssh", "known_hosts")
	if err := os.MkdirAll(filepath.Dir(knownHosts), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(knownHosts, []byte("old ssh-ed25519 AAAA"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := AcceptHostKey(knownHosts, HostKey{line: "new ssh-ed25519 BBBB"}); err != nil {
		t.Fatal(err)
	}
	if err := AcceptHostKey(knownHosts, HostKey{line: "third ssh-ed25519 CCCC"}); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(knownHosts)
	if err != nil {
		t.Fatal(err)
	}
	want := "old ssh-ed25519 AAAA\nnew ssh-ed25519 BBBB\nthird ssh-ed25519 CCCC\n"
	if string(content) != want {
		t.Fatalf("known_hosts = %q, want %q", content, want)
	}
}

func TestSSHLanguagesAcceptHostKeyRefusesMissingInput(t *testing.T) {
	for _, test := range []struct {
		path string
		key  HostKey
	}{{"", HostKey{line: "host key"}}, {filepath.Join(t.TempDir(), "known_hosts"), HostKey{}}} {
		err := AcceptHostKey(test.path, test.key)
		var sshErr *Error
		if !errors.As(err, &sshErr) || sshErr.Code != CodeSSH {
			t.Errorf("AcceptHostKey(%q, %+v) = %v", test.path, test.key, err)
		}
	}
}

func TestSSHLanguagesTransportArgsKeepBastionAndIdentityRestrictions(t *testing.T) {
	transport := &Transport{
		OpenSSH:        OpenSSH{SSH: "ssh"},
		KnownHostsFile: "known_hosts",
		ConfigFile:     "cfg",
		Proxied:        true,
	}
	args := strings.Join(transport.commonArgs(Profile{Host: "host", User: "user", IdentityFile: "id_ed25519"}), " ")
	for _, want := range []string{
		"ForwardAgent=no", "BatchMode=yes", "ConnectTimeout=300", "ServerAliveInterval=15",
		"ServerAliveCountMax=3", "UserKnownHostsFile", "-F cfg", "IdentitiesOnly=yes",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("common args %q do not contain %q", args, want)
		}
	}
}

func TestSSHLanguagesStoppedDistinguishesCancellationAndTimeout(t *testing.T) {
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	var apiErr *Error
	if err := stopped(cancelled, Profile{Host: "host"}); !errors.As(err, &apiErr) || apiErr.Code != CodeCancelled {
		t.Fatalf("cancelled = %v", err)
	}

	timedOut, cancelTimeout := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancelTimeout()
	if err := stopped(timedOut, Profile{Host: "host"}); !errors.As(err, &apiErr) || apiErr.Code != CodeTimeout {
		t.Fatalf("timed out = %v", err)
	}
}

func TestSSHLanguagesLimitedBufferDropsExcessDiagnostics(t *testing.T) {
	buffer := &limitedBuffer{max: 3}
	if n, err := buffer.Write([]byte("abcdef")); n != 6 || err != nil {
		t.Fatalf("Write() = %d, %v", n, err)
	}
	if got := string(buffer.Bytes()); got != "abc" {
		t.Fatalf("buffer = %q", got)
	}
	if n, err := buffer.Write([]byte("more")); n != 4 || err != nil || string(buffer.Bytes()) != "abc" {
		t.Fatalf("second Write() = %d, %v, %q", n, err, buffer.Bytes())
	}
	empty := &limitedBuffer{}
	if n, err := empty.Write([]byte("x")); n != 1 || err != nil || len(empty.Bytes()) != 0 {
		t.Fatalf("zero-capacity Write() = %d, %v, %q", n, err, empty.Bytes())
	}
}
