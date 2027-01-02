package lint

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
)

const (
	// maxCopyBytes bounds the private copy of a project.
	maxCopyBytes = 200 << 20
	gitDirectory = ".git"
	copyPrefix   = "adomnia-lint-"
	// staleCopyAge is far above any run: an older copy was left by a crash.
	staleCopyAge = 24 * time.Hour
)

// SkipDirectory says which directories the copy leaves out, by parent folder and name: build output and
// caches. ".git" is always left out.
type SkipDirectory func(parent, name string) bool

// ErrTooLarge means that the folder to copy is above the limit: a smaller Scope can fit.
var ErrTooLarge = errors.New("fixes cannot be previewed on a copy")

// Scope is what a preview copies and compares, for a tool that needs more or less than one whole folder.
type Scope struct {
	Root          string
	SkipDirectory SkipDirectory
	// SkipFile leaves out single files and links, by path. nil copies them all.
	SkipFile func(path string) bool
	// Fixes says which files the tool fixes, by path. A change of another file is a side effect, and is left
	// out. nil means every file.
	Fixes func(path string) bool
	// IgnoreCreated is for a tool that never creates files itself: a new one is output of the build it runs.
	IgnoreCreated bool
	// MayCreate names the files that the fixes can create, such as a lock file. They are left out.
	MayCreate []string
}

func (s Scope) isFix(path string) bool { return s.Fixes == nil || s.Fixes(path) }

// FixDirectory runs a tool in the private copy of Scope.Root.
type FixDirectory func(ctx context.Context, directory string) error

type copyRules struct {
	skip     SkipDirectory
	skipFile func(path string) bool
	limit    int64
}

// projectCopy remembers what every copied file held, by path relative to the root.
type projectCopy struct {
	root, directory string
	files           map[string][sha256.Size]byte
	links           map[string]bool
}

// Preview is PreviewScope for a whole project.
func Preview(ctx context.Context, root string, skip SkipDirectory, fix func(ctx context.Context, directory string) error, mayCreate ...string) ([]FixedFile, error) {
	return PreviewScope(ctx, Scope{Root: root, SkipDirectory: skip, MayCreate: mayCreate}, fix)
}

// PreviewScope runs fix in a private copy of scope and returns the files it changed, ordered by path, with the
// content they were copied with. The originals are never written, and the copy is removed at the end. A fix that
// creates files is refused, except for those in skipped directories and those that the scope allows.
func PreviewScope(ctx context.Context, scope Scope, fix FixDirectory) (files []FixedFile, err error) {
	removeStaleCopies()
	directory, err := os.MkdirTemp("", copyPrefix+"*") // only this user can open it
	if err != nil {
		return nil, fmt.Errorf("could not create a private folder for the preview: %w", err)
	}
	defer func() {
		if removeError := os.RemoveAll(directory); removeError != nil {
			files, err = nil, errors.Join(err, fmt.Errorf("could not remove the preview folder: %w", removeError))
		}
	}()
	copied, err := copyTree(ctx, scope.Root, directory, copyRules{skip: scope.SkipDirectory, skipFile: scope.SkipFile, limit: maxCopyBytes})
	if err != nil {
		return nil, err
	}
	if err := fix(ctx, directory); err != nil {
		return nil, err
	}
	if !scope.IgnoreCreated {
		if err := copied.refuseCreated(scope.SkipDirectory, scope.MayCreate); err != nil {
			return nil, err
		}
	}
	return copied.changes(scope)
}

// removeStaleCopies is best effort: a copy that stays takes space, and the next preview tries again.
func removeStaleCopies() {
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), copyPrefix) {
			continue
		}
		if info, err := entry.Info(); err == nil && time.Since(info.ModTime()) > staleCopyAge {
			_ = os.RemoveAll(filepath.Join(os.TempDir(), entry.Name()))
		}
	}
}

