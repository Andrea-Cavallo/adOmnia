// Package systemtool finds the command-line tools of the machine (compilers, interpreters, build
// tools) and plans their installation with the system's package manager.
package systemtool

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

var refresh sync.Mutex

// RefreshPath appends to this process's PATH the folders the system knows and the process does not:
// adOmnia started with an incomplete environment, or a tool was installed while it was running.
// The folders already there keep their precedence.
func RefreshPath() {
	refresh.Lock()
	defer refresh.Unlock()
	current := os.Getenv("PATH")
	if merged := mergePath(current, systemPath()); merged != current {
		_ = os.Setenv("PATH", merged) // best effort: a failure leaves PATH as it was
	}
}

// LookPath is exec.LookPath that looks again after RefreshPath when the tool is missing.
func LookPath(name string) (string, error) {
	if binary, err := exec.LookPath(name); err == nil {
		return binary, nil
	}
	RefreshPath()
	return exec.LookPath(name)
}

func mergePath(current string, folders []string) string {
	known := map[string]bool{}
	for _, folder := range filepath.SplitList(current) {
		known[pathKey(folder)] = true
	}
	merged := current
	for _, folder := range folders {
		folder = strings.TrimSpace(folder)
		if !filepath.IsAbs(folder) || known[pathKey(folder)] {
			continue
		}
		known[pathKey(folder)] = true
		if merged != "" {
			merged += string(os.PathListSeparator)
		}
		merged += folder
	}
	return merged
}

// existingFolders keeps the folders that are on this machine: PATH gets no entry for a tool never installed.
func existingFolders(folders []string) []string {
	return slices.DeleteFunc(folders, func(folder string) bool {
		info, err := os.Stat(folder)
		return err != nil || !info.IsDir()
	})
}

func pathKey(folder string) string {
	folder = filepath.Clean(strings.TrimSpace(folder))
	if runtime.GOOS == "windows" {
		return strings.ToLower(folder)
	}
	return folder
}
