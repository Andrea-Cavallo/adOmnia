// Package bintest verifies the command launchers installed next to the Windows
// executable (build/windows/launchers): the extension-less POSIX script that backs a
// bare "adomnia" in WSL and Git Bash, and the cmd/PowerShell forwarder.
//
// WSL resolves a bare command name only to a file literally named "adomnia" —
// it never falls back to adomnia.exe on the PATH — so the POSIX script is the
// command in WSL and Git Bash (the VS Code bin\code pattern). Under WSL it
// rewrites path arguments with wslpath so the app sees \\wsl.localhost\<distro>\…
// and runs the project's tools inside the distribution.
package launchers

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	repoRoot   = "../../.."
	launcher   = "adomnia"
	cmdWrapper = "adomnia.cmd"
)

func readFile(t *testing.T, rel string) []byte {
	t.Helper()
	data, err := os.ReadFile(rel)
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return data
}

func requireShell(t *testing.T) string {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no POSIX shell on this machine")
	}
	return sh
}

// layout stages the launcher one level above a fake adomnia.exe that echoes its
// arguments, mimicking $INSTDIR\bin\adomnia next to $INSTDIR\adomnia.exe.
func layout(t *testing.T, exeScript string) (dir string, sh string) {
	t.Helper()
	sh = requireShell(t)
	dir = t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	copy := readFile(t, launcher)
	if err := os.WriteFile(filepath.Join(dir, "bin", launcher), copy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "adomnia.exe"), []byte(exeScript), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, sh
}

func runLauncher(t *testing.T, dir, sh string, env []string, args ...string) string {
	t.Helper()
	argv := append([]string{sh, filepath.Join(dir, "bin", launcher)}, args...)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("launcher failed: %v\n%s", err, out)
	}
	return string(out)
}

// withoutWSL drops the WSL marker so the pass-through path runs on any machine.
func withoutWSL(env []string) []string {
	kept := make([]string, 0, len(env))
	for _, kv := range env {
		if strings.HasPrefix(kv, "WSL_DISTRO_NAME=") {
			continue
		}
		kept = append(kept, kv)
	}
	return kept
}

func TestLauncherKeepsLFLineEndings(t *testing.T) {
	data := readFile(t, launcher)
	if bytes.Contains(data, []byte("\r")) {
		t.Fatal("the launcher must use LF: a CRLF copy dies on its own shebang in WSL and Git Bash")
	}
	if !bytes.HasPrefix(data, []byte("#!/usr/bin/env sh\n")) {
		t.Fatal("the launcher must start with '#!/usr/bin/env sh'")
	}
}

func TestCmdWrapperForwardsToAdomniaExe(t *testing.T) {
	data := readFile(t, cmdWrapper)
	if !bytes.Contains(data, []byte(`"%~dp0..\adomnia.exe" %*`)) {
		t.Fatal("adomnia.cmd must forward %* to ..\\adomnia.exe and return its exit code")
	}
}

func TestInstallerRegistersTheCommand(t *testing.T) {
	nsi := readFile(t, filepath.Join(repoRoot, "build", "windows", "installer", "adomnia.nsi"))
	for _, want := range []string{
		`File "/oname=bin\adomnia" "${ADOMNIA_SHIM}"`,
		`File "/oname=bin\adomnia.cmd" "${ADOMNIA_CMD}"`,
		`!insertmacro EditUserPath Remove`,
		`!insertmacro EditUserPath Add`,
	} {
		if !bytes.Contains(nsi, []byte(want)) {
			t.Errorf("adomnia.nsi lost %q", want)
		}
	}
}

// The scoop manifest downloads a single exe, so it embeds the launcher bytes;
// a stale copy would silently ship an outdated command.
func TestScoopManifestEmbedsTheLauncher(t *testing.T) {
	manifest := readFile(t, filepath.Join(repoRoot, "packaging", "scoop", "adomnia.json"))
	m := regexp.MustCompile(`FromBase64String\('([A-Za-z0-9+/=]+)'\)`).FindSubmatch(manifest)
	if m == nil {
		t.Fatal("packaging/scoop/adomnia.json no longer installs the WSL/Git Bash launcher")
	}
	embedded, err := base64.StdEncoding.DecodeString(string(m[1]))
	if err != nil {
		t.Fatalf("decode embedded launcher: %v", err)
	}
	if !bytes.Equal(embedded, readFile(t, launcher)) {
		t.Fatal("the launcher embedded in packaging/scoop/adomnia.json is stale: re-embed build/windows/launchers/adomnia")
	}
}

