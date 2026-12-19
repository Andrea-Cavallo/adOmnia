package claudecode

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/milk"
	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
)

// Il binario dei test fa anche da finto aws/npm/npx: copiato nel PATH, con
// CLAUDECODE_FAKE_TOOL=1 risponde come lo strumento senza toccare la rete.
const (
	envFakeTool  = "CLAUDECODE_FAKE_TOOL"
	envFakeFail  = "CLAUDECODE_FAKE_FAIL"   // "1": output di errore ed exit 1
	envFakeNoBin = "CLAUDECODE_FAKE_NO_BIN" // "1": npm install non crea l'eseguibile; "cmd": crea solo il .cmd
)

func TestMain(m *testing.M) {
	if os.Getenv(envFakeTool) == "1" {
		os.Exit(fakeTool(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func fakeTool(args []string) int {
	if os.Getenv(envFakeFail) == "1" {
		fmt.Println("npm ERR! network ANTHROPIC_API_KEY=sk-ant-secret unreachable")
		return 1
	}
	if len(args) >= 3 && args[0] == "install" && args[1] == "--prefix" {
		bin := filepath.Join(args[2], "node_modules", ".bin")
		if err := os.MkdirAll(bin, 0o700); err != nil {
			return 1
		}
		name := "claude-agent-acp"
		switch os.Getenv(envFakeNoBin) {
		case "1":
			return 0
		case "cmd":
			name += ".cmd"
		}
		if err := os.WriteFile(filepath.Join(bin, name), []byte("adapter"), 0o700); err != nil {
			return 1
		}
		return 0
	}
	if len(args) >= 2 && args[0] == "sts" {
		fmt.Print(`{"Account":"123"}`)
	}
	return 0
}

// fakeTools mette nel PATH (e solo lì) copie del binario dei test con i nomi dati.
func fakeTools(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		copyExecutable(t, self, filepath.Join(dir, executable(name)))
	}
	t.Setenv("PATH", dir)
	t.Setenv(envFakeTool, "1")
	return dir
}

func executable(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func copyExecutable(t *testing.T, from, to string) {
	t.Helper()
	src, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }() // sola lettura
	dst, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close() // conta l'errore della copia
		t.Fatal(err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
}

// isolateHome punta config di Claude Code e cache utente in cartelle temporanee.
func isolateHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOCALAPPDATA", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	return home
}

// offline blocca ogni connessione non locale: Diagnose non deve uscire dalla macchina.
func offline(t *testing.T) {
	t.Helper()
	netpolicy.Configure(t.TempDir())
	if _, err := netpolicy.Save(netpolicy.Settings{Offline: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { netpolicy.Configure(t.TempDir()) })
}

func noAdapterDirs(t *testing.T) {
	t.Helper()
	previous := adapterDirs
	adapterDirs = func() []string { return nil }
	t.Cleanup(func() { adapterDirs = previous })
}

func TestProbeOfflineAdapterFollowsTheExitCode(t *testing.T) {
	dir := fakeTools(t, "npx")
	npx := filepath.Join(dir, executable("npx"))
	if !probeOfflineAdapter(npx) {
		t.Fatal("a cached adapter must be reported available")
	}
	t.Setenv(envFakeFail, "1")
	if probeOfflineAdapter(npx) {
		t.Fatal("a failing npx must report the adapter missing")
	}
}

func TestAgentEnvironmentForwardsProxyAndCA(t *testing.T) {
	netpolicy.Configure(t.TempDir())
	t.Setenv("HTTPS_PROXY", "")
	t.Setenv("HTTP_PROXY", "http://proxy.corp:3128")
	t.Setenv("SSL_CERT_FILE", "/certs/corp.pem")
	t.Setenv("NODE_EXTRA_CA_CERTS", "")
	env := agentEnvironment()
	for name, want := range map[string]string{
		"NPM_CONFIG_PROXY": "http://proxy.corp:3128", "NPM_CONFIG_HTTPS_PROXY": "http://proxy.corp:3128",
		"NPM_CONFIG_CAFILE": "/certs/corp.pem", "NODE_EXTRA_CA_CERTS": "/certs/corp.pem",
	} {
		if got := envValue(env, name); got != want {
			t.Fatalf("%s = %q, want %q", name, got, want)
		}
	}
	// Un NODE_EXTRA_CA_CERTS scelto dall'utente resta.
	t.Setenv("NODE_EXTRA_CA_CERTS", "/certs/mine.pem")
	if got := envValue(agentEnvironment(), "NODE_EXTRA_CA_CERTS"); got != "/certs/mine.pem" {
		t.Fatalf("NODE_EXTRA_CA_CERTS overwritten: %q", got)
	}
}

func TestAgentDescribesClaudeCode(t *testing.T) {
	agent := Agent()
	if agent.Name != "Claude Code" || agent.Resolve == nil || !agent.ProjectScoped {
		t.Fatalf("agent: %+v", agent)
	}
}

func TestResolveReportsAMissingAdapter(t *testing.T) {
	noAdapterDirs(t)
	t.Setenv("PATH", t.TempDir())
	if _, err := resolve(milk.Settings{}, t.TempDir()); err == nil {
		t.Fatal("expected the adapter to be reported missing")
	}
}

func TestResolveCanIgnoreTheAPIKey(t *testing.T) {
	isolateHome(t)
	adapter := filepath.Join(t.TempDir(), "claude-agent-acp")
	if err := os.WriteFile(adapter, []byte("x"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	t.Setenv(apiKeyVar, "sk-ant-test")
	launch, err := resolve(milk.Settings{BinaryPath: adapter, IgnoreAPIKey: true, ExtraArgs: []string{"--debug"}}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if envValue(launch.Env, apiKeyVar) != "" {
		t.Fatal("the API key must be removed when ignored")
	}
	if launch.Args[len(launch.Args)-1] != "--debug" || launch.Key == "" {
		t.Fatalf("launch: %+v", launch)
	}
}

func TestDiagnoseReportsAdapterRegistryAndBedrock(t *testing.T) {
	isolateHome(t)
	offline(t)
	noAdapterDirs(t)
	fakeTools(t, "aws", "npx")
	previous := offlineAdapterProbe
	offlineAdapterProbe = func(string) bool { return true }
	t.Cleanup(func() { offlineAdapterProbe = previous })

	lastLog := []string{"stdout: ignored"}
	for i := range 25 {
		lastLog = append(lastLog, fmt.Sprintf("stderr: line %d", i))
	}
	settings := milk.Settings{Env: map[string]string{"CLAUDE_CODE_USE_BEDROCK": "1", "HTTPS_PROXY": "http://user:pw@proxy.corp:8080"}}
	diagnosis := Diagnose(context.Background(), t.TempDir(), settings, lastLog)

	if diagnosis.Proxy != "http://proxy.corp:8080" {
		t.Fatalf("proxy must show only the host: %q", diagnosis.Proxy)
	}
	if diagnosis.Paths["aws"] == "" || diagnosis.Paths["npx"] == "" || diagnosis.Paths["node"] != "" {
		t.Fatalf("paths: %v", diagnosis.Paths)
	}
	if len(diagnosis.Arguments) == 0 || diagnosis.Arguments[len(diagnosis.Arguments)-1] != AdapterPackage {
		t.Fatalf("npx launch: %q %v", diagnosis.Command, diagnosis.Arguments)
	}
	steps := stepsByName(diagnosis)
	if steps["Adapter"].Status != "ok" || steps["npm registry"].Status != "error" || steps["AWS Bedrock identity"].Status != "ok" {
		t.Fatalf("steps: %+v", diagnosis.Steps)
	}
	if len(diagnosis.LastStderr) != 20 || diagnosis.LastStderr[19] != "stderr: line 24" {
		t.Fatalf("last stderr: %v", diagnosis.LastStderr)
	}

	t.Setenv(envFakeFail, "1")
	diagnosis = Diagnose(context.Background(), t.TempDir(), settings, nil)
	step := stepsByName(diagnosis)["AWS Bedrock identity"]
	if step.Status != "error" || strings.Contains(step.Detail, "sk-ant-secret") {
		t.Fatalf("aws failure must be reported redacted: %+v", step)
	}
}

func TestDiagnoseWithoutTools(t *testing.T) {
	isolateHome(t)
	offline(t)
	noAdapterDirs(t)
	t.Setenv("PATH", t.TempDir())
	root := t.TempDir()
	writeSettings(t, filepath.Join(root, ".claude", "settings.json"), `{"env":{"CLAUDE_CODE_USE_BEDROCK":true}}`)

	diagnosis := Diagnose(context.Background(), root, milk.Settings{}, nil)
	steps := stepsByName(diagnosis)
	if steps["Adapter"].Status != "error" || steps["AWS Bedrock identity"].Detail != "aws CLI not found" {
		t.Fatalf("steps: %+v", diagnosis.Steps)
	}
	if len(diagnosis.Paths) != 0 {
		t.Fatalf("no tool should be found: %v", diagnosis.Paths)
	}
}

func stepsByName(diagnosis Diagnosis) map[string]DiagnosticStep {
	steps := map[string]DiagnosticStep{}
	for _, step := range diagnosis.Steps {
		steps[step.Name] = step
	}
	return steps
}

func TestInstallAdapter(t *testing.T) {
	cases := []struct {
		name, noBin, fail string
		wantErr           string
		wantSuffix        string
	}{
		{name: "installed", wantSuffix: "claude-agent-acp"},
		{name: "cmd shim", noBin: "cmd", wantSuffix: "claude-agent-acp.cmd"},
		{name: "no executable", noBin: "1", wantErr: "executable was not found"},
		{name: "npm fails", fail: "1", wantErr: "adapter install failed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			isolateHome(t)
			fakeTools(t, "npm")
			t.Setenv(envFakeNoBin, c.noBin)
			t.Setenv(envFakeFail, c.fail)
			binary, err := InstallAdapter(context.Background())
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("want %q, got %v", c.wantErr, err)
				}
				if strings.Contains(err.Error(), "sk-ant-secret") {
					t.Fatalf("secret leaked: %v", err)
				}
				return
			}
			if err != nil || !strings.HasSuffix(binary, c.wantSuffix) {
				t.Fatalf("binary %q, err %v", binary, err)
			}
		})
	}
}

func TestInstallAdapterNeedsNpm(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := InstallAdapter(context.Background()); err == nil {
		t.Fatal("expected npm to be reported missing")
	}
}
