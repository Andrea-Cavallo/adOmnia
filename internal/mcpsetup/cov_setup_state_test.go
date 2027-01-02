package mcpsetup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestFirstRunSkippedForExistingInstallations(t *testing.T) {
	setup := New(func() (string, error) { return server[0], nil }, t.TempDir(), false)
	if setup.FirstRun() {
		t.Fatal("an installation that is not fresh must not be asked")
	}
	if err := setup.Answered(); err != nil {
		t.Fatalf("Answered without a pending question: %v", err)
	}
}

func TestOverviewReportsStateWithoutChanges(t *testing.T) {
	standard := jsonFormat{containers: [][]string{{"mcpServers"}}, entry: standardEntry}
	t.Run("happy path", func(t *testing.T) {
		setup, _, file := newTestSetup(t, standard, "")
		overview, err := setup.Overview(false)
		if err != nil {
			t.Fatal(err)
		}
		if overview.Executable != server[0] || overview.Warning != "" {
			t.Fatalf("overview = %+v", overview)
		}
		if len(overview.Clients) != 1 {
			t.Fatalf("clients = %v", overview.Clients)
		}
		status := overview.Clients[0]
		if status.ID != "test" || status.Name != "Test" || !status.Installed {
			t.Fatalf("status = %+v", status)
		}
		if status.File != file || status.Problem != "" {
			t.Fatalf("status = %+v", status)
		}
		if status.Before != "" || status.After == "" {
			t.Fatalf("a missing file plans a new entry: %+v", status)
		}
		if status.CanRestore {
			t.Fatal("no copy exists yet")
		}
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatal("Overview must not write the client file")
		}
	})
	t.Run("write mode plans the write flag", func(t *testing.T) {
		setup, _, _ := newTestSetup(t, standard, "")
		overview, err := setup.Overview(true)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(overview.Clients[0].After, "--write") {
			t.Fatalf("after = %q", overview.Clients[0].After)
		}
	})
	t.Run("executable error", func(t *testing.T) {
		setup, _, _ := newTestSetup(t, standard, "")
		setup.executable = func() (string, error) { return "", errors.New("no executable") }
		if _, err := setup.Overview(false); err == nil {
			t.Fatal("expected the executable error")
		}
	})
	t.Run("uneditable client file becomes a problem", func(t *testing.T) {
		setup, _, _ := newTestSetup(t, standard, "{\n  // comment\n}")
		overview, err := setup.Overview(false)
		if err != nil {
			t.Fatal(err)
		}
		if overview.Clients[0].Problem == "" {
			t.Fatal("expected a problem for the uneditable file")
		}
	})
}

func TestMovableWarningFlagsTemporaryExecutables(t *testing.T) {
	for name, test := range map[string]struct {
		executable string
		want       bool
	}{
		"temp folder":       {filepath.Join(os.TempDir(), "adomnia.exe"), true},
		"app translocation": {`C:\Apps\apptranslocation\adomnia.exe`, true},
		"appimage mount":    {"/tmp/.mount_abC123/adomnia", true},
		"permanent folder":  {server[0], false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := movableWarning(test.executable) != ""; got != test.want {
				t.Fatalf("movableWarning(%q) warning = %v, want %v", test.executable, got, test.want)
			}
		})
	}
}

func TestServerCommandAddsWriteFlag(t *testing.T) {
	if got := serverCommand("adomnia", true); !slices.Equal(got, []string{"adomnia", "mcp", "--write"}) {
		t.Fatalf("serverCommand(write) = %v", got)
	}
	if got := serverCommand("adomnia", false); !slices.Equal(got, []string{"adomnia", "mcp"}) {
		t.Fatalf("serverCommand(read) = %v", got)
	}
}

func TestStatusNotInstalledClientHasNoPlanForUnknownTools(t *testing.T) {
	standard := jsonFormat{containers: [][]string{{"mcpServers"}}, entry: standardEntry}
	setup, item, _ := newTestSetup(t, standard, "")
	item.installed = func() bool { return false }
	item.tool = "adomnia-test-no-such-tool" // unknown to systemtool on every platform
	item.download = "https://example.invalid"
	status := setup.status(item, server[0], false)
	if status.Installed {
		t.Fatal("expected the client to be missing")
	}
	if status.Install != "" {
		t.Fatalf("an unknown tool has no install plan: %q", status.Install)
	}
	if status.Download != "https://example.invalid" || status.Problem != "" {
		t.Fatalf("status = %+v", status)
	}
}

