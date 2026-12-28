package codestudio

import (
	"fmt"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/systemtool"
)

// PreviewSystemToolInstall shows the exact command that would install tool, a command a run did not
// find on PATH (g++, cmake, php, dotnet...).
func (s *Service) PreviewSystemToolInstall(sessionID, tool string) (ServerInstallPreview, error) {
	if _, err := s.session(sessionID); err != nil {
		return ServerInstallPreview{}, err
	}
	return systemtool.InstallPlan(tool)
}

// InstallSystemTool installs tool with the system's package manager after explicit confirmation, in the Run console.
func (s *Service) InstallSystemTool(sessionID, tool string, confirmed bool) (Execution, error) {
	if !confirmed {
		return Execution{}, fmt.Errorf("explicit confirmation required before installing tools")
	}
	session, err := s.session(sessionID)
	if err != nil {
		return Execution{}, err
	}
	if session.Project.Authorization != AuthorizationPermitted {
		return Execution{}, fmt.Errorf("trust the project before installing tools")
	}
	plan, err := systemtool.InstallPlan(tool)
	if err != nil {
		return Execution{}, err
	}
	return s.runInstallPlan(session, plan)
}
