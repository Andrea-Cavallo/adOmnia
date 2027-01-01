package client

// Hermetic fake of the ssh/ssh-keygen/helper child processes, used by the lifecycle tests.
// The child is this same test binary re-executed: TestMain dispatches to runFakeSSH when
// ADOMNIA_FAKE_SSH is set, before the test framework runs. Every scenario is driven by
// environment variables, which the child inherits, so the tests need no network, no shell
// scripts and no fixture files, on Windows and Linux alike.
//
// The fake implements the parts of OpenSSH the client relies on:
//   - `ssh -G <dest>` resolves a profile (Resolve).
//   - `ssh -V` prints a version (DetectOpenSSH).
//   - the accept-new probe writes a host key line into its temporary known_hosts and fails
//     authentication by design (ProbeHostKey); `ssh-keygen -l` prints its fingerprint.
//   - with ADOMNIA_FAKE_STRICT=1, script and helper invocations enforce StrictHostKeyChecking
//     against the UserKnownHostsFile of the invocation, like real ssh: a missing line fails
//     with "Host key verification failed.", a different key with the changed-key warning.
//   - `sh -c '<script>'` answers the probe, install, list and remove scripts from env vars.
//   - a quoted helper path starts the real helper protocol (remotessh.Serve) on stdio.

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

// Shared defaults: the parent test and the fake child must agree on them.
const (
	fakeBlobDefault        = "AAAAC3NzaC1lZDI1NTE5AAAAIFakeKeyFakeKeyFakeKeyFakeKeyFakeKey0"
	fakeFingerprintDefault = "SHA256:fakefakefakefakefakefakefakefakefakefakefakefake"
	fakeHelperVersion      = "fake-helper 1.0"
)

func fakeEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// fakeOption reads a `-o Name "value"` argument, which pathOption sends as one argv element.
func fakeOption(args []string, name string) string {
	for _, arg := range args {
		if value, ok := strings.CutPrefix(arg, name+" "); ok {
			return strings.Trim(value, `"`)
		}
	}
	return ""
}

