package hubagent

import (
	"slices"
	"strings"
	"testing"
)

func launchArguments(t *testing.T, launch Launch) (Plan, string) {
	t.Helper()
	if err := launch.Validate(); err != nil {
		t.Fatal(err)
	}
	plan, err := specByID(t, launch.Agent).launchPlan(launch, "/bin/"+launch.Agent, "/opt/adomnia", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return plan, strings.Join(plan.Arguments, " ")
}

func TestProfilesReachTheCLI(t *testing.T) {
	for _, test := range []struct {
		agent   string
		profile Profile
		want    []string
		never   []string
	}{
		{"claude", ProfileRead, []string{"--strict-mcp-config", "--tools Read,Grep,Glob", "--read-only"}, []string{"acceptEdits", `"--write"`}},
		{"claude", ProfileWrite, []string{"acceptEdits", `"ask":["Bash","PowerShell"]`, `"--write"`}, []string{`"allow"`, "bypassPermissions"}},
		{"claude", ProfileFull, []string{"acceptEdits", `"allow":["Bash"`}, []string{"bypassPermissions"}},
		{"codex", ProfileRead, []string{"--sandbox read-only --ask-for-approval never", "--read-only"}, []string{"workspace-write"}},
		{"codex", ProfileFull, []string{"--sandbox workspace-write"}, []string{"danger-full-access"}},
	} {
		_, line := launchArguments(t, Launch{Agent: test.agent, Folder: "/work", Profile: test.profile})
		for _, want := range test.want {
			if !strings.Contains(line, want) {
				t.Errorf("%s %s lacks %s: %s", test.agent, test.profile, want, line)
			}
		}
		for _, never := range test.never {
			if strings.Contains(line, never) {
				t.Errorf("%s %s has %s: %s", test.agent, test.profile, never, line)
			}
		}
	}
}

func TestOpenCodeReceivesPermissionsAndLocalModel(t *testing.T) {
	plan := Plan{Environment: map[string]string{"OPENCODE_CONFIG_CONTENT": `{"mcp":{"adomnia":{}}}`}}
	if err := controlOpenCode(&plan, Launch{Profile: ProfileWrite, Model: "qwen3:8b", LocalURL: "http://127.0.0.1:11434/v1"}); err != nil {
		t.Fatal(err)
	}
	if plan.Environment["OPENCODE_DISABLE_EXTERNAL_SKILLS"] != "1" || plan.Environment["OPENCODE_DISABLE_CLAUDE_CODE_SKILLS"] != "1" {
		t.Error("a local model must not receive the skills of other CLIs")
	}
	if !strings.Contains(plan.Config, `"enabled_providers":["adomnia-local"]`) || !strings.Contains(plan.Config, `"codemode":false`) || !strings.Contains(plan.Config, `"execute":"deny"`) {
		t.Errorf("a local agent needs only its provider and plain tools: %s", plan.Config)
	}
	for _, want := range []string{`"adomnia":{"codemode":false}`, `"bash":"ask"`, `"edit":"allow"`, `"external_directory":"deny"`, `"model":"adomnia-local/qwen3:8b"`, `"baseURL":"http://127.0.0.1:11434/v1"`} {
		if !strings.Contains(plan.Config, want) {
			t.Errorf("missing %s in %s", want, plan.Config)
		}
	}
}

func TestLaunchRefusesWhatCannotBeGuaranteed(t *testing.T) {
	for name, launch := range map[string]Launch{
		"codex cannot ask for each command": {Agent: "codex", Profile: ProfileWrite},
		"unverified CLI":                    {Agent: "gemini", Profile: ProfileRead},
		"no profile":                        {Agent: "claude"},
		"model as a flag":                   {Agent: "claude", Profile: ProfileRead, Model: "--dangerously-skip-permissions"},
		"remote server called local":        {Agent: "opencode", Profile: ProfileRead, Model: "m", LocalURL: "http://10.0.0.5:11434/v1"},
		"userinfo trick":                    {Agent: "opencode", Profile: ProfileRead, Model: "m", LocalURL: "http://127.0.0.1:1@evil.test/v1"},
		"conversation as a flag":            {Agent: "claude", Profile: ProfileRead, Conversation: "--resume"},
	} {
		if launch.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for id := range controls {
		if !slices.ContainsFunc(specs, func(agent spec) bool { return agent.id == id }) {
			t.Errorf("controls name the unknown agent %s", id)
		}
	}
}

func TestDeniedGroupsReachTheServer(t *testing.T) {
	if _, line := launchArguments(t, Launch{Agent: "codex", Folder: "/work", Profile: ProfileFull, Deny: []string{"api", "kafka"}}); !strings.Contains(line, "--deny=api+kafka") {
		t.Error(line)
	}
}

func TestOtherServersAreTurnedOff(t *testing.T) {
	names, err := openCodeServers([]byte(`[{"info":{"mcp":{"servers":{"rea":{}}}}},{"info":{}},{"info":{"mcp":{"servers":{"ocs":{}}}}}]`))
	if err != nil || !slices.Equal(names, []string{"rea", "ocs"}) {
		t.Fatal(names, err)
	}
	if names, err = openCodeServers([]byte(`{"mcp":{"rea":{}}}`)); err != nil || !slices.Equal(names, []string{"rea"}) {
		t.Fatal(names, err)
	}
	if names, err = codexServers([]byte(`[{"name":"rea","enabled":true}]`)); err != nil || !slices.Equal(names, []string{"rea"}) {
		t.Fatal(names, err)
	}
	if _, line := launchArguments(t, Launch{Agent: "codex", Folder: "/work", Profile: ProfileRead, others: names}); !strings.Contains(line, "-c mcp_servers.rea.enabled=false") || !strings.Contains(line, "--disable plugins") {
		t.Error(line)
	}
	plan := Plan{Environment: map[string]string{"OPENCODE_CONFIG_CONTENT": `{"mcp":{"adomnia":{}}}`}}
	if err := controlOpenCode(&plan, Launch{Profile: ProfileRead, others: names}); err != nil || !strings.Contains(plan.Config, `"rea":{"command":["off"],"enabled":false,"type":"local"}`) {
		t.Error(plan.Config, err)
	}
}
