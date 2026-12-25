package collab

import (
	jsonv1 "encoding/json"
	"testing"
)

func TestSSHLanguagesRedactSensitiveValuesOfAnyJSONType(t *testing.T) {
	input := jsonv1.RawMessage(`{"apiKey":12345,"token":{"nested":"secret"},"password":true,"items":[{"clientSecret":999}],"publicName":"keep"}`)
	output, paths, err := Redact(input)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := jsonv1.Unmarshal(output, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"apiKey", "token", "password"} {
		if decoded[key] != redactedValue {
			t.Errorf("%s was not redacted: %s", key, output)
		}
	}
	items, ok := decoded["items"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("items = %#v", decoded["items"])
	}
	row, ok := items[0].(map[string]any)
	if !ok || row["clientSecret"] != redactedValue {
		t.Errorf("nested clientSecret was not redacted: %s", output)
	}
	if decoded["publicName"] != "keep" {
		t.Errorf("public value changed: %s", output)
	}
	if len(paths) != 4 {
		t.Errorf("redacted paths = %v, want four entries", paths)
	}
}
