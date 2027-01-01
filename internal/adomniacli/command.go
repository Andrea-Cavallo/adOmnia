package adomniacli

import (
	"fmt"
	"io"
)

// Execute runs one adomnia command and returns its exit code. It is the whole command line of
// cmd/adomnia and of the Remote SSH helper, and the headless part of the desktop executable.
func Execute(version string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, Usage)
		return 2
	}
	switch args[0] {
	case "run":
		return Run(args, stdout, stderr)
	case "lint":
		return Lint(args[1:], stdout, stderr)
	case "openapi":
		return OpenAPI(args[1:], stdout, stderr)
	case "stress":
		return Stress(args[1:], stdout, stderr)
	case "mcp":
		return MCP(args, stdin, stdout, stderr)
	case "version", "--version", "-version", "-v":
		fmt.Fprintf(stdout, "adOmnia %s\n", version)
		return 0
	case "help", "--help", "-help", "-h":
		fmt.Fprint(stdout, Usage)
		return 0
	default:
		fmt.Fprintf(stderr, "adomnia: unknown command %q\n\n%s", args[0], Usage)
		return 2
	}
}
