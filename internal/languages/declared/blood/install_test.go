package blood

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/toolmanifest"
)

const localAppData = `C:\Users\Ada Lovelace\AppData\Local`

var hostileVersions = []string{"1.2.3; rm -rf x", "v1.2.3", "1.2", "1.2.3\n", "1.2.3 --root /", "$(id)", "latest"}

func TestInstallPlanPerHost(t *testing.T) {
	t.Setenv("BLOOD_HOME", "")
	t.Setenv("HOME", "/home/ada")
	t.Setenv("LOCALAPPDATA", localAppData)
	revision := "https://raw.githubusercontent.com/anomalyco/blood/c28f09053cb2fdabfd3bd6ee6aa8222ad3614309/tools/install/"
	posix := []string{revision + "install.sh", "aa370ee4ec5204e7c76273840e27af55ca55a72f8171f29de323aae0ad6a2a6e"}
	windows := []string{revision + "install.ps1", "65312de2da87419dd4a60c38e50d41441c3e292e21a97235ced05e5b0eee9c50"}
	for _, test := range []struct {
		host          host
		version       string
		executable    string
		command, note []string
	}{
		{host{"linux", "amd64"}, "", "sh", append(posix, `sh "$d/extract/install.sh" '--repo' 'anomalyco/blood' '--version' 'latest'`), []string{"latest Blood", filepath.Join("/home/ada", ".blood")}},
		{host{"linux", "arm64"}, "0.0.29", "sh", append(posix, `sh "$d/extract/install.sh" '--repo' 'anomalyco/blood' '--version' '0.0.29'`), []string{"Blood 0.0.29"}},
		{host{"darwin", "arm64"}, "", "sh", append(posix, "shasum -a 256"), []string{"network"}},
		{host{"windows", "amd64"}, "0.0.30", "powershell.exe", append(windows, "-File $s '-Repo' 'anomalyco/blood' '-Version' '0.0.30'"), []string{localAppData + `\Programs\Blood`, "user PATH"}},
	} {
		plan, err := test.host.installPlan(t.TempDir(), test.version)
		if err != nil {
			t.Errorf("%v: %v", test.host, err)
			continue
		}
		if plan.Executable != test.executable || plan.Timeout <= 0 || len(plan.Languages) != 1 || plan.Languages[0] != ID {
			t.Errorf("%v plan = %+v", test.host, plan)
		}
		if plan.Command != plan.Executable+" "+strings.Join(plan.Arguments, " ") {
			t.Errorf("%v shows another command than it runs: %s", test.host, plan.Command)
		}
		for _, want := range test.command {
			if !strings.Contains(plan.Command, want) {
				t.Errorf("%v command lacks %q: %s", test.host, want, plan.Command)
			}
		}
		for _, want := range test.note {
			if !strings.Contains(plan.Note, want) {
				t.Errorf("%v note lacks %q: %s", test.host, want, plan.Note)
			}
		}
	}
}

func TestInstallPlanNamesBloodHome(t *testing.T) {
	t.Setenv("BLOOD_HOME", "/opt/my blood")
	plan, err := host{"linux", "amd64"}.installPlan(t.TempDir(), "")
	if err != nil || !strings.Contains(plan.Note, "/opt/my blood") || strings.Contains(plan.Note, "user PATH") {
		t.Fatalf("note = %q, %v", plan.Note, err)
	}
}

func TestInstallPlanRefusesHostsWithoutAPackage(t *testing.T) {
	for target, want := range map[host]string{
		{"darwin", "amd64"}:  "Intel",
		{"windows", "arm64"}: "Windows (x64)",
		{"freebsd", "amd64"}: "Linux (x64, ARM64), macOS (Apple silicon) and Windows (x64)",
	} {
		if _, err := target.installPlan(t.TempDir(), ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v install = %v, want %q", target, err, want)
		}
		if _, err := target.toolchainPlan("/bin/blood", t.TempDir(), "0.0.30"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v toolchain = %v, want %q", target, err, want)
		}
	}
}

func TestVersionNeverReachesACommandLineUnchecked(t *testing.T) {
	t.Setenv("LOCALAPPDATA", localAppData)
	for _, version := range hostileVersions {
		for _, target := range []host{{"linux", "amd64"}, {"windows", "amd64"}} {
			if _, err := target.installPlan(t.TempDir(), version); err == nil {
				t.Errorf("%v install accepted %q", target, version)
			}
			if _, err := target.toolchainPlan("blood", t.TempDir(), version); err == nil {
				t.Errorf("%v toolchain install accepted %q", target, version)
			}
		}
		if _, _, err := UsePlan("blood", t.TempDir(), version); err == nil {
			t.Errorf("use accepted %q", version)
		}
	}
	if _, err := (host{"linux", "amd64"}).toolchainPlan("blood", t.TempDir(), ""); err == nil {
		t.Error("a toolchain needs a version")
	}
}

