package blood

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lint"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/systemtool"
)

const (
	lintTimeout    = 120 * time.Second
	lintErrorLimit = 2000
	// noToolchainDownload makes a missing pinned version an error: installing one needs the user's consent.
	noToolchainDownload = "BLOOD_TOOLCHAIN_AUTO=0"
	// storeDirectory holds Blood's cache, targetDirectory its builds.
	storeDirectory  = ".blood"
	targetDirectory = "target"
)

var lintSeverities = map[string]int{
	"error": lint.SeverityError, "warning": lint.SeverityWarning, "advice": lint.SeverityInformation,
}

// Lint runs `blood lint` on the saved files of the project in root.
func (adapter) Lint(ctx context.Context, root string) (lint.Result, error) {
	scope, err := newLintScope(root)
	if err != nil {
		return lint.Result{}, err
	}
	output, err := scope.command(scope.root, "lint").Run(ctx)
	if err != nil {
		return lint.Result{}, err
	}
	return parseLint(scope, output)
}

// PreviewFix runs `blood lint --fix` on a private copy of the project.
func (adapter) PreviewFix(ctx context.Context, root string) ([]lint.FixedFile, error) {
	scope, err := newLintScope(root)
	if err != nil {
		return nil, err
	}
	return lint.Preview(ctx, scope.root, skipLintCopy, func(ctx context.Context, directory string) error {
		output, err := scope.command(directory, "lint", "--fix").Run(ctx)
		if err != nil {
			return err
		}
		_, err = parseLint(lintScope{root: directory, operand: scope.operand}, output)
		return err
	})
}

// LintRoots runs once in a workspace for all its members, unless the workspace is above the opened project.
func (adapter) LintRoots(projectRoot string, units []string) []string {
	roots := make([]string, 0, len(units))
	for _, unit := range units {
		root := manifestRoot(unit)
		if root == "" || project.EnsureWithin(projectRoot, root) != nil {
			root = unit
		}
		if !slices.Contains(roots, root) {
			roots = append(roots, root)
		}
	}
	return roots
}

// lintScope is where Blood runs: in the manifest root, which the reported paths are relative to. operand
// limits the run to one member of a workspace.
type lintScope struct{ binary, root, operand string }

func newLintScope(directory string) (lintScope, error) {
	binary, err := systemtool.LookPath(ID)
	if err != nil {
		return lintScope{}, errors.New("blood is not on PATH: install it to lint the project")
	}
	directory, err = filepath.EvalSymlinks(directory)
	if err != nil {
		return lintScope{}, fmt.Errorf("could not read the project: %w", err)
	}
	scope := lintScope{binary: binary, root: manifestRoot(directory)}
	if scope.root == "" {
		scope.root = directory
	}
	if member := project.RelativeWithin(scope.root, directory); member != "" && member != "." {
		scope.operand = member + "/"
		if strings.HasPrefix(member, "-") {
			scope.operand = "./" + scope.operand // or Blood would read a flag
		}
	}
	return scope, nil
}

func (s lintScope) command(directory string, arguments ...string) lint.Command {
	arguments = append([]string{"--json"}, arguments...)
	if s.operand != "" {
		arguments = append(arguments, s.operand)
	}
	return lint.Command{
		Executable: s.binary, Arguments: arguments, Directory: directory,
		Environment: append(os.Environ(), noToolchainDownload), Timeout: lintTimeout,
	}
}

// manifest is the file that stands for the linted project.
func (s lintScope) manifest() string {
	if workspace := filepath.Join(s.root, workspaceManifest); s.operand == "" && isManifestEntry(workspace) {
		return workspace
	}
	return filepath.Join(s.root, filepath.FromSlash(s.operand), packageManifest)
}

// skipLintCopy leaves out the cache and the builds. A source folder can be called target too: only the one
// beside a manifest is output.
func skipLintCopy(parent, name string) bool {
	if name == targetDirectory {
		return isManifestEntry(filepath.Join(parent, packageManifest)) || isManifestEntry(filepath.Join(parent, workspaceManifest))
	}
	return name == storeDirectory || name == "node_modules"
}

// bloodLintDocument is one of the documents `blood --json lint` prints:
//   - a report: LintReport.render_json_with_spans in compiler/lint/types.blood;
//   - a report inside the answer of --fix: lint_render_fix in compiler/drive/lint/run.blood;
//   - an error: lint_k2_error and lint_fix_error in the same file;
//   - a project that does not compile: V2Report in compiler/drive/qv2/evidence.blood.
type bloodLintDocument struct {
	Findings    *[]bloodFinding    `json:"findings"`
	Lint        *bloodLintDocument `json:"lint"`
	Error       string             `json:"error"`
	Message     string             `json:"message"`
	Diagnostics []string           `json:"diagnostics"`
}

