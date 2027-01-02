package rust

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
)

// requireToolsVariable trasforma i salti per tool mancante in fallimenti: la imposta il job CI
// `rust-tools`, dove ogni tool è installato e un test reale saltato nasconderebbe un'installazione rotta.
const requireToolsVariable = "ADOMNIA_TEST_REQUIRE_TOOLS"

// toolGate è la parte di testing.TB che serve qui, così il comportamento si prova con un finto.
type toolGate interface {
	Helper()
	Skip(args ...any)
	Fatal(args ...any)
}

// skipMissingTool salta un test reale a cui manca un tool, o lo fa fallire se i tool sono obbligatori.
// Non va usata per i salti dovuti alla piattaforma.
func skipMissingTool(t toolGate, reason string) {
	t.Helper()
	if os.Getenv(requireToolsVariable) != "" {
		t.Fatal(requireToolsVariable + " is set: " + reason)
		return
	}
	t.Skip(reason)
}

type recordingGate struct{ skipped, failed string }

func (*recordingGate) Helper()             {}
func (g *recordingGate) Skip(args ...any)  { g.skipped = fmt.Sprint(args...) }
func (g *recordingGate) Fatal(args ...any) { g.failed = fmt.Sprint(args...) }

func TestSkipMissingTool(t *testing.T) {
	cases := []struct {
		name, required, skipped, failed string
	}{
		{name: "optional tools skip", skipped: "cargo is not installed"},
		{name: "required tools fail", required: "1", failed: requireToolsVariable + " is set: cargo is not installed"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv(requireToolsVariable, testCase.required)
			gate := &recordingGate{}
			skipMissingTool(gate, "cargo is not installed")
			if gate.skipped != testCase.skipped || gate.failed != testCase.failed {
				t.Fatalf("skipped = %q, failed = %q", gate.skipped, gate.failed)
			}
		})
	}
}

// TestCIInstallPinnedCodeLLDB esegue il piano di installazione dell'app (stessa versione, URL e
// SHA-256 di codelldb.go) nella cartella ADOMNIA_TEST_TOOLS. Opt-in: la usa il job CI `rust-tools`.
func TestCIInstallPinnedCodeLLDB(t *testing.T) {
	if os.Getenv("ADOMNIA_TEST_INSTALL_CODELLDB") == "" {
		t.Skip("ADOMNIA_TEST_INSTALL_CODELLDB is not set: this test downloads CodeLLDB")
	}
	toolsRoot := os.Getenv("ADOMNIA_TEST_TOOLS")
	if toolsRoot == "" {
		t.Fatal("ADOMNIA_TEST_TOOLS must name the folder to install CodeLLDB into")
	}
	plan, err := CodeLLDBInstallPlan(toolsRoot)
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.Prepare(); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(plan.Executable, plan.Arguments...)
	command.Dir = plan.Directory
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("the CodeLLDB install failed: %v\n%s", err, output)
	}
	if err := verifyManagedCodeLLDB(toolsRoot); err != nil {
		t.Fatal(err)
	}
}
