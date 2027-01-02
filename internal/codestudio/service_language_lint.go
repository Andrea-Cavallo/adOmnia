package codestudio

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lint"
)

// LanguageLintResult is what the linter of one language found in the whole project.
type LanguageLintResult struct {
	Language   string              `json:"language"`
	IssueCount int                 `json:"issueCount"`
	Truncated  bool                `json:"truncated"`
	Reports    []DiagnosticsReport `json:"reports"`
	// Error says which part of the project could not be linted; the reports of the rest stay valid.
	Error string `json:"error,omitempty"`
}

// LanguageLintFix is a preview of the automatic fixes. Nothing is written before ApplyLanguageLintFix.
type LanguageLintFix struct {
	// ID is what ApplyLanguageLintFix wants back, "" when there is nothing to fix.
	ID     string          `json:"id"`
	Change WorkspaceChange `json:"change"`
	// Notes say which problems keep their fix for later or for the user.
	Notes []string `json:"notes,omitempty"`
}

// LintLanguageProject lints the saved files of every project of a language. ctx stops it.
func (s *Service) LintLanguageProject(ctx context.Context, sessionID, languageID string) (LanguageLintResult, error) {
	ctx, done := s.trackJob(ctx, SessionID(sessionID), newID("lint"))
	defer done()
	job, err := s.languageLintJob(sessionID, languageID)
	if err != nil {
		return LanguageLintResult{}, err
	}
	return job.lint(ctx)
}

// PreviewLanguageLintFix prepares the automatic fixes of every project of a language. ctx stops it.
func (s *Service) PreviewLanguageLintFix(ctx context.Context, sessionID, languageID string) (LanguageLintFix, error) {
	ctx, done := s.trackJob(ctx, SessionID(sessionID), newID("lint"))
	defer done()
	job, err := s.languageLintJob(sessionID, languageID)
	if err != nil {
		return LanguageLintFix{}, err
	}
	if err := s.refuseUnsaved(job.session.ID, languageID); err != nil {
		return LanguageLintFix{}, err
	}
	fix, err := job.previewFix(ctx)
	if err != nil {
		return LanguageLintFix{}, err
	}
	id, err := s.rememberLintFix(ctx, job.key(), fix)
	if err != nil {
		return LanguageLintFix{}, err
	}
	return job.fixPreview(id, fix), nil
}

// LanguageLintCommand is one command that the preview of the fixes runs.
type LanguageLintCommand struct {
	// Folder is relative to the opened folder, "." for the folder itself.
	Folder  string `json:"folder"`
	Command string `json:"command"`
}

// LanguageLintFixCommands returns what PreviewLanguageLintFix runs, to confirm it first. It is empty for a tool that
// does not run code of the project. A project that cannot start is left out: the preview says why.
func (s *Service) LanguageLintFixCommands(ctx context.Context, sessionID, languageID string) ([]LanguageLintCommand, error) {
	ctx, done := s.trackJob(ctx, SessionID(sessionID), newID("lint"))
	defer done()
	job, err := s.languageLintJob(sessionID, languageID)
	if err != nil {
		return nil, err
	}
	return job.fixCommands(ctx)
}

// DiscardLanguageLintFix drops a preview the user closed.
func (s *Service) DiscardLanguageLintFix(sessionID, languageID, previewID string) {
	s.lintFixes.take(lintFixKey{SessionID(sessionID), languageID}, previewID)
}

// LanguageLintFixed is what ApplyLanguageLintFix did. Paths are relative to the project.
type LanguageLintFixed struct {
	Files []string `json:"files"`
	// WithoutHistory are the changed files whose previous version is not in Local History.
	WithoutHistory []string `json:"withoutHistory"`
}

// ApplyLanguageLintFix writes the fixes of a preview. It writes nothing when one of the files changed since.
func (s *Service) ApplyLanguageLintFix(sessionID, languageID, previewID string, confirmed bool) (LanguageLintFixed, error) {
	if !confirmed {
		return LanguageLintFixed{}, fmt.Errorf("explicit confirmation required before fixing the project")
	}
	session, err := s.trustedSession(sessionID, "fixing its files")
	if err != nil {
		return LanguageLintFixed{}, err
	}
	if err := s.refuseUnsaved(session.ID, languageID); err != nil {
		return LanguageLintFixed{}, err
	}
	fix, ok := s.lintFixes.take(lintFixKey{session.ID, languageID}, previewID)
	if !ok {
		return LanguageLintFixed{}, fmt.Errorf("this preview is no longer valid: preview the fixes again")
	}
	return s.writeLintFix(session, fix)
}

