//go:build !windows

package systemtool

import "os"

// systemPath is the Homebrew and local folders: an app started from Finder or a launcher does not get them.
func systemPath() []string {
	var folders []string
	for _, folder := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
		if info, err := os.Stat(folder); err == nil && info.IsDir() {
			folders = append(folders, folder)
		}
	}
	return folders
}
