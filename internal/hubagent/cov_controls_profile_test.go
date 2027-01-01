package hubagent

import (
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"
)

const covControlsConversationID = "123e4567-e89b-42d3-a456-426614174000"

func covControlsArgumentValue(arguments []string, flag string) (string, bool) {
	for index, argument := range arguments {
		if argument == flag && index+1 < len(arguments) {
			return arguments[index+1], true
		}
	}
	return "", false
}

func covControlsRequireArgumentValue(t *testing.T, arguments []string, flag string) string {
	t.Helper()
	value, ok := covControlsArgumentValue(arguments, flag)
	if !ok {
		t.Fatalf("arguments lack %s with a value: %q", flag, arguments)
	}
	return value
}

func covControlsDecodeObject(t *testing.T, data string) map[string]any {
	t.Helper()
	var object map[string]any
	if err := json.Unmarshal([]byte(data), &object); err != nil {
		t.Fatalf("invalid JSON object %q: %v", data, err)
	}
	return object
}

func covControlsObjectField(t *testing.T, object map[string]any, key string) map[string]any {
	t.Helper()
	value, ok := object[key]
	if !ok {
		t.Fatalf("object lacks %q: %v", key, object)
	}
	nested, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("object field %q is %T, want an object", key, value)
	}
	return nested
}

