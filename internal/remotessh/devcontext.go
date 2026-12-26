package remotessh

import (
	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/devcontext"
	"github.com/Andrea-Cavallo/adOmnia/internal/plugins"
)

// projectContext serves the Developer Context (routes, services, contracts) of the projects of this helper.
// Scans only parse files, like locally: no trust needed.
type projectContext struct {
	service *codestudio.Service
	manager *devcontext.Manager
}

func newProjectContext(service *codestudio.Service) *projectContext {
	return &projectContext{service: service, manager: devcontext.NewManager(service.SessionRoot, nil)}
}

// Snapshot returns the entities of a project. The adapters are those of the plugins of the desktop.
func (c *projectContext) Snapshot(sessionID string, adapters []plugins.Contribution, rescan bool) (devcontext.Snapshot, error) {
	c.manager.SetAdapters(adapters)
	if rescan {
		return c.manager.Rescan(sessionID)
	}
	return c.manager.Get(sessionID)
}

// Stale refreshes what changed on disk and tells whether the desktop must read the snapshot again. A project
// this helper never scanned counts as changed: the desktop may hold the snapshot of the helper before it.
func (c *projectContext) Stale(sessionID string) (bool, error) {
	if !c.manager.Scanned(sessionID) {
		return true, nil
	}
	return c.manager.CheckStale(sessionID)
}

func (c *projectContext) CloseSession(sessionID string) error {
	c.manager.Drop(sessionID)
	return c.service.CloseSession(sessionID)
}
