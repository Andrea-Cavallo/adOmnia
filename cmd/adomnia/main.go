// Command adomnia runs the headless collection, OpenAPI, stress and MCP tools
// without starting the desktop window.
package main

import (
	"os"

	"github.com/Andrea-Cavallo/adOmnia/internal/adomniacli"
)

// Version is injected by release builds with -ldflags "-X main.Version=...".
var Version = "dev"

func main() {
	os.Exit(adomniacli.Execute(Version, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
