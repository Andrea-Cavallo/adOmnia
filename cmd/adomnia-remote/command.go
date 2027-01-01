package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Andrea-Cavallo/adOmnia/internal/adomniacli"
	"github.com/Andrea-Cavallo/adOmnia/internal/clilauncher"
)

// commandName is the name that turns the helper into the headless adomnia command of the server:
// ~/.adomnia-server/bin/adomnia is a link to the helper that ran last.
const commandName = "adomnia"

const commandUsage = `  adomnia install-cli [--remove]          Add the command to ~/.local/bin of this server
`

// command runs the headless commands (run, lint, openapi, stress, mcp) on the server.
func command(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == clilauncher.CommandInstall {
		home, err := os.UserHomeDir()
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "adomnia: %v\n", err)
			return 1
		}
		// The link, not the helper behind it: updates replace the helper folder.
		return clilauncher.Run(filepath.Join(home, ".adomnia-server", "bin", commandName), args, stdout, stderr)
	}
	code := adomniacli.Execute(Version, args, stdin, stdout, stderr)
	if len(args) > 0 {
		switch args[0] {
		case "help", "--help", "-help", "-h":
			_, _ = fmt.Fprint(stdout, commandUsage)
		}
	}
	return code
}

// linkCommand points root/bin/adomnia at this helper. A helper outside root (tests, development)
// is not installed, so it gets no command.
func linkCommand(root string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return nil // no helper was installed here
	}
	if self, err = filepath.EvalSymlinks(self); err != nil {
		return err
	}
	if filepath.Dir(filepath.Dir(self)) != root {
		return nil
	}
	return replaceLink(filepath.Join("..", filepath.Base(filepath.Dir(self)), filepath.Base(self)), filepath.Join(root, "bin", commandName))
}

// replaceLink swaps the link in one step: another helper, or a command, may be starting through it.
func replaceLink(target, link string) error {
	if current, err := os.Readlink(link); err == nil && current == target {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		return err
	}
	temp := fmt.Sprintf("%s.%d", link, os.Getpid())
	_ = os.Remove(temp) // left by a helper that was killed with the same pid
	if err := os.Symlink(target, temp); err != nil {
		return err
	}
	if err := os.Rename(temp, link); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return nil
}