// install.ps1 downloads only adomnia.exe, so it embeds the launcher bytes; a stale
// copy would silently install an outdated command.
func TestInstallScriptEmbedsTheLauncher(t *testing.T) {
	script := readFile(t, filepath.Join(repoRoot, "scripts", "install.ps1"))
	m := regexp.MustCompile(`FromBase64String\('([A-Za-z0-9+/=]+)'\)`).FindSubmatch(script)
	if m == nil {
		t.Fatal("scripts/install.ps1 no longer installs the WSL/Git Bash launcher")
	}
	embedded, err := base64.StdEncoding.DecodeString(string(m[1]))
	if err != nil {
		t.Fatalf("decode embedded launcher: %v", err)
	}
	if !bytes.Equal(embedded, readFile(t, launcher)) {
		t.Fatal("the launcher embedded in scripts/install.ps1 is stale: re-embed build/windows/launchers/adomnia")
	}
	for _, want := range []string{
		`"%~dp0..\adomnia.exe" %*`,
		`[Microsoft.Win32.RegistryValueKind]::ExpandString`,
	} {
		if !bytes.Contains(script, []byte(want)) {
			t.Errorf("scripts/install.ps1 lost %q", want)
		}
	}
}

func TestLauncherForwardsArguments(t *testing.T) {
	dir, sh := layout(t, "#!/bin/sh\nprintf '%s\\n' \"$@\"\n")
	got := runLauncher(t, dir, sh, withoutWSL(os.Environ()), "one", "two words", "--flag=value")
	want := "one\ntwo words\n--flag=value\n"
	if got != want {
		t.Fatalf("forwarded arguments = %q, want %q", got, want)
	}
}

