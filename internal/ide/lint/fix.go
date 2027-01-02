package lint

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/fileio"
)

// ErrStale means that a file no longer has the content the preview showed.
var ErrStale = errors.New("the file changed after the preview: preview the fixes again")

// FixedFile is one file before and after the fixes. Original is the text the fixes were computed from, never
// a later reading of the file.
type FixedFile struct{ Path, Original, Fixed string }

// Fix is a previewed set of changes, ordered by path. It is written whole or not at all.
type Fix struct {
	Files []FixedFile
	// Notes are sentences for the user about the fixes that are not here.
	Notes []string
}

type writeFile func(path string, data []byte, mode os.FileMode) error

// Apply writes every file, only when all of them still have the previewed content. When a write fails, the
// files already written get their content back.
func (f Fix) Apply() error { return f.apply(fileio.AtomicWriteFile) }

// Check fails when a file no longer has the previewed content. Apply repeats it.
func (f Fix) Check() error {
	_, err := f.modes()
	return err
}

func (f Fix) modes() ([]os.FileMode, error) {
	modes := make([]os.FileMode, len(f.Files))
	for index, file := range f.Files {
		mode, err := file.check()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(file.Path), err)
		}
		modes[index] = mode
	}
	return modes, nil
}

func (f Fix) apply(write writeFile) error {
	modes, err := f.modes()
	if err != nil {
		return err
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
