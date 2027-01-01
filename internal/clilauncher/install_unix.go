//go:build !windows

package clilauncher

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

func commandPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "bin", "adomnia"), nil
}

// Install writes ~/.local/bin/adomnia, which starts executable.
func Install(executable string) (string, error) {
	if os.Getenv("FLATPAK_ID") != "" {
		return "", errors.New("the Flatpak starts with `flatpak run com.adomnia.app`; its sandbox cannot add a command")
	}
	path, err := commandPath()
	if err != nil {
		return "", err
	}
	if executable == path {
		return path + " is already the adomnia command." + pathHint(path), nil
	}
	script := "#!/bin/sh\n# " + marker + ", written by `adomnia install-cli`.\nexec " + shellQuote(executable) + ` "$@"` + "\n"
	if err := writeLauncher(path, script); err != nil {
		return "", err
	}
	return "Installed " + path + "." + pathHint(path), nil
}

// Remove deletes the launcher Install wrote.
func Remove(string) (string, error) {
	path, err := commandPath()
	if err != nil {
		return "", err
	}
	if err := checkOwned(path); err != nil {
		return "", err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return "", err
	}
	return "Removed " + path + ".", nil
}

func pathHint(path string) string {
	if slices.Contains(filepath.SplitList(os.Getenv("PATH")), filepath.Dir(path)) {
		return ""
	}
	return fmt.Sprintf(" If a new terminal does not find it, add %s to your PATH.", filepath.Dir(path))
}

// WSL is a Windows command: inside a distribution the Windows executable does the work.
func WSL(string, string, bool) (string, error) {
	return "", errors.New("run it from Windows, with adomnia.exe")
}