// copyTree copies the regular files of root, and the links that stay inside it.
func copyTree(ctx context.Context, root, directory string, rules copyRules) (projectCopy, error) {
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return projectCopy{}, fmt.Errorf("could not read the project: %w", err)
	}
	copied := projectCopy{root: root, directory: directory, files: map[string][sha256.Size]byte{}, links: map[string]bool{}}
	size := int64(0)
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkError error) error {
		if err := errors.Join(walkError, ctx.Err()); err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		target := filepath.Join(directory, relative)
		switch {
		case relative == ".":
			return nil
		case entry.IsDir():
			if entry.Name() == gitDirectory || rules.skip(filepath.Dir(path), entry.Name()) {
				return filepath.SkipDir
			}
			return os.Mkdir(target, 0o700)
		case rules.skipFile != nil && rules.skipFile(path):
			return nil
		case entry.Type()&fs.ModeSymlink != 0:
			copied.links[relative], err = copyLink(root, path, target)
			return err
		case !entry.Type().IsRegular():
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if size += info.Size(); size > rules.limit {
			return fmt.Errorf("the project is larger than %d MB without its build output: %w", rules.limit>>20, ErrTooLarge)
		}
		copied.files[relative], err = copyFile(path, target, info.Mode().Perm())
		return err
	})
	if err != nil {
		return projectCopy{}, fmt.Errorf("could not copy the project for the preview: %w", err)
	}
	return copied, nil
}

func copyFile(source, target string, mode fs.FileMode) (digest [sha256.Size]byte, err error) {
	input, err := os.Open(source)
	if err != nil {
		return digest, err
	}
	defer func() { _ = input.Close() }() // only read
	output, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode|0o600)
	if err != nil {
		return digest, err
	}
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(output, hash), input)
	return [sha256.Size]byte(hash.Sum(nil)), errors.Join(err, output.Close())
}

// copyLink makes the same link inside the copy. A link that leaves the project, or is broken, is left out:
// in the copy it would reach files of the user.
func copyLink(root, source, target string) (made bool, err error) {
	destination, err := filepath.EvalSymlinks(source)
	if err != nil || project.EnsureWithin(root, destination) != nil {
		return false, nil //nolint:nilerr // the tool sees a missing file, as for any broken link
	}
	relative, err := filepath.Rel(filepath.Dir(source), destination)
	if err != nil {
		return false, err
	}
	return true, os.Symlink(relative, target)
}

// refuseCreated fails when the fixes made a file that the preview could not show.
func (c projectCopy) refuseCreated(skip SkipDirectory, mayCreate []string) error {
	return filepath.WalkDir(c.directory, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("could not read the fixed files: %w", err)
		}
		relative, err := filepath.Rel(c.directory, path)
		if err != nil || relative == "." {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == gitDirectory || skip(filepath.Dir(path), entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if _, copied := c.files[relative]; copied || c.links[relative] || slices.Contains(mayCreate, entry.Name()) {
			return nil
		}
		return fmt.Errorf("the fixes create %s: apply them outside the editor", filepath.ToSlash(relative))
	})
}

// changes compares the copy with what was copied.
func (c projectCopy) changes(scope Scope) ([]FixedFile, error) {
	changes := []FixedFile{}
	for _, relative := range slices.Sorted(maps.Keys(c.files)) {
		before, path := c.files[relative], filepath.Join(c.root, relative)
		if !scope.isFix(path) {
			continue
		}
		content, err := os.ReadFile(filepath.Join(c.directory, relative))
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("the fixes delete %s: apply them outside the editor", filepath.ToSlash(relative))
		}
		if err != nil {
			return nil, fmt.Errorf("could not read the fixed files: %w", err)
		}
		if sha256.Sum256(content) == before {
			continue
		}
		if !utf8.Valid(content) {
			return nil, fmt.Errorf("the fixed %s is not text", filepath.ToSlash(relative))
		}
		original, err := os.ReadFile(path)
		if err != nil || sha256.Sum256(original) != before {
			return nil, fmt.Errorf("%s changed while the fixes were prepared: try again", filepath.ToSlash(relative))
		}
		changes = append(changes, FixedFile{Path: path, Original: string(original), Fixed: string(content)})
	}
	return changes, nil
}
