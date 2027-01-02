package archify

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func covArchifySetHome(t *testing.T, home string) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
}

func covArchifyWriteFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create fixture parent %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write fixture %s: %v", path, err)
	}
}

func covArchifyMarker(t *testing.T, version, digest string) []byte {
	t.Helper()
	data, err := json.Marshal(marker{Repository: Repository, Version: version, SHA256: digest})
	if err != nil {
		t.Fatalf("marshal marker: %v", err)
	}
	return data
}

func covArchifyWriteInstallation(t *testing.T, dir string, markerData []byte) {
	t.Helper()
	covArchifyWriteFixture(t, CliFile(dir), "#!/usr/bin/env node\n")
	if markerData != nil {
		covArchifyWriteFixture(t, filepath.Join(dir, markerFile), string(markerData))
	}
}

func covArchifyBlockDownload(t *testing.T) {
	t.Helper()
	oldURL := assetURL
	// A malformed URL makes an accidental download fail before network access.
	assetURL = "http://[::1"
	t.Cleanup(func() { assetURL = oldURL })
}

func covArchifyEmptyPath(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	t.Setenv("NoDefaultCurrentDirectoryInExePath", "1")
	t.Setenv("PATHEXT", ".EXE")
}

func covArchifyFakeNode(t *testing.T, version string, exitCode int) string {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "node-calls.log")
	t.Setenv("ARCHIFY_COV_NODE_LOG", logPath)
	t.Setenv("PATH", dir)
	t.Setenv("NoDefaultCurrentDirectoryInExePath", "1")
	code := strconv.Itoa(exitCode)
	if runtime.GOOS == "windows" {
		t.Setenv("PATHEXT", ".BAT;.CMD")
		script := "@echo off\r\n" +
			"if \"%~1\"==\"--version\" (\r\n" +
			"echo " + version + "\r\n" +
			"exit /b " + code + "\r\n" +
			")\r\n" +
			"echo %*>>\"%ARCHIFY_COV_NODE_LOG%\"\r\n" +
			"exit /b 97\r\n"
		if err := os.WriteFile(filepath.Join(dir, "node.bat"), []byte(script), 0o755); err != nil {
			t.Fatalf("write fake node: %v", err)
		}
		return logPath
	}
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = \"--version\" ]; then\n" +
		"printf '%s\\n' '" + version + "'\n" +
		"exit " + code + "\n" +
		"fi\n" +
		"printf '%s\\n' \"$*\" >> \"$ARCHIFY_COV_NODE_LOG\"\n" +
		"exit 97\n"
	path := filepath.Join(dir, "node")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake node: %v", err)
	}
	return logPath
}

func covArchifyAssertNoLaunch(t *testing.T, logPath string) {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		t.Fatalf("read fake node log: %v", err)
	}
	if strings.TrimSpace(string(data)) != "" {
		t.Fatalf("fake node received a non-version invocation: %s", data)
	}
}

func TestCovArchifyDirDetectPlanInstallUseHomeOverrides(t *testing.T) {
	home := t.TempDir()
	windowsHome := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", windowsHome)
	wantHome := home
	if runtime.GOOS == "windows" {
		wantHome = windowsHome
	}
	wantDir := filepath.Join(wantHome, ".adomnia", "archify")

	gotDir, err := Dir()
	if err != nil {
		t.Fatalf("Dir: %v", err)
	}
	if gotDir != wantDir {
		t.Fatalf("Dir = %q, want %q", gotDir, wantDir)
	}

	covArchifyFakeNode(t, "v22.14.0", 0)
	status, err := Detect()
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if status.Dir != wantDir || status.PackageDir != filepath.Join(wantDir, packageDir) || status.CliFile != CliFile(wantDir) {
		t.Errorf("Detect paths = %+v, want dir %q", status, wantDir)
	}
	if status.Installed || status.Managed || status.Current {
		t.Errorf("fresh Detect status = %+v, want no installation", status)
	}
	if !status.NodeFound || status.NodeVersion != "v22.14.0" {
		t.Errorf("Detect node = %q, %v; want fake v22.14.0", status.NodeVersion, status.NodeFound)
	}

	plan, err := PlanInstall()
	if err != nil {
		t.Fatalf("PlanInstall: %v", err)
	}
	if plan.Dir != wantDir {
		t.Errorf("PlanInstall dir = %q, want %q", plan.Dir, wantDir)
	}
	for _, part := range []string{Repository, Version, wantDir, "sha256 verified"} {
		if !strings.Contains(plan.Command, part) {
			t.Errorf("PlanInstall command %q does not contain %q", plan.Command, part)
		}
	}
	if !strings.Contains(plan.Note, "Apache-2.0") || !strings.Contains(plan.Note, "Node.js 18") {
		t.Errorf("PlanInstall note lacks install requirements: %q", plan.Note)
	}
	if _, err := os.Stat(wantDir); !os.IsNotExist(err) {
		t.Errorf("Dir/Detect/PlanInstall created %s: %v", wantDir, err)
	}
}

