//go:build !windows

package clilauncher

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestInstallRunsTheExecutable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("FLATPAK_ID", "")
	app := filepath.Join(home, "it's here", "adomnia")
	if err := os.Mkdir(filepath.Dir(app), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(app, []byte("#!/bin/sh\nprintf '%s,' \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(app); err != nil {
		t.Fatal(err)
	}
	command := filepath.Join(home, ".local", "bin", "adomnia")
	if out, err := exec.Command(command, "run", "a b").CombinedOutput(); err != nil || string(out) != "run,a b," {
		t.Fatalf("command = %q, %v", out, err)
	}
	if _, err := Remove(app); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(command); !os.IsNotExist(err) {
		t.Fatalf("the command is still there: %v", err)
	}
}
