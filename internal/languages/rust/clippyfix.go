package rust

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lint"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
)

const (
	rustExtension = ".rs"
	// maxNamedItems bounds the files and the packages that one note names.
	maxNamedItems = 5
)

// PreviewFix is PreviewPartialFix without its notes.
func (c clippy) PreviewFix(ctx context.Context, root string) ([]lint.FixedFile, error) {
	fix, err := c.PreviewPartialFix(ctx, root)
	return fix.Files, err
}

// FixCommand reads the workspace, and compiles nothing.
func (c clippy) FixCommand(ctx context.Context, root string) (string, error) {
	run, err := c.in(ctx, root)
	if err != nil {
		return "", err
	}
	return "cargo " + strings.Join(run.fixArguments(), " "), nil
}

// PreviewPartialFix runs Clippy as Lint does and applies its suggestions in memory. `cargo clippy --fix` is not
// used: it writes, and a build can reach the real files from any copy of them.
func (c clippy) PreviewPartialFix(ctx context.Context, root string) (lint.Fix, error) {
	run, err := c.in(ctx, root)
	if err != nil {
		return lint.Fix{}, err
	}
	opened, err := filepath.EvalSymlinks(c.projectRoot)
	if err != nil {
		return lint.Fix{}, fmt.Errorf("could not read the project: %w", err)
	}
	sources, err := readRustSources(ctx, opened, run.metadata.TargetDirectory)
	if err != nil {
		return lint.Fix{}, err
	}
	output, err := run.cargo(ctx, run.fixArguments()...)
	if err != nil {
		return lint.Fix{}, err
	}
	report, err := run.readReport(output)
	if err != nil {
		return lint.Fix{}, err
	}
	return newFixPlan(report, sources).fix(), nil
}

// rustSources remembers the source files of the opened folder as they were before Clippy read them.
type rustSources struct {
	opened  string
	digests map[string][sha256.Size]byte
}

// readRustSources leaves out build output. What cannot be read gets no fix.
func readRustSources(ctx context.Context, opened, target string) (rustSources, error) {
	sources := rustSources{opened: opened, digests: map[string][sha256.Size]byte{}}
	err := filepath.WalkDir(opened, func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return nil //nolint:nilerr // an unreadable folder is not a reason to refuse the others
		}
		if entry.IsDir() {
			name := entry.Name()
			output := name == ".git" || name == "node_modules" || project.SamePath(path, target) || project.BuildOutputDirectory(filepath.Dir(path), name)
			if output && path != opened {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type().IsRegular() && filepath.Ext(path) == rustExtension {
			if content, err := readLimited(path, maxManifestBytes); err == nil {
				sources.digests[path] = sha256.Sum256(content)
			}
		}
		return nil
	})
	return sources, err
}

func (s rustSources) has(path string) bool {
	_, known := s.digests[path]
	return known
}

// unchanged returns the content of a file, when it is still the one that Clippy read.
func (s rustSources) unchanged(path string) (string, bool) {
	content, err := os.ReadFile(path)
	return string(content), err == nil && sha256.Sum256(content) == s.digests[path]
}

// fixPlan chooses, among the suggestions of a report, the ones that are safe to apply together.
type fixPlan struct {
	report  clippyReport
	sources rustSources
	// files are the files with suggestions, and refused the ones that Clippy did not read as they are now.
	files   map[string]sourceText
	refused map[string]bool
	// reached are the files that the targets without a report may compile.
	reached moduleFiles
	// skipped counts what cannot be fixed here, overlapping what another run can fix, and shared what is in reached.
	skipped, overlapping, shared int
}

func newFixPlan(report clippyReport, sources rustSources) *fixPlan {
	reached := reachModules(report.incomplete, slices.Collect(maps.Keys(sources.digests)))
	return &fixPlan{report: report, sources: sources, reached: reached, files: map[string]sourceText{}, refused: map[string]bool{}}
}

func (p *fixPlan) fix() lint.Fix {
	edits := map[string][]suggestedEdit{}
	for _, suggestion := range p.applicable() {
		if slices.ContainsFunc(suggestion.edits, func(edit suggestedEdit) bool { return edit.overlapsAny(edits[edit.path]) }) {
			p.overlapping++
			continue
		}
		for _, edit := range suggestion.edits {
			edits[edit.path] = append(edits[edit.path], edit)
		}
	}
	fix := lint.Fix{}
	for _, path := range slices.Sorted(maps.Keys(edits)) {
		original := p.files[path]
		if fixed := original.with(edits[path]); fixed != original.content {
			fix.Files = append(fix.Files, lint.FixedFile{Path: path, Original: original.content, Fixed: fixed})
		}
	}
	fix.Notes = p.notes()
	return fix
}

