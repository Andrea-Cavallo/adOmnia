package adomniacli

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// An external agent prepares load tests for a whole collection and runs them, through the MCP
// protocol, against a real HTTP server: variables come from the collection's environment and
// never end up in the scenario files.
func TestMCPAgentPreparesAndRunsCollectionLoadTests(t *testing.T) {
	// SECURITY(F-0c2e948577 + F-fa24fa5b88): stress_run con report su file richiede
	// il gate --write; il dataset path ha containment nella directory del plan.
	t.Setenv("ADOMNIA_MCP_WRITE", "1")
	var hits, unauthorized atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Authorization") != "Bearer env-secret-token" {
			unauthorized.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	root := exportTestCollection(t, "{{baseUrl}}", "200")
	for _, req := range []map[string]any{
		{"id": "req-users", "name": "List users", "type": "request", "method": "GET", "url": "{{baseUrl}}/users", "headers": []map[string]any{{"id": "h1", "key": "Authorization", "value": "Bearer {{token}}", "enabled": true}}},
		{"id": "req-create", "name": "Create user", "type": "request", "method": "POST", "url": "{{baseUrl}}/users", "headers": []map[string]any{{"id": "h2", "key": "Authorization", "value": "Bearer {{token}}", "enabled": true}}},
		{"id": "req-health", "name": "Health", "type": "request", "method": "GET", "url": "{{baseUrl}}/health", "folder": "Ops"},
	} {
		folder := "Users"
		if f, ok := req["folder"].(string); ok {
			folder = f
			delete(req, "folder")
		}
		if text, isErr := callMCPTool(t, root, "collection_upsert_request", map[string]any{"folder": folder, "request": req}); isErr {
			t.Fatalf("upsert %v: %s", req["id"], text)
		}
	}
	env := map[string]any{"name": "local", "variables": []map[string]any{
		{"key": "baseUrl", "value": server.URL, "enabled": true},
		{"key": "token", "value": "env-secret-token", "enabled": true, "secret": true},
	}}
	if text, isErr := callMCPTool(t, root, "collection_upsert_environment", map[string]any{"environment": env}); isErr {
		t.Fatalf("environment: %s", text)
	}

	text, isErr := callMCPTool(t, root, "loadtest_prepare", map[string]any{
		"folder":   "Users",
		"workload": map[string]any{"executor": "vus", "vus": 3, "iterations": 30},
		"gates":    map[string]any{"maxP95Ms": 2000, "maxErrorPct": 0},
	})
	if isErr {
		t.Fatalf("prepare: %s", text)
	}
	var prepared preparedLoadTests
	if err := json.Unmarshal([]byte(text), &prepared); err != nil {
		t.Fatalf("decode %s: %v", text, err)
	}
	if prepared.Prepared != 2 || len(prepared.Files) != 2 {
		t.Fatalf("want the two requests of the Users folder only, got %+v", prepared)
	}
	for _, f := range prepared.Files {
		data, err := os.ReadFile(f.Path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "env-secret-token") || strings.Contains(string(data), server.URL) || !strings.Contains(string(data), "{{token}}") {
			t.Fatalf("%s must keep {{variables}} and no resolved value:\n%s", f.Path, data)
		}
	}

	list, _ := callMCPTool(t, root, "loadtest_list", map[string]any{})
	if !strings.Contains(list, "List users") || !strings.Contains(list, "Create user") {
		t.Fatalf("list = %s", list)
	}

	for _, f := range prepared.Files {
		before := hits.Load()
		text, isErr := callMCPTool(t, root, "stress_run", map[string]any{"plan": f.Path, "collection": root, "env": "local", "seed": 7})
		if isErr {
			t.Fatalf("run %s: %s", f.Name, text)
		}
		var reply stressRunReply
		if err := json.Unmarshal([]byte(text), &reply); err != nil {
			t.Fatalf("decode %s: %v", text, err)
		}
		if !reply.Passed || reply.Result.Stats.Requests != 30 || hits.Load()-before != 30 {
			t.Fatalf("%s: passed=%v requests=%d server=%d failures=%v", f.Name, reply.Passed, reply.Result.Stats.Requests, hits.Load()-before, reply.Failures)
		}
		if reply.Manifest == nil || reply.Manifest.Seed != 7 || strings.Contains(text, "env-secret-token") {
			t.Fatalf("manifest must carry the seed and mask the token: %s", text)
		}
	}
	if unauthorized.Load() != 0 {
		t.Fatalf("%d requests went out without the environment token", unauthorized.Load())
	}

	// Without the environment the token is missing: the gate fails and JUnit says so.
	out := filepath.Join(t.TempDir(), "junit.xml")
	text, isErr = callMCPTool(t, root, "stress_run", map[string]any{"plan": prepared.Files[0].Path, "vars": map[string]any{"baseUrl": server.URL}, "reporter": "junit", "out": out})
	if isErr || !strings.Contains(text, `"passed": false`) {
		t.Fatalf("a run without the token must fail its gate: %s", text)
	}
	if junit, err := os.ReadFile(out); err != nil || !strings.Contains(string(junit), "<failure") {
		t.Fatalf("junit report = %s, %v", junit, err)
	}
}