func TestCovControlsLaunchValidateModelAndConversationMatrix(t *testing.T) {
	tests := []struct {
		name      string
		launch    Launch
		wantError string
	}{
		{
			name:   "claude accepts model punctuation",
			launch: Launch{Agent: "claude", Profile: ProfileRead, Model: "org/model:v1@local+debug-1"},
		},
		{
			name:   "claude accepts a 160 character model",
			launch: Launch{Agent: "claude", Profile: ProfileRead, Model: strings.Repeat("a", 160)},
		},
		{
			name:      "claude rejects a model flag",
			launch:    Launch{Agent: "claude", Profile: ProfileRead, Model: "--dangerously-skip-permissions"},
			wantError: "cannot use that model name",
		},
		{
			name:      "claude rejects a model containing whitespace",
			launch:    Launch{Agent: "claude", Profile: ProfileRead, Model: "two words"},
			wantError: "cannot use that model name",
		},
		{
			name:      "claude rejects an overlong model",
			launch:    Launch{Agent: "claude", Profile: ProfileRead, Model: strings.Repeat("a", 161)},
			wantError: "cannot use that model name",
		},
		{
			name:      "an own profile cannot select a model",
			launch:    Launch{Agent: "gemini", Profile: ProfileOwn, Model: "model"},
			wantError: "cannot use that model name",
		},
		{
			name:   "claude accepts a conversation id",
			launch: Launch{Agent: "claude", Profile: ProfileRead, Conversation: covControlsConversationID},
		},
		{
			name:   "resume without a conversation is inert",
			launch: Launch{Agent: "claude", Profile: ProfileRead, Resume: true},
		},
		{
			name:      "claude rejects an uppercase conversation id",
			launch:    Launch{Agent: "claude", Profile: ProfileRead, Conversation: strings.ToUpper(covControlsConversationID)},
			wantError: "invalid conversation id",
		},
		{
			name:      "claude rejects a malformed conversation id",
			launch:    Launch{Agent: "claude", Profile: ProfileRead, Conversation: "not-a-conversation"},
			wantError: "invalid conversation id",
		},
		{
			name:      "codex cannot resume a conversation",
			launch:    Launch{Agent: "codex", Profile: ProfileRead, Conversation: covControlsConversationID},
			wantError: "invalid conversation id",
		},
		{
			name:      "opencode cannot resume a conversation",
			launch:    Launch{Agent: "opencode", Profile: ProfileRead, Conversation: covControlsConversationID},
			wantError: "invalid conversation id",
		},
		{
			name:      "a controlled agent cannot use the own profile",
			launch:    Launch{Agent: "claude", Profile: ProfileOwn},
			wantError: "cannot guarantee the",
		},
		{
			name:   "an unlisted agent can use its own profile",
			launch: Launch{Agent: "unlisted", Profile: ProfileOwn},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.launch.Validate()
			if test.wantError == "" {
				if err != nil {
					t.Fatalf("Validate() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("Validate() error = %v, want text %q", err, test.wantError)
			}
		})
	}
}

func TestCovControlsLaunchValidateLoopbackAndLocalModelMatrix(t *testing.T) {
	validURLs := []string{
		"http://127.0.0.1",
		"http://127.0.0.1/",
		"http://127.0.0.1:11434",
		"http://127.0.0.1:11434/v1",
		"http://127.0.0.1:11434/v1/",
		"http://localhost",
		"http://localhost:65535/v1",
		"http://[::1]",
		"http://[::1]:11434/v1",
	}
	for _, url := range validURLs {
		t.Run("accepts "+url, func(t *testing.T) {
			launch := Launch{Agent: "codex", Profile: ProfileRead, Model: "local-model", LocalURL: url}
			if err := launch.Validate(); err != nil {
				t.Fatalf("Validate() rejected loopback URL %q: %v", url, err)
			}
		})
	}

	tests := []struct {
		name      string
		launch    Launch
		wantError string
	}{
		{
			name:      "claude cannot use a local model server",
			launch:    Launch{Agent: "claude", Profile: ProfileRead, Model: "model", LocalURL: "http://127.0.0.1:11434/v1"},
			wantError: "cannot use a local model server",
		},
		{
			name:      "codex local server requires a model",
			launch:    Launch{Agent: "codex", Profile: ProfileRead, LocalURL: "http://127.0.0.1:11434/v1"},
			wantError: "choose a model of the local server",
		},
		{
			name:      "opencode local server requires a model",
			launch:    Launch{Agent: "opencode", Profile: ProfileRead, LocalURL: "http://localhost:11434/v1"},
			wantError: "choose a model of the local server",
		},
		{
			name:      "remote address is not loopback",
			launch:    Launch{Agent: "codex", Profile: ProfileRead, Model: "model", LocalURL: "http://10.0.0.5:11434/v1"},
			wantError: "must be a loopback address",
		},
		{
			name:      "https is not accepted",
			launch:    Launch{Agent: "codex", Profile: ProfileRead, Model: "model", LocalURL: "https://127.0.0.1:11434/v1"},
			wantError: "must be a loopback address",
		},
		{
			name:      "userinfo cannot disguise a remote host",
			launch:    Launch{Agent: "codex", Profile: ProfileRead, Model: "model", LocalURL: "http://127.0.0.1:1@evil.test/v1"},
			wantError: "must be a loopback address",
		},
		{
			name:      "port has at most five digits",
			launch:    Launch{Agent: "codex", Profile: ProfileRead, Model: "model", LocalURL: "http://127.0.0.1:123456/v1"},
			wantError: "must be a loopback address",
		},
		{
			name:      "only the v1 path is accepted",
			launch:    Launch{Agent: "codex", Profile: ProfileRead, Model: "model", LocalURL: "http://127.0.0.1:11434/other"},
			wantError: "must be a loopback address",
		},
		{
			name:      "query strings are not accepted",
			launch:    Launch{Agent: "codex", Profile: ProfileRead, Model: "model", LocalURL: "http://127.0.0.1:11434/v1?offline=1"},
			wantError: "must be a loopback address",
		},
		{
			name:      "URL validation precedes the model requirement",
			launch:    Launch{Agent: "codex", Profile: ProfileRead, LocalURL: "http://remote.test/v1"},
			wantError: "must be a loopback address",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.launch.Validate()
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("Validate() error = %v, want text %q", err, test.wantError)
			}
		})
	}
}