type bloodFinding struct {
	Rule       string `json:"rule"`
	Severity   string `json:"severity"`
	Definition string `json:"def_name"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion"`
	Fixable    bool   `json:"fixable"`
	// Span is FileSpan in std/ws/api.blood. Any part can be missing. Columns count characters.
	Span struct {
		File     string `json:"file"`
		Line     int    `json:"line"`
		Column   int    `json:"col"`
		ByteLow  *int   `json:"byte_lo"`
		ByteHigh *int   `json:"byte_hi"`
	} `json:"span"`
}

// parseLint reads what Blood printed in scope. Findings also give an exit code, so only the document counts.
func parseLint(scope lintScope, output lint.Output) (lint.Result, error) {
	var document bloodLintDocument
	if json.Unmarshal(output.Stdout, &document) != nil {
		return lint.Result{}, unexpectedLint(output)
	}
	if document.Lint != nil {
		document = *document.Lint
	}
	switch {
	case document.Findings != nil:
	case document.Error != "":
		return lint.Result{}, lintError(document.Message, document.Error)
	case len(document.Diagnostics) > 0:
		for index, diagnostic := range document.Diagnostics {
			document.Diagnostics[index] = strings.TrimSpace(diagnostic)
		}
		return lint.Result{}, lintError(strings.Join(document.Diagnostics, "\n"), "")
	default:
		return lint.Result{}, unexpectedLint(output)
	}
	reader := lintReader{lintScope: scope, sources: map[string]lint.Source{}}
	result := lint.Result{Findings: make([]lint.Finding, 0, len(*document.Findings))}
	for _, item := range *document.Findings {
		severity := lintSeverities[item.Severity]
		if severity == 0 || item.Rule == "" || item.Message == "" {
			return lint.Result{}, unexpectedLint(output)
		}
		finding := reader.locate(item)
		finding.Severity, finding.Code, finding.Help, finding.Fixable = severity, item.Rule, item.Suggestion, item.Fixable
		result.Findings = append(result.Findings, finding)
	}
	return result, nil
}

func lintError(message, fallback string) error {
	if message = process.CleanToolError([]byte(message), lintErrorLimit); message == "" {
		message = fallback
	}
	return errors.New(message)
}

func unexpectedLint(output lint.Output) error {
	if message := process.CleanToolError(output.Stderr, lintErrorLimit); message != "" && len(output.Stdout) == 0 {
		return errors.New(strings.TrimPrefix(message, "blood: "))
	}
	return fmt.Errorf("unexpected output of `blood lint`: %s", process.CleanToolError(output.Stdout, lintErrorLimit))
}

// lintReader turns Blood positions into editor ones; it reads each source file once.
type lintReader struct {
	lintScope
	sources map[string]lint.Source
}

func (r lintReader) locate(item bloodFinding) lint.Finding {
	span := item.Span
	if span.File == "" {
		// No place in a file: the manifest stands for the project, and the definition says where to look.
		message := item.Message
		if item.Definition != "" {
			message = item.Definition + ": " + message
		}
		return lint.Finding{Path: r.manifest(), Line: 1, Column: 1, EndLine: 1, EndColumn: 2, Message: message}
	}
	path := filepath.FromSlash(span.File)
	if !filepath.IsAbs(path) {
		path = filepath.Join(r.root, path)
	}
	source := r.source(path)
	line := max(1, span.Line)
	column := source.UTF16Column(line, span.Column)
	finding := lint.Finding{Path: path, Line: line, Column: column, EndLine: line, EndColumn: column + 1, Message: item.Message}
	if span.ByteLow == nil || span.ByteHigh == nil || *span.ByteHigh <= *span.ByteLow {
		return finding
	}
	// The offsets are used only when they agree with the reported line: the file can have changed since.
	startLine, _, startKnown := source.PositionAt(*span.ByteLow)
	endLine, endColumn, endKnown := source.PositionAt(*span.ByteHigh)
	if startKnown && endKnown && startLine == line && span.Column > 0 {
		finding.EndLine, finding.EndColumn = endLine, endColumn
	}
	return finding
}

func (r lintReader) source(path string) lint.Source {
	if source, known := r.sources[path]; known {
		return source
	}
	var text []byte
	if project.EnsureWithin(r.root, path) == nil {
		text, _ = os.ReadFile(path) // unreadable: the reported columns stay as they are
	}
	r.sources[path] = lint.NewSource(text)
	return r.sources[path]
}
