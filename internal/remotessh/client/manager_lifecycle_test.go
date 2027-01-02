package client

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

// statesOf records the lifecycle transitions of a manager.
func statesOf(m *Manager) *[]State {
	states := &[]State{}
	m.StateHook = func(s State) { *states = append(*states, s) }
	return states
}

func statesList(states []State) []string {
	out := make([]string, len(states))
	for i, s := range states {
		out[i] = string(s)
	}
	return out
}

func requireCode(t *testing.T, err error, code string) *Error {
	t.Helper()
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want a client *Error with code %s", err, code)
	}
	if apiErr.Code != code {
		t.Fatalf("err code = %s, want %s (err: %v)", apiErr.Code, code, err)
	}
	return apiErr
}

func TestConnectRefusesAnInvalidProfileBeforeTouchingSSH(t *testing.T) {
	argvLog := filepath.Join(t.TempDir(), "argv.log")
	t.Setenv("ADOMNIA_FAKE_ARGV_LOG", argvLog)
	m := newFakeManager(t, "OpenSSH_9.6p1", nil)
	_, err := m.Connect(t.Context(), Profile{Host: "-oProxyCommand=calc"})
	requireCode(t, err, CodeInvalidProfile)
	if lines := readLogLines(t, argvLog); len(lines) != 0 {
		t.Fatalf("ssh ran for an invalid profile: %v", lines)
	}
}

func TestConnectReportsAnUnresolvableHost(t *testing.T) {
	t.Setenv("ADOMNIA_FAKE_RESOLVE_FAIL", "1")
	m := newFakeManager(t, "OpenSSH_9.6p1", nil)
	_, err := m.Connect(t.Context(), fakeProfile())
	apiErr := requireCode(t, err, CodeInvalidProfile)
	if !strings.Contains(apiErr.Detail, "Could not resolve hostname") {
		t.Fatalf("detail = %q", apiErr.Detail)
	}
}

func TestConnectClassifiesHostKeyProbeFailures(t *testing.T) {
	for _, test := range []struct {
		stderr string
		code   string
	}{
		{"ssh: Could not resolve hostname fakehost: No such host is known.", CodeDNS},
		{"ssh: connect to host fakehost port 2222: Connection refused", CodeRefused},
		{"ssh: connect to host fakehost port 2222: Connection timed out", CodeTimeout},
		{"ssh: connect to host fakehost port 2222: No route to host", CodeUnreachable},
		{"dev@fakehost: Permission denied (publickey).", CodeAuth},
	} {
		t.Run(test.code, func(t *testing.T) {
			t.Setenv("ADOMNIA_FAKE_PROBE_UNREACHABLE", "1")
			t.Setenv("ADOMNIA_FAKE_PROBE_STDERR", test.stderr)
			m := newFakeManager(t, "OpenSSH_9.6p1", nil)
			_, err := m.Connect(t.Context(), fakeProfile())
			requireCode(t, err, test.code)
		})
	}
}