func TestCovControlsClaudeProfileFlags(t *testing.T) {
	tests := []struct {
		name         string
		profile      Profile
		mode         string
		permission   string
		wantRules    []string
		wantTools    bool
		wantSettings bool
	}{
		{name: "read", profile: ProfileRead, mode: "default", wantTools: true},
		{name: "write", profile: ProfileWrite, mode: "acceptEdits", permission: "ask", wantRules: []string{"Bash", "PowerShell"}, wantSettings: true},
		{name: "full", profile: ProfileFull, mode: "acceptEdits", permission: "allow", wantRules: []string{"Bash", "PowerShell", "mcp__adomnia"}, wantSettings: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			plan, _ := launchArguments(t, Launch{Agent: "claude", Folder: "/work", Profile: test.profile})
			if !slices.Contains(plan.Arguments, "--strict-mcp-config") {
				t.Fatalf("strict MCP configuration is missing: %q", plan.Arguments)
			}
			if got := covControlsRequireArgumentValue(t, plan.Arguments, "--permission-mode"); got != test.mode {
				t.Errorf("permission mode = %q, want %q", got, test.mode)
			}
			tools, hasTools := covControlsArgumentValue(plan.Arguments, "--tools")
			if hasTools != test.wantTools || (hasTools && tools != "Read,Grep,Glob") {
				t.Errorf("tools = %q, present = %v", tools, hasTools)
			}
			if test.wantTools {
				if got := covControlsRequireArgumentValue(t, plan.Arguments, "--allowedTools"); got != "mcp__adomnia" {
					t.Errorf("allowed tools = %q", got)
				}
			}
			settings, hasSettings := covControlsArgumentValue(plan.Arguments, "--settings")
			if hasSettings != test.wantSettings {
				t.Fatalf("settings present = %v, want %v", hasSettings, test.wantSettings)
			}
			if !hasSettings {
				return
			}
			var payload struct {
				Permissions map[string][]string `json:"permissions"`
			}
			if err := json.Unmarshal([]byte(settings), &payload); err != nil {
				t.Fatalf("invalid settings JSON: %v", err)
			}
			if len(payload.Permissions) != 1 || !slices.Equal(payload.Permissions[test.permission], test.wantRules) {
				t.Errorf("permissions = %v, want %s %v", payload.Permissions, test.permission, test.wantRules)
			}
		})
	}
}

func TestCovControlsClaudeModelAndConversationFlags(t *testing.T) {
	tests := []struct {
		name         string
		model        string
		conversation string
		resume       bool
		wantFlag     string
		avoidFlag    string
	}{
		{name: "model and new conversation", model: "org/model:v1", conversation: covControlsConversationID, wantFlag: "--session-id", avoidFlag: "--resume"},
		{name: "model and resumed conversation", model: "org/model:v1", conversation: covControlsConversationID, resume: true, wantFlag: "--resume", avoidFlag: "--session-id"},
		{name: "resume without conversation adds no flag", model: "model", resume: true, avoidFlag: "--resume"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			plan, _ := launchArguments(t, Launch{
				Agent: "claude", Folder: "/work", Profile: ProfileRead,
				Model: test.model, Conversation: test.conversation, Resume: test.resume,
			})
			if got := covControlsRequireArgumentValue(t, plan.Arguments, "--model"); got != test.model {
				t.Errorf("model = %q, want %q", got, test.model)
			}
			if test.wantFlag != "" {
				if got := covControlsRequireArgumentValue(t, plan.Arguments, test.wantFlag); got != test.conversation {
					t.Errorf("%s = %q, want %q", test.wantFlag, got, test.conversation)
				}
			}
			if _, ok := covControlsArgumentValue(plan.Arguments, test.avoidFlag); ok {
				t.Errorf("unexpected %s in %q", test.avoidFlag, plan.Arguments)
			}
			if test.conversation == "" {
				if _, ok := covControlsArgumentValue(plan.Arguments, "--session-id"); ok {
					t.Errorf("conversation flag without an id: %q", plan.Arguments)
				}
			}
		})
	}
}

