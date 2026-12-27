package client

import (
	"encoding/json"
	"testing"
)

func TestNormalizeMCPResponseUsesArrays(t *testing.T) {
	resp := NormalizeMCPResponse(MCPResponse{Error: "nothing happened"})
	encoded, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, field := range []string{"content", "tools", "resources", "prompts", "notifications", "warnings", "supportedVersions", "capabilities"} {
		value, present := decoded[field]
		if !present {
			t.Errorf("%s is missing", field)
			continue
		}
		if _, ok := value.([]any); !ok {
			t.Errorf("%s serialized as %T, want an array", field, value)
		}
	}
	httpFields := decoded["http"].(map[string]any)
	if headers, ok := httpFields["headers"].([]any); !ok {
		t.Errorf("http.headers serialized as %T, want an array", headers)
	}
}