func TestCovArchifyHomeErrorsPropagate(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	if _, err := Dir(); err == nil || !strings.Contains(err.Error(), "home folder") {
		t.Errorf("Dir error = %v, want missing home error", err)
	}
	if _, err := Detect(); err == nil || !strings.Contains(err.Error(), "home folder") {
		t.Errorf("Detect error = %v, want missing home error", err)
	}
	if _, err := PlanInstall(); err == nil || !strings.Contains(err.Error(), "home folder") {
		t.Errorf("PlanInstall error = %v, want missing home error", err)
	}
}

func TestCovArchifyDetectMarkerStates(t *testing.T) {
	currentMarker := covArchifyMarker(t, Version, SHA256)
	staleMarker := covArchifyMarker(t, "v3.3.5", "older-digest")
	wrongDigestMarker := covArchifyMarker(t, Version, "wrong-digest")
	emptyVersionMarker := covArchifyMarker(t, "", SHA256)
	cases := []struct {
		name          string
		cliState      string
		marker        []byte
		wantInstalled bool
		wantManaged   bool
		wantCurrent   bool
		wantVersion   string
	}{
		{name: "unmanaged installation without marker", cliState: "file", wantInstalled: true},
		{name: "managed current marker", cliState: "file", marker: currentMarker, wantInstalled: true, wantManaged: true, wantCurrent: true, wantVersion: Version},
		{name: "managed stale marker", cliState: "file", marker: staleMarker, wantInstalled: true, wantManaged: true, wantVersion: "v3.3.5"},
		{name: "managed marker with wrong digest", cliState: "file", marker: wrongDigestMarker, wantInstalled: true, wantManaged: true, wantVersion: Version},
		{name: "corrupt marker is unmanaged", cliState: "file", marker: []byte("{not-json"), wantInstalled: true},
		{name: "marker without version is unmanaged", cliState: "file", marker: emptyVersionMarker, wantInstalled: true},
		{name: "directory at CLI path is not installed", cliState: "directory", marker: currentMarker},
		{name: "marker without CLI is not installed", cliState: "missing", marker: currentMarker},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			covArchifySetHome(t, home)
			covArchifyFakeNode(t, "v22.14.0", 0)
			dir, err := Dir()
			if err != nil {
				t.Fatalf("Dir: %v", err)
			}
			switch tc.cliState {
			case "directory":
				if err := os.MkdirAll(CliFile(dir), 0o755); err != nil {
					t.Fatalf("create CLI directory: %v", err)
				}
			case "missing":
			default:
				covArchifyWriteFixture(t, CliFile(dir), "#!/usr/bin/env node\n")
			}
			if tc.marker != nil {
				covArchifyWriteFixture(t, filepath.Join(dir, markerFile), string(tc.marker))
			}

			status, err := Detect()
			if err != nil {
				t.Fatalf("Detect: %v", err)
			}
			if status.Installed != tc.wantInstalled || status.Managed != tc.wantManaged || status.Current != tc.wantCurrent || status.Version != tc.wantVersion {
				t.Errorf("Detect status = %+v, want installed=%v managed=%v current=%v version=%q", status, tc.wantInstalled, tc.wantManaged, tc.wantCurrent, tc.wantVersion)
			}
			if !status.NodeFound || status.NodeVersion != "v22.14.0" {
				t.Errorf("Detect node = %q, %v; want fake node", status.NodeVersion, status.NodeFound)
			}
		})
	}
}

