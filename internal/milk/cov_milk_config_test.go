package milk

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCovMilkPermissionCategoryCoversACPAliases(t *testing.T) {
	for _, tc := range []struct {
		toolKind string
		want     string
	}{
		{toolKind: " read ", want: PermissionRead},
		{toolKind: "SEARCH", want: PermissionRead},
		{toolKind: "edit", want: PermissionWrite},
		{toolKind: "delete", want: PermissionWrite},
		{toolKind: "move", want: PermissionWrite},
		{toolKind: "execute", want: PermissionShell},
		{toolKind: "fetch", want: PermissionNetwork},
		{toolKind: "switch_mode", want: PermissionOther},
	} {
		if got := permissionCategory(tc.toolKind); got != tc.want {
			t.Errorf("permissionCategory(%q) = %q, want %q", tc.toolKind, got, tc.want)
		}
	}
}

func TestCovMilkTokenCommandFallsBackWhenShellIsUnavailable(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if got := tokenCommand("API_KEY"); got != "echo %API_KEY%" {
		t.Fatalf("tokenCommand() = %q, want cmd fallback", got)
	}
}

func TestCovMilkConfigPathFailurePropagatesToConsumers(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	t.Setenv("HOMEDRIVE", "")
	t.Setenv("HOMEPATH", "")

	if _, err := ConfigPath(); err == nil || !strings.Contains(err.Error(), "cannot find the home folder") {
		t.Fatalf("ConfigPath() error = %v, want missing home error", err)
	}
	if _, err := Agents(); err == nil {
		t.Fatal("Agents() succeeded without a home folder")
	}
	if _, err := configuredAgentControl(); err == nil {
		t.Fatal("configuredAgentControl() succeeded without a home folder")
	}
	if _, err := selectConfiguredAgent("local"); err == nil {
		t.Fatal("selectConfiguredAgent() succeeded without a home folder")
	}
	t.Setenv("DEEPSEEK_API_KEY", "test-key")
	if _, err := UseProvider("deepseek", "primary"); err == nil {
		t.Fatal("UseProvider() succeeded without a home folder")
	}
}

func TestCovMilkConfigConsumersReportReadFailure(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("DEEPSEEK_API_KEY", "test-key")
	path := filepath.Join(home, ".milk", "config.json")
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}

	if _, err := UseProvider("deepseek", "primary"); err == nil || !strings.Contains(err.Error(), "cannot read milk config") {
		t.Fatalf("UseProvider() error = %v, want config read failure", err)
	}
	if _, err := selectConfiguredAgent("local"); err == nil || !strings.Contains(err.Error(), "cannot read milk config") {
		t.Fatalf("selectConfiguredAgent() error = %v, want config read failure", err)
	}
}

func TestCovMilkSelectConfiguredAgentNoopPreservesFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := filepath.Join(home, ".milk", "config.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	original := []byte(`{"agent":"local","agents":[{"name":"local","provider":"local"}]}`)
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}

	changed, err := selectConfiguredAgent("local")
	if err != nil || changed {
		t.Fatalf("selectConfiguredAgent() = %v, %v, want unchanged", changed, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(original) {
		t.Fatalf("unchanged selection rewrote config: %s", data)
	}
}

func TestCovMilkAttachmentRootWithoutCache(t *testing.T) {
	originalRoot := attachmentRoot
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("HOME", "")
	t.Setenv("LOCALAPPDATA", "")
	t.Setenv("USERPROFILE", "")
	if got := originalRoot(); got != "" {
		t.Fatalf("attachmentRoot() = %q without a cache directory", got)
	}
}

func TestCovMilkWriteConfigReportsMarshalAndWriteFailures(t *testing.T) {
	t.Run("unsupported value", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.json")
		if err := writeConfig(path, map[string]any{"bad": make(chan int)}); err == nil {
			t.Fatal("writeConfig() accepted an unsupported value")
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("config file created after marshal failure: %v", err)
		}
	})

	t.Run("temporary path is a directory", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.json")
		if err := os.Mkdir(path+".tmp", 0o700); err != nil {
			t.Fatal(err)
		}
		if err := writeConfig(path, map[string]any{}); err == nil || !strings.Contains(err.Error(), "cannot write milk config") {
			t.Fatalf("writeConfig() error = %v, want temporary write failure", err)
		}
	})
}

func TestCovMilkAgentEntryIgnoresMalformedConfigEntries(t *testing.T) {
	config := map[string]any{"agents": []any{
		"not-an-object",
		map[string]any{"name": "other"},
	}}
	if got := agentEntry(config, "missing"); got != nil {
		t.Fatalf("agentEntry() = %+v, want nil", got)
	}
}

func TestCovMilkWithNativeClaudeEnvironmentBranches(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("withNativeClaude has no Windows environment branches on this platform")
	}

	t.Run("explicit executable wins case insensitively", func(t *testing.T) {
		env := []string{"A=B", "claude_code_executable=C:\\tools\\claude.exe"}
		got := withNativeClaude(env)
		if len(got) != len(env) || got[1] != env[1] {
			t.Fatalf("withNativeClaude() = %v, want unchanged environment", got)
		}
	})

	t.Run("no native executable leaves environment unchanged", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		env := []string{"A=B"}
		got := withNativeClaude(env)
		if len(got) != 1 || got[0] != "A=B" {
			t.Fatalf("withNativeClaude() = %v, want unchanged environment", got)
		}
	})
}