func TestPlanFileErrors(t *testing.T) {
	standard := jsonFormat{containers: [][]string{{"mcpServers"}}, entry: standardEntry}
	t.Run("file func error", func(t *testing.T) {
		item := client{id: "test", name: "Test", file: func() (string, error) { return "", errors.New("no file") }, installed: func() bool { return true }, format: standard}
		if _, err := plan(item, server); err == nil {
			t.Fatal("expected the file error")
		}
	})
	t.Run("client file is a directory", func(t *testing.T) {
		dir := t.TempDir()
		item := client{id: "test", name: "Test", file: func() (string, error) { return dir, nil }, installed: func() bool { return true }, format: standard}
		if _, err := plan(item, server); err == nil {
			t.Fatal("expected the read error")
		}
	})
	t.Run("missing file plans a new entry", func(t *testing.T) {
		_, item, file := newTestSetup(t, standard, "")
		next, err := plan(item, server)
		if err != nil {
			t.Fatal(err)
		}
		if next.file != file || next.exists {
			t.Fatalf("change = %+v", next)
		}
		if next.name != serverName || next.before != "" || next.after == "" {
			t.Fatalf("change = %+v", next)
		}
	})
}

func TestApplyRejectsUnknownClientAndExecutableErrors(t *testing.T) {
	standard := jsonFormat{containers: [][]string{{"mcpServers"}}, entry: standardEntry}
	t.Run("unknown client", func(t *testing.T) {
		setup, _, _ := newTestSetup(t, standard, "")
		if _, err := setup.Apply("nope", false); err == nil || !strings.Contains(err.Error(), `unknown client "nope"`) {
			t.Fatalf("expected the unknown client error, got %v", err)
		}
	})
	t.Run("executable error", func(t *testing.T) {
		setup, _, _ := newTestSetup(t, standard, "")
		setup.executable = func() (string, error) { return "", errors.New("no executable") }
		if _, err := setup.Apply("test", false); err == nil || !strings.Contains(err.Error(), "no executable") {
			t.Fatalf("expected the executable error, got %v", err)
		}
	})
}

func TestApplyStopsAtConfigureFailure(t *testing.T) {
	standard := jsonFormat{containers: [][]string{{"mcpServers"}}, entry: standardEntry}
	setup, _, _ := newTestSetup(t, standard, "{\n  // comment\n}")
	steps, err := setup.Apply("test", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 1 || steps[0].ID != "configure" || steps[0].Error == "" {
		t.Fatalf("steps = %v", steps)
	}
}

func TestApplyNoOpConfigureThenConnectFailure(t *testing.T) {
	standard := jsonFormat{containers: [][]string{{"mcpServers"}}, entry: standardEntry}
	setup, item, _ := newTestSetup(t, standard, "")
	missing := filepath.Join(t.TempDir(), "missing", "adomnia.exe")
	setup.executable = func() (string, error) { return missing, nil }
	if _, err := setup.configure(item, []string{missing, "mcp"}); err != nil {
		t.Fatal(err)
	}
	steps, err := setup.Apply("test", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 {
		t.Fatalf("steps = %v", steps)
	}
	if steps[0].ID != "configure" || steps[0].Error != "" {
		t.Fatalf("an already configured client is only checked: %+v", steps[0])
	}
	if steps[1].ID != "connect" || steps[1].Error == "" {
		t.Fatalf("the missing executable must fail the connect phase: %+v", steps[1])
	}
}

func TestApplyInstallRefusedWithoutTool(t *testing.T) {
	standard := jsonFormat{containers: [][]string{{"mcpServers"}}, entry: standardEntry}
	setup, item, _ := newTestSetup(t, standard, "")
	item.installed = func() bool { return false }
	item.download = "https://example.invalid"
	setup.clients = []client{item}
	// tool is empty: install refuses before running anything, so no installer runs.
	steps, err := setup.Apply("test", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 1 || steps[0].ID != "install" || !strings.Contains(steps[0].Error, "install Test from https://example.invalid") {
		t.Fatalf("steps = %v", steps)
	}
}

func TestReplaceCasAndMkdirBehavior(t *testing.T) {
	t.Run("conflict when the file changed meanwhile", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(file, []byte("modified"), 0o600); err != nil {
			t.Fatal(err)
		}
		snapshot := change{file: file, data: []byte("original"), exists: true}
		err := replace(snapshot, []byte("new"))
		if err == nil || !strings.Contains(err.Error(), "changed while adOmnia was editing") {
			t.Fatalf("expected the conflict error, got %v", err)
		}
		if got := read(t, file); got != "modified" {
			t.Fatalf("the file must stay untouched: %q", got)
		}
	})
	t.Run("writes when the file is unchanged", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(file, []byte("original"), 0o600); err != nil {
			t.Fatal(err)
		}
		snapshot := change{file: file, data: []byte("original"), exists: true}
		if err := replace(snapshot, []byte("new")); err != nil {
			t.Fatal(err)
		}
		if got := read(t, file); got != "new" {
			t.Fatalf("file = %q", got)
		}
	})
	t.Run("creates missing parent folders", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "sub", "config.json")
		snapshot := change{file: file, exists: false}
		if err := replace(snapshot, []byte("new")); err != nil {
			t.Fatal(err)
		}
		if got := read(t, file); got != "new" {
			t.Fatalf("file = %q", got)
		}
	})
	t.Run("mkdir failure when a parent is a file", func(t *testing.T) {
		blocker := filepath.Join(t.TempDir(), "blocker")
		if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		snapshot := change{file: filepath.Join(blocker, "config.json"), exists: false}
		if err := replace(snapshot, []byte("new")); err == nil {
			t.Fatal("expected the mkdir error")
		}
	})
	t.Run("read failure when the path is a directory", func(t *testing.T) {
		snapshot := change{file: t.TempDir(), exists: true}
		if err := replace(snapshot, []byte("new")); err == nil {
			t.Fatal("expected the read error")
		}
	})
}

