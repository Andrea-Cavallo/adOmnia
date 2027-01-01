package codestudio

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	demoTemplate   = "demo-orders"
	demoParentName = "adOmnia-demo"
	demoName       = "orders-api"
	demoModule     = "example.com/orders-api"
)

// OpenDemoProject opens the bundled demo (a small Go orders API) from ~/adOmnia-demo/orders-api.
// The first call creates it from the demo template: the Hub button that triggers it is the
// explicit confirmation for go mod init. Later calls reopen the same folder untouched.
func (s *Service) OpenDemoProject() (CreateProjectResult, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return CreateProjectResult{}, fmt.Errorf("home folder not found: %w", err)
	}
	return s.openDemoProjectIn(filepath.Join(home, demoParentName))
}

func (s *Service) openDemoProjectIn(parent string) (CreateProjectResult, error) {
	target := filepath.Join(parent, demoName)
	if _, err := os.Stat(filepath.Join(target, "go.mod")); err == nil {
		session, err := s.OpenProject(target)
		return CreateProjectResult{Session: session}, err
	} else if !errors.Is(err, fs.ErrNotExist) {
		return CreateProjectResult{}, err
	}
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return CreateProjectResult{}, fmt.Errorf("create %s: %w", parent, err)
	}
	return s.CreateProject(CreateProjectRequest{ParentPath: parent, Name: demoName, ModulePath: demoModule, Template: demoTemplate, Confirmed: true})
}
