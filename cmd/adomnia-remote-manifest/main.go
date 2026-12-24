// Command adomnia-remote-manifest writes the digest manifest of the bundled Remote SSH helpers
// and, when an embed directory is given, copies the helpers there so the desktop build embeds
// them into the executable (internal/remotessh/helperbin).
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/client"
)

func main() { os.Exit(run(os.Args[1:], os.Stderr)) }

// run writes the manifest and, with a third argument, the embed copy. Exit codes: 0 ok, 1 failure, 2 usage.
func run(args []string, stderr io.Writer) int {
	if len(args) < 2 || len(args) > 3 {
		_, _ = fmt.Fprintln(stderr, "usage: adomnia-remote-manifest <helpers dir> <version> [embed dir]")
		return 2
	}
	if err := client.WriteManifest(args[0], args[1]); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if len(args) == 3 {
		if err := copyEmbed(args[0], args[2]); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 1
		}
	}
	return 0
}

// copyEmbed copies the manifest and both helpers from src into dst (the helperbin helpers dir).
func copyEmbed(src, dst string) error {
	for _, rel := range []string{"manifest.json", "linux-amd64/adomnia-remote", "linux-arm64/adomnia-remote"} {
		if err := copyFile(filepath.Join(src, filepath.FromSlash(rel)), filepath.Join(dst, filepath.FromSlash(rel))); err != nil {
			return fmt.Errorf("embed %s: %w", rel, err)
		}
	}
	return nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from) // #nosec G703 -- build tool: paths come from the Taskfile, not from user input
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil { // #nosec G703 -- build tool: paths come from the Taskfile
		return err
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755) // #nosec G703 -- build tool: paths come from the Taskfile; 0755 because the helpers are executables
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
