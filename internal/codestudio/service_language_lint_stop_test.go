package codestudio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/process/proctest"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/declared/blood"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/rust"
)

// Without this, a page reload left Clippy running for up to half an hour.
func TestClosingTheProjectStopsItsLint(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake tools are shell scripts")
	}
	const slow = "sleep 600 & echo $! > \"$LINT_PID.new\"; mv \"$LINT_PID.new\" \"$LINT_PID\"; wait"
	lintRun := func(service *Service, id, language string) error {
		_, err := service.LintLanguageProject(context.Background(), id, language)
		return err
	}
	previewRun := func(service *Service, id, language string) error {
		_, err := service.PreviewLanguageLintFix(context.Background(), id, language)
		return err
	}
	closeProject := func(service *Service, id string) error { return service.CloseSession(id) }
	shutdown := func(service *Service, _ string) error { service.Shutdown(); return nil }
	for name, test := range map[string]struct {
		language string
		run      func(service *Service, id, language string) error
		stop     func(service *Service, id string) error
	}{
		"lint, project closed":           {blood.ID, lintRun, closeProject},
		"Blood preview, shutdown":        {blood.ID, previewRun, shutdown},
		"Clippy preview, project closed": {rust.ID, previewRun, closeProject},
		"Clippy, shutdown":               {rust.ID, lintRun, shutdown},
	} {
		t.Run(name, func(t *testing.T) {
			pidFile, tools, root := filepath.Join(t.TempDir(), "pid"), t.TempDir(), t.TempDir()
			t.Setenv("LINT_PID", pidFile)
			cargo := strings.Split(fakeCargoFix, "printf 'changed'")[0] + slow
			for tool, body := range map[string]string{"blood": "#!/bin/sh\n" + slow, "cargo": cargo} {
				if err := os.WriteFile(filepath.Join(tools, tool), []byte(body+"\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
			writeFixtureFile(t, root, "shop/package.blood", bloodTestManifest)
			writeFixtureFile(t, root, "shop/src/main.blood", "module shop\n")
			writeFixtureFile(t, root, "app/Cargo.toml", "[package]\nname = \"app\"\n")
			writeFixtureFile(t, root, "app/src/lib.rs", "original")
			service, id := openTrustedFolder(t, root)

			finished := make(chan error, 1)
			go func() { finished <- test.run(service, id, test.language) }()
			pid := 0
			started := waitUntil(func() bool {
				data, _ := os.ReadFile(pidFile)
				pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
				return pid > 0
			})
			if !started {
				t.Fatal("the tool did not start")
			}
			if err := test.stop(service, id); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-finished:
				if !errors.Is(err, context.Canceled) {
					t.Errorf("error = %v", err)
				}
			case <-time.After(10 * time.Second):
				if running, err := os.FindProcess(pid); err == nil {
					_ = running.Kill() // the child of this test
				}
				t.Fatal("the tool was not stopped")
			}
			if !waitUntil(func() bool { return !proctest.Alive(pid) }) {
				t.Error("a process of the tool is alive")
			}
			if len(service.searches) != 0 {
				t.Errorf("jobs left: %d", len(service.searches))
			}
		})
	}
}
