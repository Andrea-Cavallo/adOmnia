package client

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

// Transport builds every ssh invocation. The fields other than OpenSSH exist for the fixture
// tests: production uses the user's own ssh config and known_hosts.
type Transport struct {
	OpenSSH OpenSSH
	// KnownHostsFile overrides UserKnownHostsFile (tests keep their own file, never ~/.ssh).
	KnownHostsFile string
	// ConfigFile replaces the ssh config of the user.
	ConfigFile string
	// Proxied: the connection goes through a bastion (ProxyJump or ProxyCommand) with a sign-in of its own.
	Proxied bool
	asker   *asker // nil: ssh never asks
}

// commonArgs asks only through the asker, never on a console. It never allocates a PTY and keeps ssh's own
// keepalive as the transport heartbeat: a dead link ends the helper stream within 60 s (three unanswered probes, one every 15 s).
func (t *Transport) commonArgs(p Profile) []string {
	batch, connectTimeout := "yes", "15"
	if t.asker != nil {
		batch = "no"
	}
	if t.Proxied {
		// It covers the sign-in on the bastion too, where the user may be typing.
		connectTimeout = "300"
	}
	args := []string{
		"-T",
		// The server works with its own keys: never lend it the local agent, whatever ssh_config says.
		"-o", "ForwardAgent=no",
		"-o", "BatchMode=" + batch,
		"-o", "ConnectTimeout=" + connectTimeout,
		"-o", "ServerAliveInterval=15",
		"-o", "ServerAliveCountMax=3",
		// Text shrinks 4-6 times: a save over a real link takes a fraction of the time. The price is 5 ms per MiB on a LAN.
		"-o", "Compression=yes",
		// INFO, not ERROR: with ConnectTimeout, Windows OpenSSH reports a refused connection only at INFO.
		"-o", "LogLevel=INFO",
	}
	if t.KnownHostsFile != "" {
		args = append(args, "-o", pathOption("UserKnownHostsFile", t.KnownHostsFile))
	}
	args = append(args, t.configArgs()...)
	return append(args, p.sshArgs()...)
}

func (t *Transport) configArgs() []string {
	if t.ConfigFile == "" {
		return nil
	}
	return []string{"-F", t.ConfigFile}
}

// command builds `ssh <opts> -- <dest> <remote command>` with strict host key checking.
func (t *Transport) command(ctx context.Context, p Profile, remote string) *exec.Cmd {
	args := append(t.commonArgs(p), "-o", "StrictHostKeyChecking=yes", "--", p.Destination(), remote)
	cmd := procutil.CommandContext(ctx, t.OpenSSH.SSH, args...)
	cmd.WaitDelay = 3 * time.Second
	return cmd
}

// run executes a short remote POSIX sh script and classifies ssh failures.
func (t *Transport) run(ctx context.Context, p Profile, script string, stdin []byte) (captured, error) {
	cmd := t.command(ctx, p, shScript(script))
	env, done := t.asker.command()
	cmd.Env = env
	var out captured
	stdout, stderr := &limitedBuffer{max: 1 << 20}, &limitedBuffer{max: 64 << 10}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	err := cmd.Run()
	out = captured{stdout.Bytes(), stderr.Bytes()}
	refused := exitCode(err) == 255 // ssh itself failed, not the script
	done(ctx.Err() == nil && !refused)
	if ctx.Err() != nil {
		return out, stopped(ctx, p)
	}
	if refused {
		return out, classifySSH(out.stderr, p.Label())
	}
	return out, err
}

// stopped tells a cancelled sign-in from one that took too long.
func stopped(ctx context.Context, p Profile) *Error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &Error{Code: CodeTimeout, Message: p.Label() + " did not answer in time."}
	}
	return &Error{Code: CodeCancelled, Message: "Cancelled."}
}

// shScript runs script with sh whatever the user's login shell is (fish, csh…).
func shScript(script string) string { return "sh -c " + quote(script) }

func quote(value string) string { return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'" }

// pathOption quotes the path: ssh reads these options as a list split at spaces. The space after the
// name (not "=") makes Go wrap the whole argument, or the ssh of Git for Windows fails on the quotes.
func pathOption(name, path string) string { return name + ` "` + filepath.ToSlash(path) + `"` }

// HostKey is what the user confirms: the line appended to known_hosts is kept server-side
// (in the Manager) and never round-trips through the frontend.
type HostKey struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Algorithm   string `json:"algorithm"`
	Fingerprint string `json:"fingerprint"`
	line        string
}

