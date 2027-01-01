package adomniacli

import (
	stdjson "encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/collectionfs"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func covMoreEnvironmentJSON(t *testing.T, value any) stdjson.RawMessage {
	t.Helper()
	data, err := stdjson.Marshal(value)
	if err != nil {
		t.Fatalf("marshal environment: %v", err)
	}
	return data
}

func TestCovMoreEnvironmentValidationBoundaries(t *testing.T) {
	valid := collectionfs.Environment{
		Name: "dev_1.example",
		Variables: []requestcontract.Variable{
			{Key: "  API_URL  ", Value: "http://example.test"},
			{Key: strings.Repeat("k", 256)},
		},
	}
	if err := validateMCPEnvironment(valid); err != nil {
		t.Fatalf("valid environment rejected: %v", err)
	}
	if valid.Variables[0].Key != "API_URL" {
		t.Fatalf("variable key was not trimmed: %q", valid.Variables[0].Key)
	}

	tests := []struct {
		name        string
		environment collectionfs.Environment
		want        string
	}{
		{name: "empty name", environment: collectionfs.Environment{}, want: "environment.name"},
		{name: "leading punctuation", environment: collectionfs.Environment{Name: "-dev"}, want: "environment.name"},
		{name: "traversal", environment: collectionfs.Environment{Name: "../dev"}, want: "environment.name"},
		{name: "too long", environment: collectionfs.Environment{Name: strings.Repeat("a", 129)}, want: "environment.name"},
		{name: "private", environment: collectionfs.Environment{Name: "dev", Private: true}, want: "private environments"},
		{name: "empty key", environment: collectionfs.Environment{Name: "dev", Variables: []requestcontract.Variable{{Key: "  "}}}, want: "keys are required"},
		{name: "long key", environment: collectionfs.Environment{Name: "dev", Variables: []requestcontract.Variable{{Key: strings.Repeat("k", 257)}}}, want: "at most 256"},
		{name: "duplicate after trimming", environment: collectionfs.Environment{Name: "dev", Variables: []requestcontract.Variable{{Key: "token"}, {Key: " token "}}}, want: `duplicate environment variable "token"`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateMCPEnvironment(test.environment)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("validateMCPEnvironment() error = %v, want text %q", err, test.want)
			}
		})
	}
}

func TestCovMoreEnvironmentResolutionAndMerge(t *testing.T) {
	environments := []collectionfs.Environment{
		{ID: "env-a", Name: "alpha"},
		{ID: "env-b", Name: "beta"},
	}
	tests := []struct {
		name   string
		target collectionfs.Environment
		want   int
		err    string
	}{
		{name: "missing", target: collectionfs.Environment{ID: "new", Name: "new"}, want: -1},
		{name: "id and name agree", target: collectionfs.Environment{ID: "env-a", Name: "alpha"}, want: 0},
		{name: "id wins for a new name", target: collectionfs.Environment{ID: "env-b", Name: "renamed"}, want: 1},
		{name: "name without id", target: collectionfs.Environment{Name: "beta"}, want: 1},
		{name: "id and name disagree", target: collectionfs.Environment{ID: "env-a", Name: "beta"}, want: -1, err: "id and name refer to different environments"},
		{name: "name has another id", target: collectionfs.Environment{ID: "different", Name: "beta"}, want: -1, err: `environment "beta" already exists with a different id`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := findMCPEnvironment(environments, test.target)
			if test.err != "" {
				if err == nil || !strings.Contains(err.Error(), test.err) || got != -1 {
					t.Fatalf("findMCPEnvironment() = %d, %v; want -1 and error containing %q", got, err, test.err)
				}
				return
			}
			if err != nil || got != test.want {
				t.Fatalf("findMCPEnvironment() = %d, %v; want %d", got, err, test.want)
			}
		})
	}

	current := []requestcontract.Variable{
		{Key: "a", Value: "old-a", Enabled: true},
		{Key: "b", Value: "old-b"},
	}
	updates := []requestcontract.Variable{
		{Key: "b", Value: "new-b", Enabled: true},
		{Key: "c", Value: "new-c"},
		{Key: "a", Value: "new-a"},
	}
	currentBefore := append([]requestcontract.Variable(nil), current...)
	updatesBefore := append([]requestcontract.Variable(nil), updates...)
	merged := mergeMCPVariables(current, updates)
	want := []requestcontract.Variable{
		{Key: "a", Value: "new-a"},
		{Key: "b", Value: "new-b", Enabled: true},
		{Key: "c", Value: "new-c"},
	}
	if !reflect.DeepEqual(merged, want) {
		t.Fatalf("mergeMCPVariables() = %#v, want %#v", merged, want)
	}
	if !reflect.DeepEqual(current, currentBefore) || !reflect.DeepEqual(updates, updatesBefore) {
		t.Fatalf("merge mutated its inputs: current=%#v updates=%#v", current, updates)
	}
}