// The whole host key lifecycle against the fake server: an unknown key prompts, the user
// accepts, and the same connect then installs the helper and reaches ready.
func TestConnectUnknownHostKeyPromptsThenAcceptInstallsAndReachesReady(t *testing.T) {
	argvLog := filepath.Join(t.TempDir(), "argv.log")
	installLog := filepath.Join(t.TempDir(), "install.log")
	t.Setenv("ADOMNIA_FAKE_ARGV_LOG", argvLog)
	t.Setenv("ADOMNIA_FAKE_INSTALL_LOG", installLog)
	t.Setenv("ADOMNIA_FAKE_INSTALL_DIGEST_CHECK", "1")
	m := newFakeManager(t, "OpenSSH_9.6p1", nil)
	states := statesOf(m)
	p := fakeProfile()

	first, err := m.Connect(t.Context(), p)
	if err != nil {
		t.Fatalf("first connect: %v", err)
	}
	prompt := first.HostKeyPrompt
	if prompt == nil || first.PromptToken == "" {
		t.Fatalf("first connect = %+v, want a host key prompt", first)
	}
	if prompt.Fingerprint != fakeFingerprintDefault || prompt.Algorithm != "ED25519" || prompt.Host != "fakehost" || prompt.Port != 2222 {
		t.Fatalf("prompt = %+v", prompt)
	}
	if first.Status.State != StateClosed {
		t.Fatalf("state = %s, want closed while the key is unconfirmed", first.Status.State)
	}
	if _, err := os.Stat(m.KnownHostsFile); !os.IsNotExist(err) {
		t.Fatal("known_hosts written before the user confirmed")
	}
	if got := strings.Join(statesList(*states), ","); got != "connecting,authenticating,closed" {
		t.Fatalf("states = %s", got)
	}

	ready, err := m.AcceptHostKey(t.Context(), first.PromptToken)
	if err != nil {
		t.Fatalf("accept: %v\nlogs:\n%s", err, m.Logs(first.Status.ConnectionID))
	}
	id := ready.Status.ConnectionID
	defer m.Disconnect(id)
	if ready.Status.State != StateReady {
		t.Fatalf("state = %s, want ready", ready.Status.State)
	}
	if ready.Status.Helper != fakeHelperVersion {
		t.Fatalf("helper = %q, want %q", ready.Status.Helper, fakeHelperVersion)
	}
	if ready.Status.Platform.OS != "Linux" || ready.Status.Platform.Arch != "amd64" || ready.Status.Platform.Home != "/home/fake" {
		t.Fatalf("platform = %+v", ready.Status.Platform)
	}
	if ready.Status.HostKey.Fingerprint != fakeFingerprintDefault {
		t.Fatalf("host key = %+v", ready.Status.HostKey)
	}
	if got := strings.Join(statesList(*states), ","); got != "connecting,authenticating,closed,connecting,authenticating,installing,negotiating,ready" {
		t.Fatalf("states = %s", got)
	}
	// The bundle went over stdin exactly once, digest verified by the fake install script.
	if got := readLogLines(t, installLog); len(got) != 1 {
		t.Fatalf("installs = %v, want exactly one", got)
	}
	lines, err := os.ReadFile(m.KnownHostsFile)
	if err != nil || strings.Count(string(lines), "\n") != 1 {
		t.Fatalf("known_hosts = %q, %v", lines, err)
	}

	// A second connect to the same target returns the running connection: it resolves the
	// profile and reads the cached host key, but never probes or starts the helper again.
	before := len(readLogLines(t, argvLog))
	again, err := m.Connect(t.Context(), p)
	if err != nil || again.Status.ConnectionID != id || again.Status.State != StateReady {
		t.Fatalf("second connect = %+v, %v", again, err)
	}
	newCalls := readLogLines(t, argvLog)[before:]
	if len(newCalls) != 1 || !strings.HasPrefix(newCalls[0], "-G ") {
		t.Fatalf("second connect ran more than the resolve: %v", newCalls)
	}

	// The expired token is refused.
	if _, err := m.AcceptHostKey(t.Context(), first.PromptToken); err == nil {
		t.Fatal("prompt token reusable")
	}
}

