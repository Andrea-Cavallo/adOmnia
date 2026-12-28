//go:build !windows

package systemtool

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSystemPathFindsTheBloodToolchain(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("BLOOD_HOME", "")
	blood := filepath.Join(home, ".blood", "bin")
	if err := os.MkdirAll(blood, 0o700); err != nil {
		t.Fatal(err)
	}
	folders := systemPath()
	if !slices.Contains(folders, blood) {
		t.Fatalf("systemPath = %v, want %s", folders, blood)
	}
	if slices.Contains(folders, filepath.Join(home, ".local", "bin")) {
		t.Fatal("a missing folder must not be added")
	}

	custom := filepath.Join(t.TempDir(), "toolchain")
	if err := os.MkdirAll(filepath.Join(custom, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BLOOD_HOME", custom)
	if folders := systemPath(); !slices.Contains(folders, filepath.Join(custom, "bin")) {
		t.Fatalf("BLOOD_HOME ignored: %v", folders)
	}
}

func TestLookPathFindsBloodOutsideThePath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("BLOOD_HOME", "")
	bin := filepath.Join(home, ".blood", "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "blood"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	got, err := LookPath("blood")
	if err != nil || got != filepath.Join(bin, "blood") {
		t.Fatalf("LookPath = %q, %v", got, err)
	}
}
