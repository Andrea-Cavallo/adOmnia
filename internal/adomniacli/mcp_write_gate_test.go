package adomniacli

import (
	jsonv1 "encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/collectionfs"
)

// F-4f8f9b4434: the collection write tools modify files on disk, so they must
// enforce the same explicit --write opt-in as their sibling write tools.
func TestCollectionWriteToolsRequireWriteGate(t *testing.T) {
	root := exportTestCollection(t, "{{baseUrl}}", "200")
	project := writeMCPProject(t)
	server := &mcpServer{defaultFolder: root, workspace: root} // allowWrite is false

	request := jsonv1.RawMessage(`{"id":"req-gate","method":"GET","url":"/ok"}`)
	if _, err := server.collectionUpsertRequest(root, "", request); err == nil || !strings.Contains(err.Error(), "--write") {
		t.Errorf("collectionUpsertRequest without --write = %v", err)
	}
	pre := "x"
	if _, err := server.collectionSetRequestScripts(root, "req-gate", scriptPatch{Pre: &pre}); err == nil || !strings.Contains(err.Error(), "--write") {
		t.Errorf("collectionSetRequestScripts without --write = %v", err)
	}
	if _, err := server.collectionDeleteRequest(root, "req-gate"); err == nil || !strings.Contains(err.Error(), "--write") {
		t.Errorf("collectionDeleteRequest without --write = %v", err)
	}
	if _, err := server.collectionCreateFromCode(project, filepath.Join(t.TempDir(), "out"), "", ""); err == nil || !strings.Contains(err.Error(), "--write") {
		t.Errorf("collectionCreateFromCode without --write = %v", err)
	}

	// The gate must fire before anything touches disk: the collection is unchanged.
	countRequests := func() int {
		collection, err := collectionfs.ImportCollection(root)
		if err != nil {
			t.Fatal(err)
		}
		return collectionfs.CountRequests(collection.Children)
	}
	before := countRequests()
	server = &mcpServer{defaultFolder: root, workspace: root, allowWrite: true}
	if _, err := server.collectionUpsertRequest(root, "", request); err != nil {
		t.Fatalf("upsert with --write = %v", err)
	}
	if after := countRequests(); after != before+1 {
		t.Fatalf("upsert with --write did not persist the request: before=%d after=%d", before, after)
	}
}

// F-6aceb1dde4: performance_report may save the report to disk only with the
// --write opt-in and only inside the server workspace.
func TestPerformanceReportSaveRequiresWriteAndWorkspaceConfinement(t *testing.T) {
	useStartupProbe(t, `{"startupMs":123}`, nil)
	workspace := t.TempDir()
	outside := t.TempDir()

	// Without --write the save is refused and nothing is created.
	server := &mcpServer{workspace: workspace}
	if _, err := server.performanceReport(perfReportParams{OutputDir: filepath.Join(workspace, "reports")}); err == nil || !strings.Contains(err.Error(), "--write") {
		t.Errorf("save without --write = %v", err)
	}
	if _, err := os.Stat(filepath.Join(workspace, "reports")); !os.IsNotExist(err) {
		t.Errorf("report directory was created without --write: %v", err)
	}

	// With --write but an output directory outside the workspace the save is refused.
	server = &mcpServer{workspace: workspace, allowWrite: true}
	if _, err := server.performanceReport(perfReportParams{OutputDir: outside}); err == nil || !strings.Contains(err.Error(), "outside the workspace") {
		t.Errorf("save outside the workspace = %v", err)
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Errorf("report was written outside the workspace: %v %v", entries, err)
	}

	// With --write and an output directory inside the workspace the report is saved.
	text, err := server.performanceReport(perfReportParams{Title: "Gate Check", OutputDir: filepath.Join(workspace, "reports")})
	if err != nil {
		t.Fatalf("save inside the workspace = %v", err)
	}
	content, savedPath := decodeReport(t, text)
	if savedPath == "" || !strings.HasPrefix(savedPath, workspace) {
		t.Fatalf("savedPath = %q", savedPath)
	}
	if data, err := os.ReadFile(savedPath); err != nil || string(data) != content {
		t.Fatalf("saved report = %v", err)
	}
}

// F-ea8219c60e: broker_save persists the connection in the desktop app (and its
// Vault), so it must enforce the --write opt-in. broker_prepare only fills a
// draft and stays ungated; the gate returns before the app lane is touched.
func TestBrokerSaveRequiresWriteGate(t *testing.T) {
	args := []byte(`{"name":"Payments","brokers":["127.0.0.1:1"]}`)
	server := &mcpServer{} // allowWrite is false
	if _, err := server.callBrokerTool("broker_save", args); err == nil || !strings.Contains(err.Error(), "--write") {
		t.Errorf("broker_save without --write = %v", err)
	}
}

// Every tool that writes, generates load or changes a broker must refuse on a read-only server, before
// it validates arguments or opens a connection.
func TestReadOnlyServerRefusesLoadAndBrokerWrites(t *testing.T) {
	server := &mcpServer{}
	for name := range writeGatedTools {
		if !mcpKnownTool(name) {
			t.Errorf("%s is gated but not a tool", name)
		}
		if _, err := server.callTool(name, []byte(`{}`)); err == nil || !strings.Contains(err.Error(), "--write") {
			t.Errorf("%s without --write = %v", name, err)
		}
	}
	if _, err := server.stressRun("plan.stress.json"); err == nil || !strings.Contains(err.Error(), "--write") {
		t.Errorf("performance_report stress without --write = %v", err)
	}
}

func TestReadOnlyFlagWinsOverWriteAndEnvironment(t *testing.T) {
	t.Setenv("ADOMNIA_MCP_WRITE", "1")
	input := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"loadtest_prepare","arguments":{}}}` + "\n"
	var out, errOut strings.Builder
	if code := MCP([]string{"mcp", "--write", "--read-only"}, strings.NewReader(input), &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "writing is disabled") {
		t.Fatalf("--read-only did not win: %s", out.String())
	}
}

func TestDraftToolsValidateBeforeReachingTheApp(t *testing.T) {
	server := &mcpServer{allowWrite: true}
	if _, err := server.callTool("database_prepare", []byte(`{"name":"x","driver":"access","port":1}`)); err == nil || !strings.Contains(err.Error(), "driver must be") {
		t.Errorf("unknown driver = %v", err)
	}
	if _, err := server.callTool("database_prepare", []byte(`{"name":"x","driver":"postgres","port":1,"password":"s"}`)); err == nil || !strings.Contains(err.Error(), "not accepted") {
		t.Errorf("password = %v", err)
	}
	if _, err := server.callTool("docker_lab_logs", []byte(`{"project":"--help"}`)); err == nil || !strings.Contains(err.Error(), "not a Docker Lab") {
		t.Errorf("foreign project = %v", err)
	}
}
