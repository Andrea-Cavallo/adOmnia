package systemtool

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMergePathAppendsOnlyMissingAbsoluteFolders(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	got := filepath.SplitList(mergePath(first, []string{first + string(filepath.Separator), "relative", "", second, second}))
	if len(got) != 2 || got[0] != first || got[1] != second {
		t.Fatalf("merged = %q", got)
	}
}

func TestRefreshPathKeepsTheProcessFoldersFirst(t *testing.T) {
	folder := t.TempDir()
	t.Setenv("PATH", folder)
	RefreshPath()
	if got := filepath.SplitList(os.Getenv("PATH")); got[0] != folder {
		t.Fatalf("PATH = %q", got)
	}
}

func TestInstallPlan(t *testing.T) {
	found := func(name string) (string, error) { return "/bin/" + name, nil }
	missing := func(string) (string, error) { return "", errors.New("missing") }
	plan, err := installPlan("clang++", "windows", found)
	if err != nil || plan.Executable != "/bin/winget" || !strings.Contains(plan.Command, "BrechtSanders.WinLibs.POSIX.UCRT") {
		t.Fatalf("windows plan = %+v %v", plan, err)
	}
	if plan, err := installPlan("php", "darwin", found); err != nil || plan.Command != "brew install php" {
		t.Fatalf("mac plan = %+v %v", plan, err)
	}
	for name, run := range map[string]func() error{
		"apt install build-essential": func() error { _, err := installPlan("g++", "linux", found); return err },
		"winget is not available":     func() error { _, err := installPlan("php", "windows", missing); return err },
		"cannot install nonsense":     func() error { _, err := installPlan("nonsense", "windows", found); return err },
		"no winget package":           func() error { _, err := installPlan("Rscript", "windows", found); return err },
	} {
		if err := run(); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("want %q, got %v", name, err)
		}
	}
}