func (s *Service) writeLintFix(session Session, fix lint.Fix) (LanguageLintFixed, error) {
	if err := fix.Check(); err != nil {
		return LanguageLintFixed{}, err
	}
	fixed := LanguageLintFixed{Files: make([]string, 0, len(fix.Files)), WithoutHistory: []string{}}
	originals, results := make([]fileVersion, 0, len(fix.Files)), make([]fileVersion, 0, len(fix.Files))
	for _, file := range fix.Files {
		relative := relativeWithin(session.Project.RealPath, file.Path)
		fixed.Files = append(fixed.Files, relative)
		originals = append(originals, fileVersion{relative, file.Original})
		results = append(results, fileVersion{relative, file.Fixed})
	}
	// An error means that every original is missing, and the user is told.
	missing, _ := s.history.RecordAll(session.ID, "Before lint fixes", originals)
	for _, version := range missing {
		fixed.WithoutHistory = append(fixed.WithoutHistory, version.path)
	}
	if err := fix.Apply(); err != nil {
		return LanguageLintFixed{}, err
	}
	kept := slices.DeleteFunc(originals, func(version fileVersion) bool { return slices.Contains(missing, version) })
	// Best effort: these versions are on disk.
	_ = s.history.RecordIfRoom(session.ID, "Lint fixes", results, kept)
	return fixed, nil
}

// rememberLintFix keeps a preview, unless it was stopped or its project closed meanwhile.
func (s *Service) rememberLintFix(ctx context.Context, key lintFixKey, fix lint.Fix) (string, error) {
	id := s.lintFixes.remember(key, fix)
	_, closed := s.session(string(key.session))
	if err := cmp.Or(ctx.Err(), closed); err != nil {
		s.lintFixes.take(key, id)
		return "", err
	}
	return id, nil
}

// refuseUnsaved fails when a file of the language has unsaved changes: the tool reads and fixes saved files.
// The editor sends every unsaved buffer for recovery.
func (s *Service) refuseUnsaved(sessionID SessionID, languageID string) error {
	session, err := s.session(string(sessionID))
	if err != nil {
		return err
	}
	for _, buffer := range s.recovery.List(sessionID) {
		owner, _, known := s.workspace.languages.ForPath(buffer.RelativePath)
		if !known || owner.ID() != languageID {
			continue
		}
		saved, _, _, err := readTextFile(filepath.Join(session.Project.RealPath, filepath.FromSlash(buffer.RelativePath)))
		if err != nil || saved != buffer.Content {
			return fmt.Errorf("save %s first: fixes change the saved files", buffer.RelativePath)
		}
	}
	return nil
}

// languageLintJob is one run of a linter over the projects of its language.
type languageLintJob struct {
	session  Session
	language language.Language
	linter   lint.ProjectLinter
	roots    []string
}

func (s *Service) languageLintJob(sessionID, languageID string) (languageLintJob, error) {
	session, err := s.trustedSession(sessionID, "linting it")
	if err != nil {
		return languageLintJob{}, err
	}
	adapter, known := s.workspace.languages.Get(languageID)
	if !known {
		return languageLintJob{}, fmt.Errorf("no project linter for %q", languageID)
	}
	linter, err := s.projectLinter(session, adapter)
	if err != nil {
		return languageLintJob{}, err
	}
	job := languageLintJob{session: session, language: adapter, linter: linter}
	for _, unit := range languageUnits(session.Project, languageID) {
		job.roots = append(job.roots, unit.Root)
	}
	if len(job.roots) == 0 {
		return languageLintJob{}, fmt.Errorf("no %s project in this folder", adapter.Name())
	}
	if grouper, ok := linter.(lint.RootsGrouper); ok {
		job.roots = grouper.LintRoots(session.Project.RealPath, job.roots)
	}
	return job, nil
}

func (s *Service) projectLinter(session Session, adapter language.Language) (lint.ProjectLinter, error) {
	if linter, lints := adapter.(lint.ProjectLinter); lints {
		return linter, nil
	}
	provider, provides := adapter.(lint.LinterProvider)
	if !provides {
		return nil, fmt.Errorf("no project linter for %q", adapter.ID())
	}
	environment, err := s.executionEnvironment(session.ID, adapter.ID(), s.withSharedEnvironment(nil))
	if err != nil {
		return nil, err
	}
	return provider.ProjectLinter(session.Project.RealPath, environment), nil
}

