package codestudio

import (
	"context"
	"errors"
	"fmt"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/systemtool"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/declared/blood"
)

// BloodToolchainReport is what the user needs to choose a Blood version.
type BloodToolchainReport struct {
	// Installed is false when this machine has no blood command.
	Installed bool `json:"installed"`
	// Running is the version of that command, "" when it could not be read.
	Running string `json:"running"`
	// Toolchains has the versions Blood lists and the running one, which can be outside Blood's folder.
	Toolchains []blood.Toolchain       `json:"toolchains"`
	Projects   []BloodProjectToolchain `json:"projects"`
	// Error says why Toolchains or Running is incomplete; the rest of the report stays valid.
	Error string `json:"error,omitempty"`
}

// BloodProjectToolchain is the version choice of one Blood project of the workspace.
type BloodProjectToolchain struct {
	// Module is the folder of the project, relative to the workspace ("" for its root).
	Module string `json:"module"`
	// Manifest is the file that holds the choice: a parent workspace can own the package. "" when unknown.
	Manifest string `json:"manifest"`
	// Pinned is the chosen version, "" when the project uses the default one.
	Pinned string `json:"pinned"`
}

// BloodToolchains lists the installed Blood versions and the choice of every Blood project.
func (s *Service) BloodToolchains(ctx context.Context, sessionID string) (BloodToolchainReport, error) {
	session, err := s.trustedSession(sessionID, "listing the Blood versions")
	if err != nil {
		return BloodToolchainReport{}, err
	}
	report := BloodToolchainReport{Toolchains: []blood.Toolchain{}, Projects: []BloodProjectToolchain{}}
	root := session.Project.RealPath
	units := languageUnits(session.Project, blood.ID)
	for _, unit := range units {
		manifest, pinned := blood.ProjectPin(unit.Root)
		report.Projects = append(report.Projects, BloodProjectToolchain{Module: projectRelativePath(session.Project, unit.Root), Manifest: manifest, Pinned: pinned})
	}
	binary, err := systemtool.LookPath(blood.ID)
	if err != nil {
		return report, nil // not installed: the dialog offers the install
	}
	if len(units) > 0 {
		root = units[0].Root
	}
	listed, listError := blood.Toolchains(ctx, binary, root)
	running, versionError := blood.RunningVersion(ctx, binary)
	_, pin := blood.ProjectPin(root)
	report.Installed, report.Running = true, running
	report.Toolchains = append(report.Toolchains, blood.WithRunning(listed, running, pin)...)
	if err := errors.Join(listError, versionError); err != nil {
		report.Error = err.Error()
	}
	return report, nil
}

// PreviewBloodToolchainInstall says what installing version would run, without running it. An empty version
// installs the latest Blood on a machine that has none.
func (s *Service) PreviewBloodToolchainInstall(sessionID, version string) (ServerInstallPreview, error) {
	if _, err := s.session(sessionID); err != nil {
		return ServerInstallPreview{}, err
	}
	return blood.ToolchainInstallPlan(s.toolsRoot, version)
}

// InstallBloodToolchain installs a Blood version in the Run console, after an explicit confirmation.
func (s *Service) InstallBloodToolchain(sessionID, version string, confirmed bool) (Execution, error) {
	if !confirmed {
		return Execution{}, fmt.Errorf("explicit confirmation required before installing tools")
	}
	session, err := s.trustedSession(sessionID, "installing tools")
	if err != nil {
		return Execution{}, err
	}
	plan, err := blood.ToolchainInstallPlan(s.toolsRoot, version)
	if err != nil {
		return Execution{}, err
	}
	return s.runInstallPlan(session, plan)
}

// BloodToolchainUse is what the user confirms before a project changes its Blood version.
type BloodToolchainUse struct {
	Plan ServerInstallPreview `json:"plan"`
	// Manifest is the file the command edits: UseBloodToolchain wants it back.
	Manifest string `json:"manifest"`
}

// PreviewBloodToolchainUse says what choosing version for the project in module would run and edit.
func (s *Service) PreviewBloodToolchainUse(sessionID, module, version string) (BloodToolchainUse, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return BloodToolchainUse{}, err
	}
	return bloodToolchainUse(session, module, version)
}

// UseBloodToolchain writes version in the manifest of the project in module. confirmedManifest is the file the
// user confirmed; empty means no confirmation. It refuses when the command would now edit another file.
func (s *Service) UseBloodToolchain(sessionID, module, version, confirmedManifest string) (Execution, error) {
	if confirmedManifest == "" {
		return Execution{}, fmt.Errorf("explicit confirmation required before editing the project")
	}
	session, err := s.trustedSession(sessionID, "choosing its Blood version")
	if err != nil {
		return Execution{}, err
	}
	use, err := bloodToolchainUse(session, module, version)
	if err != nil {
		return Execution{}, err
	}
	if use.Manifest != confirmedManifest {
		return Execution{}, fmt.Errorf("the project changed: Blood would now edit %s, not the confirmed %s. Choose the version again", use.Manifest, confirmedManifest)
	}
	return s.runInstallPlan(session, use.Plan)
}

func bloodToolchainUse(session Session, module, version string) (BloodToolchainUse, error) {
	for _, unit := range languageUnits(session.Project, blood.ID) {
		if projectRelativePath(session.Project, unit.Root) != module {
			continue
		}
		binary, err := systemtool.LookPath(blood.ID)
		if err != nil {
			return BloodToolchainUse{}, fmt.Errorf("blood is not on PATH: install it to choose a version")
		}
		plan, manifest, err := blood.UsePlan(binary, unit.Root, version)
		return BloodToolchainUse{Plan: plan, Manifest: manifest}, err
	}
	return BloodToolchainUse{}, fmt.Errorf("no Blood project in %q", module)
}

func (s *Service) trustedSession(sessionID, action string) (Session, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return Session{}, err
	}
	if session.Project.Authorization != AuthorizationPermitted {
		return Session{}, fmt.Errorf("trust the project before %s", action)
	}
	return session, nil
}
