//go:build !windows

package systemtool

import (
	"os"
	"path/filepath"
)

// machineFolders are the Homebrew and local folders: an app started from Finder or a launcher does not get them.
var machineFolders = []string{"/opt/homebrew/bin", "/usr/local/bin"}

// systemPath is the machine folders, then the user's own install folders. A user installer adds
// its folder only to the shell profile, so an app started from a launcher does not see it either.
func systemPath() []string {
	var folders []string
	for _, folder := range append(append([]string{}, machineFolders...), userFolders()...) {
		if info, err := os.Stat(folder); err == nil && info.IsDir() {
			folders = append(folders, folder)
		}
	}
	return folders
}

// userFolders are where per-user installers put their commands: ~/.local/bin (XDG, pipx, the Blood
// shim) and the Blood toolchain ($BLOOD_HOME/bin, by default ~/.blood/bin), where `blood lsp` lives.
func userFolders() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	bloodHome := os.Getenv("BLOOD_HOME")
	if bloodHome == "" {
		bloodHome = filepath.Join(home, ".blood")
	}
	return []string{filepath.Join(home, ".local", "bin"), filepath.Join(bloodHome, "bin")}
}