func fakeArgAfter(args []string, flag string) string {
	for i, arg := range args {
		if arg == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// fakeDestAndPort returns the destination after "--" and the -p port (22 when absent).
func fakeDestAndPort(args []string) (string, int) {
	dest := ""
	for i, arg := range args {
		if arg == "--" && i+1 < len(args) {
			dest = args[i+1]
			break
		}
	}
	port := 22
	if p, err := strconv.Atoi(fakeArgAfter(args, "-p")); err == nil && p != 0 {
		port = p
	}
	return dest, port
}

// fakeHostField is the known_hosts host field of the fake server: [dest]:port, or dest on 22.
func fakeHostField(dest string, port int) string {
	if port == 22 {
		return dest
	}
	return "[" + dest + "]:" + strconv.Itoa(port)
}

func fakeLogLine(path, line string) {
	if path == "" {
		return
	}
	f, err := os.OpenFile(filepath.FromSlash(path), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, _ = f.WriteString(line + "\n")
	_ = f.Close()
}

// fakeStrictCheck enforces StrictHostKeyChecking=yes against the invocation's known_hosts.
// It returns the ssh stderr and false when the check fails.
func fakeStrictCheck(args []string) (string, bool) {
	knownHosts := fakeOption(args, "UserKnownHostsFile")
	if knownHosts == "" {
		return "", true // no file configured: nothing to verify against
	}
	dest, port := fakeDestAndPort(args)
	data, err := os.ReadFile(filepath.FromSlash(knownHosts))
	if err != nil {
		return "Host key verification failed.\r\n", false
	}
	want := fakeHostField(dest, port)
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || (fields[0] != want && fields[0] != dest) {
			continue
		}
		if fields[2] == fakeEnv("ADOMNIA_FAKE_HOSTKEY_BLOB", fakeBlobDefault) {
			return "", true
		}
		return "@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@\r\n" +
			"@    WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!     @\r\n" +
			"@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@\r\n" +
			"Host key for " + dest + " has changed and you have requested strict checking.\r\n", false
	}
	return "Host key verification failed.\r\n", false
}

// unquoteScript undoes shScript/quote: `sh -c '<script>'` -> <script>.
func unquoteScript(command string) string {
	script, ok := strings.CutPrefix(command, "sh -c ")
	if !ok {
		return command
	}
	script = strings.TrimPrefix(script, "'")
	script = strings.TrimSuffix(script, "'")
	return strings.ReplaceAll(script, `'\''`, "'")
}

func runFakeSSH(args []string) int {
	fakeLogLine(os.Getenv("ADOMNIA_FAKE_ARGV_LOG"), strings.Join(args, " "))
	if len(args) == 0 {
		return 0
	}
	switch args[0] {
	case "-V":
		fmt.Fprintf(os.Stderr, "%s\r\n", fakeEnv("ADOMNIA_FAKE_VERSION", "OpenSSH_9.6p1"))
		return 0
	case "-G":
		return fakeResolve(args)
	case "-l":
		return fakeKeygen(args)
	}
	for _, arg := range args {
		if arg == "StrictHostKeyChecking=accept-new" {
			return fakeProbeHostKey(args)
		}
	}
	last := args[len(args)-1]
	switch {
	case last == "true":
		return 0
	case strings.HasPrefix(last, "sh -c "):
		return fakeScript(args, unquoteScript(last))
	case strings.HasPrefix(last, "'"):
		return fakeHelper(args)
	}
	return 0
}

func fakeResolve(args []string) int {
	if os.Getenv("ADOMNIA_FAKE_RESOLVE_FAIL") != "" {
		fmt.Fprint(os.Stderr, "ssh: Could not resolve hostname nope: No such host is known.\r\n")
		return 1
	}
	dest, port := fakeDestAndPort(args)
	user := fakeArgAfter(args, "-l")
	if user == "" {
		user = "dev"
	}
	fmt.Printf("user %s\nhostname %s\nport %d\n", user, dest, port)
	fmt.Printf("proxyjump %s\n", fakeEnv("ADOMNIA_FAKE_PROXYJUMP", "none"))
	fmt.Print("proxycommand none\n")
	fmt.Printf("userknownhostsfile %s\n", fakeEnv("ADOMNIA_FAKE_KNOWN_HOSTS", "~/.ssh/known_hosts"))
	fmt.Print("identityfile ~/.ssh/id_ed25519\n")
	return 0
}

func fakeKeygen(args []string) int {
	if os.Getenv("ADOMNIA_FAKE_KEYGEN_FAIL") != "" {
		fmt.Fprint(os.Stderr, "keygen: load failed\r\n")
		return 1
	}
	// -l -E sha256 -f <known_hosts>: one line per key, "bits fingerprint host (algorithm)".
	fmt.Printf("256 %s [fake]:22 (ED25519)\n", fakeEnv("ADOMNIA_FAKE_FINGERPRINT", fakeFingerprintDefault))
	return 0
}

func fakeProbeHostKey(args []string) int {
	if os.Getenv("ADOMNIA_FAKE_PROBE_UNREACHABLE") != "" {
		fmt.Fprint(os.Stderr, fakeEnv("ADOMNIA_FAKE_PROBE_STDERR", "ssh: connect to host fake port 22: Connection refused\r\n"))
		return 255
	}
	knownHosts := fakeOption(args, "UserKnownHostsFile")
	dest, port := fakeDestAndPort(args)
	line := fakeHostField(dest, port) + " ssh-ed25519 " + fakeEnv("ADOMNIA_FAKE_HOSTKEY_BLOB", fakeBlobDefault) + "\n"
	if knownHosts != "" {
		path := filepath.FromSlash(knownHosts)
		_ = os.MkdirAll(filepath.Dir(path), 0o700)
		_ = os.WriteFile(path, []byte(line), 0o600)
	}
	// Authentication fails by design: the probe only learns the host key.
	fmt.Fprint(os.Stderr, "dev@fake: Permission denied (publickey).\r\n")
	return 255
}

func fakeScript(args []string, script string) int {
	if os.Getenv("ADOMNIA_FAKE_STRICT") != "" {
		if stderr, ok := fakeStrictCheck(args); !ok {
			fmt.Fprint(os.Stderr, stderr)
			return 255
		}
	}
	if code := os.Getenv("ADOMNIA_FAKE_SCRIPT_EXIT"); code != "" {
		fmt.Fprint(os.Stderr, os.Getenv("ADOMNIA_FAKE_SCRIPT_STDERR"))
		n, _ := strconv.Atoi(code)
		return n
	}
	switch {
	case strings.Contains(script, "uname"):
		// The platform probe, alone or extended with the installed helper version.
		fmt.Printf("os=%s\narch=%s\nhome=%s\n",
			fakeEnv("ADOMNIA_FAKE_OS", "Linux"), fakeEnv("ADOMNIA_FAKE_ARCH", "x86_64"), fakeEnv("ADOMNIA_FAKE_HOME", "/home/fake"))
		if strings.Contains(script, "version=") {
			if installed := os.Getenv("ADOMNIA_FAKE_INSTALLED"); installed != "" {
				fmt.Printf("version=%s\n", installed)
			}
		}
		return 0
	case strings.Contains(script, "mktemp"):
		return fakeInstall(script)
	case strings.Contains(script, "basename"):
		if code := os.Getenv("ADOMNIA_FAKE_LIST_EXIT"); code != "" {
			fmt.Fprint(os.Stderr, os.Getenv("ADOMNIA_FAKE_LIST_STDERR"))
			n, _ := strconv.Atoi(code)
			return n
		}
		for name := range strings.SplitSeq(os.Getenv("ADOMNIA_FAKE_DIRS"), ",") {
			if name != "" {
				fmt.Println(name)
			}
		}
		return 0
	case strings.Contains(script, "/proc/"):
		return fakeRemoveDir(script)
	case strings.Contains(script, "--version"):
		fmt.Println(os.Getenv("ADOMNIA_FAKE_INSTALLED"))
		return 0
	}
	return 0
}

func fakeInstall(script string) int {
	fakeLogLine(os.Getenv("ADOMNIA_FAKE_INSTALL_LOG"), "install")
	data, _ := io.ReadAll(os.Stdin) // always drain: the parent copies the bundle into the pipe
	if code := os.Getenv("ADOMNIA_FAKE_INSTALL_EXIT"); code != "" {
		fmt.Fprint(os.Stderr, os.Getenv("ADOMNIA_FAKE_INSTALL_STDERR"))
		n, _ := strconv.Atoi(code)
		return n
	}
	if os.Getenv("ADOMNIA_FAKE_INSTALL_DIGEST_CHECK") != "" {
		// The install script carries the expected digest: [ "$sum" = "<sha256>" ].
		const marker = `[ "$sum" = "`
		if i := strings.Index(script, marker); i >= 0 {
			want := script[i+len(marker) : i+len(marker)+64]
			if DigestBytes(data) != want {
				fmt.Fprint(os.Stderr, "digest mismatch\r\n")
				return 12
			}
		}
	}
	fmt.Println("installed")
	return 0
}

func fakeRemoveDir(script string) int {
	// The script embeds the directory name: d="$HOME/.adomnia-server/<name>"
	name := ""
	if i := strings.Index(script, ".adomnia-server/"); i >= 0 {
		rest := script[i+len(".adomnia-server/"):]
		if j := strings.Index(rest, `"`); j >= 0 {
			name = rest[:j]
		}
	}
	fakeLogLine(os.Getenv("ADOMNIA_FAKE_REMOVE_LOG"), name)
	if code := os.Getenv("ADOMNIA_FAKE_REMOVE_EXIT"); code != "" {
		fmt.Fprint(os.Stderr, os.Getenv("ADOMNIA_FAKE_REMOVE_STDERR"))
		n, _ := strconv.Atoi(code)
		return n
	}
	if os.Getenv("ADOMNIA_FAKE_REMOVE_USED") != "" {
		fmt.Println("used")
	}
	return 0
}

func fakeHelper(args []string) int {
	if os.Getenv("ADOMNIA_FAKE_STRICT") != "" {
		if stderr, ok := fakeStrictCheck(args); !ok {
			fmt.Fprint(os.Stderr, stderr)
			return 255
		}
	}
	stream := &protocol.Stream{Reader: os.Stdin, Writer: os.Stdout}
	switch os.Getenv("ADOMNIA_FAKE_HELPER_MODE") {
	case "badhandshake":
		fmt.Fprintln(os.Stdout, "this is not a protocol frame")
		return 0
	case "wrongkind", "wrongprotocol", "badjson":
		// Answer the client's handshake with a frame that must be refused.
		hello, err := stream.Read()
		if err != nil {
			return 1
		}
		frame := protocol.Frame{Version: protocol.Version, Kind: protocol.Handshake, Generation: hello.Generation}
		switch os.Getenv("ADOMNIA_FAKE_HELPER_MODE") {
		case "wrongkind":
			frame.Kind = protocol.Response
		case "wrongprotocol":
			frame.Payload = []byte(fmt.Sprintf(`{"version":"x","protocol":%d,"maxFrameSize":1,"maxPending":1,"parts":false}`, protocol.Version+1))
		case "badjson":
			frame.Payload = []byte(`not json{`)
		}
		if err := stream.Write(frame); err != nil {
			return 1
		}
		return 0
	}
	_ = remotessh.Serve(os.Stdin, os.Stdout, fakeEnv("ADOMNIA_FAKE_HELPER_VERSION", fakeHelperVersion), "")
	return 0
}

// fakeHelpers is a HelperSource whose bundles live in memory.
type fakeHelpers struct {
	version string
	data    []byte
	err     error
}

func (f fakeHelpers) For(arch string) (Bundle, error) {
	if f.err != nil {
		return Bundle{}, f.err
	}
	version := f.version
	if version == "" {
		version = "1.0.0"
	}
	data := f.data
	if data == nil {
		data = []byte("fake helper binary for " + arch)
	}
	sum := DigestBytes(data)
	return Bundle{Version: version, Arch: arch, SHA256: sum, Size: int64(len(data)),
		readFile: func() ([]byte, error) { return data, nil }}, nil
}

// newFakeManager returns a manager whose ssh, ssh-keygen and helper are the fake child
// processes of this test binary. known_hosts lives in a temp dir (with a space, to exercise
// the quoting of pathOption), and ADOMNIA_FAKE_STRICT is on unless the test disables it.
func newFakeManager(t *testing.T, version string, helpers HelperSource) *Manager {
	t.Helper()
	t.Setenv("ADOMNIA_FAKE_SSH", "1")
	t.Setenv("ADOMNIA_FAKE_STRICT", "1")
	if helpers == nil {
		helpers = fakeHelpers{}
	}
	m := NewManager(nil, helpers, nil)
	m.openssh = &OpenSSH{SSH: os.Args[0], Keygen: os.Args[0], Version: version}
	m.KnownHostsFile = filepath.Join(t.TempDir(), "with space", "known_hosts")
	return m
}

// fakeProfile is the profile every fake test connects with.
func fakeProfile() Profile {
	return Profile{ID: "p1", Host: "fakehost", User: "dev", Port: 2222}
}

// trustFakeHost writes the fake server's key line into the manager's known_hosts, as
// AcceptHostKey would after the user confirmed the prompt.
func trustFakeHost(t *testing.T, m *Manager, p Profile) {
	t.Helper()
	port := p.Port
	if port == 0 {
		port = 22
	}
	line := fakeHostField(p.Destination(), port) + " ssh-ed25519 " + fakeEnv("ADOMNIA_FAKE_HOSTKEY_BLOB", fakeBlobDefault) + "\n"
	if err := os.MkdirAll(filepath.Dir(m.KnownHostsFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.KnownHostsFile, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
}

// fakeConnect runs a full connect against the fake server and fails the test on error.
func fakeConnect(t *testing.T, m *Manager, p Profile) ConnectResult {
	t.Helper()
	trustFakeHost(t, m, p)
	result, err := m.Connect(t.Context(), p)
	if err != nil {
		t.Fatalf("connect: %v\nlogs:\n%s", err, m.Logs(result.Status.ConnectionID))
	}
	if result.Status.State != StateReady {
		t.Fatalf("state = %s, want ready", result.Status.State)
	}
	t.Cleanup(func() { m.Disconnect(result.Status.ConnectionID) })
	return result
}

// argvLog reads the recorded invocations of the fake ssh.
func readLogLines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.FromSlash(path))
	if err != nil {
		return nil
	}
	var lines []string
	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}
