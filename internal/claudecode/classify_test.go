package claudecode

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestInspectClassifiesEveryProvider(t *testing.T) {
	cases := []struct {
		name         string
		env          map[string]string
		settings     string
		provider     string
		endpoint     string
		wantWarnings int
	}{
		{name: "vertex incomplete", env: map[string]string{"CLAUDE_CODE_USE_VERTEX": "true"}, provider: "vertex", wantWarnings: 1},
		{name: "vertex", env: map[string]string{"CLAUDE_CODE_USE_VERTEX": "1", "CLOUD_ML_REGION": "us-east5", "ANTHROPIC_VERTEX_PROJECT_ID": "p", "ANTHROPIC_VERTEX_BASE_URL": "https://vertex.corp/v1?k=1"}, provider: "vertex", endpoint: "https://vertex.corp"},
		{name: "foundry incomplete", env: map[string]string{"CLAUDE_CODE_USE_FOUNDRY": "1"}, provider: "foundry", wantWarnings: 1},
		{name: "foundry", env: map[string]string{"CLAUDE_CODE_USE_FOUNDRY": "1", "ANTHROPIC_FOUNDRY_RESOURCE": "res"}, provider: "foundry"},
		{name: "gateway", env: map[string]string{"ANTHROPIC_BASE_URL": "https://user:pw@llm.corp/path"}, provider: "gateway", endpoint: "https://llm.corp"},
		{name: "gateway unparsable", env: map[string]string{"ANTHROPIC_BASE_URL": "not a url"}, provider: "gateway", endpoint: "set"},
		{name: "auth token", env: map[string]string{"ANTHROPIC_AUTH_TOKEN": "tok"}, provider: "api-key"},
		{name: "api key helper", settings: `{"apiKeyHelper":"vault read key"}`, provider: "api-key"},
		{name: "bedrock disabled", env: map[string]string{"CLAUDE_CODE_USE_BEDROCK": "false"}, provider: "account"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			if c.settings != "" {
				writeSettings(t, filepath.Join(home, "settings.json"), c.settings)
			}
			getenv := func(name string) string {
				if name == "CLAUDE_CONFIG_DIR" {
					return home
				}
				return c.env[name]
			}
			config := inspect(t.TempDir(), false, getenv)
			if config.Provider != c.provider || config.Endpoint != c.endpoint || len(config.Warnings) != c.wantWarnings {
				t.Fatalf("got provider=%q endpoint=%q warnings=%v", config.Provider, config.Endpoint, config.Warnings)
			}
		})
	}
}

func TestInspectSettingsValues(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	getenv := func(name string) string { return map[string]string{"CLAUDE_CONFIG_DIR": home}[name] }
	// Booleani e numeri nel blocco env diventano stringhe; oggetti e valori vuoti si ignorano.
	writeSettings(t, filepath.Join(home, "settings.json"), `{"model":"opus","env":{"CLAUDE_CODE_USE_BEDROCK":false,"AWS_REGION":"  ","ANTHROPIC_SMALL_FAST_MODEL":3.5,"AWS_PROFILE":{"x":1},"ANTHROPIC_API_KEY":"sk"}}`)

	config := inspect(root, true, getenv)
	if config.Provider != "api-key" || config.Model != "opus (user settings)" {
		t.Fatalf("config: %+v", config)
	}
	if len(config.Warnings) != 1 || !strings.Contains(config.Warnings[0], "ANTHROPIC_API_KEY is set in") {
		t.Fatalf("an ignored key set in settings must be warned about: %v", config.Warnings)
	}
	values := map[string]string{}
	for _, variable := range config.Variables {
		values[variable.Name] = variable.Value
	}
	if values["CLAUDE_CODE_USE_BEDROCK"] != "0" || values["ANTHROPIC_SMALL_FAST_MODEL"] != "3.5" || values[apiKeyVar] != "set" {
		t.Fatalf("values: %v", values)
	}
	if _, ok := values["AWS_PROFILE"]; ok {
		t.Fatal("an object value must be ignored")
	}
	if _, ok := values["AWS_REGION"]; ok {
		t.Fatal("a blank value must be ignored")
	}
}

func TestInspectReadsTheProcessEnvironment(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	t.Setenv("ANTHROPIC_BASE_URL", "https://gateway.corp")
	if config := Inspect(t.TempDir(), false); config.Provider != "gateway" {
		t.Fatalf("config: %+v", config)
	}
}

func TestSettingsEnvironmentSkipsBrokenFiles(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	getenv := func(name string) string { return map[string]string{"CLAUDE_CONFIG_DIR": home}[name] }
	writeSettings(t, filepath.Join(home, "settings.json"), `{"env":{"A":"user"}}`)
	writeSettings(t, filepath.Join(root, ".claude", "settings.json"), `{broken`)
	if env := settingsEnvironment(root, getenv); env["A"] != "user" || len(env) != 1 {
		t.Fatalf("env: %v", env)
	}
}
