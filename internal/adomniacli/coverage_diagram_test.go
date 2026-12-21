package adomniacli

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/diagrams"
)

func covCLIBasicAnalysis() diagrams.WorkspaceAnalysis {
	return diagrams.WorkspaceAnalysis{
		Root: "/ws", Fingerprint: "fp", Languages: []string{"java"}, Stats: map[string]int{"service": 2, "function": 3},
		Problems: []string{"minor issue"}, Truncated: true,
		Links: []diagrams.WorkspaceLink{{From: "svc1", To: "fn1", Kind: "calls"}, {From: "fn1", To: "fn2", Kind: "calls"}},
		Entities: []diagrams.WorkspaceEntity{
			{ID: "svc:payments", Kind: diagrams.EntityService, Label: "Payments API", File: "Payment.java", Line: 1, Language: "java"},
			{ID: "svc:ledger", Kind: diagrams.EntityService, Label: "Ledger", File: "Ledger.java", Line: 1, Language: "java"},
			{ID: "fn:pay", Kind: diagrams.EntityFunction, Label: "payOrder", File: "Payment.java", Line: 10, Service: "svc:payments", Language: "java"},
			{ID: "fn:refund", Kind: diagrams.EntityFunction, Label: "refund", File: "Payment.java", Line: 20, Service: "svc:payments", Language: "java"},
			{ID: "fn:other", Kind: diagrams.EntityFunction, Label: "other", File: "Other.java", Line: 5, Language: "java"},
		},
	}
}

func TestCovCLIDiagramOverviewAndFindDirect(t *testing.T) {
	analysis := covCLIBasicAnalysis()
	overview := diagramOverview(analysis, []string{"java", "xml"}, 1)
	if overview["root"] != "/ws" || overview["fingerprint"] != "fp" || overview["links"] != 2 || overview["truncated"] != true {
		t.Fatalf("overview = %#v", overview)
	}
	if adapters, ok := overview["adapters"].([]string); !ok || len(adapters) != 2 {
		t.Fatalf("adapters = %#v", overview["adapters"])
	}
	kinds, ok := overview["kinds"].([]string)
	if !ok || len(kinds) != 2 || kinds[0] != "function" || kinds[1] != "service" {
		t.Fatalf("kinds = %#v", overview["kinds"])
	}
	byKind, ok := overview["entitiesByKind"].(map[string][]map[string]any)
	if !ok || len(byKind["function"]) != 1 || len(byKind["service"]) != 1 {
		t.Fatalf("entitiesByKind = %#v", overview["entitiesByKind"])
	}
	services, ok := overview["services"].(map[string]map[string]any)
	if !ok || len(services) != 2 || services["svc:payments"]["label"] != "Payments API" {
		t.Fatalf("services = %#v", overview["services"])
	}
	// When the limit is larger than the entity count all entities are listed.
	all := diagramOverview(analysis, nil, 20)
	if len(all["entitiesByKind"].(map[string][]map[string]any)["function"]) != 3 {
		t.Fatalf("full overview truncated functions: %#v", all["entitiesByKind"])
	}

	// diagramFind matches label, id and file case-insensitively.
	found := diagramFind(analysis, "PAY", nil, 0)
	hits := found["hits"].([]map[string]any)
	if len(hits) != 3 || found["total"] != 3 || found["truncated"] != false {
		t.Fatalf("find pay = %#v", found)
	}
	if found := diagramFind(analysis, "fn:refund", nil, 0); found["total"] != 1 {
		t.Fatalf("find by id = %#v", found)
	}
	if found := diagramFind(analysis, "other.java", nil, 0); found["total"] != 1 {
		t.Fatalf("find by file = %#v", found)
	}
	filtered := diagramFind(analysis, "", []string{" Service "}, 0)
	if filtered["total"] != 2 {
		t.Fatalf("kind filter = %#v", filtered)
	}
	limited := diagramFind(analysis, "pay", nil, 1)
	if limited["total"] != 1 || limited["truncated"] != true || len(limited["hits"].([]map[string]any)) != 1 {
		t.Fatalf("limited find = %#v", limited)
	}
	if clamped := diagramFind(analysis, "pay", nil, 500); clamped["truncated"] != false || clamped["total"] != 3 {
		t.Fatalf("clamped find = %#v", clamped)
	}
	empty := diagramFind(analysis, "does-not-exist", nil, -3)
	if empty["total"] != 0 || empty["truncated"] != false {
		t.Fatalf("empty find = %#v", empty)
	}
}

