package remotessh

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

const (
	loginEnvMark    = "__ADOMNIA_ENV__"
	loginEnvTimeout = 5 * time.Second
)

// languageHomes are the variables a profile uses to say where a language lives, besides GO*.
var languageHomes = map[string]bool{
	"JAVA_HOME": true, "MAVEN_HOME": true, "M2_HOME": true, "GRADLE_HOME": true, "GRADLE_USER_HOME": true,
	"CARGO_HOME": true, "RUSTUP_HOME": true, "NVM_DIR": true, "NODE_PATH": true, "PYENV_ROOT": true,
}

// adoptLoginEnvironment gives the helper the PATH, GO* and languageHomes variables of the user's login shell. sshd starts
// it with a bare PATH, so a Go added in ~/.profile or ~/.bashrc would look missing here while the terminal
// finds it. It runs the user's own profile, so only after a folder is trusted.
func adoptLoginEnvironment(ctx context.Context, shell string) error {
	if shell == "" {
		return nil // not started by sshd (tests, Windows): keep the environment
	}
	ctx, cancel := context.WithTimeout(ctx, loginEnvTimeout)
	defer cancel()
	command := procutil.CommandContext(ctx, shell, "-l", "-i", "-c", "echo "+loginEnvMark+"; env; echo "+loginEnvMark)
	procutil.ConfigureChild(command)
	command.Cancel = func() error { return procutil.KillTree(command) }
	command.WaitDelay = time.Second // a daemon started by the profile may keep stdout open
	var output bytes.Buffer
	command.Stdout = &output
	runErr := command.Run()
	values := parseLoginEnvironment(output.String())
	if values["PATH"] == "" {
		return fmt.Errorf("the login shell %s did not report its PATH, using the one from sshd: %w", shell, runErr)
	}
	for name, value := range values {
		if err := os.Setenv(name, value); err != nil {
			return err
		}
	}
	return nil
}

// parseLoginEnvironment reads `env` between the two marks: a profile may print anything around them.
func parseLoginEnvironment(output string) map[string]string {
	values := map[string]string{}
	parts := strings.Split(output, loginEnvMark+"\n")
	if len(parts) < 3 {
		return values
	}
	for line := range strings.SplitSeq(parts[1], "\n") {
		name, value, ok := strings.Cut(line, "=")
		if ok && (name == "PATH" || strings.HasPrefix(name, "GO") || languageHomes[name]) {
			values[name] = value
		}
	}
	return values
}
