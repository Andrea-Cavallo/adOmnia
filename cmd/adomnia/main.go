// Command adomnia runs the headless collection, OpenAPI, stress and MCP tools
// without starting the desktop window.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/Andrea-Cavallo/adOmnia/internal/adomniacli"
)

// Version is injected by release builds with -ldflags "-X main.Version=...".
var Version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, adomniacli.Usage)
		return 2
	}
	switch args[0] {
	case "run":
		return adomniacli.Run(args, stdout, stderr)
	case "lint":
		return adomniacli.Lint(args[1:], stdout, stderr)
	case "openapi":
		return adomniacli.OpenAPI(args[1:], stdout, stderr)
	case "stress":
		return adomniacli.Stress(args[1:], stdout, stderr)
	case "mcp":
		return adomniacli.MCP(args, stdin, stdout, stderr)
	case "version", "--version", "-version", "-v":
		fmt.Fprintf(stdout, "adOmnia %s\n", Version)
		return 0
	case "help", "--help", "-help", "-h":
		fmt.Fprint(stdout, adomniacli.Usage)
		return 0
	default:
		fmt.Fprintf(stderr, "adomnia: unknown command %q\n\n%s", args[0], adomniacli.Usage)
		return 2
	}
}