// A known_hosts line with a different key is what a swapped server looks like: the connect
// fails before the helper is touched, and a cached key re-probes to name the presented key.
func TestConnectChangedHostKeyFailsBeforeTheHelper(t *testing.T) {
	argvLog := filepath.Join(t.TempDir(), "argv.log")
	t.Setenv("ADOMNIA_FAKE_ARGV_LOG", argvLog)
	m := newFakeManager(t, "OpenSSH_9.6p1", nil)
	p := fakeProfile()
	// Some other server's key recorded under this host's name.
	other := strings.Replace(fakeBlobDefault, "FakeKey", "OtherK", 1)
	port := p.Port
	line := fakeHostField(p.Destination(), port) + " ssh-ed25519 " + other + "\n"
	if err := os.MkdirAll(filepath.Dir(m.KnownHostsFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.KnownHostsFile, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := m.Connect(t.Context(), p)
	apiErr := requireCode(t, err, CodeHostKeyChanged)
	if !strings.Contains(apiErr.Detail, "presented ED25519 "+fakeFingerprintDefault) {
		t.Fatalf("detail = %q, want the presented fingerprint", apiErr.Detail)
	}
	if status := m.Statuses(); len(status) != 1 || status[0].State != StateFailed {
		t.Fatalf("statuses = %+v", status)
	}
	after, _ := os.ReadFile(m.KnownHostsFile)
	if string(after) != line {
		t.Fatalf("known_hosts modified: %q", after)
	}
	for _, invocation := range readLogLines(t, argvLog) {
		if strings.Contains(invocation, "adomnia-remote'") {
			t.Fatalf("helper started despite the changed key: %s", invocation)
		}
	}

	// Again on the same manager: the probed key is cached, so the connect skips the probe and
	// must re-probe on the changed-key path to name the key the server presents now.
	_, err = m.Connect(t.Context(), p)
	again := requireCode(t, err, CodeHostKeyChanged)
	if again.Detail != apiErr.Detail {
		t.Fatalf("cached retry detail = %q, want %q", again.Detail, apiErr.Detail)
	}
	if len(m.hostKeys) != 0 {
		t.Fatalf("the stale cached key was not forgotten: %v", m.hostKeys)
	}
}

func TestConnectInstallsOnlyWhenTheHelperVersionDiffers(t *testing.T) {
	bundle, err := fakeHelpers{}.For("amd64")
	if err != nil {
		t.Fatal(err)
	}
	want := "adomnia-remote " + bundle.Version + " protocol " + strconv.Itoa(protocol.Version)
	for _, test := range []struct {
		name      string
		installed string
		installs  int
	}{
		{"not installed", "", 1},
		{"older version", "adomnia-remote 0.9 protocol 1", 1},
		{"current version", want, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			installLog := filepath.Join(t.TempDir(), "install.log")
			t.Setenv("ADOMNIA_FAKE_INSTALL_LOG", installLog)
			if test.installed != "" {
				t.Setenv("ADOMNIA_FAKE_INSTALLED", test.installed)
			}
			m := newFakeManager(t, "OpenSSH_9.6p1", nil)
			result := fakeConnect(t, m, fakeProfile())
			if got := len(readLogLines(t, installLog)); got != test.installs {
				t.Fatalf("installs = %d, want %d", got, test.installs)
			}
			m.Disconnect(result.Status.ConnectionID)
		})
	}
}

func TestConnectMapsInstallExitCodesToErrors(t *testing.T) {
	for _, test := range []struct {
		name   string
		exit   string
		stderr string
		code   string
		part   string
	}{
		{"home not writable", "10", "mkdir: permission denied", CodeNotWritable, "Cannot create"},
		{"disk full", "11", "write: No space left on device", CodeDiskFull, "disk is full"},
		{"write failed", "11", "write: input/output error", CodeInstall, "Writing the helper"},
		{"digest mismatch", "12", "digest mismatch", CodeInstall, "arrived corrupted"},
		{"noexec home", "14", "", CodeNoExec, "noexec"},
		{"helper does not run", "15", "", CodeInstall, "Installing the helper failed"},
		{"unexpected exit", "3", "weird failure", CodeInstall, "Installing the helper failed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("ADOMNIA_FAKE_INSTALL_EXIT", test.exit)
			t.Setenv("ADOMNIA_FAKE_INSTALL_STDERR", test.stderr)
			m := newFakeManager(t, "OpenSSH_9.6p1", nil)
			trustFakeHost(t, m, fakeProfile())
			result, err := m.Connect(t.Context(), fakeProfile())
			apiErr := requireCode(t, err, test.code)
			if !strings.Contains(apiErr.Message, test.part) {
				t.Fatalf("message = %q, want it to contain %q", apiErr.Message, test.part)
			}
			if result.Status.State != StateFailed {
				t.Fatalf("state = %s, want failed", result.Status.State)
			}
		})
	}
}

func TestConnectRefusesAServerThatRunsNoCommand(t *testing.T) {
	t.Setenv("ADOMNIA_FAKE_SCRIPT_EXIT", "1")
	t.Setenv("ADOMNIA_FAKE_SCRIPT_STDERR", "This account is currently not available.")
	m := newFakeManager(t, "OpenSSH_9.6p1", nil)
	trustFakeHost(t, m, fakeProfile())
	_, err := m.Connect(t.Context(), fakeProfile())
	apiErr := requireCode(t, err, CodeUnsupportedServer)
	if !strings.Contains(apiErr.Message, "did not run a command") {
		t.Fatalf("message = %q", apiErr.Message)
	}
}

func TestConnectCancelledAtEachLifecycleStep(t *testing.T) {
	for _, step := range []State{StateConnecting, StateAuthenticating, StateNegotiating} {
		t.Run(string(step), func(t *testing.T) {
			m := newFakeManager(t, "OpenSSH_9.6p1", nil)
			trustFakeHost(t, m, fakeProfile())
			// Skip the install so the negotiating step is reached quickly.
			bundle, _ := fakeHelpers{}.For("amd64")
			t.Setenv("ADOMNIA_FAKE_INSTALLED", "adomnia-remote "+bundle.Version+" protocol "+strconv.Itoa(protocol.Version))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			m.StateHook = func(s State) {
				if s == step {
					cancel()
				}
			}
			result, err := m.Connect(ctx, fakeProfile())
			requireCode(t, err, CodeCancelled)
			if result.Status.State != StateClosed {
				t.Fatalf("state = %s, want closed after a cancelled connect", result.Status.State)
			}
		})
	}
}

