package hubagent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCovControlsPureWireHelpers(t *testing.T) {
	t.Run("TOML strings and arrays", func(t *testing.T) {
		if got := tomlString("plain"); got != "'plain'" {
			t.Errorf("tomlString(plain) = %q", got)
		}
		if got := tomlString("it's"); got != `"it's"` {
			t.Errorf("tomlString(apostrophe) = %q", got)
		}
		if got := tomlString("line\nbreak"); got != `"line\nbreak"` {
			t.Errorf("tomlString(newline) = %q", got)
		}
		if got := tomlArray([]string{"plain", "it's"}); got != `['plain',"it's"]` {
			t.Errorf("tomlArray() = %q", got)
		}
		if got := tomlArray(nil); got != "[]" {
			t.Errorf("tomlArray(nil) = %q", got)
		}
	})

	t.Run("JSON server shapes", func(t *testing.T) {
		server := []string{"/opt/adomnia", "mcp", "--read-only"}
		entry := serverEntry(server)
		if entry["command"] != server[0] {
			t.Errorf("server command = %v", entry["command"])
		}
		arguments, ok := entry["args"].([]string)
		if !ok || !slices.Equal(arguments, server[1:]) {
			t.Errorf("server arguments = %v", entry["args"])
		}
		for name, shape := range map[string]any{"wrapped": wrapped(server), "bare": bare(server)} {
			data, err := indented(shape)
			if err != nil {
				t.Fatalf("indented(%s): %v", name, err)
			}
			config := covControlsDecodeObject(t, data)
			if name == "wrapped" {
				config = covControlsObjectField(t, config, "mcpServers")
			}
			adomnia := covControlsObjectField(t, config, "adomnia")
			if adomnia["command"] != server[0] {
				t.Errorf("%s command = %v", name, adomnia["command"])
			}
		}
		if _, err := indented(map[string]any{"unsupported": make(chan int)}); err == nil {
			t.Error("indented accepted an unsupported JSON value")
		}
	})
}

func TestCovControlsInlineWireHelpers(t *testing.T) {
	server := []string{"/opt/adomnia", "mcp", "--read-only"}
	t.Run("Claude", func(t *testing.T) {
		plan := Plan{}
		if err := wireClaude(&plan, launch{server: server}); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(plan.Arguments, []string{"--mcp-config", plan.Config}) {
			t.Errorf("Claude arguments = %q", plan.Arguments)
		}
		config := covControlsDecodeObject(t, plan.Config)
		adomnia := covControlsObjectField(t, covControlsObjectField(t, config, "mcpServers"), "adomnia")
		if adomnia["command"] != server[0] {
			t.Errorf("Claude command = %v", adomnia["command"])
		}
		arguments, ok := adomnia["args"].([]any)
		if !ok || len(arguments) != 2 || arguments[0] != "mcp" || arguments[1] != "--read-only" {
			t.Errorf("Claude arguments = %v", adomnia["args"])
		}
	})

	t.Run("Codex", func(t *testing.T) {
		plan := Plan{}
		if err := wireCodex(&plan, launch{server: server}); err != nil {
			t.Fatal(err)
		}
		command := "mcp_servers.adomnia.command='/opt/adomnia'"
		arguments := "mcp_servers.adomnia.args=['mcp','--read-only']"
		if plan.Config != command+"\n"+arguments {
			t.Errorf("Codex config = %q", plan.Config)
		}
		if !slices.Equal(plan.Arguments, []string{"-c", command, "-c", arguments}) {
			t.Errorf("Codex arguments = %q", plan.Arguments)
		}
	})

	t.Run("variable", func(t *testing.T) {
		plan := Plan{Environment: map[string]string{}}
		if err := wireVariable("KILO_CONFIG_CONTENT")(&plan, launch{server: server}); err != nil {
			t.Fatal(err)
		}
		if plan.Config == "" || plan.Environment["KILO_CONFIG_CONTENT"] != plan.Config {
			t.Fatalf("variable configuration was not propagated: %+v", plan)
		}
		config := covControlsDecodeObject(t, plan.Config)
		adomnia := covControlsObjectField(t, covControlsObjectField(t, config, "mcp"), "adomnia")
		if adomnia["type"] != "local" || adomnia["enabled"] != true {
			t.Errorf("variable server = %v", adomnia)
		}
	})

	t.Run("Goose", func(t *testing.T) {
		plan := Plan{}
		gooseServer := []string{"/opt/ad omnia", "mcp", "/work/it's"}
		if err := wireGoose(&plan, launch{server: gooseServer}); err != nil {
			t.Fatal(err)
		}
		want := `'/opt/ad omnia' mcp '/work/it'\''s'`
		if plan.Config != want || !slices.Equal(plan.Arguments, []string{"--with-extension", want}) {
			t.Errorf("Goose wire = %q, %q; want %q", plan.Config, plan.Arguments, want)
		}
	})
}

