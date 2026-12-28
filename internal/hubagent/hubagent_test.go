package hubagent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func specByID(t *testing.T, id string) spec {
	t.Helper()
	index := slices.IndexFunc(specs, func(s spec) bool { return s.id == id })
	if index < 0 {
		t.Fatalf("no spec %q", id)
	}
	return specs[index]
}

func TestNewPlanRefusesAgentsOutsideTheAllowlist(t *testing.T) {
	for _, id := range []string{"", "bash", `C:\Windows\System32\cmd.exe`, "claude --dangerously"} {
		if _, err := NewPlan(id, "adomnia", t.TempDir(), t.TempDir(), false); err == nil || !strings.Contains(err.Error(), "unknown agent") {
			t.Errorf("NewPlan(%q) = %v", id, err)
		}
	}
}

func TestPlanIsReadOnlyUnlessWriteIsAsked(t *testing.T) {
	for _, id := range []string{"claude", "codex"} {
		for _, write := range []bool{false, true} {
			plan, err := specByID(t, id).plan("/bin/"+id, "/opt/ad omnia", "/work/it's", t.TempDir(), write)
			if err != nil {
				t.Fatal(err)
			}
			launch := strings.Join(plan.Arguments, " ")
			if strings.Contains(launch, "--write") != write || strings.Contains(launch, "--read-only") == write {
				t.Errorf("%s write=%v runs %s", id, write, launch)
			}
			if !strings.Contains(launch, "--workspace") || plan.Command == "" || plan.Config == "" {
				t.Errorf("%s plan is incomplete: %+v", id, plan)
			}
		}
	}
}

func TestBatchShimsNeverReceiveShellMetacharacters(t *testing.T) {
	codex := specByID(t, "codex")
	if _, err := codex.plan(`C:\npm\codex.cmd`, `C:\adomnia.exe`, `C:\work\a&calc`, t.TempDir(), false); err == nil {
		t.Error("a workspace with & reached a .cmd shim")
	}
	if _, err := codex.plan(`C:\npm\codex.cmd`, `C:\adomnia.exe`, `C:\work\my app`, t.TempDir(), false); err != nil {
		t.Errorf("a plain path was refused: %v", err)
	}
}

// Every agent can be planned, and none starts with write access that was not asked for.
func TestEveryAgentPlansItsAccess(t *testing.T) {
	seen := map[string]bool{}
	for _, agent := range specs {
		if seen[agent.id] || len(agent.commands) == 0 || (agent.wire == nil) == (agent.setup == nil) {
			t.Errorf("%s: duplicate or incomplete entry", agent.id)
		}
		seen[agent.id] = true
		if agent.id == "opencode" { // asks the executable for its version
			continue
		}
		for _, write := range []bool{false, true} {
			folder := t.TempDir()
			plan, err := agent.plan("/bin/x", "/opt/adomnia", "/work/app", folder, write)
			if err != nil {
				t.Fatalf("%s: %v", agent.id, err)
			}
			if strings.Contains(plan.Config, "--write") != write || strings.Contains(plan.Config, "--read-only") == write {
				t.Errorf("%s write=%v receives %s", agent.id, write, plan.Config)
			}
			if plan.Connected != (agent.wire != nil) {
				t.Errorf("%s connected=%v", agent.id, plan.Connected)
			}
			if !plan.Connected && strings.Contains(plan.Config, "--workspace") {
				t.Errorf("%s: a permanent configuration is tied to one project", agent.id)
			}
		}
	}
}

// npm shims cannot receive JSON, so these agents get a file: it must exist and hold the configuration.
func TestSessionFilesReachBatchShims(t *testing.T) {
	for _, id := range []string{"copilot", "amp", "qwen", "pi"} {
		folder := t.TempDir()
		plan, err := specByID(t, id).plan(`C:\npm\x.cmd`, `C:\ad omnia\adomnia.exe`, `C:\work\my app`, folder, false)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		path := strings.TrimPrefix(plan.Arguments[len(plan.Arguments)-1], "@")
		data, err := os.ReadFile(path)
		if err != nil || string(data) != plan.Config || filepath.Dir(path) != folder {
			t.Errorf("%s: session file %s: %v", id, path, err)
		}
	}
}

func TestMilkSetupKeepsPathsWithSpacesWhole(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MILK_CONFIG_ROOT", root)
	if err := os.WriteFile(filepath.Join(root, "config.json"), []byte(`{"agent":"local"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	plain, err := milkSetup([]string{"/opt/adomnia", "mcp", "--read-only"})
	if err != nil || !strings.Contains(plain, "args=mcp,--read-only") || !strings.HasSuffix(plain, "assign adomnia local") {
		t.Errorf("plain = %s, %v", plain, err)
	}
	spaced, err := milkSetup([]string{"/opt/ad omnia", "mcp", "--read-only"})
	if err != nil || strings.Contains(spaced, "mcp add") || !strings.Contains(spaced, `"/opt/ad omnia"`) {
		t.Errorf("spaced = %s, %v", spaced, err)
	}
}

func TestCommandLineQuotesForEachShell(t *testing.T) {
	plan := Plan{Executable: `C:\Program Files\x.exe`, Arguments: []string{"-c", "a='b'"}}
	if got := commandLine("windows", plan); got != `& 'C:\Program Files\x.exe' -c 'a=''b'''` {
		t.Errorf("windows = %s", got)
	}
	plan = Plan{Executable: "/bin/x", Arguments: []string{"a='b'"}, Environment: map[string]string{"V": "1 2"}}
	if got := commandLine("linux", plan); got != `V='1 2' /bin/x 'a='\''b'\'''` {
		t.Errorf("linux = %s", got)
	}
}

func TestMajorVersion(t *testing.T) {
	for version, want := range map[string]int{"opencode v2.1.3": 2, "1.0.5": 1, "": 0, "dev": 0} {
		if got := majorVersion(version); got != want {
			t.Errorf("majorVersion(%q) = %d", version, got)
		}
	}
}
