package main

import (
	"errors"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/devcontext"
	"github.com/Andrea-Cavallo/adOmnia/internal/plugins"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/client"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// DevContext exposes the project context of gO sessions to the frontend.
type DevContext struct {
	manager *devcontext.Manager
	recent  func() ([]codestudio.RecentProject, error)
	desktop *application.App
	remote  *client.Manager // the projects on servers; set by RemoteSSH.follow
}

func NewDevContext(goIDE *GoIDE) *DevContext {
	d := newDevContext(goIDE.sessionRoot)
	d.recent = goIDE.ListRecentProjects
	goIDE.onServiceEvent(d.handleGoIDEEvent)
	return d
}

func newDevContext(resolveRoot devcontext.RootResolver) *DevContext {
	d := &DevContext{}
	d.manager = devcontext.NewManager(resolveRoot, func(sessionID string, version int64) {
		if d.desktop != nil {
			d.desktop.Event.Emit("devcontext:changed", map[string]any{"sessionId": sessionID, "version": version})
		}
	})
	return d
}

func (d *DevContext) attachDesktop(desktop *application.App) { d.desktop = desktop }

func (d *DevContext) handleGoIDEEvent(event codestudio.EventEnvelope) {
	switch event.Type {
	case "document.saved":
		if doc, ok := event.Payload.(codestudio.Document); ok {
			go d.manager.Invalidate(string(event.SessionID), doc.RelativePath)
		}
	case "session.closed":
		d.manager.Drop(string(event.SessionID))
	}
}

// handleRemoteEvent refreshes the context of a project on a server after a save.
func (d *DevContext) handleRemoteEvent(event codestudio.EventEnvelope) {
	if event.Type == "document.saved" {
		go func() { _, _ = d.CheckStale(string(event.SessionID)) }() // best effort: the next focus checks again
	}
}

// remoteSnapshot reads the context of a project on a server, scanned there with the plugins of this desktop.
func (d *DevContext) remoteSnapshot(sessionID string, rescan bool) (devcontext.Snapshot, error) {
	contributions := []plugins.Contribution{}
	if globalPluginManager != nil {
		contributions = append(contributions, globalPluginManager.GetContributions()...)
	}
	snapshot, err := client.Call[devcontext.Snapshot](d.remote, "DevContextSnapshot", sessionID, contributions, rescan)
	if err != nil {
		return devcontext.Snapshot{}, err
	}
	return devcontext.WithPluginAdapters(snapshot, contributions), nil
}

// GetContext returns the context of a gO session, scanning it on first use.
func (d *DevContext) GetContext(sessionID string) (devcontext.Snapshot, error) {
	if onServer(sessionID) {
		return d.remoteSnapshot(sessionID, false)
	}
	if globalPluginManager != nil {
		d.manager.SetAdapters(globalPluginManager.GetContributions())
	}
	snapshot, err := d.manager.Get(sessionID)
	if err == nil && globalPluginManager != nil {
		snapshot = devcontext.WithPluginAdapters(snapshot, globalPluginManager.GetContributions())
	}
	return snapshot, err
}

// RescanContext forces a full rescan of the session folder.
func (d *DevContext) RescanContext(sessionID string) (devcontext.Snapshot, error) {
	if onServer(sessionID) {
		return d.remoteSnapshot(sessionID, true)
	}
	if globalPluginManager != nil {
		d.manager.SetAdapters(globalPluginManager.GetContributions())
	}
	snapshot, err := d.manager.Rescan(sessionID)
	if err == nil && globalPluginManager != nil {
		snapshot = devcontext.WithPluginAdapters(snapshot, globalPluginManager.GetContributions())
	}
	return snapshot, err
}

// CheckStale rescans files changed outside gO; true when something changed.
func (d *DevContext) CheckStale(sessionID string) (bool, error) {
	if onServer(sessionID) {
		changed, err := client.Call[bool](d.remote, "DevContextStale", sessionID)
		if changed && d.desktop != nil {
			d.desktop.Event.Emit("devcontext:changed", map[string]any{"sessionId": sessionID})
		}
		return changed, err
	}
	if globalPluginManager != nil {
		d.manager.SetAdapters(globalPluginManager.GetContributions())
	}
	return d.manager.CheckStale(sessionID)
}

// ScanRecentProject returns the HTTP routes of a recent project without opening
// it. Only folders the user already opened in Code Studio are accepted.
func (d *DevContext) ScanRecentProject(root string) (devcontext.Snapshot, error) {
	if d.recent == nil {
		return devcontext.Snapshot{}, errors.New("recent projects are not available")
	}
	projects, err := d.recent()
	if err != nil {
		return devcontext.Snapshot{}, err
	}
	for _, project := range projects {
		if project.RootPath == root && project.Available {
			return d.manager.ScanRoutes(project.RealPath)
		}
	}
	return devcontext.Snapshot{}, errors.New("the folder is not an available recent project")
}

// ReadContextFile returns an OpenAPI, proto or WSDL document of the session.
func (d *DevContext) ReadContextFile(sessionID, relPath string) (string, error) {
	if onServer(sessionID) {
		return client.Call[string](d.remote, "DevContextFile", sessionID, relPath)
	}
	return d.manager.ReadFile(sessionID, relPath)
}
