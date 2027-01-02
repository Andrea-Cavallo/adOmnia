package milk

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCovMilkSettingsStoreReportsTemporaryWriteFailure(t *testing.T) {
	store := NewSettingsStoreFile(t.TempDir(), "settings.json")
	if err := os.Mkdir(store.path+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}

	if _, err := store.Save(Settings{Enabled: true}); err == nil || !strings.Contains(err.Error(), "cannot write milk settings") {
		t.Fatalf("Save() error = %v, want temporary write failure", err)
	}
}

func TestCovMilkProjectPermissionStoreAtomicWriteFailures(t *testing.T) {
	root := t.TempDir()
	rules := map[string]string{PermissionRead: RuleAllow}

	t.Run("temporary path is a directory", func(t *testing.T) {
		store := NewProjectPermissionStore(t.TempDir())
		if err := os.Mkdir(store.path+".tmp", 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Save(root, rules); err == nil || !strings.Contains(err.Error(), "cannot write project permission rules") {
			t.Fatalf("Save() error = %v, want temporary write failure", err)
		}
	})

	t.Run("rename failure removes temporary file", func(t *testing.T) {
		store := NewProjectPermissionStore(t.TempDir())
		if err := os.MkdirAll(store.path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(store.path, "child"), []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Save(root, rules); err == nil || !strings.Contains(err.Error(), "cannot save project permission rules") {
			t.Fatalf("Save() error = %v, want rename failure", err)
		}
		if _, err := os.Stat(store.path + ".tmp"); !os.IsNotExist(err) {
			t.Fatalf("temporary file remains after rename failure: %v", err)
		}
	})
}

func TestCovMilkMainWorktreeAcceptsRelativeGitPointers(t *testing.T) {
	main := t.TempDir()
	admin := filepath.Join(main, ".git", "worktrees", "task")
	worktree := filepath.Join(t.TempDir(), "wt")
	if err := os.MkdirAll(admin, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(worktree, 0o700); err != nil {
		t.Fatal(err)
	}
	relativeAdmin, err := filepath.Rel(worktree, admin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktree, ".git"), []byte("gitdir: "+relativeAdmin+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(admin, "gitdir"), []byte(".git\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if got := mainWorktree(worktree); !samePath(got, main) {
		t.Fatalf("mainWorktree() = %q, want %q", got, main)
	}
}

func TestCovMilkMCPServerStoreRejectsCorruptAndInvalidFiles(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
	}{
		{name: "malformed JSON", data: "{bad"},
		{name: "invalid server", data: `[{"name":"bad","command":"tool","url":"https://example.test"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := NewMCPServerStore(t.TempDir())
			if err := os.WriteFile(store.path, []byte(tc.data), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := store.Load(); got != nil {
				t.Fatalf("Load() = %+v, want nil for invalid store", got)
			}
		})
	}
}

func TestCovMilkMCPServerValidationLimitAndNilArgs(t *testing.T) {
	servers := make([]MCPServer, 33)
	for index := range servers {
		servers[index] = MCPServer{Name: fmt.Sprintf("server-%d", index), Command: "tool"}
	}
	if _, err := ValidateMCPServers(servers); err == nil || !strings.Contains(err.Error(), "too many") {
		t.Fatalf("ValidateMCPServers() error = %v, want server limit", err)
	}

	store := NewMCPServerStore(t.TempDir())
	if _, err := store.Save([]MCPServer{{Name: "missing-transport"}}); err == nil {
		t.Fatal("Save() accepted a server without a transport")
	}
	valid, err := ValidateMCPServers([]MCPServer{{Name: " local ", Command: " tool "}})
	if err != nil {
		t.Fatal(err)
	}
	if valid[0].Name != "local" || valid[0].Command != "tool" {
		t.Fatalf("validation did not trim transport fields: %+v", valid[0])
	}
	args, ok := valid[0].acpParams()["args"].([]string)
	if !ok || args == nil || len(args) != 0 {
		t.Fatalf("nil args must become an empty ACP list: %#v", valid[0].acpParams()["args"])
	}
}

func TestCovMilkMCPServerStoreAtomicWriteFailures(t *testing.T) {
	valid := []MCPServer{{Name: "local", Command: "tool"}}

	t.Run("parent is a file", func(t *testing.T) {
		blocker := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		store := NewMCPServerStore(filepath.Join(blocker, "child"))
		if _, err := store.Save(valid); err == nil || !strings.Contains(err.Error(), "cannot create settings folder") {
			t.Fatalf("Save() error = %v, want folder creation failure", err)
		}
	})

	t.Run("temporary path is a directory", func(t *testing.T) {
		store := NewMCPServerStore(t.TempDir())
		if err := os.Mkdir(store.path+".tmp", 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Save(valid); err == nil || !strings.Contains(err.Error(), "cannot write MCP servers") {
			t.Fatalf("Save() error = %v, want temporary write failure", err)
		}
	})

	t.Run("rename failure removes temporary file", func(t *testing.T) {
		store := NewMCPServerStore(t.TempDir())
		if err := os.MkdirAll(store.path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(store.path, "child"), []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Save(valid); err == nil || !strings.Contains(err.Error(), "cannot save MCP servers") {
			t.Fatalf("Save() error = %v, want rename failure", err)
		}
		if _, err := os.Stat(store.path + ".tmp"); !os.IsNotExist(err) {
			t.Fatalf("temporary file remains after rename failure: %v", err)
		}
	})
}

func TestCovMilkBuiltinMCPServerRespectsDisableAndUserOverride(t *testing.T) {
	if got := withBuiltinMCPServer(nil, t.TempDir(), true); len(got) != 0 {
		t.Fatalf("disabled builtin returned servers: %+v", got)
	}
	custom := []MCPServer{{Name: "adomnia", Command: "custom"}}
	got := withBuiltinMCPServer(custom, t.TempDir(), false)
	if len(got) != 1 || got[0].Command != "custom" {
		t.Fatalf("user server was replaced by builtin: %+v", got)
	}
}
