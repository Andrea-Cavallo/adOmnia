// Package launchfolder carries the project folder or file a launch was given on the
// command line (adomnia <folder>, adomnia <file>) from process start to the frontend.
//
// The desktop app is single instance, so the target can arrive twice: at
// process start, when the frontend asks for it with App.ConsumeLaunchTarget,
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

// Target is what a launch asks Code Studio to open. The zero value means nothing.
type Target struct {
	Folder string `json:"folder"` // clean absolute path of the project
	File   string `json:"file"`   // slash path inside Folder; "" when the launch named a folder
}

// FromArgs returns the first argument that names an existing folder or file. Flags
// (--like-this) are skipped, so `adomnia .`, `adomnia ..\api`, `adomnia main.go` and
// `adomnia \\wsl.localhost\Ubuntu\home\me\api` all resolve; anything else yields the zero
// Target and the app starts with the usual workspace. A file opens in its project.
// Relative arguments start from workingDir (the folder of the terminal that launched);
// "" means the working directory of this process.
func FromArgs(workingDir string, args []string) Target {
	for _, arg := range args {
		if arg == "" || strings.HasPrefix(arg, "-") {
			continue
		}
		if workingDir != "" && !filepath.IsAbs(arg) {
			arg = filepath.Join(workingDir, arg)
		}
		info, err := os.Stat(arg)
		if err != nil || !info.IsDir() && !info.Mode().IsRegular() {
			continue
		}
		path, err := filepath.Abs(arg)
		if err != nil {
			// Only when the working directory itself is gone; the cleaned
			// argument is still usable then.
			path = filepath.Clean(arg)
		}
		if info.IsDir() {
			return Target{Folder: path}
		}
		return fileTarget(path)
	}
	return Target{}
}

// fileTarget opens file in its Git repository, or in its own folder when it is in none.
func fileTarget(file string) Target {
	parent := filepath.Dir(file)
	for folder := parent; ; folder = filepath.Dir(folder) {
		if _, err := os.Stat(filepath.Join(folder, ".git")); err == nil { // a file in worktrees and submodules
			if relative, err := filepath.Rel(folder, file); err == nil {
				return Target{Folder: folder, File: filepath.ToSlash(relative)}
			}
		}
		if folder == filepath.Dir(folder) {
			return Target{Folder: parent, File: filepath.Base(file)}
		}
	}
}

// Store hands the launch target to the frontend exactly once: the frontend
// consumes it when it mounts, so emitting an event before it listens cannot
// lose it.
type Store struct {
	mu      sync.Mutex
	pending Target
}

// Set remembers target for the next Consume.
func (s *Store) Set(target Target) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = target
}

// Consume returns the remembered target and clears it.
func (s *Store) Consume() Target {
	s.mu.Lock()
	defer s.mu.Unlock()
	target := s.pending
	s.pending = Target{}
	return target
}
