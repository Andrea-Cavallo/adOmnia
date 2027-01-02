//go:build windows

package clilauncher

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBinFolderFindsBundledAndPortableLaunchers(t *testing.T) {
	executable := filepath.Join(t.TempDir(), "adomnia.exe")
	bundled := filepath.Join(filepath.Dir(executable), "bin")
	if err := os.MkdirAll(bundled, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundled, "adomnia.cmd"), []byte(" launcher "), 0o755); err != nil {
		t.Fatal(err)
	}
	folder, isBundled, err := binFolder(executable)
	if err != nil || !isBundled || folder != bundled {
		t.Fatalf("bundled binFolder = %q, %v, %v", folder, isBundled, err)
	}

	portableExecutable := filepath.Join(t.TempDir(), "adomnia.exe")
	local := t.TempDir()
	t.Setenv("LOCALAPPDATA", local)
	folder, isBundled, err = binFolder(portableExecutable)
	want := filepath.Join(local, "adOmnia", "bin")
	if err != nil || isBundled || folder != want {
		t.Fatalf("portable binFolder = %q, %v, %v, want %q", folder, isBundled, err, want)
	}

	t.Setenv("LOCALAPPDATA", "")
	if _, _, err := binFolder(portableExecutable); err == nil || !strings.Contains(err.Error(), "LOCALAPPDATA") {
		t.Fatalf("missing LOCALAPPDATA error = %v", err)
	}
}

func TestCmdLauncherPathVariants(t *testing.T) {
	got, err := cmdLauncher(`C:\Tools\100% apps\adomnia.exe`, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `"C:\Tools\100%% apps\adomnia.exe" %*`) || strings.Contains(got, "%USERPROFILE%") {
		t.Fatalf("absolute launcher = %q", got)
	}

	home := `C:\Users\Andrea`
	got, err = cmdLauncher(`c:\users\andrea\Tools\adomnia.exe`, home)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `"%USERPROFILE%\Tools\adomnia.exe" %*`) {
		t.Fatalf("home-relative launcher = %q", got)
	}

	got, err = cmdLauncher(`C:\Users\AndreaOther\adomnia.exe`, home)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "%USERPROFILE%") || !strings.Contains(got, `"C:\Users\AndreaOther\adomnia.exe" %*`) {
		t.Fatalf("similar-prefix path must stay absolute: %q", got)
	}
}