func TestConnectHelperHandshakeFailures(t *testing.T) {
	for _, test := range []struct {
		mode string
		part string
	}{
		{"badhandshake", "did not answer with a valid handshake"},
		{"wrongkind", "did not answer with a valid handshake"},
		{"badjson", "did not answer with a valid handshake"},
		{"wrongprotocol", "does not match the desktop protocol"},
	} {
		t.Run(test.mode, func(t *testing.T) {
			t.Setenv("ADOMNIA_FAKE_HELPER_MODE", test.mode)
			m := newFakeManager(t, "OpenSSH_9.6p1", nil)
			trustFakeHost(t, m, fakeProfile())
			_, err := m.Connect(t.Context(), fakeProfile())
			apiErr := requireCode(t, err, CodeHandshake)
			if !strings.Contains(apiErr.Message, test.part) {
				t.Fatalf("message = %q, want it to contain %q", apiErr.Message, test.part)
			}
		})
	}
}

func TestConnectWhenSSHCannotRun(t *testing.T) {
	// A ssh that cannot even resolve the profile fails the connect before any sign-in.
	m := newFakeManager(t, "OpenSSH_9.6p1", nil)
	m.openssh.SSH = filepath.Join(t.TempDir(), "no-such-ssh")
	_, err := m.Connect(t.Context(), fakeProfile())
	requireCode(t, err, CodeInvalidProfile)
}

func TestConnectThroughABastionSkipsTheHostKeyCache(t *testing.T) {
	argvLog := filepath.Join(t.TempDir(), "argv.log")
	t.Setenv("ADOMNIA_FAKE_ARGV_LOG", argvLog)
	t.Setenv("ADOMNIA_FAKE_PROXYJUMP", "bastion")
	m := newFakeManager(t, "OpenSSH_9.6p1", nil)
	// A stale key in the cache must not be consulted through a bastion: the probe runs again.
	m.cacheHostKey(Effective{User: "dev", HostName: "fakehost", Port: 2222}, HostKey{Fingerprint: "SHA256:stale"})
	result := fakeConnect(t, m, fakeProfile())
	defer m.Disconnect(result.Status.ConnectionID)
	if !m.conns[result.Status.ConnectionID].proxied {
		t.Fatal("connection not marked proxied")
	}
	if result.Status.HostKey.Fingerprint != fakeFingerprintDefault {
		t.Fatalf("host key = %+v, want the probed key, not the stale cached one", result.Status.HostKey)
	}
	// The proxied probe and commands use the bastion timeouts.
	probes := 0
	for _, invocation := range readLogLines(t, argvLog) {
		if strings.Contains(invocation, "StrictHostKeyChecking=accept-new") {
			probes++
			if !strings.Contains(invocation, "ConnectTimeout=300") {
				t.Fatalf("proxied probe without the bastion timeout: %s", invocation)
			}
		}
	}
	if probes != 1 {
		t.Fatalf("probes = %d, want 1 (the cache is not consulted through a bastion)", probes)
	}
}

func TestDisconnectClosesAReadyConnectionWithoutAFailure(t *testing.T) {
	m := newFakeManager(t, "OpenSSH_9.6p1", nil)
	states := statesOf(m)
	result := fakeConnect(t, m, fakeProfile())
	id := result.Status.ConnectionID

	m.Disconnect(id)
	if got := m.status(id).State; got != StateClosed {
		t.Fatalf("state = %s, want closed", got)
	}
	// The watcher saw a deliberate close, not a lost connection.
	for _, s := range *states {
		if s == StateFailed {
			t.Fatalf("states = %v, a deliberate disconnect must not fail", *states)
		}
	}
	if got := strings.Join(statesList(*states), ","); !strings.HasSuffix(got, "ready,closed") {
		t.Fatalf("states = %s", got)
	}
	// Disconnecting again, or an unknown id, is a no-op.
	m.Disconnect(id)
	m.Disconnect("missing")
	m.Cancel("missing")
	if got := m.Logs("missing"); got != "" {
		t.Fatalf("logs of a missing connection = %q", got)
	}
}

