package blood

import (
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
	toolchainErrorLimit  = 400
	noToolchains         = "no toolchains installed"
)

// toolchainLine is a line of toolchain_format_list in compiler/drive_core/toolchain/manage.blood.
var toolchainLine = regexp.MustCompile(`^([* ]) (\d+\.\d+\.\d+)( \(default\))?$`)

// Toolchains lists the installed versions with `blood toolchain list`, which never downloads and never
// switches version. root is the folder of the Blood project. The caller has checked project trust.
func Toolchains(ctx context.Context, binary, root string) ([]Toolchain, error) {
	output, err := query(ctx, process.Query{Binary: binary, Directory: root}, "toolchain", "list")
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
	command := process.Query{
		Binary: binary, Directory: os.TempDir(),
		Environment: append(os.Environ(), "BLOOD_TOOLCHAIN=local", "BLOOD_TOOLCHAIN_AUTO=0", "BLOOD_CALLS=off"),
	}
	output, err := query(ctx, command, "--version")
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

// query runs a blood command that only reads, and returns its output or Blood's own error.
func query(ctx context.Context, command process.Query, arguments ...string) (string, error) {
	command.Timeout = toolchainReadTimeout
	output, problems, err := command.Output(ctx, arguments...)
	if err == nil || ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
		return string(output), err
	}
	return "", commandError(err, append(output, problems...))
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
