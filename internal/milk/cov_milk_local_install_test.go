package milk

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCovMilkDefaultInstallPathValidatesEnvironment(t *testing.T) {
	var want string
	if runtime.GOOS == "windows" {
		t.Setenv("LOCALAPPDATA", "")
		if _, err := DefaultInstallPath(); err == nil {
			t.Fatal("DefaultInstallPath() succeeded without LOCALAPPDATA")
		}
		local := t.TempDir()
		t.Setenv("LOCALAPPDATA", local)
		want = filepath.Join(local, "milk", "bin", "milk.exe")
	} else {
		t.Setenv("HOME", "")
		t.Setenv("USERPROFILE", "")
		if _, err := DefaultInstallPath(); err == nil {
			t.Fatal("DefaultInstallPath() succeeded without a home folder")
		}
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("USERPROFILE", home)
		want = filepath.Join(home, ".local", "bin", "milk")
	}

	got, err := DefaultInstallPath()
	if err != nil || got != want {
		t.Fatalf("DefaultInstallPath() = %q, %v, want %q", got, err, want)
	}
}

func TestCovMilkInstallReturnsPathFailureBeforeDownload(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Setenv("LOCALAPPDATA", "")
	} else {
		t.Setenv("HOME", "")
		t.Setenv("USERPROFILE", "")
		t.Setenv("HOMEDRIVE", "")
		t.Setenv("HOMEPATH", "")
	}
	manager := NewManager(NewSettingsStore(t.TempDir()))

	if _, err := manager.Install(context.Background()); err == nil {
		t.Fatal("Install() succeeded without a valid install path")
	}
	if manager.Status().State == StateInstalling {
		t.Fatal("Install() started a download after install-path validation failed")
	}
}

func TestCovMilkResolveMilkRejectsMissingConfiguredBinary(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing-milk")
	if _, err := resolveMilk(Settings{BinaryPath: missing}, ""); err == nil {
		t.Fatal("resolveMilk() accepted a missing configured binary")
	}
}