func TestRestoreMissingAndSuccess(t *testing.T) {
	standard := jsonFormat{containers: [][]string{{"mcpServers"}}, entry: standardEntry}
	t.Run("unknown client", func(t *testing.T) {
		setup, _, _ := newTestSetup(t, standard, "")
		if err := setup.Restore("nope"); err == nil || !strings.Contains(err.Error(), `unknown client "nope"`) {
			t.Fatalf("expected the unknown client error, got %v", err)
		}
	})
	t.Run("no copy to restore", func(t *testing.T) {
		setup, _, _ := newTestSetup(t, standard, "")
		if err := setup.Restore("test"); err == nil || !strings.Contains(err.Error(), "there is no copy to restore") {
			t.Fatalf("expected the missing copy error, got %v", err)
		}
	})
	t.Run("success restores the file and retires the copy", func(t *testing.T) {
		content := "{\n  \"mcpServers\": {\n    \"rea\": {\"command\": \"node\"}\n  }\n}\n"
		setup, item, file := newTestSetup(t, standard, content)
		if _, err := setup.configure(item, server); err != nil {
			t.Fatal(err)
		}
		if read(t, file) == content {
			t.Fatal("configure must change the file first")
		}
		if err := setup.Restore("test"); err != nil {
			t.Fatal(err)
		}
		if got := read(t, file); got != content {
			t.Fatalf("restored:\n%q\nwant:\n%q", got, content)
		}
		if latest := setup.latestBackup("test"); latest != "" {
			t.Fatalf("the restored copy is retired: %q", latest)
		}
		if retired := setup.backups("test", restoredSuffix); len(retired) != 1 {
			t.Fatalf("expected one retired copy, got %v", retired)
		}
	})
}

func TestBackupRetentionAndLookup(t *testing.T) {
	standard := jsonFormat{containers: [][]string{{"mcpServers"}}, entry: standardEntry}
	t.Run("prunes copies beyond the kept limit", func(t *testing.T) {
		setup, _, _ := newTestSetup(t, standard, "")
		oldest := ""
		for i := 1; i <= keptBackups; i++ {
			name := fmt.Sprintf("test_200001%02dT000000.000000000.bak", i)
			if i == 1 {
				oldest = name
			}
			if err := os.WriteFile(filepath.Join(setup.folder, name), []byte("old"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := setup.backup("test", []byte("new")); err != nil {
			t.Fatal(err)
		}
		if kept := setup.backups("test", ""); len(kept) != keptBackups {
			t.Fatalf("kept %d copies, want %d", len(kept), keptBackups)
		}
		if _, err := os.Stat(filepath.Join(setup.folder, oldest)); !os.IsNotExist(err) {
			t.Fatal("the oldest copy must be pruned")
		}
		if setup.latestBackup("test") == "" {
			t.Fatal("the new copy must be the latest")
		}
	})
	t.Run("mkdir failure when the folder is a file", func(t *testing.T) {
		blocker := filepath.Join(t.TempDir(), "blocker")
		if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		setup := New(func() (string, error) { return server[0], nil }, blocker, false)
		if err := setup.backup("test", []byte("data")); err == nil {
			t.Fatal("expected the mkdir error")
		}
	})
	t.Run("backups sorts copies and refuses bad patterns", func(t *testing.T) {
		setup, _, _ := newTestSetup(t, standard, "")
		for _, name := range []string{"test_20000102T000000.000000000.bak", "test_20000101T000000.000000000.bak"} {
			if err := os.WriteFile(filepath.Join(setup.folder, name), []byte("old"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		got := setup.backups("test", "")
		if len(got) != 2 || !strings.HasSuffix(got[0], "20000101T000000.000000000.bak") || !strings.HasSuffix(got[1], "20000102T000000.000000000.bak") {
			t.Fatalf("backups = %v", got)
		}
		if latest := setup.latestBackup("test"); latest != got[1] {
			t.Fatalf("latestBackup = %q, want %q", latest, got[1])
		}
		if latest := setup.latestBackup("other"); latest != "" {
			t.Fatalf("latestBackup without copies = %q", latest)
		}
		if bad := setup.backups("test[", ""); bad != nil {
			t.Fatalf("a bad glob pattern must return nil, got %v", bad)
		}
	})
}