// The checksum is what makes a downloaded script safe to run: a changed file must never start.
func TestInstallerRunsOnlyWhenItsChecksumMatches(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("runs the POSIX command")
	}
	marker := filepath.Join(t.TempDir(), "ran")
	script := "#!/bin/sh\nprintf '%s ' \"$@\" >'" + marker + "'\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(script)) }))
	t.Cleanup(server.Close)
	run := func(sha256 string) error {
		download := host{runtime.GOOS, runtime.GOARCH}.installer(filepath.Join(t.TempDir(), "with space"), []string{"--version", "0.0.30"})
		if download.URL = server.URL; sha256 != "" {
			download.SHA256 = sha256
		}
		executable, arguments := download.CommandFor(runtime.GOOS)
		return exec.CommandContext(t.Context(), executable, arguments...).Run()
	}
	if err := run(""); err == nil {
		t.Error("a mismatch must fail")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a script with another checksum was executed")
	}
	if err := run(toolmanifest.Digest([]byte(script))); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(marker); err != nil || string(got) != "--version 0.0.30 " {
		t.Fatalf("arguments = %q, %v", got, err)
	}
}

func TestToolchainPlan(t *testing.T) {
	t.Setenv("HOME", "/home/ada")
	plan, err := host{"linux", "amd64"}.toolchainPlan("/opt/blood/bin/blood", t.TempDir(), "0.0.29")
	if err != nil || plan.Executable != "/opt/blood/bin/blood" || plan.Command != "BLOOD_TOOLCHAIN_REPO=anomalyco/blood blood toolchain install 0.0.29" || plan.Environment["BLOOD_TOOLCHAIN_REPO"] != "anomalyco/blood" || strings.Join(plan.Arguments, " ") != "toolchain install 0.0.29" {
		t.Fatalf("plan = %+v, %v", plan, err)
	}

	// Blood cannot install a version on Windows: its installer puts it where `toolchain list` looks.
	t.Setenv("LOCALAPPDATA", localAppData)
	plan, err = host{"windows", "amd64"}.toolchainPlan(`C:\blood.exe`, t.TempDir(), "0.0.29")
	if err != nil || !strings.Contains(plan.Command, `'-Version' '0.0.29' '-InstallRoot' '`+localAppData+`\Blood\toolchains\v0.0.29' '-NoPathUpdate'`) || strings.Contains(plan.Note, "user PATH") {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	t.Setenv("LOCALAPPDATA", "")
	if _, err := (host{"windows", "amd64"}).toolchainPlan(`C:\blood.exe`, t.TempDir(), "0.0.29"); err == nil {
		t.Fatal("without LOCALAPPDATA there is no folder to install into")
	}
}

func TestToolchainInstallPlanInstallsBloodWhenItIsMissing(t *testing.T) {
	if currentHost().check() != nil {
		t.Skip("no Blood package for this host")
	}
	requireNoBloodToolchain(t)
	t.Setenv("LOCALAPPDATA", localAppData)
	plan, err := ToolchainInstallPlan(t.TempDir(), "0.0.29")
	if err != nil || plan.Task != installTask || !strings.Contains(plan.Command, "0.0.29") {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	fakeBloodToolchain(t, nil)
	if plan, err = ToolchainInstallPlan(t.TempDir(), "0.0.29"); err != nil || plan.Task != toolchainTask {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
}

func TestBloodServerIsInstallable(t *testing.T) {
	if currentHost().check() != nil {
		t.Skip("no Blood package for this host")
	}
	t.Setenv("LOCALAPPDATA", localAppData)
	provider := New().(language.ServerProvider)
	plan, err := provider.InstallPlan(t.TempDir())
	if err != nil || plan.Task != installTask {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	if _, err := provider.InstallPlan(""); err == nil {
		t.Fatal("without a tools folder there is nowhere to download")
	}
}

// The downloaded installer and `blood toolchain install` share Blood's folders: one install at a time.
func TestEveryInstallUsesTheSameFolder(t *testing.T) {
	t.Setenv("LOCALAPPDATA", localAppData)
	tools := t.TempDir()
	for _, target := range []host{{"linux", "amd64"}, {"windows", "amd64"}} {
		first, err := target.installPlan(tools, "")
		if err != nil {
			t.Fatal(err)
		}
		second, err := target.toolchainPlan("blood", tools, "0.0.29")
		if err != nil || first.Folder == "" || first.Folder != second.Folder {
			t.Errorf("%v folders = %q, %q, %v", target, first.Folder, second.Folder, err)
		}
	}
}
