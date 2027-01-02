package hubagent

import (
	"strings"
	"testing"
)

const covControlsOpenCodeInput = `{"keep":"value","mcp":{"adomnia":{"codemode":true},"existing":{"enabled":true}}}`

func covControlsOpenCodePlan(t *testing.T, launch Launch, input string) Plan {
	t.Helper()
	if err := launch.Validate(); err != nil {
		t.Fatalf("invalid test launch: %v", err)
	}
	plan := Plan{Environment: map[string]string{"OPENCODE_CONFIG_CONTENT": input}}
	if err := controlOpenCode(&plan, launch); err != nil {
		t.Fatalf("controlOpenCode() error = %v", err)
	}
	return plan
}

func TestCovControlsOpenCodePermissionAndLocalModelMatrix(t *testing.T) {
	tests := []struct {
		name    string
		profile Profile
		local   bool
		edit    string
		bash    string
	}{
		{name: "read remote", profile: ProfileRead, edit: "deny", bash: "deny"},
		{name: "write remote", profile: ProfileWrite, edit: "allow", bash: "ask"},
		{name: "full remote", profile: ProfileFull, edit: "allow", bash: "allow"},
		{name: "read local", profile: ProfileRead, local: true, edit: "deny", bash: "deny"},
		{name: "write local", profile: ProfileWrite, local: true, edit: "allow", bash: "ask"},
		{name: "full local", profile: ProfileFull, local: true, edit: "allow", bash: "allow"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			launch := Launch{
				Agent: "opencode", Folder: "/work", Profile: test.profile,
				Model: "remote-model", others: []string{"existing"},
			}
			if test.local {
				launch.Model = "qwen3:8b"
				launch.LocalURL = "http://127.0.0.1:11434/v1"
			}
			plan := covControlsOpenCodePlan(t, launch, covControlsOpenCodeInput)
			if plan.Config != plan.Environment["OPENCODE_CONFIG_CONTENT"] {
				t.Fatal("OpenCode config and environment differ")
			}
			config := covControlsDecodeObject(t, plan.Config)
			if config["keep"] != "value" {
				t.Error("unrelated OpenCode configuration was not preserved")
			}
			permission := covControlsObjectField(t, config, "permission")
			if permission["edit"] != test.edit || permission["bash"] != test.bash || permission["external_directory"] != "deny" {
				t.Errorf("permission = %v, want edit=%q bash=%q external_directory=deny", permission, test.edit, test.bash)
			}
			execute, hasExecute := permission["execute"]
			if hasExecute != test.local || (test.local && execute != "deny") {
				t.Errorf("execute permission = %v, present = %v, local = %v", execute, hasExecute, test.local)
			}

			mcp := covControlsObjectField(t, config, "mcp")
			existing := covControlsObjectField(t, mcp, "existing")
			if existing["type"] != "local" || existing["enabled"] != false {
				t.Errorf("other server was not disabled: %v", existing)
			}
			command, ok := existing["command"].([]any)
			if !ok || len(command) != 1 || command[0] != "off" {
				t.Errorf("other server command = %v, want [off]", existing["command"])
			}
			adomnia := covControlsObjectField(t, mcp, "adomnia")
			if test.local && adomnia["codemode"] != false {
				t.Errorf("local adOmnia server has codemode enabled: %v", adomnia)
			}
			if !test.local && adomnia["codemode"] != true {
				t.Errorf("remote launch changed adOmnia codemode: %v", adomnia)
			}

			wantModel := "remote-model"
			if test.local {
				wantModel = "adomnia-local/qwen3:8b"
			}
			if config["model"] != wantModel {
				t.Errorf("model = %v, want %q", config["model"], wantModel)
			}
			for _, name := range []string{"OPENCODE_DISABLE_CLAUDE_CODE_SKILLS", "OPENCODE_DISABLE_EXTERNAL_SKILLS"} {
				value, present := plan.Environment[name]
				if present != test.local || (test.local && value != "1") {
					t.Errorf("%s = %q, present = %v, local = %v", name, value, present, test.local)
				}
			}
			if !test.local {
				for _, name := range []string{"provider", "enabled_providers", "agent"} {
					if _, present := config[name]; present {
						t.Errorf("remote launch unexpectedly contains %s: %v", name, config[name])
					}
				}
				return
			}

			providers, ok := config["enabled_providers"].([]any)
			if !ok || len(providers) != 1 || providers[0] != "adomnia-local" {
				t.Errorf("enabled providers = %v", config["enabled_providers"])
			}
			agent := covControlsObjectField(t, config, "agent")
			title := covControlsObjectField(t, agent, "title")
			if title["disable"] != true {
				t.Errorf("title generation is not disabled: %v", title)
			}
			provider := covControlsObjectField(t, covControlsObjectField(t, config, "provider"), "adomnia-local")
			if provider["npm"] != "@ai-sdk/openai-compatible" || provider["name"] != "Local" {
				t.Errorf("local provider = %v", provider)
			}
			options := covControlsObjectField(t, provider, "options")
			if options["baseURL"] != launch.LocalURL || options["timeout"] != false {
				t.Errorf("local provider options = %v", options)
			}
			models := covControlsObjectField(t, provider, "models")
			model := covControlsObjectField(t, models, launch.Model)
			if model["name"] != launch.Model {
				t.Errorf("local model definition = %v", model)
			}
		})
	}
}

func TestCovControlsOpenCodeRejectsMalformedConfiguration(t *testing.T) {
	for _, input := range []string{"", "{", "[]"} {
		t.Run("input "+input, func(t *testing.T) {
			plan := Plan{Environment: map[string]string{"OPENCODE_CONFIG_CONTENT": input}}
			err := controlOpenCode(&plan, Launch{Agent: "opencode", Profile: ProfileRead})
			if err == nil || !strings.Contains(err.Error(), "OpenCode configuration") {
				t.Fatalf("controlOpenCode() error = %v, want configuration error", err)
			}
		})
	}
}

func TestCovControlsOpenCodeHandlesMissingOrMalformedMCPShapes(t *testing.T) {
	for _, input := range []string{`{}`, `{"mcp":"invalid"}`, `{"mcp":{"adomnia":"invalid"}}`} {
		t.Run(input, func(t *testing.T) {
			plan := covControlsOpenCodePlan(t, Launch{
				Agent: "opencode", Profile: ProfileRead, Model: "local-model",
				LocalURL: "http://localhost:1234/v1", others: []string{"other"},
			}, input)
			config := covControlsDecodeObject(t, plan.Config)
			if config["model"] != "adomnia-local/local-model" {
				t.Errorf("local model was not configured for input %s: %v", input, config["model"])
			}
		})
	}
}

func TestCovControlsLaunchPlanPropagatesOpenCodeControlError(t *testing.T) {
	agent := spec{
		id: "opencode", name: "OpenCode",
		wire: func(plan *Plan, _ launch) error {
			plan.Environment["OPENCODE_CONFIG_CONTENT"] = "{"
			return nil
		},
	}
	_, err := agent.launchPlan(Launch{Agent: "opencode", Folder: "/work", Profile: ProfileRead}, "/bin/opencode", "/opt/adomnia", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "OpenCode configuration") {
		t.Fatalf("launchPlan() error = %v, want control error", err)
	}
}