// ProbeHostKey learns the server key without authenticating: empty temporary known_hosts,
// accept-new into that file only, and every authentication method disabled.
func (t *Transport) ProbeHostKey(ctx context.Context, p Profile, e Effective) (HostKey, error) {
	dir, err := os.MkdirTemp("", "adomnia-hostkey-")
	if err != nil {
		return HostKey{}, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	knownHosts, global := filepath.Join(dir, "known_hosts"), filepath.Join(dir, "global")
	if err := os.WriteFile(global, nil, 0o600); err != nil {
		return HostKey{}, err
	}
	limit, connectTimeout := 30*time.Second, "15"
	if t.Proxied {
		limit, connectTimeout = 5*time.Minute, "300" // the bastion signs in first, and may ask
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	args := []string{
		"-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=" + connectTimeout, "-o", "LogLevel=INFO",
		"-o", pathOption("UserKnownHostsFile", knownHosts), "-o", pathOption("GlobalKnownHostsFile", global),
		"-o", "StrictHostKeyChecking=accept-new", "-o", "UpdateHostKeys=no",
		"-o", "PubkeyAuthentication=no", "-o", "PasswordAuthentication=no",
		"-o", "KbdInteractiveAuthentication=no", "-o", "GSSAPIAuthentication=no",
		"-o", "HostbasedAuthentication=no", "-o", "IdentityAgent=none",
	}
	args = append(append(append(args, t.configArgs()...), p.sshArgs()...), "--", p.Destination(), "true")
	env, done := t.asker.command()
	out, _ := runCapture(ctx, t.OpenSSH.SSH, env, args...) // fails at auth by design
	line, _ := os.ReadFile(knownHosts)
	reached := strings.TrimSpace(string(line)) != ""
	done(reached) // the bastion, if any, accepted its answers
	if !reached {
		if ctx.Err() != nil {
			return HostKey{}, stopped(ctx, p)
		}
		return HostKey{}, classifySSH(out.stderr, p.Label())
	}
	listed, err := runCapture(ctx, t.OpenSSH.Keygen, nil, "-l", "-E", "sha256", "-f", knownHosts)
	if err != nil {
		return HostKey{}, &Error{Code: CodeSSH, Message: "ssh-keygen could not read the server key.", Detail: lastLines(string(listed.stderr), 2)}
	}
	key := parseFingerprint(string(listed.stdout))
	key.Host, key.Port, key.line = e.HostName, e.Port, strings.TrimSpace(string(line))
	return key, nil
}

// parseFingerprint reads "256 SHA256:abc… host (ED25519)".
func parseFingerprint(listing string) HostKey {
	fields := strings.Fields(strings.SplitN(strings.TrimSpace(listing), "\n", 2)[0])
	var key HostKey
	if len(fields) >= 2 {
		key.Fingerprint = fields[1]
	}
	if len(fields) >= 3 {
		key.Algorithm = strings.Trim(fields[len(fields)-1], "()")
	}
	return key
}

// AcceptHostKey appends exactly the probed line to the user's known_hosts file.
func AcceptHostKey(knownHostsFile string, key HostKey) error {
	if knownHostsFile == "" || key.line == "" {
		return &Error{Code: CodeSSH, Message: "No known_hosts file or host key to record."}
	}
	// Also catches /home/me on Windows: written there, ssh would never find the key.
	if !filepath.IsAbs(knownHostsFile) {
		return &Error{Code: CodeSSH, Message: "The key was not saved: " + knownHostsFile + " is not a full path on this computer. Check UserKnownHostsFile and which ssh comes first on PATH."}
	}
	if err := os.MkdirAll(filepath.Dir(knownHostsFile), 0o700); err != nil {
		return err
	}
	existing, err := os.ReadFile(knownHostsFile)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	prefix := ""
	if len(existing) > 0 && existing[len(existing)-1] != '\n' {
		prefix = "\n"
	}
	file, err := os.OpenFile(knownHostsFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := file.WriteString(prefix + key.line + "\n"); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

// limitedBuffer keeps at most max bytes (diagnostics must not grow without bound).
type limitedBuffer struct {
	max  int
	data []byte
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.max - len(b.data); room > 0 {
		b.data = append(b.data, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

func (b *limitedBuffer) Bytes() []byte { return b.data }