func TestCovControlsCodexSandboxProviderAndModelFlags(t *testing.T) {
	tests := []struct {
		name     string
		launch   Launch
		sandbox  string
		provider string
		model    string
	}{
		{
			name:    "read sandbox",
			launch:  Launch{Agent: "codex", Folder: "/work", Profile: ProfileRead},
			sandbox: "read-only",
		},
		{
			name: "full sandbox model and other servers",
			launch: Launch{
				Agent: "codex", Folder: "/work", Profile: ProfileFull, Model: "org/model:v1",
				others: []string{"zeta", "alpha"},
			},
			sandbox: "workspace-write",
			model:   "org/model:v1",
		},
		{
			name: "ollama local provider",
			launch: Launch{
				Agent: "codex", Folder: "/work", Profile: ProfileRead, Model: "qwen3:8b",
				LocalURL: "http://127.0.0.1:11434/v1",
			},
			sandbox:  "read-only",
			provider: "ollama",
			model:    "qwen3:8b",
		},
		{
			name: "lmstudio local provider",
			launch: Launch{
				Agent: "codex", Folder: "/work", Profile: ProfileRead, Model: "local-model",
				LocalURL: "http://localhost:1234/v1",
			},
			sandbox:  "read-only",
			provider: "lmstudio",
			model:    "local-model",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			plan, line := launchArguments(t, test.launch)
			if got := covControlsRequireArgumentValue(t, plan.Arguments, "--sandbox"); got != test.sandbox {
				t.Errorf("sandbox = %q, want %q", got, test.sandbox)
			}
			if got := covControlsRequireArgumentValue(t, plan.Arguments, "--ask-for-approval"); got != "never" {
				t.Errorf("approval = %q, want never", got)
			}
			if !strings.Contains(line, "--disable plugins --disable apps") {
				t.Errorf("plugin and app disabling is missing: %s", line)
			}
			for _, name := range test.launch.others {
				want := "mcp_servers." + name + ".enabled=false"
				if !slices.Contains(plan.Arguments, want) {
					t.Errorf("other server %q was not disabled: %q", name, plan.Arguments)
				}
			}
			provider, hasProvider := covControlsArgumentValue(plan.Arguments, "--local-provider")
			if hasProvider != (test.provider != "") || (hasProvider && provider != test.provider) {
				t.Errorf("local provider = %q, present = %v, want %q", provider, hasProvider, test.provider)
			}
			if slices.Contains(plan.Arguments, "--oss") != (test.provider != "") {
				t.Errorf("--oss presence does not match local provider: %q", plan.Arguments)
			}
			model, hasModel := covControlsArgumentValue(plan.Arguments, "--model")
			if hasModel != (test.model != "") || (hasModel && model != test.model) {
				t.Errorf("model = %q, present = %v, want %q", model, hasModel, test.model)
			}
		})
	}
}

func TestCovControlsLaunchPlanOptionsAndLocalEnvironment(t *testing.T) {
	plan, _ := launchArguments(t, Launch{
		Agent: "codex", Folder: "/work", Profile: ProfileFull,
		Model: "local-model", LocalURL: "http://127.0.0.1:11434/v1",
		Deny: []string{"api", "kafka"}, Identity: "reviewer",
	})
	for _, want := range []string{"--deny=api+kafka", "--compact", "--agent=reviewer"} {
		if !strings.Contains(plan.Config, want) {
			t.Errorf("server configuration lacks %q: %s", want, plan.Config)
		}
	}
	if !plan.Write {
		t.Error("full profile did not request write access")
	}
	if got := plan.Environment["ADOMNIA_AGENT_LOCAL"]; got != "1" {
		t.Errorf("ADOMNIA_AGENT_LOCAL = %q, want 1", got)
	}
	if !strings.Contains(plan.Command, "ADOMNIA_AGENT_LOCAL") {
		t.Errorf("command does not contain the local environment: %s", plan.Command)
	}
}

func TestCovControlsLaunchPlanOmitsEmptyOptions(t *testing.T) {
	plan, _ := launchArguments(t, Launch{Agent: "codex", Folder: "/work", Profile: ProfileRead})
	for _, unwanted := range []string{"--deny=", "--compact", "--agent="} {
		if strings.Contains(plan.Config, unwanted) {
			t.Errorf("empty option %q reached %s", unwanted, plan.Config)
		}
	}
	if _, ok := plan.Environment["ADOMNIA_AGENT_LOCAL"]; ok {
		t.Error("local environment was set without a local URL")
	}
}

func TestCovControlsLaunchPlanRejectsBatchUnsafeInput(t *testing.T) {
	agent := specByID(t, "codex")
	t.Run("workspace", func(t *testing.T) {
		_, err := agent.launchPlan(Launch{
			Agent: "codex", Folder: `C:\work\a&calc`, Profile: ProfileRead,
		}, `C:\npm\codex.cmd`, `C:\adomnia.exe`, t.TempDir())
		if err == nil || !strings.Contains(err.Error(), "cannot receive safely") {
			t.Fatalf("launchPlan() error = %v, want batch rejection", err)
		}
	})
	t.Run("argument added by control", func(t *testing.T) {
		_, err := agent.launchPlan(Launch{
			Agent: "codex", Folder: `C:\work\safe`, Profile: ProfileRead,
			others: []string{"bad&name"},
		}, `C:\npm\codex.cmd`, `C:\adomnia.exe`, t.TempDir())
		if err == nil || !strings.Contains(err.Error(), "cannot receive safely") {
			t.Fatalf("launchPlan() error = %v, want final batch rejection", err)
		}
	})
}