func TestCovControlsWireFileAndPiReportErrors(t *testing.T) {
	t.Run("file shape", func(t *testing.T) {
		wire := wireFile("--config", "", func([]string) any {
			return map[string]any{"unsupported": make(chan int)}
		})
		if err := wire(&Plan{}, launch{server: []string{"adomnia"}, folder: t.TempDir()}); err == nil {
			t.Error("wireFile accepted an unsupported shape")
		}
	})

	for _, test := range []struct {
		name string
		wire func(*Plan, launch) error
	}{
		{name: "file session", wire: wireFile("--config", "", bare)},
		{name: "Pi session", wire: wirePi},
	} {
		t.Run(test.name, func(t *testing.T) {
			blocker := filepath.Join(t.TempDir(), "regular-file")
			if err := os.WriteFile(blocker, []byte("not a directory"), 0o600); err != nil {
				t.Fatal(err)
			}
			err := test.wire(&Plan{}, launch{server: []string{"adomnia", "mcp"}, folder: blocker})
			if err == nil {
				t.Error("wire accepted a regular file as its session folder")
			}
		})
	}
}

func TestCovControlsSessionFileReusesContentAndReportsErrors(t *testing.T) {
	folder := t.TempDir()
	first, err := sessionFile(folder, ".json", "same content")
	if err != nil {
		t.Fatal(err)
	}
	second, err := sessionFile(folder, ".json", "same content")
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Errorf("same content produced %q and %q", first, second)
	}
	data, err := os.ReadFile(first)
	if err != nil || string(data) != "same content" {
		t.Errorf("session file = %q, %v", data, err)
	}
	different, err := sessionFile(folder, ".json", "different content")
	if err != nil {
		t.Fatal(err)
	}
	if different == first {
		t.Error("different content reused the same session file")
	}

	blocker := filepath.Join(t.TempDir(), "regular-file")
	if err := os.WriteFile(blocker, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := sessionFile(blocker, ".json", "content"); err == nil {
		t.Error("sessionFile accepted a regular file as its folder")
	}

	collisionFolder := t.TempDir()
	collision, err := sessionFile(collisionFolder, ".json", "collision")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(collision); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(collision, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := sessionFile(collisionFolder, ".json", "collision"); err == nil {
		t.Error("sessionFile overwrote a directory at its target path")
	}
}

func TestCovControlsMilkPrimaryAgentTempConfigEdges(t *testing.T) {
	tests := []struct {
		name     string
		contents string
		create   bool
		want     string
	}{
		{name: "configured agent", contents: `{"agent":"local"}`, create: true, want: "local"},
		{name: "missing config", want: "<agent>"},
		{name: "malformed config", contents: "{", create: true, want: "<agent>"},
		{name: "empty agent", contents: `{"agent":""}`, create: true, want: "<agent>"},
		{name: "wrong agent type", contents: `{"agent":42}`, create: true, want: "<agent>"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("MILK_CONFIG_ROOT", root)
			if test.create {
				if err := os.WriteFile(filepath.Join(root, "config.json"), []byte(test.contents), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if got := milkPrimaryAgent(); got != test.want {
				t.Errorf("milkPrimaryAgent() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestCovControlsMilkPrimaryAgentHomeFallback(t *testing.T) {
	t.Run("temporary home", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("MILK_CONFIG_ROOT", "")
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		root := filepath.Join(home, ".milk")
		if err := os.MkdirAll(root, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "config.json"), []byte(`{"agent":"home-agent"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := milkPrimaryAgent(); got != "home-agent" {
			t.Errorf("milkPrimaryAgent() = %q, want home-agent", got)
		}
	})
	t.Run("undefined home", func(t *testing.T) {
		t.Setenv("MILK_CONFIG_ROOT", "")
		t.Setenv("HOME", "")
		t.Setenv("USERPROFILE", "")
		t.Setenv("HOMEDRIVE", "")
		t.Setenv("HOMEPATH", "")
		if got := milkPrimaryAgent(); got != "<agent>" {
			t.Errorf("milkPrimaryAgent() = %q, want <agent>", got)
		}
	})
}

func TestCovControlsMilkSetupUsesTempConfig(t *testing.T) {
	root := t.TempDir()
	t.Setenv("MILK_CONFIG_ROOT", root)
	if err := os.WriteFile(filepath.Join(root, "config.json"), []byte(`{"agent":"primary agent"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	config, err := milkSetup([]string{"/opt/adomnia", "mcp", "--read-only"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(config, "assign adomnia 'primary agent'") {
		t.Errorf("Milk setup did not use the configured primary agent: %s", config)
	}
}
