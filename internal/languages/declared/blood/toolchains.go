package blood

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

// Toolchain is a version of Blood installed on this machine.
type Toolchain struct {
	Version string `json:"version"`
	// Active is the version of the blood command found on PATH.
	Active bool `json:"active"`
	// Default is the version Blood uses in a project that chooses none.
	Default bool `json:"default"`
	// Pinned is the version the project chooses in its manifest.
	Pinned bool `json:"pinned"`
}

const (
	toolchainReadTimeout = 15 * time.Second
	toolchainUseTimeout  = time.Minute
	toolchainWaitDelay   = time.Second
	toolchainErrorLimit  = 400
	noToolchains         = "no toolchains installed"
)

// toolchainLine is a line of toolchain_format_list in compiler/drive_core/toolchain/manage.blood.
var toolchainLine = regexp.MustCompile(`^([* ]) (\d+\.\d+\.\d+)( \(default\))?$`)

// Toolchains lists the installed versions with `blood toolchain list`, which never downloads and never
// switches version. root is the folder of the Blood project. The caller has checked project trust.
func Toolchains(ctx context.Context, binary, root string) ([]Toolchain, error) {
	output, err := toolchainQuery{binary: binary, directory: root}.run(ctx, "toolchain", "list")
	if err != nil {
		return nil, fmt.Errorf("could not list the Blood versions: %w", err)
	}
	toolchains, err := parseToolchains(output)
	if err != nil {
		return nil, err
	}
	_, pin := ProjectPin(root)
	for i := range toolchains {
		toolchains[i].Pinned = toolchains[i].Version == pin
	}
	return toolchains, nil
}

// RunningVersion is the version of the blood command itself, also when it is outside the toolchains folder
// (the first install on Windows, a custom BLOOD_HOME). BLOOD_TOOLCHAIN=local makes Blood run in place before
// it reads any manifest, and a version request never downloads (toolchain_maybe_dispatch in
// compiler/drive_core/toolchain/dispatch.blood). These are the settings of the check in tools/install/install.sh.
func RunningVersion(ctx context.Context, binary string) (string, error) {
	query := toolchainQuery{
		binary: binary, directory: os.TempDir(),
		environment: append(os.Environ(), "BLOOD_TOOLCHAIN=local", "BLOOD_TOOLCHAIN_AUTO=0", "BLOOD_CALLS=off"),
	}
	output, err := query.run(ctx, "--version")
	if err != nil {
		return "", fmt.Errorf("could not read the version of Blood: %w", err)
	}
	return parseVersion(output)
}

// versionLine is the text of render_version in compiler/drive/cli.blood.
var versionLine = regexp.MustCompile(`^blood (\d+\.\d+\.\d+)(?: \([^()\r\n]*\))?\r?\n?$`)

func parseVersion(output string) (string, error) {
	match := versionLine.FindStringSubmatch(output)
	if match == nil {
		return "", fmt.Errorf("unexpected output of `blood --version`: %q", process.CleanToolError([]byte(output), toolchainErrorLimit))
	}
	return match[1], nil
}

// WithRunning adds the running version in front of a list that lacks it. Empty means that it is unknown.
func WithRunning(toolchains []Toolchain, running, pin string) []Toolchain {
	if running == "" || slices.ContainsFunc(toolchains, func(item Toolchain) bool { return item.Version == running }) {
		return toolchains
	}
	return append([]Toolchain{{Version: running, Active: true, Pinned: running == pin}}, toolchains...)
}

// toolchainQuery is how to start a blood command that only reads. A nil environment is the one of adOmnia,
// and no limit is toolchainReadTimeout.
type toolchainQuery struct {
	binary, directory string
	environment       []string
	limit             time.Duration
}

// run returns the output of the command, or Blood's own error.
func (q toolchainQuery) run(ctx context.Context, arguments ...string) (string, error) {
	output, stderr, err := q.output(ctx, arguments...)
	if err == nil {
		return string(output), nil
	}
	return "", commandError(err, append(output, stderr...))
}

// output returns what the command printed, also when it failed. At the limit, or when ctx is cancelled, the
// command and the processes it started are killed.
func (q toolchainQuery) output(ctx context.Context, arguments ...string) (output, stderr []byte, err error) {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(q.limit, toolchainReadTimeout))
	defer cancel()
	command := procutil.CommandContext(ctx, q.binary, arguments...)
	command.Dir, command.Env, command.WaitDelay = q.directory, q.environment, toolchainWaitDelay
	process.Configure(command, false)
	command.Cancel = func() error { return process.TerminateTree(command) }
	var problems bytes.Buffer
	command.Stderr = &problems
	output, err = command.Output()
	if ctx.Err() != nil {
		return nil, nil, fmt.Errorf("the command did not finish: %w", ctx.Err())
	}
	return output, problems.Bytes(), err
}

// commandError is what Blood printed when it failed with err, or err itself when it printed nothing.
func commandError(err error, printed []byte) error {
	if message := process.CleanToolError(printed, toolchainErrorLimit); message != "" {
		return errors.New(strings.TrimPrefix(message, "blood: "))
	}
	return err
}

func parseToolchains(output string) ([]Toolchain, error) {
	toolchains := []Toolchain{}
	text := strings.TrimRight(strings.ReplaceAll(output, "\r\n", "\n"), "\n")
	if text == noToolchains {
		return toolchains, nil
	}
	for line := range strings.SplitSeq(text, "\n") {
		match := toolchainLine.FindStringSubmatch(line)
		if match == nil {
			return nil, fmt.Errorf("unexpected output of `blood toolchain list`: %q", process.CleanToolError([]byte(line), toolchainErrorLimit))
		}
		toolchains = append(toolchains, Toolchain{Version: match[2], Active: match[1] == "*", Default: match[3] != ""})
	}
	return toolchains, nil
}

// UsePlan writes version in a manifest of the project, and returns that file: the user confirms it by name.
func UsePlan(binary, root, version string) (plan lsp.InstallPlan, manifest string, err error) {
	if err := checkVersion(version); err != nil {
		return lsp.InstallPlan{}, "", err
	}
	manifest, _ = ProjectPin(root)
	if manifest == "" {
		return lsp.InstallPlan{}, "", fmt.Errorf("no %s or %s to write the version in", packageManifest, workspaceManifest)
	}
	return lsp.InstallPlan{
		Task: useTask, Title: "Use Blood " + version + " in this project?", Label: "Choosing Blood " + version,
		Note:    "This edits " + manifest + ". Everyone who builds this project then uses Blood " + version + ".",
		Command: "blood toolchain use " + version, Executable: binary, Arguments: []string{"toolchain", "use", version},
		Directory: root, Languages: []string{ID}, Timeout: toolchainUseTimeout,
	}, manifest, nil
}
