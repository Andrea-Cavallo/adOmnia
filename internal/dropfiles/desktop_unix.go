//go:build !windows

package dropfiles

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// desktopDir is ~/Desktop, or the XDG desktop directory when Linux names it differently (Scrivania…).
func desktopDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if dir := xdgDesktop(home); dir != "" {
		return dir, nil
	}
	dir := filepath.Join(home, "Desktop")
	return dir, os.MkdirAll(dir, 0o755)
}

func xdgDesktop(home string) string {
	file, err := os.Open(filepath.Join(home, ".config", "user-dirs.dirs"))
	if err != nil {
		return ""
	}
	defer func() { _ = file.Close() }() // read-only
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		value, ok := strings.CutPrefix(strings.TrimSpace(scanner.Text()), "XDG_DESKTOP_DIR=")
		if !ok {
			continue
		}
		dir := strings.ReplaceAll(strings.Trim(value, `"`), "$HOME", home)
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
	}
	return ""
}