// applicable returns the suggestions that are valid on their own, in the order of their position.
func (p *fixPlan) applicable() []suggestion {
	candidates := make([]suggestion, 0, len(p.report.suggestions))
	for _, suggestion := range p.report.suggestions {
		if suggestion.fromMacro || slices.ContainsFunc(suggestion.edits, func(edit suggestedEdit) bool { return !p.sources.has(edit.path) }) {
			p.skipped++
			continue
		}
		p.read(suggestion)
		candidates = append(candidates, *suggestion)
	}
	seen := map[string]bool{}
	chosen := make([]suggestion, 0, len(candidates))
	for _, suggestion := range candidates {
		if slices.ContainsFunc(suggestion.edits, func(edit suggestedEdit) bool { return p.refused[edit.path] }) {
			continue
		}
		if suggestion.reports < p.report.compilations(suggestion, p.inTests(suggestion)) {
			p.skipped++
			continue
		}
		if slices.ContainsFunc(suggestion.edits, func(edit suggestedEdit) bool { return p.reached.has(edit.path) }) {
			p.shared++
			continue
		}
		if edits := suggestion.editKey(); !seen[edits] { // two lints can suggest the same change
			seen[edits] = true
			chosen = append(chosen, suggestion)
		}
	}
	slices.SortFunc(chosen, compareSuggestions)
	return chosen
}

// read loads the files of a suggestion, and refuses the ones that do not match what Clippy says about them.
func (p *fixPlan) read(suggestion *suggestion) {
	for _, edit := range suggestion.edits {
		text, known := p.files[edit.path]
		if !known {
			content, unchanged := p.sources.unchanged(edit.path)
			text = newSourceText(content)
			p.files[edit.path], p.refused[edit.path] = text, !unchanged
		}
		if !text.matches(edit.span) {
			p.refused[edit.path] = true
		}
	}
}

// inTests is true for code that only the targets with tests compile.
func (p *fixPlan) inTests(suggestion suggestion) bool {
	return !slices.ContainsFunc(suggestion.edits, func(edit suggestedEdit) bool { return !p.files[edit.path].onlyInTests(edit) })
}

func (p *fixPlan) notes() []string {
	var notes []string
	if packages := p.report.leftOut; len(packages) > 0 {
		notes = append(notes, fmt.Sprintf("No fixes for %s: the code, or a dependency, does not compile. Run the lint to see the errors.", nameSome(packages)))
	}
	if targets := p.report.unchecked; len(targets) > 0 {
		notes = append(notes, fmt.Sprintf("Clippy did not check %s: a denied lint stopped the build, or the target needs a feature that is off.", nameSome(targets)))
	}
	if p.shared > 0 {
		notes = append(notes, fmt.Sprintf("%s left out: code that Clippy did not fully check may use the same file. Run the lint to see them, and fix them by hand.", countFixes(p.shared)))
	}
	var refused []string
	for _, path := range slices.Sorted(maps.Keys(p.refused)) {
		if p.refused[path] {
			refused = append(refused, project.RelativeWithin(p.sources.opened, path))
		}
	}
	if len(refused) > 0 {
		notes = append(notes, fmt.Sprintf("No fixes for %s: the content is not what Clippy read. Save the changes and ask for the fixes again.", nameSome(refused)))
	}
	if p.skipped > 0 {
		notes = append(notes, fmt.Sprintf("%s left out: in a macro, in generated code, outside the opened folder, or wrong for another target of the package. Run the lint to see them, and fix them by hand.", countFixes(p.skipped)))
	}
	if p.overlapping > 0 {
		notes = append(notes, fmt.Sprintf("%s left out because of an overlap with another one. Apply these, then ask for the fixes again to find more.", countFixes(p.overlapping)))
	}
	return notes
}

func countFixes(count int) string {
	if count == 1 {
		return "1 fix is"
	}
	return fmt.Sprintf("%d fixes are", count)
}

func nameSome(names []string) string {
	if more := len(names) - maxNamedItems; more > 0 {
		return fmt.Sprintf("%s and %d more", strings.Join(names[:maxNamedItems], ", "), more)
	}
	return strings.Join(names, ", ")
}