// When the helper dies unexpectedly the watcher fails the connection and ends the work that
// went away with it: terminals, runs, downloads and language servers get their closing events.
func TestWatchFailsTheConnectionAndEndsServerWorkWhenTheHelperDies(t *testing.T) {
	m := newFakeManager(t, "OpenSSH_9.6p1", nil)
	result := fakeConnect(t, m, fakeProfile())
	id := result.Status.ConnectionID

	// A session with live work on the helper, as the event flow would have registered it.
	session := &remoteSession{
		root: "/home/fake/project", remoteID: "r1",
		docs:      map[string]remoteDocument{},
		terminals: map[string]remoteTerminal{id + "~t1": {remoteID: "t1"}, id + "~t2": {remoteID: "t2", exited: true}},
		runs:      map[string]string{id + "~run1": "run1"},
		work: map[string]remoteWork{
			"run1":      {kind: "run.started", remoteID: "run1", state: map[string]any{"status": "running"}, since: time.Now()},
			"tests:tr1": {kind: "tests.updated", remoteID: "tr1", state: map[string]any{"status": "running"}},
			"dbg1":      {kind: "debug.state", remoteID: "dbg1", state: map[string]any{"state": "started"}},
		},
		servers: map[string]bool{"go": true},
	}
	m.mu.Lock()
	m.conns[id].sessions["ssh~"+id+"~s1"] = session
	conn := m.conns[id].conn
	m.mu.Unlock()

	var events []map[string]any
	m.emit = func(name string, payload any) {
		if name == "code-studio:event" {
			events = append(events, payload.(map[string]any))
		}
	}
	conn.kill() // the helper process dies without a Close
	<-conn.Done()

	deadline := time.Now().Add(5 * time.Second)
	for m.status(id).State != StateFailed && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	status := m.status(id)
	if status.State != StateFailed {
		t.Fatalf("state = %s, want failed", status.State)
	}
	if status.Error == nil || status.Error.Code != CodeDisconnected {
		t.Fatalf("error = %+v", status.Error)
	}

	kinds := map[string]int{}
	for _, event := range events {
		kinds[event["type"].(string)]++
	}
	// The live terminal gets output and an exit; the already-exited one is left alone.
	if kinds["terminal.output"] != 1 || kinds["terminal.exited"] != 1 {
		t.Fatalf("terminal events = %v", kinds)
	}
	if kinds["lsp.status"] != 1 || kinds["run.finished"] != 1 || kinds["tests.updated"] != 1 || kinds["debug.state"] != 1 {
		t.Fatalf("work events = %v", kinds)
	}
	for _, event := range events {
		if event["sessionId"] != "ssh~"+id+"~s1" {
			t.Fatalf("event leaked a raw session id: %v", event)
		}
	}
	if len(session.terminals) != 0 || len(session.runs) != 0 || len(session.servers) != 0 || len(session.work) != 0 {
		t.Fatalf("session work not cleared: %+v", session)
	}
}

func TestReconnectReopensTheSameSessionAfterTheHelperDied(t *testing.T) {
	m := newFakeManager(t, "OpenSSH_9.6p1", nil)
	m.Store = NewStore(t.TempDir())
	result := fakeConnect(t, m, fakeProfile())
	id := result.Status.ConnectionID
	ctx := t.Context()

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	opened, err := m.OpenFolder(ctx, id, root)
	if err != nil {
		t.Fatal(err)
	}
	sid := opened["id"].(string)
	doc, err := m.Invoke(ctx, "OpenDocument", []any{sid, "a.txt"})
	if err != nil {
		t.Fatal(err)
	}
	docID := doc.(map[string]any)["document"].(map[string]any)["id"].(string)

	// The helper dies: the connection fails, the session survives on the desktop.
	m.mu.Lock()
	conn := m.conns[id].conn
	m.mu.Unlock()
	conn.kill()
	<-conn.Done()
	deadline := time.Now().Add(5 * time.Second)
	for m.status(id).State != StateFailed && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if state := m.status(id).State; state != StateFailed {
		t.Fatalf("state = %s after the helper died, want failed (the wait must not pass vacuously)", state)
	}

	reconnected, err := m.Reconnect(ctx, id)
	if err != nil {
		t.Fatalf("reconnect: %v\nlogs:\n%s", err, m.Logs(id))
	}
	if reconnected.Status.State != StateReady || reconnected.Status.ConnectionID != id {
		t.Fatalf("reconnected = %+v", reconnected)
	}
	// The same desktop session id and document id still work against the new helper.
	if got := m.SessionRoot(sid); got == "" {
		t.Fatal("the session did not survive the reconnect")
	}
	saved, err := m.Invoke(ctx, "SaveDocument", []any{sid, docID, "two\n", doc.(map[string]any)["diskToken"], false})
	if err != nil {
		t.Fatalf("save after reconnect: %v", err)
	}
	if got := saved.(map[string]any)["document"].(map[string]any)["id"]; got != docID {
		t.Fatalf("document id changed across the reconnect: %v", got)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "a.txt")); string(data) != "two\n" {
		t.Fatalf("server file = %q", data)
	}

	// An unknown connection is refused.
	_, err = m.Reconnect(ctx, "missing")
	requireCode(t, err, CodeDisconnected)
}

