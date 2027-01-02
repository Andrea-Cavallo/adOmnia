// Package lint is what every project linter shares: the findings, running the command, trying its fixes on
// a private copy of the project, and writing the confirmed ones. An adapter only adds its command and the
// parser of its output.
package lint

import "context"

// Severities follow the Language Server Protocol, which the Problems panel uses.
const (
	SeverityError = iota + 1
	SeverityWarning
	SeverityInformation
)

// Finding is one problem. Lines and columns start at 1, and columns count UTF-16 units like the editor.
type Finding struct {
	// Path is the absolute path of the file.
	Path                string
	Line, Column        int
	EndLine, EndColumn  int
	Severity            int
	Code, Message, Help string
	// Fixable is true when the linter can fix it by itself.
	Fixable bool
}

// Result is what one run found.
type Result struct{ Findings []Finding }

// ProjectLinter is the optional capability of a language whose tool lints, and fixes, a whole project.
type ProjectLinter interface {
	Lint(ctx context.Context, root string) (Result, error)
	// PreviewFix returns the files the fixes change, and writes nothing.
	PreviewFix(ctx context.Context, root string) ([]FixedFile, error)
}

// PartialFixer is for a linter that can leave fixes out of its preview: the notes of the result say which and why.
// A project that it cannot fix does not stop the preview of the others.
type PartialFixer interface {
	// FixCommand is the command line that PreviewPartialFix runs, to show before it runs.
	FixCommand(ctx context.Context, root string) (string, error)
	PreviewPartialFix(ctx context.Context, root string) (Fix, error)
}

// RootsGrouper is for linters where one run covers several units, such as the members of a workspace.
type RootsGrouper interface {
	// LintRoots returns the folders to run in, never outside projectRoot, so that each unit is linted once.
	LintRoots(projectRoot string, units []string) []string
}

// LinterProvider is for a language whose linter needs the folder opened in the IDE and the environment of its
// runs, such as the toolchain chosen for the project.
type LinterProvider interface {
	ProjectLinter(projectRoot string, environment []string) ProjectLinter
}
