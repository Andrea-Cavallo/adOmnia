// Package launchfolder carries the project folder a launch was given on the
// command line (adomnia <folder>) from process start to the frontend.
//
// The desktop app is single instance, so the folder can arrive twice: at
// process start, when the frontend asks for it with App.ConsumeLaunchFolder,
// and from a later launch, whose arguments reach the running instance through
// the Wails second-instance callback and are delivered as the
// adomnia:open-folder window event.
package launchfolder

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// FromArgs returns the first argument that names an existing directory, as a
// clean absolute path. Flags (--like-this) and file arguments are skipped, so
// `adomnia .`, `adomnia ..\api` and `adomnia \\wsl.localhost\Ubuntu\home\me\api`
// all resolve; anything that is not a directory yields "" and the app starts
// with the usual workspace. Relative arguments start from workingDir (the folder of the
// terminal that launched); "" means the working directory of this process.
func FromArgs(workingDir string, args []string) string {
	for _, arg := range args {
		if arg == "" || strings.HasPrefix(arg, "-") {
			continue
		}
		if workingDir != "" && !filepath.IsAbs(arg) {
			arg = filepath.Join(workingDir, arg)
		}
		info, err := os.Stat(arg)
		if err != nil || !info.IsDir() {
			continue
		}
		abs, err := filepath.Abs(arg)
		if err != nil {
			// Only when the working directory itself is gone; the cleaned
			// argument is still a usable folder then.
			return filepath.Clean(arg)
		}
		return filepath.Clean(abs)
	}
	return ""
}

// Store hands the launch folder to the frontend exactly once: the frontend
// consumes it when it mounts, so emitting an event before it listens cannot
// lose the folder.
type Store struct {
	mu      sync.Mutex
	pending string
}

// Set remembers folder for the next Consume.
func (s *Store) Set(folder string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = folder
}

// Consume returns the remembered folder and clears it.
func (s *Store) Consume() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	folder := s.pending
	s.pending = ""
	return folder
}
