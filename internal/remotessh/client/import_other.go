//go:build !windows

package client

import (
	"os"
	"path/filepath"
	"strings"
)

// installedPuTTY reads the sessions of PuTTY from ~/.putty/sessions. No folder means no PuTTY.
func installedPuTTY() []Profile {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	files, _ := filepath.Glob(filepath.Join(home, ".putty", "sessions", "*")) // the pattern is valid
	var found []Profile
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		settings := map[string]string{}
		for line := range strings.Lines(string(data)) {
			if key, value, ok := strings.Cut(strings.TrimRight(line, "\r\n"), "="); ok {
				settings[key] = value
			}
		}
		if p, ok := puttyProfile(filepath.Base(file), settings); ok {
			found = append(found, p)
		}
	}
	return found
}
