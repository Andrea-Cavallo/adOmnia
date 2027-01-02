package lint

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/fileio"
)

// ErrStale means that a file no longer has the content the preview showed.
var ErrStale = errors.New("the file changed after the preview: preview the fixes again")

// FixedFile is one file before and after the fixes.
type FixedFile struct{ Path, Original, Fixed string }

// Fix is a previewed set of changes, ordered by path. It is written whole or not at all.
type Fix struct{ Files []FixedFile }

type writeFile func(path string, data []byte, mode os.FileMode) error

// NewFix reads what the changed files hold now.
func NewFix(changes map[string]string) (Fix, error) {
	fix := Fix{Files: make([]FixedFile, 0, len(changes))}
	for _, path := range slices.Sorted(maps.Keys(changes)) {
		original, err := os.ReadFile(path)
		if err != nil {
			return Fix{}, fmt.Errorf("could not read a file to fix: %w", err)
		}
		fix.Files = append(fix.Files, FixedFile{Path: path, Original: string(original), Fixed: changes[path]})
	}
	return fix, nil
}

// Apply writes every file, only when all of them still have the previewed content. When a write fails, the
// files already written get their content back.
func (f Fix) Apply() error { return f.apply(fileio.AtomicWriteFile) }

func (f Fix) apply(write writeFile) error {
	modes := make([]os.FileMode, len(f.Files))
	for index, file := range f.Files {
		mode, err := file.check()
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(file.Path), err)
		}
		modes[index] = mode
	}
	for index, file := range f.Files {
		if err := write(file.Path, []byte(file.Fixed), modes[index]); err != nil {
			err = fmt.Errorf("could not write %s: %w", filepath.Base(file.Path), err)
			for done, written := range f.Files[:index] {
				if restoreError := write(written.Path, []byte(written.Original), modes[done]); restoreError != nil {
					err = errors.Join(err, fmt.Errorf("could not restore %s: %w", written.Path, restoreError))
				}
			}
			return err
		}
	}
	return nil
}

func (f FixedFile) check() (os.FileMode, error) {
	info, err := os.Stat(f.Path)
	if err != nil {
		return 0, err
	}
	current, err := os.ReadFile(f.Path)
	if err != nil {
		return 0, err
	}
	if string(current) != f.Original {
		return 0, ErrStale
	}
	return info.Mode().Perm(), nil
}