func TestCovMoreEnvironmentSecretKeyFileErrors(t *testing.T) {
	root := t.TempDir()
	if _, err := mcpSecretVariableKeys(root, "missing"); !os.IsNotExist(err) {
		t.Fatalf("missing secret file error = %v, want os.ErrNotExist", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "environments"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "environments", "dev.json")
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := mcpSecretVariableKeys(root, "dev"); err == nil {
		t.Fatal("malformed secret file was accepted")
	}
	data := `{"variables":[{"key":"explicit","value":"x","secret":true},{"key":"password","value":"y"},{"key":"disabled","value":"z","secret":false}]}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	keys, err := mcpSecretVariableKeys(root, "dev")
	if err != nil {
		t.Fatalf("read secret keys: %v", err)
	}
	if !reflect.DeepEqual(keys, map[string]bool{"explicit": true}) {
		t.Fatalf("secret keys = %#v, want only the explicitly secret variable", keys)
	}
}

func TestCovMoreEnvironmentDirectStoreLifecycle(t *testing.T) {
	root := exportTestCollection(t, "{{baseUrl}}", "200")
	locked := &mcpServer{defaultFolder: root}
	valid := map[string]any{
		"name": "dev",
		"variables": []map[string]any{
			{"key": "baseUrl", "value": "http://one.test", "enabled": true},
			{"key": "token", "value": "secret", "enabled": true, "secret": true},
		},
	}
	if _, err := locked.collectionUpsertEnvironment("", covMoreEnvironmentJSON(t, valid), false); err == nil || !strings.Contains(err.Error(), "writing is disabled") {
		t.Fatalf("write gate error = %v", err)
	}

	server := &mcpServer{defaultFolder: root, allowWrite: true}
	covMoreEnvironmentRejectsInvalid(t, server, valid)

	text, err := server.collectionUpsertEnvironment("", covMoreEnvironmentJSON(t, valid), false)
	if err != nil || !strings.Contains(text, `"created": true`) || !strings.Contains(text, `"variableCount": 2`) {
		t.Fatalf("create environment = %q, %v", text, err)
	}
	environments, err := readMCPEnvironments(root)
	if err != nil || len(environments) != 1 {
		t.Fatalf("read created environments = %#v, %v", environments, err)
	}
	devID := environments[0].ID
	if devID == "" {
		t.Fatal("created environment has no generated id")
	}

	conflict := covMoreEnvironmentJSON(t, map[string]any{"id": "another-id", "name": "dev"})
	if _, err := server.collectionUpsertEnvironment("", conflict, false); err == nil || !strings.Contains(err.Error(), "already exists with a different id") {
		t.Fatalf("id conflict error = %v", err)
	}
	other := covMoreEnvironmentJSON(t, map[string]any{"id": "env-other", "name": "other"})
	if _, err := server.collectionUpsertEnvironment("", other, false); err != nil {
		t.Fatalf("create second environment: %v", err)
	}
	mismatch := covMoreEnvironmentJSON(t, map[string]any{"id": devID, "name": "other"})
	if _, err := server.collectionUpsertEnvironment("", mismatch, false); err == nil || !strings.Contains(err.Error(), "refer to different environments") {
		t.Fatalf("id/name mismatch error = %v", err)
	}

	covMoreEnvironmentMergeAndReplace(t, server, root, devID)
	covMoreEnvironmentDelete(t, server, root)
}

// covMoreEnvironmentRejectsInvalid covers the inputs refused before anything is written.
func covMoreEnvironmentRejectsInvalid(t *testing.T, server *mcpServer, valid map[string]any) {
	t.Helper()
	for _, raw := range []stdjson.RawMessage{nil, stdjson.RawMessage("null"), stdjson.RawMessage("{broken")} {
		if _, err := server.collectionUpsertEnvironment("", raw, false); err == nil {
			t.Fatalf("invalid raw environment %q was accepted", raw)
		}
	}
	if _, err := server.collectionUpsertEnvironment("", covMoreEnvironmentJSON(t, map[string]any{"name": "../dev"}), false); err == nil || !strings.Contains(err.Error(), "environment.name") {
		t.Fatalf("validation error = %v", err)
	}
	if _, err := server.collectionUpsertEnvironment(filepath.Join(t.TempDir(), "missing"), covMoreEnvironmentJSON(t, valid), false); err == nil || !strings.Contains(err.Error(), "no adOmnia collection") {
		t.Fatalf("missing collection error = %v", err)
	}
}

// covMoreEnvironmentMergeAndReplace merges variables into dev, then replaces them wholesale.
func covMoreEnvironmentMergeAndReplace(t *testing.T, server *mcpServer, root, devID string) {
	t.Helper()
	merge := covMoreEnvironmentJSON(t, map[string]any{
		"name": "dev",
		"variables": []map[string]any{
			{"key": "baseUrl", "value": "http://two.test", "enabled": true},
			{"key": "extra", "value": "added"},
		},
	})
	text, err := server.collectionUpsertEnvironment("", merge, true)
	if err != nil || !strings.Contains(text, `"created": false`) || !strings.Contains(text, `"variableCount": 3`) {
		t.Fatalf("merge environment = %q, %v", text, err)
	}
	environments, err := readMCPEnvironments(root)
	if err != nil {
		t.Fatal(err)
	}
	var dev collectionfs.Environment
	for _, environment := range environments {
		if environment.Name == "dev" {
			dev = environment
		}
	}
	if dev.ID != devID || len(dev.Variables) != 3 || dev.Variables[0].Value != "http://two.test" || dev.Variables[1].Value != "secret" || dev.Variables[2].Key != "extra" {
		t.Fatalf("merged environment = %#v", dev)
	}

	replace := covMoreEnvironmentJSON(t, map[string]any{
		"id": devID, "name": "dev",
		"variables": []map[string]any{{"key": "only", "value": "replacement"}},
	})
	if _, err := server.collectionUpsertEnvironment("", replace, false); err != nil {
		t.Fatalf("replace environment: %v", err)
	}
	environments, err = readMCPEnvironments(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, environment := range environments {
		if environment.Name == "dev" && (environment.ID != devID || len(environment.Variables) != 1 || environment.Variables[0].Key != "only") {
			t.Fatalf("replaced environment = %#v", environment)
		}
	}
}

// covMoreEnvironmentDelete covers the delete guards and the store after a delete.
func covMoreEnvironmentDelete(t *testing.T, server *mcpServer, root string) {
	t.Helper()
	if _, err := server.collectionDeleteEnvironment("", "  "); err == nil || !strings.Contains(err.Error(), "name is required") {
		t.Fatalf("blank delete error = %v", err)
	}
	if _, err := server.collectionDeleteEnvironment("", "missing"); err == nil || !strings.Contains(err.Error(), `no environment "missing"`) {
		t.Fatalf("missing delete error = %v", err)
	}
	text, err := server.collectionDeleteEnvironment("", "other")
	if err != nil || !strings.Contains(text, `"deleted": true`) {
		t.Fatalf("delete environment = %q, %v", text, err)
	}
	environments, err := readMCPEnvironments(root)
	if err != nil || len(environments) != 1 || environments[0].Name != "dev" {
		t.Fatalf("environments after delete = %#v, %v", environments, err)
	}
}

func TestCovMoreEnvironmentStoreReadFailures(t *testing.T) {
	for _, operation := range []string{"upsert", "delete"} {
		t.Run(operation, func(t *testing.T) {
			root := exportTestCollection(t, "{{baseUrl}}", "200")
			if err := os.MkdirAll(filepath.Join(root, "environments"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "environments", "bad.json"), []byte("{broken"), 0o600); err != nil {
				t.Fatal(err)
			}
			server := &mcpServer{defaultFolder: root, allowWrite: true}
			var err error
			if operation == "upsert" {
				_, err = server.collectionUpsertEnvironment("", covMoreEnvironmentJSON(t, map[string]any{"name": "dev"}), false)
			} else {
				_, err = server.collectionDeleteEnvironment("", "dev")
			}
			if err == nil || !strings.Contains(err.Error(), "decode environment bad.json") {
				t.Fatalf("%s malformed store error = %v", operation, err)
			}
		})
	}
}
