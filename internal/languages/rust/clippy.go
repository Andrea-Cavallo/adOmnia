package rust

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lint"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
)

const (
	cargoManifest = "Cargo.toml"

	// clippyTimeout covers the first build of every dependency. The user can stop the run before.
	clippyTimeout        = 30 * time.Minute
	cargoMetadataTimeout = 30 * time.Second

	machineApplicable = "MachineApplicable"
)

// ProjectLinter returns Clippy, run with the toolchain and the environment that Run uses in the opened folder.
func (*Language) ProjectLinter(projectRoot string, environment []string) lint.ProjectLinter {
	return clippy{projectRoot: projectRoot, environment: environment}
}

// clippy lints and fixes the Cargo projects of the folder opened in the IDE.
type clippy struct {
	projectRoot string
	environment []string
}

// Lint runs Clippy in the project itself, as the `clippy` run does, and returns its problems and the errors of
// the compiler.
func (c clippy) Lint(ctx context.Context, root string) (lint.Result, error) {
	run, err := c.in(ctx, root)
	if err != nil {
		return lint.Result{}, err
	}
	output, err := run.cargo(ctx, run.arguments("--message-format=json")...)
	if err != nil {
		return lint.Result{}, err
	}
	return parseClippy(run.workspace, output)
}

// LintRoots returns one folder for each Cargo workspace, and one for each package outside them. A workspace above
// the opened folder is not run whole: its members are.
func (clippy) LintRoots(projectRoot string, units []string) []string {
	roots := make([]string, 0, len(units))
	for _, unit := range units {
		if root := WorkspaceRoot(projectRoot, unit); !slices.Contains(roots, root) {
			roots = append(roots, root)
		}
	}
	return roots
}

// clippyRun is Cargo in one folder: the root of a workspace, or a member of a workspace above the opened folder.
type clippyRun struct {
	executable  string
	environment []string
	// directory is where Cargo runs: it reads .cargo/config.toml, and rustup the toolchain file, from there upwards.
	directory string
	// workspace is the root of the workspace, which the compiler reports paths from.
	workspace string
	metadata  cargoMetadata
}

func (c clippy) in(ctx context.Context, directory string) (clippyRun, error) {
	toolchain, err := ResolveToolchain(c.projectRoot, directory, "")
	if err != nil {
		return clippyRun{}, err
	}
	directory, err = filepath.EvalSymlinks(directory)
	if err != nil {
		return clippyRun{}, fmt.Errorf("could not read the project: %w", err)
	}
	run := clippyRun{
		executable: toolchain.Cargo, directory: directory,
		environment: append(cargoEnvironment(c.environment, toolchain.Channel), "CARGO_TERM_COLOR=never", "CARGO_TERM_QUIET=false"),
	}
	run.metadata, err = run.readMetadata(ctx, directory)
	run.workspace = run.metadata.WorkspaceRoot
	return run, err
}

// arguments covers the whole workspace only when the run starts at its root.
func (r clippyRun) arguments(options ...string) []string {
	arguments := append([]string{"clippy"}, options...)
	if r.wholeWorkspace() {
		arguments = append(arguments, "--workspace")
	}
	return append(arguments, "--all-targets")
}

// fixArguments also checks what does not depend on a package that fails.
func (r clippyRun) fixArguments() []string {
	return r.arguments("--message-format=json", "--keep-going")
}

func (r clippyRun) wholeWorkspace() bool { return project.SamePath(r.directory, r.workspace) }

func (r clippyRun) cargo(ctx context.Context, arguments ...string) (lint.Output, error) {
	return r.command(clippyTimeout, arguments).Run(ctx)
}

func (r clippyRun) command(timeout time.Duration, arguments []string) lint.Command {
	return lint.Command{
		Executable: r.executable, Arguments: arguments, Directory: r.directory, Environment: r.environment, Timeout: timeout,
	}
}

// cargoMetadata is the part used of `cargo metadata --no-deps`, which resolves no dependency: it needs no network
// and writes no Cargo.lock.
type cargoMetadata struct {
	WorkspaceRoot   string            `json:"workspace_root"`
	TargetDirectory string            `json:"target_directory"`
	Packages        []metadataPackage `json:"packages"` // the members of the workspace
}

type metadataPackage struct {
	ID           string           `json:"id"`
	Name         string           `json:"name"`
	ManifestPath string           `json:"manifest_path"`
	Targets      []metadataTarget `json:"targets"`
}

