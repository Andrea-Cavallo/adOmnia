package client

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/sshcore"
)

func TestProfileValidate(t *testing.T) {
	cases := []struct {
		name string
		p    Profile
		ok   bool
	}{
		{"alias", Profile{Alias: "pi"}, true},
		{"host user port", Profile{Host: "10.0.0.5", User: "dev", Port: 2222}, true},
		{"empty", Profile{}, false},
		{"option host", Profile{Host: "-oProxyCommand=calc"}, false},
		{"option alias", Profile{Alias: "-F/tmp/x"}, false},
		{"option user", Profile{Host: "h", User: "-lroot"}, false},
		{"space", Profile{Host: "a b"}, false},
		{"control", Profile{Host: "a\nb"}, false},
		{"user in host", Profile{Host: "dev@h"}, false},
		{"bad port", Profile{Host: "h", Port: 70000}, false},
		{"option identity", Profile{Host: "h", IdentityFile: "-oX"}, false},
	}
	for _, c := range cases {
		if err := c.p.Validate(); (err == nil) != c.ok {
			t.Errorf("%s: Validate() = %v, want ok=%v", c.name, err, c.ok)
		}
	}
}

func TestProfileArgsEndWithDestination(t *testing.T) {
	tr := &Transport{OpenSSH: OpenSSH{SSH: "ssh"}}
	cmd := tr.command(t.Context(), Profile{Host: "h", User: "u", Port: 2200}, "true")
	args := strings.Join(cmd.Args, " ")
	if !strings.Contains(args, "-p 2200 -l u") || !strings.HasSuffix(args, "StrictHostKeyChecking=yes -- h true") {
		t.Fatalf("args = %s", args)
	}
}

func TestParseSSHG(t *testing.T) {
	out := "user dev\nhostname 127.0.0.1\nport 2222\nproxyjump none\nuserknownhostsfile /k/known_hosts /k/known_hosts2\nidentityfile /k/id_ed25519\n"
	e := sshcore.ParseSSHG([]byte(out))
	if e.User != "dev" || e.HostName != "127.0.0.1" || e.Port != 2222 || e.ProxyJump != "" || e.KnownHostsFile != "/k/known_hosts" || len(e.IdentityFiles) != 1 {
		t.Fatalf("ParseSSHG = %+v", e)
	}
}

func TestParsePlatform(t *testing.T) {
	p, err := parsePlatform("os=Linux\narch=aarch64\nhome=/home/pi\n")
	if err != nil || p.Arch != "arm64" || p.Home != "/home/pi" {
		t.Fatalf("parsePlatform = %+v, %v", p, err)
	}
	for _, bad := range []string{"os=Darwin\narch=arm64\nhome=/Users/x", "os=Linux\narch=armv7l\nhome=/home/x", "os=Linux\narch=x86_64\nhome="} {
		if _, err := parsePlatform(bad); err == nil {
			t.Errorf("parsePlatform(%q) accepted", bad)
		}
	}
}

func TestParseFingerprint(t *testing.T) {
	k := parseFingerprint("256 SHA256:abcDEF [127.0.0.1]:2222 (ED25519)\n")
	if k.Fingerprint != "SHA256:abcDEF" || k.Algorithm != "ED25519" {
		t.Fatalf("parseFingerprint = %+v", k)
	}
}

func TestClassifySSH(t *testing.T) {
	cases := map[string]string{
		"@@@ WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED! @@@":               CodeHostKeyChanged,
		"No ED25519 host key is known for [h]:22\nHost key verification failed.": CodeHostKeyUnknown,
		"ssh: Could not resolve hostname nope: No such host is known.":           CodeDNS,
		"ssh: connect to host h port 22: Connection timed out":                   CodeTimeout,
		"ssh: connect to host h port 22: Connection refused":                     CodeRefused,
		"banner exchange: Connection to UNKNOWN port -1: Connection refused":     CodeRefused, // Windows OpenSSH with ConnectTimeout
		"dev@h: Permission denied (publickey).":                                  CodeAuth,
	}
	for stderr, want := range cases {
		if got := classifySSH([]byte(stderr), "h").Code; got != want {
			t.Errorf("classify(%q) = %s, want %s", stderr, got, want)
		}
	}
}

func TestRewriteNeverTouchesContent(t *testing.T) {
	in := map[string]any{
		"sessionId": "remote-1",
		"document":  map[string]any{"uri": "file:///home/dev/p/main.go", "sessionId": "remote-1"},
		"content":   "see file:///etc/passwd remote-1",
	}
	out := rewrite(in, "c1", map[string]string{"remote-1": "ssh~c1~x"}, true).(map[string]any)
	doc := out["document"].(map[string]any)
	if out["sessionId"] != "ssh~c1~x" || doc["sessionId"] != "ssh~c1~x" || doc["uri"] != "adomnia-ssh://c1/home/dev/p/main.go" {
		t.Fatalf("rewrite = %+v", out)
	}
	if out["content"] != in["content"] {
		t.Fatalf("content changed: %v", out["content"])
	}
	back := rewrite(out, "c1", map[string]string{"ssh~c1~x": "remote-1"}, false).(map[string]any)
	if back["document"].(map[string]any)["uri"] != "file:///home/dev/p/main.go" || back["sessionId"] != "remote-1" {
		t.Fatalf("inverse rewrite = %+v", back)
	}
}

func TestInvokeRefusesLocalAndUnlisted(t *testing.T) {
	m := NewManager(nil, Helpers{}, nil)
	if _, err := m.Invoke(t.Context(), "OpenDocument", []any{"session-local", "a.go"}); err == nil {
		t.Fatal("local session id was routed remotely")
	}
	_, err := m.Invoke(t.Context(), "StartPreview", []any{map[string]any{"sessionId": "ssh~c1~x"}})
	if e, ok := errors.AsType[*Error](err); !ok || e.Code != CodeUnsupported {
		t.Fatalf("StartPreview error = %v, want unsupported", err)
	}
}