func TestKafkaPayloadKeepsTextAndCompactsJSON(t *testing.T) {
	for raw, want := range map[string]string{`"plain text"`: "plain text", `{"id": 1, "tags": ["a"]}`: `{"id":1,"tags":["a"]}`} {
		got, err := kafkaPayload([]byte(raw))
		if err != nil || got != want {
			t.Fatalf("kafkaPayload(%s) = %q, %v; want %q", raw, got, err, want)
		}
	}
	if _, err := kafkaPayload(nil); err == nil {
		t.Fatal("a missing value must be refused")
	}
}

// An agent picks a built-in preset and adds a header through the Header Manager: the file keeps
// the preset's workload and gates, and every request of the run carries the header.
func TestMCPAgentPreparesLoadTestFromPresetWithHeaders(t *testing.T) {
	// SECURITY(F-4f8f9b4434): collection_upsert_request now requires the --write gate.
	t.Setenv("ADOMNIA_MCP_WRITE", "1")
	var hits, marked atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("X-Load-Test") == "true" && r.Header.Get("Authorization") == "Bearer preset-token" {
			marked.Add(1)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	presets, isErr := callMCPTool(t, emptyCollection(t), "loadtest_presets", map[string]any{})
	for _, id := range []string{"smoke", "load", "stress", "spike", "soak", "breakpoint"} {
		if isErr || !strings.Contains(presets, `"id": "`+id+`"`) {
			t.Fatalf("loadtest_presets misses %s: %s", id, presets)
		}
	}

	dir := exportTestCollection(t, "{{baseUrl}}", "200")
	request := map[string]any{"id": "req-orders", "name": "Orders", "type": "request", "method": "GET", "url": "{{baseUrl}}/orders",
		"headers": []map[string]any{{"id": "h1", "key": "authorization", "value": "Bearer stale", "enabled": true}}}
	if text, isErr := callMCPTool(t, dir, "collection_upsert_request", map[string]any{"folder": "Shop", "request": request}); isErr {
		t.Fatalf("upsert: %s", text)
	}
	text, isErr := callMCPTool(t, dir, "loadtest_prepare", map[string]any{
		"ids": []string{"req-orders"}, "preset": "smoke",
		"headers": map[string]any{"X-Load-Test": "true", "Authorization": "Bearer {{token}}"},
	})
	if isErr {
		t.Fatalf("prepare: %s", text)
	}
	var prepared preparedLoadTests
	if err := json.Unmarshal([]byte(text), &prepared); err != nil || prepared.Prepared != 1 {
		t.Fatalf("prepare = %s, %v", text, err)
	}
	if prepared.Workload.VUs != 1 || prepared.Workload.Iterations != 10 || prepared.Gates == nil || prepared.Gates.MaxErrorPct == nil {
		t.Fatalf("the smoke preset was not applied: %+v %+v", prepared.Workload, prepared.Gates)
	}
	data, err := os.ReadFile(prepared.Files[0].Path)
	if err != nil || strings.Contains(string(data), "Bearer stale") || !strings.Contains(string(data), "X-Load-Test") {
		t.Fatalf("the Header Manager must replace Authorization and add X-Load-Test:\n%s", data)
	}

	text, isErr = callMCPTool(t, dir, "stress_run", map[string]any{"plan": prepared.Files[0].Path, "vars": map[string]any{"baseUrl": server.URL, "token": "preset-token"}})
	if isErr || !strings.Contains(text, `"passed": true`) {
		t.Fatalf("run: %s", text)
	}
	if hits.Load() != 10 || marked.Load() != 10 {
		t.Fatalf("server saw %d requests, %d with the headers; want 10 and 10", hits.Load(), marked.Load())
	}

	if text, isErr := callMCPTool(t, dir, "loadtest_prepare", map[string]any{"preset": "marathon"}); !isErr || !strings.Contains(text, "unknown preset") {
		t.Fatalf("an unknown preset must be refused: %s", text)
	}
}

func emptyCollection(t *testing.T) string {
	t.Helper()
	return exportTestCollection(t, "http://127.0.0.1", "200")
}
