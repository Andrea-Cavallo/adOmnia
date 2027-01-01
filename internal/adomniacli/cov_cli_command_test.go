package adomniacli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCovCLIExecuteDispatchesCommandsWithoutExternalTools(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		stdin      string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{name: "no arguments prints usage", wantCode: 2, wantStderr: "adOmnia command-line tools"},
		{name: "version", args: []string{"version"}, wantStdout: "adOmnia 1.2.3\n"},
		{name: "long version alias", args: []string{"--version"}, wantStdout: "adOmnia 1.2.3\n"},
		{name: "single dash version alias", args: []string{"-version"}, wantStdout: "adOmnia 1.2.3\n"},
		{name: "short version alias", args: []string{"-v"}, wantStdout: "adOmnia 1.2.3\n"},
		{name: "help", args: []string{"help"}, wantStdout: "Usage:"},
		{name: "long help alias", args: []string{"--help"}, wantStdout: "Usage:"},
		{name: "single dash help alias", args: []string{"-help"}, wantStdout: "Usage:"},
		{name: "short help alias", args: []string{"-h"}, wantStdout: "Usage:"},
		{name: "unknown command", args: []string{"unknown"}, wantCode: 2, wantStderr: `unknown command "unknown"`},
		{name: "run validates its folder", args: []string{"run"}, wantCode: 2, wantStderr: "usage: adomnia run"},
		{name: "lint validates its target", args: []string{"lint"}, wantCode: 2, wantStderr: "usage: adomnia lint"},
		{name: "openapi check help", args: []string{"openapi", "check", "--help"}, wantStdout: "Flags:"},
		{name: "stress validates its plan", args: []string{"stress"}, wantCode: 2, wantStderr: "usage: adomnia stress"},
		{
			name: "mcp serves ping and ignores newer flags", args: []string{"mcp", "--read-only", "--future-flag"},
			stdin: `{"jsonrpc":"2.0","id":1,"method":"ping"}` + "\n", wantStdout: `"result"`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Execute("1.2.3", test.args, strings.NewReader(test.stdin), &stdout, &stderr)
			if code != test.wantCode {
				t.Fatalf("exit = %d, want %d; stdout=%q stderr=%q", code, test.wantCode, stdout.String(), stderr.String())
			}
			if test.wantStdout != "" && !strings.Contains(stdout.String(), test.wantStdout) {
				t.Fatalf("stdout = %q, want it to contain %q", stdout.String(), test.wantStdout)
			}
			if test.wantStderr != "" && !strings.Contains(stderr.String(), test.wantStderr) {
				t.Fatalf("stderr = %q, want it to contain %q", stderr.String(), test.wantStderr)
			}
		})
	}
}

func TestCovCLIAgentConfigsAreCompleteAndParseable(t *testing.T) {
	const executable = `C:\Program Files\adOmnia\adomnia.exe`
	configs := AgentConfigs(executable, true)
	wantIDs := []string{"claude-code", "claude-desktop", "cursor", "vscode", "codex", "opencode"}
	if len(configs) != len(wantIDs) {
		t.Fatalf("got %d configs, want %d", len(configs), len(wantIDs))
	}
	for index, config := range configs {
		if config.ID != wantIDs[index] || config.Client == "" || config.Where == "" || config.Text == "" {
			t.Errorf("config %d is incomplete: %+v", index, config)
		}
		wantKind := "file"
		if index == 0 {
			wantKind = "command"
		}
		if config.Kind != wantKind {
			t.Errorf("%s kind = %q, want %q", config.ID, config.Kind, wantKind)
		}
		if !strings.Contains(config.Text, "--write") {
			t.Errorf("%s omitted the requested write mode: %s", config.ID, config.Text)
		}
	}
	for _, config := range AgentConfigs(executable, false) {
		if strings.Contains(config.Text, "--write") {
			t.Errorf("%s read-only config contains --write: %s", config.ID, config.Text)
		}
	}

	for _, test := range []struct {
		index int
		root  string
	}{{1, "mcpServers"}, {2, "mcpServers"}, {3, "servers"}} {
		var document map[string]map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		}
		if err := json.Unmarshal([]byte(configs[test.index].Text), &document); err != nil {
			t.Fatalf("%s produced invalid JSON: %v\n%s", configs[test.index].ID, err, configs[test.index].Text)
		}
		server, ok := document[test.root]["adomnia"]
		if !ok || server.Command != executable || strings.Join(server.Args, " ") != "mcp --write" {
			t.Errorf("%s server = %+v, present=%v", configs[test.index].ID, server, ok)
		}
	}
	if text := configs[4].Text; !strings.Contains(text, "command = '"+executable+"'") || !strings.Contains(text, `args = ["mcp", "--write"]`) {
		t.Fatalf("Codex config = %s", text)
	}
	var openCode struct {
		MCP map[string]struct {
			Type    string   `json:"type"`
			Command []string `json:"command"`
			Enabled bool     `json:"enabled"`
		} `json:"mcp"`
	}
	if err := json.Unmarshal([]byte(configs[5].Text), &openCode); err != nil {
		t.Fatalf("OpenCode produced invalid JSON: %v\n%s", err, configs[5].Text)
	}
	server := openCode.MCP["adomnia"]
	if server.Type != "local" || !server.Enabled || strings.Join(server.Command, " ") != executable+" mcp --write" {
		t.Fatalf("OpenCode server = %+v", server)
	}
}
