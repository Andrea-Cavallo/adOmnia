package clilauncher

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/build/windows/launchers"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/remote"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

// wslTimeout covers the cold start of a distribution.
const wslTimeout = time.Minute

// binFolder is where the launchers of executable are. The installer and install.ps1 put them next to
// it (bundled); a portable copy gets its own folder, because it may sit in Downloads.
func binFolder(executable string) (folder string, bundled bool, err error) {
	folder = filepath.Join(filepath.Dir(executable), "bin")
	if _, err := os.Stat(filepath.Join(folder, "adomnia.cmd")); err == nil {
		return folder, true, nil
	}
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return "", false, errors.New("LOCALAPPDATA is not set")
	}
	return filepath.Join(local, "adOmnia", "bin"), false, nil
}

// Install adds the command to cmd, PowerShell, Git Bash and the WSL distributions that see the Windows Path,
// and "Open with adOmnia" to File Explorer.
func Install(executable string) (string, error) {
	folder, bundled, err := binFolder(executable)
	if err != nil {
		return "", err
	}
	if !bundled {
		batch, err := cmdLauncher(executable, os.Getenv("USERPROFILE"))
		if err != nil {
			return "", err
		}
		if err := writeLauncher(filepath.Join(folder, "adomnia"), shellLauncher(executable)); err != nil {
			return "", err
		}
		if err := writeLauncher(filepath.Join(folder, "adomnia.cmd"), batch); err != nil {
			return "", err
		}
	}
	if err := editUserPath("Add", folder); err != nil {
		return "", err
	}
	if err := registerExplorer(classesRoot, executable); err != nil {
		return "", fmt.Errorf("added %s to your Path, but not \"Open with adOmnia\" to File Explorer: %w", folder, err)
	}
	return "Added " + folder + " to your Path and \"Open with adOmnia\" to File Explorer. Open a new terminal and type adomnia.", nil
}

// Remove undoes Install. The launchers of an installed copy stay: its uninstaller owns them.
func Remove(executable string) (string, error) {
	folder, bundled, err := binFolder(executable)
	if err != nil {
		return "", err
	}
	if err := editUserPath("Remove", folder); err != nil {
		return "", err
	}
	if err := unregisterExplorer(classesRoot, executable); err != nil {
		return "", err
	}
	if !bundled {
		for _, name := range []string{"adomnia", "adomnia.cmd"} {
			path := filepath.Join(folder, name)
			if err := checkOwned(path); err != nil {
				return "", err
			}
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return "", err
			}
		}
		_ = os.Remove(folder) // only when empty
	}
	return "Removed " + folder + " from your Path and \"Open with adOmnia\" from File Explorer.", nil
}

// shellLauncher is the WSL and Git Bash launcher, with the path of executable written in it.
func shellLauncher(executable string) string {
	return strings.Replace(launchers.Shell, "\ninstalled=\n", "\ninstalled="+shellQuote(filepath.ToSlash(executable))+"\n", 1)
}

// cmdLauncher is the cmd and PowerShell launcher. cmd reads batch files in the code page of the
// console, so a letter outside ASCII only works when it is part of the home folder (%USERPROFILE%).
func cmdLauncher(executable, home string) (string, error) {
	prefix, rest := "", executable
	if home != "" && len(executable) > len(home) && strings.EqualFold(executable[:len(home)], home) && executable[len(home)] == '\\' {
		prefix, rest = "%USERPROFILE%", executable[len(home):]
	}
	if strings.ContainsFunc(rest, func(r rune) bool { return r > 127 }) {
		return "", fmt.Errorf("move adomnia.exe to a folder without accented or special letters, then try again: cmd cannot start %s", executable)
	}
	return "@echo off\r\nrem " + marker + ", written by adomnia install-cli.\r\nsetlocal\r\n" +
		`"` + prefix + strings.ReplaceAll(rest, "%", "%%") + `" %*` + "\r\nexit /b %ERRORLEVEL%\r\n", nil
}

func editUserPath(action, folder string) error {
	dir, err := os.MkdirTemp("", "adomnia-path-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }() // our own temporary folder
	script := filepath.Join(dir, "user-path.ps1")
	if err := os.WriteFile(script, []byte(launchers.UserPath), 0o600); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), wslTimeout)
	defer cancel()
	powershell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	command := procutil.CommandContext(ctx, powershell, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script, "-Action", action, "-Dir", folder)
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("the user Path was not changed: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

// The scripts run inside the distribution. The launcher arrives on stdin.
const (
	wslOwned = `f="$HOME/.local/bin/adomnia"
if [ -e "$f" ] && ! grep -q '` + marker + `' "$f"; then echo "$f is not the adOmnia launcher: it was left as it is" >&2; exit 1; fi
`
	wslInstall = "set -e\n" + wslOwned + `d="$HOME/.local/bin"
mkdir -p "$d"
t=$(mktemp "$d/.adomnia.XXXXXX")
trap 'rm -f "$t"' EXIT
cat > "$t"
chmod 755 "$t"
mv -f "$t" "$f"
"${SHELL:-sh}" -lc 'case ":$PATH:" in *":$HOME/.local/bin:"*) echo on-path ;; esac' 2>/dev/null || true`
	wslRemove = "set -e\n" + wslOwned + `rm -f "$f"`
)

// WSL installs or removes the command in distribution, or in all of them when it is empty. It is for
// the distributions with appendWindowsPath=false, where the Windows Path never reaches the shell.
func WSL(executable, distribution string, remove bool) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), wslTimeout)
	defer cancel()
	distributions := remote.WSLDistributions(ctx)
	if distribution != "" {
		distributions = []string{distribution}
	}
	if len(distributions) == 0 {
		return "", errors.New("no WSL distribution found")
	}
	var done []string
	var failed error
	for _, name := range distributions {
		message, err := wslOne(executable, name, remove)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("%s: %w", name, err))
			continue
		}
		done = append(done, name+": "+message)
	}
	return strings.Join(done, "\n"), failed
}

func wslOne(executable, distribution string, remove bool) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), wslTimeout)
	defer cancel()
	script, input := wslInstall, shellLauncher(executable)
	if remove {
		script, input = wslRemove, ""
	}
	command := procutil.CommandContext(ctx, "wsl.exe", "-d", distribution, "--exec", "sh", "-c", script)
	command.Stdin = strings.NewReader(input)
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		// wsl.exe itself reports on stdout, in UTF-16.
		detail := strings.TrimSpace(stderr.String() + remote.DecodeWSLOutput(stdout.Bytes()))
		return "", fmt.Errorf("%w: %s", err, detail)
	}
	if remove {
		return "removed ~/.local/bin/adomnia.", nil
	}
	if !strings.Contains(stdout.String(), "on-path") {
		return "installed ~/.local/bin/adomnia. Add ~/.local/bin to the PATH of your shell if it is not found.", nil
	}
	return "installed ~/.local/bin/adomnia. Open a new terminal and type adomnia.", nil
}
