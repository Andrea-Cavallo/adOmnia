// Package clilauncher installs the `adomnia` command for copies of adOmnia that no installer set up:
// the portable executable, a WSL distribution that does not see the Windows Path, and the Remote SSH
// helper of a server. It only writes files of the current user and never replaces a command that is not ours.
package clilauncher

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	// CommandInstall registers the command on this machine.
	CommandInstall = "install-cli"
	// CommandInstallWSL registers it inside the WSL distributions.
	CommandInstallWSL = "install-wsl-cli"

	// Usage lists the commands of this package for the desktop executable.
	Usage = `  adomnia install-cli [--remove]          Add the adomnia command to your terminals (portable copies)
  adomnia install-wsl-cli [--remove] [distribution]
                                          Add it inside WSL (~/.local/bin), when WSL does not see the Windows Path
`

	// marker is in every launcher: a file without it belongs to someone else.
	marker = "adOmnia command launcher"
)

// Handles reports whether command belongs to this package.
func Handles(command string) bool { return command == CommandInstall || command == CommandInstallWSL }

// Run executes install-cli or install-wsl-cli for executable and returns the exit code.
func Run(executable string, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("adomnia "+args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	remove := flags.Bool("remove", false, "remove the command again")
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	wsl := args[0] == CommandInstallWSL
	if flags.NArg() > 1 || !wsl && flags.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "adomnia %s: unexpected argument %q\n", args[0], flags.Arg(flags.NArg()-1))
		return 2
	}
	var message string
	var err error
	switch {
	case wsl:
		message, err = WSL(executable, flags.Arg(0), *remove)
	case *remove:
		message, err = Remove(executable)
	default:
		message, err = Install(executable)
	}
	if message != "" {
		_, _ = fmt.Fprintln(stdout, message)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "adomnia %s: %v\n", args[0], err)
		return 1
	}
	return 0
}

// checkOwned refuses path when it holds a command that adOmnia did not write.
func checkOwned(path string) error {
	content, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !bytes.Contains(content, []byte(marker)) {
		return fmt.Errorf("%s exists and is not the adOmnia launcher: it was left as it is", path)
	}
	return nil
}

// writeLauncher replaces path in one step: a terminal may be running the previous launcher.
func writeLauncher(path, content string) error {
	if err := checkOwned(path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { // #nosec G301 -- a bin folder, like ~/.local/bin
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".adomnia-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(temp.Name()) }() // already renamed when everything went well
	_, err = temp.WriteString(content)
	if err = errors.Join(err, temp.Close()); err != nil {
		return err
	}
	if err := os.Chmod(temp.Name(), 0o755); err != nil { // #nosec G302 -- a command must be executable
		return err
	}
	return os.Rename(temp.Name(), path)
}

func shellQuote(value string) string { return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'" }
