package client

import (
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func TestFromContractMapsSavedRequest(t *testing.T) {
	req := requestcontract.Request{
		ID:     "request-1",
		Method: "",
		URL:    "https://example.test/mcp",
		Headers: []requestcontract.KVRow{
			{Key: "Authorization", Value: "Bearer {{token}}", Enabled: true},
		},
		MCP: &requestcontract.MCPRequest{
			Method:    "tools/call",
			Name:      "demo",
			Arguments: `{"value":"{{value}}","linked":"{{adomniaRef:test}}"}`,
		},
	}
	mapped, err := FromContract(ContractInput{
		Request:     req,
		Vars:        map[string]string{"token": "secret", "value": "42"},
		WorkspaceID: "default",
		Client:      ClientInfo{Name: "adOmnia", Version: "test"},
		ResolveSecret: func(_ string, text string) (string, error) {
			return strings.ReplaceAll(text, "{{adomniaRef:test}}", "resolved"), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if mapped.Method != "POST" || mapped.URL != "https://example.test/mcp" {
		t.Fatalf("transport = %s %s", mapped.Method, mapped.URL)
	}
	if mapped.MCPMethod != "tools/call" || mapped.MCPName != "demo" {
		t.Fatalf("MCP fields = %+v", mapped)
	}
	if mapped.MCPArguments != `{"value":"42","linked":"resolved"}` {
		t.Errorf("arguments = %q", mapped.MCPArguments)
	}
	if len(mapped.Headers) != 1 || mapped.Headers[0].Value != "Bearer secret" {
		t.Errorf("headers = %+v", mapped.Headers)
	}
	if mapped.Client.Version != "test" || mapped.RequestID != "request-1" {
		t.Errorf("metadata = %+v", mapped)
	}
	if len(mapped.SecretEnvironmentValues) != 2 {
		t.Errorf("secret values = %v", mapped.SecretEnvironmentValues)
	}
}

func TestFromContractRequiresMCPAndValidURL(t *testing.T) {
	if _, err := FromContract(ContractInput{Request: requestcontract.Request{URL: "https://example.test"}}); err == nil {
		t.Fatal("missing MCP configuration must fail")
	}
	req := requestcontract.Request{URL: "not a URL", MCP: &requestcontract.MCPRequest{Method: "tools/list"}}
	if _, err := FromContract(ContractInput{Request: req}); err == nil {
		t.Fatal("invalid URL must fail")
	}
}