func TestRemoveInactiveHelpersKeepsTheCurrentAndActiveVersions(t *testing.T) {
	removeLog := filepath.Join(t.TempDir(), "remove.log")
	t.Setenv("ADOMNIA_FAKE_REMOVE_LOG", removeLog)
	m := newFakeManager(t, "OpenSSH_9.6p1", nil)
	result := fakeConnect(t, m, fakeProfile())
	id := result.Status.ConnectionID
	defer m.Disconnect(id)

	bundle, err := m.Helpers.For("amd64")
	if err != nil {
		t.Fatal(err)
	}
	current := strings.TrimPrefix(bundle.InstallDir(), ".adomnia-server/")
	// A second active connection on the same home keeps its own architecture's directory.
	other, _ := m.Helpers.For("arm64")
	otherDir := strings.TrimPrefix(other.InstallDir(), ".adomnia-server/")
	m.mu.Lock()
	m.conns["other"] = &entry{conn: &Conn{}, status: Status{Platform: Platform{OS: "Linux", Arch: "arm64", Home: "/home/fake"}}}
	m.mu.Unlock()

	old := "0.9.0-abcdef123456"
	t.Setenv("ADOMNIA_FAKE_DIRS", strings.Join([]string{current, otherDir, old, "toolchains", ".hidden", "not-a-version"}, ","))
	removed, err := m.RemoveInactiveHelpers(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != old {
		t.Fatalf("removed = %v, want only %s", removed, old)
	}
	if got := readLogLines(t, removeLog); len(got) != 1 || got[0] != old {
		t.Fatalf("remove calls = %v", got)
	}

	// A helper another computer may be running is reported as kept.
	t.Setenv("ADOMNIA_FAKE_REMOVE_USED", "1")
	removed, err = m.RemoveInactiveHelpers(t.Context(), id)
	if err != nil || len(removed) != 0 {
		t.Fatalf("removed = %v, %v; a used helper must be kept", removed, err)
	}

	// Unknown connections and connections that never probed a platform are refused.
	_, err = m.RemoveInactiveHelpers(t.Context(), "missing")
	requireCode(t, err, CodeDisconnected)
	m.mu.Lock()
	m.conns["never"] = &entry{profile: fakeProfile(), status: Status{ConnectionID: "never"}, logs: &LogRing{}, sessions: map[string]*remoteSession{}}
	m.mu.Unlock()
	_, err = m.RemoveInactiveHelpers(t.Context(), "never")
	apiErr := requireCode(t, err, CodeDisconnected)
	if !strings.Contains(apiErr.Message, "Connect to this host once") {
		t.Fatalf("message = %q", apiErr.Message)
	}
}

func TestRemoveInactiveHelpersReportsListAndRemoveFailures(t *testing.T) {
	m := newFakeManager(t, "OpenSSH_9.6p1", nil)
	result := fakeConnect(t, m, fakeProfile())
	id := result.Status.ConnectionID
	defer m.Disconnect(id)
	t.Setenv("ADOMNIA_FAKE_DIRS", "0.9.0-abcdef123456")

	t.Setenv("ADOMNIA_FAKE_LIST_EXIT", "1")
	t.Setenv("ADOMNIA_FAKE_LIST_STDERR", "sh: cannot read")
	_, err := m.RemoveInactiveHelpers(t.Context(), id)
	requireCode(t, err, CodePermission)

	t.Setenv("ADOMNIA_FAKE_LIST_EXIT", "")
	t.Setenv("ADOMNIA_FAKE_REMOVE_EXIT", "1")
	t.Setenv("ADOMNIA_FAKE_REMOVE_STDERR", "rm: failed")
	_, err = m.RemoveInactiveHelpers(t.Context(), id)
	requireCode(t, err, CodePermission)
}