func (j languageLintJob) key() lintFixKey { return lintFixKey{j.session.ID, j.language.ID()} }

func (j languageLintJob) lint(ctx context.Context) (LanguageLintResult, error) {
	findings := map[lint.Finding]bool{} // nested projects can report the same one
	var failures []error
	for _, root := range j.roots {
		found, err := j.linter.Lint(ctx, root)
		if ctx.Err() != nil {
			return LanguageLintResult{}, ctx.Err()
		}
		if err != nil {
			failures = append(failures, j.inProject(root, err))
		}
		for _, finding := range found.Findings {
			findings[finding] = true
		}
	}
	if len(failures) == len(j.roots) {
		return LanguageLintResult{}, errors.Join(failures...)
	}
	return j.result(findings, failures), nil
}

func (j languageLintJob) result(findings map[lint.Finding]bool, failures []error) LanguageLintResult {
	byFile := map[string][]lint.Finding{}
	outside := 0
	for finding := range findings {
		relative := relativeWithin(j.session.Project.RealPath, finding.Path)
		if relative == "" {
			outside++
			continue
		}
		byFile[relative] = append(byFile[relative], finding)
	}
	if outside > 0 {
		failures = append(failures, fmt.Errorf("%d more problems are in files outside the opened folder", outside))
	}
	result := LanguageLintResult{Language: j.language.ID(), Reports: []DiagnosticsReport{}}
	for _, relative := range slices.Sorted(maps.Keys(byFile)) {
		items := byFile[relative]
		if room := maxLintIssues - result.IssueCount; len(items) > room {
			items, result.Truncated = items[:room], true
		}
		if len(items) == 0 {
			break
		}
		result.IssueCount += len(items)
		result.Reports = append(result.Reports, j.report(relative, items))
	}
	if err := errors.Join(failures...); err != nil {
		result.Error = err.Error()
	}
	return result
}

func (j languageLintJob) report(relative string, findings []lint.Finding) DiagnosticsReport {
	path := filepath.Join(j.session.Project.RealPath, filepath.FromSlash(relative))
	report := DiagnosticsReport{URI: fileURI(path), Path: path, RelativePath: relative, DocumentID: stableDocumentID(j.session.ID, path)}
	slices.SortFunc(findings, func(a, b lint.Finding) int {
		return cmp.Or(cmp.Compare(a.Line, b.Line), cmp.Compare(a.Column, b.Column), strings.Compare(a.Code, b.Code), strings.Compare(a.Message, b.Message))
	})
	for _, finding := range findings {
		message := finding.Message
		if finding.Help != "" {
			message += "\nhelp: " + finding.Help
		}
		report.Diagnostics = append(report.Diagnostics, EditorDiagnostic{
			Range:    EditorRange{StartLine: finding.Line, StartColumn: finding.Column, EndLine: finding.EndLine, EndColumn: finding.EndColumn},
			Severity: finding.Severity, Message: message, Source: j.language.ID() + " lint", Code: finding.Code,
		})
	}
	return report
}

func (j languageLintJob) fixCommands(ctx context.Context) ([]LanguageLintCommand, error) {
	commands := []LanguageLintCommand{}
	partial, ok := j.linter.(lint.PartialFixer)
	if !ok {
		return commands, nil
	}
	var failures []error
	for _, root := range j.roots {
		command, err := partial.FixCommand(ctx, root)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			failures = append(failures, j.inProject(root, err))
			continue
		}
		commands = append(commands, LanguageLintCommand{Folder: cmp.Or(projectRelativePath(j.session.Project, root), "."), Command: command})
	}
	if len(commands) == 0 {
		return nil, errors.Join(failures...)
	}
	return commands, nil
}

