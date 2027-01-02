package blood

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/systemtool"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/toolmanifest"
)

// The official installer scripts, pinned to the commit of tag v0.0.30 and to their SHA-256.
const (
	installerRelease  = "0.0.30"
	installerRevision = "c28f09053cb2fdabfd3bd6ee6aa8222ad3614309"
	installerFolder   = "https://raw.githubusercontent.com/anomalyco/blood/" + installerRevision + "/tools/install/"
	posixInstaller    = "aa370ee4ec5204e7c76273840e27af55ca55a72f8171f29de323aae0ad6a2a6e"
	windowsInstaller  = "65312de2da87419dd4a60c38e50d41441c3e292e21a97235ced05e5b0eee9c50"
)

const (
	installTask   = "install-blood"
	toolchainTask = "install-blood-toolchain"
	useTask       = "use-blood-toolchain"
	latestVersion = "latest"
	// Passed to every install: BLOOD_TOOLCHAIN_REPO and BLOOD_RELEASE_REPO could name another repository.
	releaseRepo         = "anomalyco/blood"
	releaseRepoVariable = "BLOOD_TOOLCHAIN_REPO"
	installTimeout      = 30 * time.Minute
)

var versionPattern = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

func checkVersion(version string) error {
	if !versionPattern.MatchString(version) {
		return fmt.Errorf("enter a Blood version like %s", installerRelease)
	}
	return nil
}

type host struct{ os, arch string }

func currentHost() host { return host{runtime.GOOS, runtime.GOARCH} }

// supportedHosts are the platforms Blood publishes a package for.
var supportedHosts = map[host]bool{
	{"linux", "amd64"}: true, {"linux", "arm64"}: true, {"darwin", "arm64"}: true, {"windows", "amd64"}: true,
}

func (h host) check() error {
	if supportedHosts[h] {
		return nil
	}
	if h.os == "darwin" {
		return fmt.Errorf("there is no Blood package for a Mac with an Intel processor: Blood supports macOS on Apple silicon only")
	}
	return fmt.Errorf("there is no Blood package for %s/%s: Blood supports Linux (x64, ARM64), macOS (Apple silicon) and Windows (x64)", h.os, h.arch)
}

// InstallPlan installs Blood on a machine that has none: the latest release, or version when it is not empty.
func InstallPlan(toolsRoot, version string) (lsp.InstallPlan, error) {
	return currentHost().installPlan(toolsRoot, version)
}

func (h host) installPlan(toolsRoot, version string) (lsp.InstallPlan, error) {
	if err := h.check(); err != nil {
		return lsp.InstallPlan{}, err
	}
	name := "Blood " + version
	if version == "" {
		version, name = latestVersion, "the latest Blood"
	} else if err := checkVersion(version); err != nil {
		return lsp.InstallPlan{}, err
	}
	folder, err := h.installFolder()
	if err != nil {
		return lsp.InstallPlan{}, err
	}
	arguments := []string{"--repo", releaseRepo, "--version", version}
	note := fmt.Sprintf("Installs %s for your user in %s.", name, folder)
	if h.os == "windows" {
		arguments = []string{"-Repo", releaseRepo, "-Version", version}
		note += " The installer also adds Blood to your user PATH."
	}
	plan, err := h.scriptPlan(toolsRoot, arguments)
	plan.Task, plan.Title, plan.Label, plan.Note = installTask, "Install Blood?", "Installing Blood", note+" "+plan.Note
	return plan, err
}

// ToolchainInstallPlan adds version next to the ones already installed, without changing the default one.
// It installs Blood itself when the machine has none.
func ToolchainInstallPlan(toolsRoot, version string) (lsp.InstallPlan, error) {
	binary, err := systemtool.LookPath(ID)
	if err != nil {
		return InstallPlan(toolsRoot, version)
	}
	return currentHost().toolchainPlan(binary, toolsRoot, version)
}