func TestCovCLIDiagramMarkdownAndResult(t *testing.T) {
	root := t.TempDir()
	server := &mcpServer{workspace: root, allowWrite: true}
	// Direct markdown text without output returns the blueprint and a hint.
	text, err := server.callDiagramTool("diagram_from_markdown", []byte(`{"markdown":"# Demo\n## Services\n- API\nAPI -> DB: query\n"}`))
	if err != nil || !strings.Contains(text, "blueprint") || !strings.Contains(text, "hint") {
		t.Fatalf("markdown result = %s %v", text, err)
	}
	// Both markdown and path missing.
	if _, err := server.callDiagramTool("diagram_from_markdown", []byte(`{}`)); err == nil || !strings.Contains(err.Error(), "markdown or path is required") {
		t.Fatalf("empty markdown = %v", err)
	}
	// Path traversal, missing file, too large and read error.
	if _, err := server.callDiagramTool("diagram_from_markdown", []byte(`{"path":"../escape.md"}`)); err == nil {
		t.Fatal("path escape must fail")
	}
	if _, err := server.callDiagramTool("diagram_from_markdown", []byte(`{"path":"missing.md"}`)); err == nil || !strings.Contains(err.Error(), "read missing.md") {
		t.Fatalf("missing path = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "big.md"), make([]byte, diagrams.MaxMarkdownBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := server.callDiagramTool("diagram_from_markdown", []byte(`{"path":"big.md"}`)); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("oversized markdown = %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "dir.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := server.callDiagramTool("diagram_from_markdown", []byte(`{"path":"dir.md"}`)); err == nil || !strings.Contains(err.Error(), "read dir.md") {
		t.Fatalf("directory markdown = %v", err)
	}
	// Oversized inline markdown is rejected by FromMarkdown.
	oversized, _ := json.Marshal(map[string]string{"markdown": strings.Repeat("x", diagrams.MaxMarkdownBytes+1)})
	if _, err := server.callDiagramTool("diagram_from_markdown", oversized); err == nil || !strings.Contains(err.Error(), "limit is") {
		t.Fatalf("oversized inline markdown = %v", err)
	}

	// diagram_create validation and write paths.
	if _, err := server.callDiagramTool("diagram_create", []byte(`{}`)); err == nil || !strings.Contains(err.Error(), "diagram is required") {
		t.Fatalf("create missing diagram = %v", err)
	}
	if _, err := server.callDiagramTool("diagram_create", []byte(`{"diagram":"nope"}`)); err == nil || !strings.Contains(err.Error(), "invalid diagram") {
		t.Fatalf("create invalid diagram JSON = %v", err)
	}
	if _, err := server.callDiagramTool("diagram_create", []byte(`{"diagram":{"nodes":[{"key":"a","shape":"service","label":"A"},{"key":"a","shape":"service","label":"B"}]}}`)); err == nil {
		t.Fatal("duplicate node keys must fail validation")
	}
	text, err = server.callDiagramTool("diagram_create", []byte(`{"diagram":{"name":"Orders","nodes":[{"key":"a","shape":"service","label":"A"}],"links":[]}}`))
	if err != nil || !strings.Contains(text, "hint") {
		t.Fatalf("create without output = %s %v", text, err)
	}
	text, err = server.callDiagramTool("diagram_create", []byte(`{"diagram":{"name":"Orders","nodes":[{"key":"a","shape":"service","label":"A"}],"links":[]},"output":"default"}`))
	if err != nil || !strings.Contains(text, "orders.adomnia-diagram.json") {
		t.Fatalf("create with default output = %s %v", text, err)
	}
	if _, err := os.Stat(filepath.Join(root, "diagrams", "orders.adomnia-diagram.json")); err != nil {
		t.Fatalf("diagram file missing: %v", err)
	}
	text, err = server.callDiagramTool("diagram_create", []byte(`{"diagram":{"name":"Custom","nodes":[{"key":"a","shape":"service","label":"A"}],"links":[]},"output":"nested/custom.json"}`))
	if err != nil || !strings.Contains(text, "nested") {
		t.Fatalf("create custom output = %s %v", text, err)
	}
	if _, err := server.callDiagramTool("diagram_create", []byte(`{"diagram":{"nodes":[{"key":"a","shape":"service","label":"A"}]},"output":"../outside.json"}`)); err == nil {
		t.Fatal("output escape must fail")
	}
	// A file blocking the output directory makes MkdirAll fail.
	if err := os.WriteFile(filepath.Join(root, "blocked"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := server.callDiagramTool("diagram_create", []byte(`{"diagram":{"nodes":[{"key":"a","shape":"service","label":"A"}]},"output":"blocked/x.json"}`)); err == nil || !strings.Contains(err.Error(), "create") {
		t.Fatalf("blocked output dir = %v", err)
	}
	// Write requires --write and a valid workspace.
	readOnly := &mcpServer{workspace: root}
	if _, err := readOnly.callDiagramTool("diagram_create", []byte(`{"diagram":{"nodes":[{"key":"a","shape":"service","label":"A"}]},"output":"x.json"}`)); err == nil || !strings.Contains(err.Error(), "--write") {
		t.Fatalf("output without write = %v", err)
	}
	missingWorkspace := &mcpServer{workspace: filepath.Join(root, "missing"), allowWrite: true}
	if _, err := missingWorkspace.callDiagramTool("diagram_create", []byte(`{"diagram":{"nodes":[{"key":"a","shape":"service","label":"A"}]},"output":"x.json"}`)); err == nil {
		t.Fatal("output in missing workspace must fail")
	}
	// Invalid arguments and unknown tool.
	if _, err := server.callDiagramTool("diagram_create", []byte(`{`)); err == nil || !strings.Contains(err.Error(), "invalid arguments") {
		t.Fatalf("invalid args = %v", err)
	}
	if _, err := server.callDiagramTool("diagram_nope", []byte(`{}`)); err == nil || !strings.Contains(err.Error(), "unknown tool") {
		t.Fatalf("unknown diagram tool = %v", err)
	}
}

func TestCovCLIDiagramWorkspaceTools(t *testing.T) {
	root := t.TempDir()
	server := &mcpServer{workspace: root}
	text, err := server.callDiagramTool("diagram_workspace_overview", []byte(`{"limit":500}`))
	if err != nil || !strings.Contains(text, "entitiesByKind") || !strings.Contains(text, "kinds") {
		t.Fatalf("workspace overview = %s %v", text, err)
	}
	text, err = server.callDiagramTool("diagram_workspace_overview", []byte(`{"refresh":true,"limit":0}`))
	if err != nil || !strings.Contains(text, "adapters") {
		t.Fatalf("workspace overview refresh = %s %v", text, err)
	}
	text, err = server.callDiagramTool("diagram_find_entity", []byte(`{"query":"anything","kinds":["service"],"limit":1}`))
	if err != nil || !strings.Contains(text, "hits") || !strings.Contains(text, "truncated") {
		t.Fatalf("find entity = %s %v", text, err)
	}
	if _, err := server.callDiagramTool("diagram_workspace_overview", []byte(`{"workspace":"/definitely/missing/adomnia"}`)); err == nil {
		t.Fatal("workspace overview with missing workspace must fail")
	}
	if _, err := server.callDiagramTool("diagram_find_entity", []byte(`{"workspace":"/definitely/missing/adomnia"}`)); err == nil {
		t.Fatal("find entity with missing workspace must fail")
	}
}