func TestConnectionOf(t *testing.T) {
	if id, ok := ConnectionOf("ssh~abc~def"); !ok || id != "abc" {
		t.Fatalf("ConnectionOf = %q %v", id, ok)
	}
	if _, ok := ConnectionOf("session-123"); ok {
		t.Fatal("local id parsed as remote")
	}
}

func TestStoreKeepsProfilesAndRecentsApart(t *testing.T) {
	s := NewStore(t.TempDir())
	p, err := s.SaveProfile(Profile{Host: "h", User: "u"})
	if err != nil || p.ID == "" || p.Name != "u@h" {
		t.Fatalf("SaveProfile = %+v, %v", p, err)
	}
	if _, err := s.SaveProfile(Profile{Host: "-x"}); err == nil {
		t.Fatal("invalid profile saved")
	}
	if err := s.AddRecent(Recent{ProfileID: p.ID, Root: "/a"}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteProfile(p.ID); err != nil {
		t.Fatal(err)
	}
	profiles, _ := s.Profiles()
	recents, _ := s.Recents()
	if len(profiles) != 0 || len(recents) != 1 {
		t.Fatalf("profiles=%v recents=%v", profiles, recents)
	}
}

func TestSaveProfileReusesTheSameTarget(t *testing.T) {
	s := NewStore(t.TempDir())
	save := func(p Profile) Profile {
		t.Helper()
		saved, err := s.SaveProfile(p)
		if err != nil {
			t.Fatal(err)
		}
		return saved
	}
	if _, err := s.SaveProfile(Profile{Host: "h", Color: "red;x"}); err == nil {
		t.Error("invalid color accepted")
	}
	first := save(Profile{Host: "h", User: "u", Port: 2222, IdentityFile: "/old", Tags: []string{"prod"}, Color: "#22b8a8"})
	again := save(Profile{Host: "H", User: "u", Port: 2222, IdentityFile: "/new"})
	if again.ID != first.ID || again.IdentityFile != "/new" || again.Color != "#22b8a8" || len(again.Tags) != 1 {
		t.Fatalf("second save = %+v, want id %s with the new key and the old color and tags", again, first.ID)
	}
	for _, other := range []Profile{{Host: "h", User: "u", Port: 2223}, {Host: "h", User: "root", Port: 2222}, {Alias: "h"}} {
		if save(other).ID == first.ID {
			t.Errorf("%+v replaced a different target", other)
		}
	}
	if profiles, err := s.Profiles(); err != nil || len(profiles) != 4 {
		t.Fatalf("profiles = %+v, %v", profiles, err)
	}
}

func TestParseSSHGKnownHostsWithSpaces(t *testing.T) {
	for value, want := range map[string]string{
		`C:\Users\Mario Rossi/.ssh/known_hosts C:\Users\Mario Rossi/.ssh/known_hosts2`: `C:\Users\Mario Rossi/.ssh/known_hosts`,
		"/c/Users/Mario Rossi/.ssh/known_hosts /c/Users/Mario Rossi/.ssh/known_hosts2": "/c/Users/Mario Rossi/.ssh/known_hosts",
		"/only one/known_hosts": "/only one/known_hosts",
	} {
		if got := sshcore.ParseSSHG([]byte("userknownhostsfile " + value + "\n")).KnownHostsFile; got != want {
			t.Errorf("known hosts of %q = %q, want %q", value, got, want)
		}
	}
}

func TestWindowsPathFromMSYS(t *testing.T) {
	for in, want := range map[string]string{
		"/c/Users/me/.ssh/known_hosts":         `C:\Users\me\.ssh\known_hosts`,
		"/cygdrive/d/home/me/.ssh/known_hosts": `D:\home\me\.ssh\known_hosts`,
		`C:\Users\me/.ssh/known_hosts`:         `C:\Users\me/.ssh/known_hosts`,
		"/home/me/.ssh/known_hosts":            "/home/me/.ssh/known_hosts",
	} {
		if got := sshcore.WindowsPath(in); got != want {
			t.Errorf("windowsPath(%q) = %q, want %q", in, got, want)
		}
	}
}

// The ssh of Git for Windows rejects a quote inside an argument that Go did not wrap in quotes.
func TestPathOptionIsAcceptedByInstalledSSH(t *testing.T) {
	candidates := []string{`C:\Program Files\Git\usr\bin\ssh.exe`, `C:\Windows\System32\OpenSSH\ssh.exe`}
	if onPath, err := exec.LookPath("ssh"); err == nil {
		candidates = append(candidates, onPath)
	}
	for _, ssh := range candidates {
		if _, err := os.Stat(ssh); err != nil {
			continue
		}
		for _, path := range []string{"/keys/known_hosts", "/my keys/known_hosts"} {
			out, err := runCapture(t.Context(), ssh, nil, "-G", "-o", pathOption("UserKnownHostsFile", path), "host")
			if err != nil || !strings.Contains(string(out.stdout), "userknownhostsfile "+path) {
				t.Errorf("%s with %q: %v %s", ssh, path, err, out.stderr)
			}
		}
	}
}

func TestAcceptHostKeyRefusesRelativePath(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := AcceptHostKey("ssh/known_hosts", HostKey{line: "h ssh-ed25519 AAAA"}); err == nil {
		t.Fatal("key recorded in a relative path, where ssh does not read it")
	}
	if _, err := os.Stat("ssh"); !os.IsNotExist(err) {
		t.Fatalf("directory created: %v", err)
	}
}