// previewFix is all or nothing for the projects, unless the linter can leave fixes out: then it says so in the notes.
func (j languageLintJob) previewFix(ctx context.Context) (lint.Fix, error) {
	byPath := map[string]lint.FixedFile{}
	fix := lint.Fix{}
	_, mayLeaveOut := j.linter.(lint.PartialFixer)
	var failures []error
	for _, root := range j.roots {
		fixed, err := j.previewRoot(ctx, root)
		if ctx.Err() != nil {
			return lint.Fix{}, ctx.Err()
		}
		if err != nil && !mayLeaveOut {
			return lint.Fix{}, j.inProject(root, err)
		}
		if err != nil {
			failures = append(failures, j.inProject(root, err))
			fix.Notes = append(fix.Notes, fmt.Sprintf("No fixes for %s: %v", cmp.Or(projectRelativePath(j.session.Project, root), "the project in the opened folder"), err))
			continue
		}
		for _, note := range fixed.Notes {
			fix.Notes = append(fix.Notes, j.projectPrefix(root)+note)
		}
		if err := j.merge(byPath, fixed.Files); err != nil {
			return lint.Fix{}, err
		}
	}
	if len(failures) == len(j.roots) {
		return lint.Fix{}, errors.Join(failures...)
	}
	for _, path := range slices.Sorted(maps.Keys(byPath)) {
		fix.Files = append(fix.Files, byPath[path])
	}
	return fix, nil
}

func (j languageLintJob) previewRoot(ctx context.Context, root string) (lint.Fix, error) {
	if partial, ok := j.linter.(lint.PartialFixer); ok {
		return partial.PreviewPartialFix(ctx, root)
	}
	files, err := j.linter.PreviewFix(ctx, root)
	return lint.Fix{Files: files}, err
}

func (j languageLintJob) merge(byPath map[string]lint.FixedFile, files []lint.FixedFile) error {
	for _, file := range files {
		if relativeWithin(j.session.Project.RealPath, file.Path) == "" {
			return fmt.Errorf("the fixes also change %s, outside the opened folder: open its project to fix it", file.Path)
		}
		// Another original means that the file was saved between the two runs.
		if other, both := byPath[file.Path]; both && other != file {
			return fmt.Errorf("two projects fix %s in different ways: try again, or fix it by hand", file.Path)
		}
		byPath[file.Path] = file
	}
	return nil
}

func (j languageLintJob) fixPreview(id string, fix lint.Fix) LanguageLintFix {
	preview := LanguageLintFix{ID: id, Change: WorkspaceChange{Label: "Fix " + j.language.Name() + " lint problems", Files: []FileChange{}}, Notes: fix.Notes}
	for _, file := range fix.Files {
		preview.Change.Files = append(preview.Change.Files, FileChange{
			URI: fileURI(file.Path), Path: file.Path, RelativePath: relativeWithin(j.session.Project.RealPath, file.Path),
			DocumentID: stableDocumentID(j.session.ID, file.Path), Edits: []EditorTextEdit{},
			OriginalContent: file.Original, NewContent: file.Fixed,
		})
	}
	return preview
}

// inProject names the project of an error when there is more than one.
func (j languageLintJob) inProject(root string, err error) error {
	if prefix := j.projectPrefix(root); prefix != "" {
		return fmt.Errorf("%s%w", prefix, err)
	}
	return err
}

func (j languageLintJob) projectPrefix(root string) string {
	if module := projectRelativePath(j.session.Project, root); len(j.roots) > 1 && module != "" {
		return module + ": "
	}
	return ""
}

type lintFixKey struct {
	session  SessionID
	language string
}

type pendingLintFix struct {
	id  string
	fix lint.Fix
}

// languageLintFixes keeps the last preview of every project and language until it is applied.
type languageLintFixes struct {
	mu      sync.Mutex
	pending map[lintFixKey]pendingLintFix
}

// remember replaces the previous preview, and returns the id of the new one ("" when it changes nothing).
func (f *languageLintFixes) remember(key lintFixKey, fix lint.Fix) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.pending, key)
	if len(fix.Files) == 0 {
		return ""
	}
	if f.pending == nil {
		f.pending = map[lintFixKey]pendingLintFix{}
	}
	id := newID("lint-fix")
	f.pending[key] = pendingLintFix{id, fix}
	return id
}

// take returns the preview once: a second apply needs a new one.
func (f *languageLintFixes) take(key lintFixKey, id string) (lint.Fix, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	found, ok := f.pending[key]
	if !ok || found.id != id {
		return lint.Fix{}, false
	}
	delete(f.pending, key)
	return found.fix, true
}

func (f *languageLintFixes) forget(session SessionID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for key := range f.pending {
		if key.session == session {
			delete(f.pending, key)
		}
	}
}
