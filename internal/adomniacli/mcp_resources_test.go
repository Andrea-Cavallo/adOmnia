package adomniacli

import (
	"strings"
	"testing"
)

func TestMCPResourceTemplatesAndPromptCatalog(t *testing.T) {
	templates := mcpResourceTemplates()
	if len(templates) != 2 {
		t.Fatalf("templates = %d", len(templates))
	}
	if templates[0]["uriTemplate"] != mcpRequestPrefix+"{id}" || templates[1]["uriTemplate"] != mcpEnvironmentPref+"{name}" {
		t.Fatalf("templates = %v", templates)
	}
	prompts := mcpPrompts()
	if len(prompts) != 5 {
		t.Fatalf("prompts = %d", len(prompts))
	}
	required := map[string][]string{
		"create_collection_from_code": {"project"},
		"configure_environment":       {"name", "variables"},
		"test_endpoint":               {"request"},
		"mock_dependency":             {"method", "path"},
	}
	for _, prompt := range prompts {
		if prompt.Title == "" || prompt.Description == "" {
			t.Errorf("incomplete prompt %s", prompt.Name)
		}
		want := required[prompt.Name]
		got := []string{}
		for _, arg := range prompt.Arguments {
			if arg.Required {
				got = append(got, arg.Name)
			}
		}
		if strings.Join(got, ",") != strings.Join(want, ",") && prompt.Name != "run_collection_report" {
			t.Errorf("%s required = %v, want %v", prompt.Name, got, want)
		}
	}
}

func TestMCPResourcesReadMasksSecretsAndRejectsBadURIs(t *testing.T) {
	root := mcpCollection(t)
	server := &mcpServer{defaultFolder: root}

	text, err := server.readResource(mcpEnvironmentPref + "dev")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "s3cr3t") || !strings.Contains(text, maskedValue) {
		t.Fatalf("environment resource leaked a secret: %s", text)
	}

	if _, err := server.readResource(mcpRequestPrefix + "%zz"); err == nil || !strings.Contains(err.Error(), "bad resource uri") {
		t.Fatalf("bad request uri = %v", err)
	}
	if _, err := server.readResource(mcpEnvironmentPref + "%zz"); err == nil || !strings.Contains(err.Error(), "bad resource uri") {
		t.Fatalf("bad environment uri = %v", err)
	}
	if _, err := server.readResource("adomnia://other"); err == nil || !strings.Contains(err.Error(), "unknown resource") {
		t.Fatalf("unknown resource = %v", err)
	}

	if _, mcpErr := server.resourcesRead([]byte(`{`)); mcpErr == nil || mcpErr.Code != rpcInvalidParams {
		t.Fatalf("invalid read params = %+v", mcpErr)
	}
	if _, mcpErr := server.resourcesRead([]byte(`{}`)); mcpErr == nil {
		t.Fatal("missing uri must fail")
	}
}

func TestMCPPromptsGetDefaultsAndRequiredArguments(t *testing.T) {
	server := &mcpServer{}
	if _, mcpErr := server.promptsGet([]byte(`{`)); mcpErr == nil || mcpErr.Code != rpcInvalidParams {
		t.Fatalf("invalid prompt params = %+v", mcpErr)
	}
	if text := promptText("create_collection_from_code", map[string]string{"project": "/src/api"}); !strings.Contains(text, "{{baseUrl}}") {
		t.Fatalf("default baseUrl missing: %s", text)
	}
	if text := promptText("test_endpoint", map[string]string{"request": "req-1"}); strings.Contains(text, "environment") {
		t.Fatalf("empty env must not add a clause: %s", text)
	}
	if text := promptText("run_collection_report", map[string]string{"env": "dev"}); !strings.Contains(text, `"dev"`) {
		t.Fatalf("env clause missing: %s", text)
	}
	if text := promptText("mock_dependency", map[string]string{"method": "put", "path": "/v1"}); !strings.Contains(text, "PUT /v1 answering 200") {
		t.Fatalf("default mock status = %s", text)
	}

	result, mcpErr := server.promptsGet([]byte(`{"name":"configure_environment","arguments":{"name":"dev"}}`))
	if mcpErr == nil || !strings.Contains(mcpErr.Message, "variables") {
		t.Fatalf("missing variables = %+v %+v", result, mcpErr)
	}
}

func TestMCPResourcesListWithoutCollectionIsSummaryOnly(t *testing.T) {
	server := &mcpServer{defaultFolder: t.TempDir()}
	listed, mcpErr := server.resourcesList(nil)
	if mcpErr != nil {
		t.Fatal(mcpErr)
	}
	resources := listed.(map[string]any)["resources"].([]mcpResource)
	if len(resources) != 1 || resources[0].URI != mcpCollectionURI {
		t.Fatalf("resources = %+v", resources)
	}
}
