package rust

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lint"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
)

const (
	cargoManifest = "Cargo.toml"
	cargoTarget   = "target"
	// fixedStatus is the line Cargo prints for each source file it fixed.
	fixedStatus = " Fixed "
	// rejectedFixes ends the note of Cargo about a crate whose fixes do not compile, and were taken back.
	rejectedFixes = "original diagnostics will follow"
)

// PreviewFix runs `cargo clippy --fix` on a private copy of the workspace of root, then compiles the result: the
// fixes of one target can break another one, and Cargo does not notice. The copy has its own target folder.
func (c clippy) PreviewFix(ctx context.Context, root string) ([]lint.FixedFile, error) {
	run, err := c.in(ctx, root)
	if err != nil {
		return nil, err
	}
	sources, err := run.sources(ctx)
	if err != nil {
		return nil, err
	}
	// Builds also read files beside the workspace, such as a proto folder or the pages of a desktop app. A folder
	// too large to copy is left out: most builds do not need it.
	opened := sources.with(c.projectRoot)
	files, err := run.previewCopy(ctx, opened)
	if errors.Is(err, lint.ErrTooLarge) && len(opened) > len(sources) {
		files, err = run.previewCopy(ctx, sources)
	}
	return files, err
}

func (r clippyRun) previewCopy(ctx context.Context, sources copiedPaths) ([]lint.FixedFile, error) {
	base, rejected := sources.base(), false
	scope := lint.Scope{
		Root: base, SkipDirectory: sources.skipDirectory, SkipFile: sources.skipFile,
		// Cargo.lock and what a build.rs writes are not fixes.
		Fixes:         func(path string) bool { return filepath.Ext(path) == ".rs" },
		IgnoreCreated: true,
	}
	files, err := lint.PreviewScope(ctx, scope, func(ctx context.Context, directory string) error {
		var err error
		rejected, err = r.fixCopy(ctx, privateCopy{base: base, directory: directory})
		return err
	})
	if err == nil && rejected && len(files) == 0 {
		return nil, errors.New("the code does not compile with the fixes of Clippy, so Cargo took them back: fix the problems by hand")
	}
	return files, err
}

// fixCopy fixes and compiles the workspace in the copy. rejected is true when Cargo took back the fixes of a crate.
func (r clippyRun) fixCopy(ctx context.Context, copied privateCopy) (rejected bool, err error) {
	target := filepath.Join(copied.path(r.workspace), cargoTarget)
	place := []string{"--manifest-path", filepath.Join(copied.path(r.directory), cargoManifest), "--target-dir", target}
	// The configuration of the project can choose another folder for the intermediate files too.
	r.environment = append(slices.Clone(r.environment), "CARGO_BUILD_BUILD_DIR="+target)

	output, err := r.cargo(ctx, append(r.arguments("--fix", "--allow-no-vcs"), place...)...)
	if err != nil {
		return false, err
	}
	report := string(output.Stderr)
	if output.ExitCode != 0 {
		return false, copied.failure(output, strings.Contains(report, fixedStatus))
	}
	// Only errors can fail this build, not lints: the project may deny warnings that have no automatic fix.
	check := append(append(r.arguments(), place...), "--", "--cap-lints", "warn")
	output, err = r.cargo(ctx, check...)
	if err != nil {
		return false, err
	}
	if output.ExitCode != 0 {
		return false, copied.failure(output, true)
	}
	return strings.Contains(strings.ToLower(report), rejectedFixes), nil
}

// privateCopy is the copy, in directory, of files below base.
type privateCopy struct{ base, directory string }

func (c privateCopy) path(original string) string {
	relative, err := filepath.Rel(c.base, original)
	if err != nil {
		return original // never: base is above every copied path
	}
	return filepath.Join(c.directory, relative)
}

// failure is the error of Cargo, which compiled the original code or the fixed one.
func (c privateCopy) failure(output lint.Output, fixed bool) error {
	text := c.originalPaths(cargoFailure(output.Stderr).Error())
	if fixed {
		return fmt.Errorf("the code does not compile after the automatic fixes, so they are not offered. Your files did not change:\n%s", text)
	}
	return errors.New(text)
}

