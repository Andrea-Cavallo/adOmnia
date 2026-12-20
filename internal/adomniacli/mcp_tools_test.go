package adomniacli

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/collectionfs"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/mock"
)

func TestMCPToolRegistrySchemasAndUniqueNames(t *testing.T) {
	seen := map[string]bool{}
	for _, tool := range mcpTools() {
		if tool.Name == "" || tool.Title == "" || tool.Description == "" {
			t.Errorf("incomplete tool metadata: %+v", tool)
		}
		if seen[tool.Name] {
			t.Errorf("duplicate tool %s", tool.Name)
		}
		seen[tool.Name] = true
		if tool.InputSchema["type"] != "object" {
			t.Errorf("%s schema type = %v", tool.Name, tool.InputSchema["type"])
		}
		if tool.Annotations == nil {
			t.Errorf("%s missing annotations", tool.Name)
		}
		if !mcpKnownTool(tool.Name) {
			t.Errorf("mcpKnownTool missed %s", tool.Name)
		}
	}
	for _, name := range []string{
		"collection_list_requests", "collection_get_request", "collection_list_environments",
		"mock_status", "project_list_routes", "workspace_read_file", "workspace_write_file",
		"osgi_runtime_start", "broker_prepare", "ide_status",
	} {
		if !seen[name] {
			t.Errorf("expected tool %s to be registered", name)
		}
	}
}

func TestMCPToolReadOnlyAndWriteAnnotations(t *testing.T) {
	byName := map[string]mcpTool{}
	for _, tool := range mcpTools() {
		byName[tool.Name] = tool
	}
	readOnly := []string{"collection_list_requests", "collection_get_request", "collection_list_environments", "mock_status", "workspace_read_file", "workspace_overview", "osgi_runtime"}
	for _, name := range readOnly {
		tool, ok := byName[name]
		if !ok {
			t.Fatalf("missing %s", name)
		}
		if tool.Annotations["readOnlyHint"] != true {
			t.Errorf("%s should be read-only: %v", name, tool.Annotations)
		}
	}
	writes := []string{"workspace_write_file", "osgi_runtime_start", "osgi_runtime_stop", "collection_upsert_request", "collection_delete_request", "collection_set_request_scripts"}
	for _, name := range writes {
		tool, ok := byName[name]
		if !ok {
			t.Fatalf("missing %s", name)
		}
		if tool.Annotations["readOnlyHint"] != false {
			t.Errorf("%s should not be read-only: %v", name, tool.Annotations)
		}
	}
}

func TestMCPCallToolRejectsInvalidArgumentsAndUnknownTools(t *testing.T) {
	server := &mcpServer{}
	if _, err := server.callTool("collection_list_requests", []byte(`{`)); err == nil || !strings.Contains(err.Error(), "invalid arguments") {
		t.Fatalf("invalid JSON = %v", err)
	}
	if _, err := server.callTool("not_a_tool", nil); err == nil || !strings.Contains(err.Error(), "unknown tool") {
		t.Fatalf("unknown tool = %v", err)
	}
	if _, err := server.callTool("mock_start", []byte(`{}`)); err == nil || !strings.Contains(err.Error(), "config is required") {
		t.Fatalf("mock_start without config = %v", err)
	}
}

func TestMCPGetRequestMasksSecrets(t *testing.T) {
	raw := map[string]any{
		"id": "req-secret", "name": "Secret Probe", "type": "request", "method": "GET",
		"url": "http://127.0.0.1/secret",
		"headers": []map[string]any{
			{"id": "h1", "key": "Authorization", "value": "Bearer leaked-token", "enabled": true},
			{"id": "h2", "key": "X-Run", "value": "cli", "enabled": true},
		},
		"auth": map[string]any{"type": "bearer", "token": "super-secret"},
	}
	encoded, err := jsonutil.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "collection")
	collection := collectionfs.Collection{
		ID: "col-secret", Name: "Secret Collection",
		Children: []collectionfs.Node{{ID: "req-secret", Name: "Secret Probe", Type: "request", Raw: encoded}},
	}
	if err := collectionfs.ExportCollection(root, collection, collectionfs.ExportOptions{}); err != nil {
		t.Fatal(err)
	}
	server := &mcpServer{defaultFolder: root}
	text, err := server.getRequest("", "req-secret")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "leaked-token") || strings.Contains(text, "super-secret") {
		t.Fatalf("secret leaked: %s", text)
	}
	if !strings.Contains(text, maskedValue) || !strings.Contains(text, "cli") {
		t.Fatalf("mask or kept header missing: %s", text)
	}
}

func TestMCPListEnvironmentsMasksSecretFlagAndSecretLookingKeys(t *testing.T) {
	root := mcpCollection(t)
	secretEnv := `{"variables":[{"key":"session","value":"plain-but-flagged","enabled":true,"secret":true},{"key":"apiToken","value":"named-secret","enabled":true}]}`
	if err := os.WriteFile(filepath.Join(root, "environments", "secret.json"), []byte(secretEnv), 0o644); err != nil {
		t.Fatal(err)
	}
	server := &mcpServer{defaultFolder: root}
	text, err := server.listEnvironments("")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "plain-but-flagged") || strings.Contains(text, "named-secret") || strings.Contains(text, "s3cr3t") {
		t.Fatalf("environment secrets leaked: %s", text)
	}
	if !strings.Contains(text, maskedValue) || !strings.Contains(text, "http://dev") {
		t.Fatalf("masked listing = %s", text)
	}
}

func TestMCPFolderOfAndEmptyEnvironments(t *testing.T) {
	if folderOf([]string{"Auth", "id-auth", "Login", "id-login"}) != "Auth/Login" {
		t.Fatalf("folderOf names = %q", folderOf([]string{"Auth", "id-auth", "Login", "id-login"}))
	}
	root := exportTestCollection(t, "http://127.0.0.1:1", "200")
	server := &mcpServer{defaultFolder: root}
	envs, err := server.environments("")
	if err != nil {
		t.Fatal(err)
	}
	if len(envs) != 0 {
		t.Fatalf("environments = %+v", envs)
	}
	text, err := server.listRequests("")
	if err != nil || !strings.Contains(text, "req-cli") {
		t.Fatalf("listRequests = %s %v", text, err)
	}
}

func TestMCPMockErrorPath(t *testing.T) {
	server := &mcpServer{mux: http.NewServeMux()}
	mock.RegisterHandlers(server.mux)
	_, err := server.callTool("mock_start", []byte(`{"config":"not-an-object"}`))
	if err == nil {
		t.Fatal("invalid mock config must fail")
	}
}
