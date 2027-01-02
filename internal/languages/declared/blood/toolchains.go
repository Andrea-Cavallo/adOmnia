package blood

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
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
	toolchainListTimeout = 15 * time.Second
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
	ctx, cancel := context.WithTimeout(ctx, toolchainListTimeout)
	defer cancel()
	command := procutil.CommandContext(ctx, binary, "toolchain", "list")
	command.Dir, command.WaitDelay = root, toolchainWaitDelay
	process.Configure(command, false)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("`blood toolchain list` did not finish: %w", ctx.Err())
	}
	if err != nil {
		if message := process.CleanToolError(append(output, stderr.Bytes()...), toolchainErrorLimit); message != "" {
			return nil, fmt.Errorf("could not list the Blood versions: %s", strings.TrimPrefix(message, "blood: "))
		}
		return nil, fmt.Errorf("could not list the Blood versions: %w", err)
	}
	toolchains, err := parseToolchains(string(output))
	if err != nil {
		return nil, err
	}
	_, pin := ProjectPin(root)
	for i := range toolchains {
		toolchains[i].Pinned = toolchains[i].Version == pin
	}
	return toolchains, nil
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

// UsePlan writes version in the manifest ProjectPin names. It is an edit of the project: confirm it first.
func UsePlan(binary, root, version string) (lsp.InstallPlan, error) {
	if err := checkVersion(version); err != nil {
		return lsp.InstallPlan{}, err
	}
	return lsp.InstallPlan{
		Task: useTask, Title: "Use Blood " + version + " in this project?", Label: "Choosing Blood " + version,
		Command: "blood toolchain use " + version, Executable: binary, Arguments: []string{"toolchain", "use", version},
		Directory: root, Languages: []string{ID}, Timeout: toolchainUseTimeout,
	}, nil
}