// originalPaths names the files of the user in a message about the copy.
func (c privateCopy) originalPaths(text string) string {
	const separator = string(filepath.Separator)
	if resolved, err := filepath.EvalSymlinks(c.directory); err == nil {
		text = strings.ReplaceAll(text, resolved, c.directory) // macOS: /private/var and /var
	}
	text = strings.ReplaceAll(text, c.directory+separator, strings.TrimSuffix(c.base, separator)+separator)
	return strings.ReplaceAll(text, c.directory, c.base)
}

// copiedPaths are the files and folders that Cargo needs, in their real places: relative paths work in the copy.
type copiedPaths []string

// with adds a path, unless a folder in the list already holds it. A link is copied with its destination.
func (p copiedPaths) with(path string) copiedPaths {
	paths := []string{filepath.Clean(path)}
	if resolved, err := filepath.EvalSymlinks(path); err == nil && resolved != paths[0] {
		paths = append(paths, resolved)
	}
	for _, path := range paths {
		held := slices.ContainsFunc(p, func(folder string) bool { return project.EnsureWithin(folder, path) == nil })
		// An absolute path to another Windows drive works from the copy as it is.
		if held || (len(p) > 0 && !strings.EqualFold(filepath.VolumeName(p[0]), filepath.VolumeName(path))) {
			continue
		}
		p = append(slices.Clone(p), path)
	}
	return p
}

// base is the deepest folder above every path.
func (p copiedPaths) base() string {
	base := p[0]
	for _, path := range p {
		for project.EnsureWithin(base, path) != nil {
			base = filepath.Dir(base)
		}
	}
	return base
}

func (p copiedPaths) skipFile(path string) bool {
	return !slices.ContainsFunc(p, func(copied string) bool {
		// A link above a copied path leads to it.
		return project.EnsureWithin(copied, path) == nil || project.EnsureWithin(path, copied) == nil
	})
}

func (p copiedPaths) skipDirectory(parent, name string) bool {
	path := filepath.Join(parent, name)
	if slices.ContainsFunc(p, func(copied string) bool { return project.EnsureWithin(path, copied) == nil }) {
		return false
	}
	return p.skipFile(path) || name == "node_modules" || project.BuildOutputDirectory(parent, name)
}

// sources finds what the workspace needs: itself, the packages it takes from other folders, and the configuration
// of Clippy above it.
func (r clippyRun) sources(ctx context.Context) (copiedPaths, error) {
	paths := copiedPaths(nil).with(r.workspace)
	if config := clippyConfiguration(r.workspace); config != "" {
		paths = paths.with(config)
	}
	external := r.metadata.localPackages(func(metadataPackage) bool { return true })
	external = append(external, patchPaths(r.workspace)...)
	for visited := map[string]bool{}; len(external) > 0; external = external[1:] {
		folder := filepath.Clean(external[0])
		if visited[folder] || !hasFile(filepath.Join(folder, cargoManifest)) {
			continue // Cargo says what is wrong with a missing one
		}
		visited[folder] = true
		paths = paths.with(folder)
		if project.EnsureWithin(r.workspace, folder) == nil {
			continue
		}
		metadata, err := r.readMetadata(ctx, folder)
		if err != nil {
			return nil, err
		}
		// A package can inherit fields from the manifest of its own workspace.
		paths = paths.with(filepath.Join(metadata.WorkspaceRoot, cargoManifest))
		external = append(external, metadata.localPackages(func(other metadataPackage) bool {
			return project.SamePath(filepath.Dir(other.ManifestPath), folder)
		})...)
	}
	return paths, nil
}

// localPackages are the folders of the chosen packages and of the ones they depend on by path.
func (m cargoMetadata) localPackages(chosen func(metadataPackage) bool) []string {
	var folders []string
	for _, member := range m.Packages {
		if !chosen(member) {
			continue
		}
		folders = append(folders, filepath.Dir(member.ManifestPath))
		for _, dependency := range member.Dependencies {
			if dependency.Path != "" {
				folders = append(folders, dependency.Path)
			}
		}
	}
	return folders
}

// clippyConfiguration is the nearest configuration file above the workspace, "" when there is none. Clippy looks
// in every parent folder.
func clippyConfiguration(workspace string) string {
	for directory := filepath.Dir(workspace); ; directory = filepath.Dir(directory) {
		for _, name := range []string{".clippy.toml", "clippy.toml"} {
			if path := filepath.Join(directory, name); hasFile(path) {
				return path
			}
		}
		if directory == filepath.Dir(directory) {
			return ""
		}
	}
}