func (h host) toolchainPlan(binary, toolsRoot, version string) (lsp.InstallPlan, error) {
	if err := checkVersion(version); err != nil {
		return lsp.InstallPlan{}, err
	}
	if err := h.check(); err != nil {
		return lsp.InstallPlan{}, err
	}
	plan := lsp.InstallPlan{
		// It reads this variable before BLOOD_RELEASE_REPO (toolchain_release_repo in
		// compiler/drive_core/toolchain/manage.blood) and has no option for the repository.
		Command: releaseRepoVariable + "=" + releaseRepo + " blood toolchain install " + version, Environment: map[string]string{releaseRepoVariable: releaseRepo},
		Folder: installerDirectory(toolsRoot), Executable: binary, Arguments: []string{"toolchain", "install", version},
		Directory: toolsRoot, Prepare: func() error { return os.MkdirAll(toolsRoot, 0o755) },
		Languages: []string{ID}, Timeout: installTimeout,
		Note: "Blood downloads it from GitHub and checks it. Needs network access now. The output appears in the Run console.",
	}
	if h.os == "windows" {
		// `blood toolchain install` refuses Windows: this is the command it asks to run instead
		// (tc_win_install_command in compiler/drive_core/toolchain/manage.blood).
		base, err := localAppDataFolder()
		if err != nil {
			return lsp.InstallPlan{}, err
		}
		slot := base + `\Blood\toolchains\v` + version
		if plan, err = h.scriptPlan(toolsRoot, []string{"-Repo", releaseRepo, "-Version", version, "-InstallRoot", slot, "-NoPathUpdate"}); err != nil {
			return lsp.InstallPlan{}, err
		}
	}
	plan.Task, plan.Title, plan.Label = toolchainTask, "Install Blood "+version+"?", "Installing Blood "+version
	plan.Note = "Adds Blood " + version + " next to the versions you have. Your default version does not change. " + plan.Note
	return plan, nil
}

// scriptPlan downloads the pinned installer, checks it and runs it with arguments. The caller has checked
// the host and names the plan.
func (h host) scriptPlan(toolsRoot string, arguments []string) (lsp.InstallPlan, error) {
	if toolsRoot == "" {
		return lsp.InstallPlan{}, fmt.Errorf("adOmnia tools folder not configured")
	}
	directory := installerDirectory(toolsRoot)
	executable, commandArguments := h.installer(directory, arguments).CommandFor(h.os)
	return lsp.InstallPlan{
		Command: executable + " " + strings.Join(commandArguments, " "), Executable: executable, Arguments: commandArguments,
		Directory: toolsRoot, Folder: directory, Prepare: func() error { return os.MkdirAll(directory, 0o755) },
		Languages: []string{ID}, Timeout: installTimeout,
		Note: "adOmnia downloads the official installer and checks its SHA-256 before running it; the installer downloads Blood from GitHub and checks it too. Needs network access now. The output appears in the Run console.",
	}, nil
}

// installerDirectory holds the downloaded installer. It also stands for every folder an install of Blood writes.
func installerDirectory(toolsRoot string) string {
	return filepath.Join(toolsRoot, "blood-installer-"+installerRelease)
}

func (h host) installer(directory string, arguments []string) toolmanifest.Download {
	name, sha256 := "install.sh", posixInstaller
	if h.os == "windows" {
		name, sha256 = "install.ps1", windowsInstaller
	}
	return toolmanifest.Download{Directory: directory, Archive: name, Binary: true, URL: installerFolder + name, SHA256: sha256, Run: arguments}
}

// installFolder is where the installer puts Blood when it gets no folder.
func (h host) installFolder() (string, error) {
	if h.os == "windows" {
		base, err := localAppDataFolder()
		return base + `\Programs\Blood`, err
	}
	if folder := os.Getenv("BLOOD_HOME"); folder != "" {
		return folder, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot find your home folder: %w", err)
	}
	return filepath.Join(home, ".blood"), nil
}

func localAppDataFolder() (string, error) {
	folder := os.Getenv("LOCALAPPDATA")
	if folder == "" {
		return "", fmt.Errorf("LOCALAPPDATA is not set: Blood has no folder to install into")
	}
	return strings.TrimRight(folder, `\`), nil
}