type metadataTarget struct {
	cargoTarget
	// SourcePath is the root file of the target.
	SourcePath string `json:"src_path"`
	// Test is true when --all-targets also compiles the target with its tests.
	Test bool `json:"test"`
}

func (r clippyRun) readMetadata(ctx context.Context, directory string) (cargoMetadata, error) {
	arguments := []string{"metadata", "--no-deps", "--format-version", "1", "--manifest-path", filepath.Join(directory, cargoManifest)}
	output, err := r.command(cargoMetadataTimeout, arguments).Run(ctx)
	if err != nil {
		return cargoMetadata{}, err
	}
	if output.ExitCode != 0 {
		return cargoMetadata{}, cargoFailure(output.Stderr)
	}
	var metadata cargoMetadata
	if json.Unmarshal(output.Stdout, &metadata) != nil || !filepath.IsAbs(metadata.WorkspaceRoot) {
		return cargoMetadata{}, fmt.Errorf("unexpected output of `cargo metadata`: %s", process.CleanToolError(output.Stdout, 0))
	}
	return metadata, nil
}

// maxCargoErrorLines bounds the text shown when Cargo fails: the first error is the one that counts.
const maxCargoErrorLines = 30

// cargoFailure is the error Cargo printed, without the progress and the warnings before it.
func cargoFailure(stderr []byte) error {
	lines := strings.Split(strings.TrimSpace(process.StripANSI(strings.ReplaceAll(string(stderr), "\r\n", "\n"))), "\n")
	if first := slices.IndexFunc(lines, func(line string) bool { return strings.HasPrefix(line, "error") }); first > 0 {
		lines = lines[first:]
	}
	if len(lines) > maxCargoErrorLines {
		lines = append(lines[:maxCargoErrorLines:maxCargoErrorLines], "…")
	}
	if text := strings.Join(lines, "\n"); text != "" {
		return errors.New(text)
	}
	return errors.New("cargo failed without an error message")
}

// parseClippy reads the JSON messages of Cargo. Problems also give an exit code, so a failure is an error only
// when no message explains it.
func parseClippy(workspace string, output lint.Output) (lint.Result, error) {
	reader := clippyReader{workspace: workspace, sources: map[string]lint.Source{}}
	result, finished, failed := lint.Result{}, false, false
	for line := range bytes.Lines(output.Stdout) {
		var message cargoDiagnostic
		if json.Unmarshal(line, &message) != nil {
			continue // a procedural macro can print too
		}
		finished = finished || message.Reason == "build-finished"
		if finding, located := reader.finding(message); located {
			result.Findings = append(result.Findings, finding)
			failed = failed || finding.Severity == lint.SeverityError
		}
	}
	if output.ExitCode != 0 && !failed {
		return lint.Result{}, cargoFailure(output.Stderr)
	}
	if !finished {
		return lint.Result{}, fmt.Errorf("unexpected output of `cargo clippy`: %s", process.CleanToolError(output.Stdout, 0))
	}
	return result, nil
}

// clippyReader turns the positions of the compiler into editor ones; it reads each source file once.
type clippyReader struct {
	workspace string
	sources   map[string]lint.Source
}

// finding is false for what has no place in a file, such as the final count of the warnings.
func (r clippyReader) finding(message cargoDiagnostic) (lint.Finding, bool) {
	diagnostic, isDiagnostic := message.diagnostic()
	span, located := message.primarySpan()
	if !isDiagnostic || !located {
		return lint.Finding{}, false
	}
	path := span.path(r.workspace)
	source := r.source(path)
	return lint.Finding{
		Path: path, Line: span.LineStart, Column: source.UTF16Column(span.LineStart, span.ColumnStart),
		EndLine: span.LineEnd, EndColumn: source.UTF16Column(span.LineEnd, span.ColumnEnd),
		Severity: min(diagnostic.Severity, lint.SeverityInformation),
		Code:     diagnostic.Code, Message: diagnostic.Message, Help: diagnostic.Help, Fixable: message.fixable(),
	}, true
}

func (message cargoDiagnostic) fixable() bool {
	return slices.ContainsFunc(message.Message.Children, func(child cargoChild) bool {
		return slices.ContainsFunc(child.Spans, func(span cargoSpan) bool { return span.Applicability == machineApplicable })
	})
}

func (r clippyReader) source(path string) lint.Source {
	source, known := r.sources[path]
	if !known {
		text, _ := readLimited(path, maxManifestBytes) // unreadable: the reported columns stay as they are
		source = lint.NewSource(text)
		r.sources[path] = source
	}
	return source
}
