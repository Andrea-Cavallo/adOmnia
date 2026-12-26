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

func TestSSHLanguagesRedactSecretRowsWithNonStringValues(t *testing.T) {
	input := jsonv1.RawMessage(`[{"key":"apiKey","value":999},{"key":"token","value":{"nested":"secret"}},{"key":"password","value":true},{"key":"public","value":42}]`)
	output, paths, err := Redact(input)
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := jsonv1.Unmarshal(output, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatalf("rows = %s", output)
	}
	for index := range 3 {
		if rows[index]["value"] != redactedValue {
			t.Errorf("row %d was not redacted: %s", index, output)
		}
	}
	if rows[3]["value"] != float64(42) {
		t.Errorf("public row changed: %s", output)
	}
	if len(paths) != 3 {
		t.Errorf("redacted paths = %v, want three entries", paths)
	}
}
