package codestudio

import (
	"context"
	"fmt"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/systemtool"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/declared/blood"
)

// BloodToolchainReport is what the user needs to choose a Blood version.
type BloodToolchainReport struct {
	// Installed is false when this machine has no blood command.
	Installed  bool                    `json:"installed"`
	Toolchains []blood.Toolchain       `json:"toolchains"`
	Projects   []BloodProjectToolchain `json:"projects"`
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
	report.Installed = true
	report.Toolchains, err = blood.Toolchains(ctx, binary, root)
	return report, err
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

// UseBloodToolchain writes version in the manifest of the Blood project in module, after an explicit
// confirmation that names the file.
func (s *Service) UseBloodToolchain(sessionID, module, version string, confirmed bool) (Execution, error) {
	if !confirmed {
		return Execution{}, fmt.Errorf("explicit confirmation required before editing the project")
	}
	session, err := s.trustedSession(sessionID, "choosing its Blood version")
	if err != nil {
		return Execution{}, err
	}
	for _, unit := range languageUnits(session.Project, blood.ID) {
		if projectRelativePath(session.Project, unit.Root) != module {
			continue
		}
		binary, err := systemtool.LookPath(blood.ID)
		if err != nil {
			return Execution{}, fmt.Errorf("blood is not on PATH: install it to choose a version")
		}
		plan, err := blood.UsePlan(binary, unit.Root, version)
		if err != nil {
			return Execution{}, err
		}
		return s.runInstallPlan(session, plan)
	}
	return Execution{}, fmt.Errorf("no Blood project in %q", module)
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