func TestCovArchifyInstallRefusesUnmanagedBeforeDownload(t *testing.T) {
	home := t.TempDir()
	covArchifySetHome(t, home)
	covArchifyFakeNode(t, "v22.14.0", 0)
	dir, err := Dir()
	if err != nil {
		t.Fatalf("Dir: %v", err)
	}
	covArchifyWriteInstallation(t, dir, nil)
	covArchifyBlockDownload(t)

	status, err := Install(t.Context())
	if err == nil || !strings.Contains(err.Error(), "did not install") {
		t.Fatalf("Install error = %v, want unmanaged refusal", err)
	}
	if strings.Contains(err.Error(), "cannot download") {
		t.Fatalf("Install reached download instead of refusing: %v", err)
	}
	if !status.Installed || status.Managed {
		t.Errorf("Install status = %+v, want existing unmanaged installation", status)
	}
	if _, statErr := os.Stat(filepath.Join(dir, markerFile)); !os.IsNotExist(statErr) {
		t.Errorf("Install wrote a marker during refusal: %v", statErr)
	}
}

func TestCovArchifyInstallRefusesMissingNodeBeforeDownload(t *testing.T) {
	covArchifySetHome(t, t.TempDir())
	covArchifyEmptyPath(t)
	covArchifyBlockDownload(t)

	status, err := Install(t.Context())
	if err == nil || !strings.Contains(err.Error(), "Node.js 18 or newer") {
		t.Fatalf("Install error = %v, want missing Node refusal", err)
	}
	if strings.Contains(err.Error(), "cannot download") {
		t.Fatalf("Install reached download instead of refusing: %v", err)
	}
	if status.Installed || status.NodeFound {
		t.Errorf("Install status = %+v, want no installation and no Node", status)
	}
}

func TestCovArchifyInstallHomeErrorBeforeDownload(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	covArchifyBlockDownload(t)
	if _, err := Install(t.Context()); err == nil || !strings.Contains(err.Error(), "home folder") {
		t.Fatalf("Install error = %v, want missing home error", err)
	}
}

func TestCovArchifyNodeVersionWithFakeExecutable(t *testing.T) {
	t.Run("accepted version", func(t *testing.T) {
		covArchifyFakeNode(t, "v22.14.0", 0)
		got, err := nodeVersion()
		if err != nil || got != "v22.14.0" {
			t.Fatalf("nodeVersion = %q, %v; want v22.14.0", got, err)
		}
	})
	t.Run("old version", func(t *testing.T) {
		covArchifyFakeNode(t, "v16.20.2", 0)
		if _, err := nodeVersion(); err == nil || !strings.Contains(err.Error(), "18 or newer") {
			t.Fatalf("nodeVersion error = %v, want version refusal", err)
		}
	})
	t.Run("malformed version", func(t *testing.T) {
		covArchifyFakeNode(t, "not-a-version", 0)
		if _, err := nodeVersion(); err == nil {
			t.Fatal("nodeVersion accepted malformed helper output")
		}
	})
	t.Run("helper failure", func(t *testing.T) {
		covArchifyFakeNode(t, "v22.14.0", 1)
		if _, err := nodeVersion(); err == nil {
			t.Fatal("nodeVersion ignored helper failure")
		}
	})
	t.Run("missing executable", func(t *testing.T) {
		covArchifyEmptyPath(t)
		if _, err := nodeVersion(); err == nil {
			t.Fatal("nodeVersion found a node outside the isolated PATH")
		}
	})
}
