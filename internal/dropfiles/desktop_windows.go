//go:build windows

package dropfiles

import "golang.org/x/sys/windows"

// desktopDir is the Desktop known folder, which follows OneDrive or a moved Desktop.
func desktopDir() (string, error) {
	return windows.KnownFolderPath(windows.FOLDERID_Desktop, 0)
}
