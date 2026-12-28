package adomniacli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeWorkspaceFile(t *testing.T, content string) (*mcpServer, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "demo.adomnia"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return &mcpServer{workspace: dir, allowWrite: true}, "demo.adomnia"
}

func TestAppWorkspacePayloadConvertsLegacyEnvironments(t *testing.T) {
	s, file := writeWorkspaceFile(t, `{
		"version": 2,
		"collections": [{"id": "c1", "name": "Demo", "children": []}],
		"environments": [
			{"id": "env-a", "name": "local", "variables": {"baseUrl": "http://localhost:8080", "token": "x"}},
			{"name": "lan", "variables": [{"key": "baseUrl", "value": "http://10.0.0.2", "enabled": false, "type": "secret"}]}
		],
		"activeEnvId": "env-a",
		"flows": [{"id": "f1", "name": "Flow"}]
	}`)
	payload, err := s.appWorkspacePayload(appWorkspaceArgs{File: file, ReplaceEnvironments: true, ActiveEnvironment: "lan"})
	if err != nil {
		t.Fatalf("payload: %v", err)
	}
	envs := payload["environments"].([]map[string]any)
	local := envs[0]["variables"].([]map[string]any)
	if len(local) != 2 || local[0]["key"] != "baseUrl" || local[0]["enabled"] != true || local[0]["id"] != "env-a-baseUrl" {
		t.Fatalf("flat map not converted: %+v", local)
	}
	lan := envs[1]["variables"].([]map[string]any)
	if lan[0]["enabled"] != false || lan[0]["type"] != "secret" || envs[1]["id"] == "" {
		t.Fatalf("array variables must be kept: %+v %+v", envs[1], lan)
	}
	if payload["activeEnvId"] != envs[1]["id"] || payload["replaceEnvironments"] != true {
		t.Fatalf("active environment not selected by name: %+v", payload)
	}
}

func TestAppWorkspacePayloadRefusals(t *testing.T) {
	cases := map[string]struct {
		content string
		args    appWorkspaceArgs
		want    string
	}{
		"empty file":              {`{"version": 2}`, appWorkspaceArgs{}, "no collections"},
		"replace without envs":    {`{"collections": [{"id": "c", "name": "C", "children": []}]}`, appWorkspaceArgs{ReplaceEnvironments: true}, "refusing to delete"},
		"unknown active env":      {`{"environments": [{"name": "a", "variables": []}]}`, appWorkspaceArgs{ActiveEnvironment: "b"}, `"b" is not in`},
		"duplicate environment":   {`{"environments": [{"name": "a"}, {"name": "a"}]}`, appWorkspaceArgs{}, "appears twice"},
		"variable without key":    {`{"environments": [{"name": "a", "variables": [{"value": "x"}]}]}`, appWorkspaceArgs{}, "has no key"},
		"collection without name": {`{"collections": [{"id": "c"}]}`, appWorkspaceArgs{}, "has no name"},
		"collection of requests":  {`{"collections": [{"id": "c", "name": "C", "requests": []}]}`, appWorkspaceArgs{}, `needs a "children" array`},
		"request without url":     {`{"collections": [{"id": "c", "name": "C", "children": [{"id": "f", "name": "F", "type": "folder", "children": [{"id": "r", "name": "R", "type": "request", "method": "GET"}]}]}]}`, appWorkspaceArgs{}, `"R" needs a method and a url`},
		"item without type":       {`{"collections": [{"id": "c", "name": "C", "children": [{"id": "r", "name": "R"}]}]}`, appWorkspaceArgs{}, `"folder" or "request"`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s, file := writeWorkspaceFile(t, tc.content)
			tc.args.File = file
			if _, err := s.appWorkspacePayload(tc.args); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestAppImportWorkspaceRequiresWriteAndStaysInWorkspace(t *testing.T) {
	s, _ := writeWorkspaceFile(t, `{"environments": [{"name": "a"}]}`)
	s.allowWrite = false
	if _, err := s.callAppWorkspaceTool([]byte(`{"file": "demo.adomnia"}`)); err == nil || !strings.Contains(err.Error(), "--write") {
		t.Fatalf("read-only server must refuse: %v", err)
	}
	s.allowWrite = true
	if _, err := s.appWorkspacePayload(appWorkspaceArgs{File: "../outside.adomnia"}); err == nil {
		t.Fatal("a path outside the workspace must be refused")
	}
}