func TestLauncherTranslatesExistingPathsUnderWSL(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("MSYS setsid cannot exec the shell-script stand-in for adomnia.exe; runs on Linux")
	}
	// A detached launch leaves nothing on the terminal, so the fake app also
	// records its arguments in a file.
	dir, sh := layout(t, "#!/bin/sh\nprintf '%s\\n' \"$@\" >> \"$ARG_LOG\"\nprintf '%s\\n' \"$@\"\n")
	stubDir := filepath.Join(dir, "stub")
	if err := os.Mkdir(stubDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// A wslpath stub: wslpath -m -- <path> prints WIN:<path>.
	if err := os.WriteFile(filepath.Join(stubDir, "wslpath"), []byte("#!/bin/sh\nprintf 'WIN:%s\\n' \"$3\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(dir, "exists.txt")
	if err := os.WriteFile(existing, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "args.log")
	env := append(withoutWSL(os.Environ()),
		"WSL_DISTRO_NAME=Test",
		"ARG_LOG="+log,
		"PATH="+stubDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if got := runLauncher(t, dir, sh, env, existing, "missing", "--flag"); got != "" {
		t.Fatalf("detached launch wrote to the terminal: %q", got)
	}
	want := "WIN:" + existing + "\nmissing\n--flag\n"
	deadline := time.Now().Add(10 * time.Second)
	var got string
	for {
		if data, err := os.ReadFile(log); err == nil {
			got = string(data)
			if got == want {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("translated arguments = %q, want %q", got, want)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// `adomnia run exists.txt` stays a subcommand in a folder that contains "run".
	t.Chdir(dir)
	if err := os.Mkdir("run", 0o755); err != nil {
		t.Fatal(err)
	}
	if got, want := runLauncher(t, dir, sh, env, "run", "run"), "run\nWIN:run\n"; got != want {
		t.Fatalf("subcommand arguments = %q, want %q", got, want)
	}
}

// WSL waits for every process it started: with exec, a desktop launch held the
// terminal for the whole life of the app, which is the reported bug. The
// detached launch returns at once, even while the app is still running.
func TestLauncherDesktopLaunchUnderWSLReturnsAtOnce(t *testing.T) {
	dir, sh := layout(t, "#!/bin/sh\nsleep 5\n")
	env := append(withoutWSL(os.Environ()), "WSL_DISTRO_NAME=Test")
	start := time.Now()
	runLauncher(t, dir, sh, env)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("the launcher held the terminal for %v", elapsed)
	}
}

// Headless subcommands keep the terminal under WSL as everywhere else: their
// output and exit code must reach the shell.
func TestLauncherSubcommandsKeepTheTerminalUnderWSL(t *testing.T) {
	dir, sh := layout(t, "#!/bin/sh\nprintf '%s\\n' \"$@\"\nexit 7\n")
	cmd := exec.Command(sh, filepath.Join(dir, "bin", launcher), "version")
	cmd.Env = append(withoutWSL(os.Environ()), "WSL_DISTRO_NAME=Test")
	out, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 7 {
		t.Fatalf("exit = %v, want code 7", err)
	}
	if string(out) != "version\n" {
		t.Fatalf("output = %q", out)
	}
}

// install-cli writes the path of a portable adomnia.exe in the launcher, with any file name.
func TestLauncherUsesTheInstalledPath(t *testing.T) {
	sh := requireShell(t)
	dir := t.TempDir()
	app := filepath.Join(dir, "my apps", "adomnia-1.0.0-windows-amd64.exe")
	if err := os.Mkdir(filepath.Dir(app), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(app, []byte("#!/bin/sh\nprintf 'portable %s\\n' \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := strings.Replace(Shell, "\ninstalled=\n", "\ninstalled='"+filepath.ToSlash(app)+"'\n", 1)
	path := filepath.Join(dir, "adomnia")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(sh, path, "version")
	cmd.Env = withoutWSL(os.Environ())
	if out, err := cmd.CombinedOutput(); err != nil || string(out) != "portable version\n" {
		t.Fatalf("launcher = %q, %v", out, err)
	}
}

func TestLauncherFailsClearlyWithoutAdomniaExe(t *testing.T) {
	sh := requireShell(t)
	if runtime.GOOS == "windows" {
		t.Skip("the launcher is for POSIX shells")
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", launcher), readFile(t, launcher), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(sh, filepath.Join(dir, "bin", launcher))
	// The launcher falls back to an adomnia.exe found on the PATH: hide any such
	// entry so the missing-install error is what runs on every machine.
	env := withoutWSL(os.Environ())
	for i, kv := range env {
		if !strings.HasPrefix(kv, "PATH=") {
			continue
		}
		kept := make([]string, 0, 8)
		for _, entry := range filepath.SplitList(strings.TrimPrefix(kv, "PATH=")) {
			if _, err := os.Stat(filepath.Join(entry, "adomnia.exe")); err == nil {
				continue
			}
			kept = append(kept, entry)
		}
		env[i] = "PATH=" + strings.Join(kept, string(os.PathListSeparator))
	}
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatal("expected a non-zero exit when adomnia.exe is missing")
	}
	if !strings.Contains(string(out), "cannot find adomnia.exe") {
		t.Fatalf("error output = %q", out)
	}
}

// A Path longer than an NSIS string (1024 characters) must survive install and uninstall untouched.
func TestUserPathKeepsALongPath(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("edits the Windows registry")
	}
	key := `Software\adOmnia-test-` + strconv.Itoa(os.Getpid())
	powershell := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("powershell", append([]string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("powershell: %v\n%s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	t.Cleanup(func() { powershell("-Command", `Remove-Item -LiteralPath 'HKCU:\`+key+`'`) })
	read := func() string {
		return powershell("-Command", `[Console]::Out.Write((Get-Item -LiteralPath 'HKCU:\`+key+`').GetValue('Path','','DoNotExpandEnvironmentNames'))`)
	}
	long := `%USERPROFILE%\bin` + strings.Repeat(`;C:\some\quite\long\folder`, 120)
	powershell("-Command", `New-Item -Path 'HKCU:\`+key+`' | New-ItemProperty -Name Path -PropertyType ExpandString -Value '`+long+`' | Out-Null`)
	edit := func(action string) {
		powershell("-File", "user-path.ps1", "-Action", action, "-Dir", `C:\adOmnia\bin`, "-Key", key)
	}
	edit("Add")
	edit("Add") // an upgrade does not add it twice
	if got := read(); got != long+`;C:\adOmnia\bin` {
		t.Errorf("after Add: %d characters, want %d", len(got), len(long)+15)
	}
	edit("Remove")
	if got := read(); got != long {
		t.Errorf("after Remove: %d characters, want %d", len(got), len(long))
	}
}
