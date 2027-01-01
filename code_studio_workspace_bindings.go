package main

import (
	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
)

// WorkspaceModuleGraph restituisce le dipendenze tra i moduli del progetto, lette dai go.mod.
func (g *GoIDE) WorkspaceModuleGraph(sessionID string) ([]codestudio.WorkspaceModule, error) {
	return g.service.WorkspaceModuleGraph(sessionID)
}

// OpenProject registra una cartella locale senza avviarne codice o strumenti.
func (g *GoIDE) OpenProject(path string) (codestudio.Session, error) {
	return g.service.OpenProject(path)
}

// CreateProject crea un modulo Go (opzionalmente da template) soltanto dopo la conferma esplicita inclusa nella richiesta.
func (g *GoIDE) CreateProject(request codestudio.CreateProjectRequest) (codestudio.CreateProjectResult, error) {
	return g.service.CreateProject(request)
}

// OpenDemoProject apre il progetto demo (API ordini in Go), creandolo in ~/adOmnia-demo al primo uso.
func (g *GoIDE) OpenDemoProject() (codestudio.CreateProjectResult, error) {
	return g.service.OpenDemoProject()
}

// ListProjectTemplates restituisce i template di progetto integrati e quelli dell'utente.
func (g *GoIDE) ListProjectTemplates() (codestudio.ProjectTemplateList, error) {
	return g.service.ListProjectTemplates()
}

// ListSessions restituisce le sessioni Code Studio correnti e ripristinate.
func (g *GoIDE) ListSessions() ([]codestudio.Session, error) {
	return g.service.ListSessions()
}

// ListRecentProjects restituisce i progetti locali aperti di recente.
func (g *GoIDE) ListRecentProjects() ([]codestudio.RecentProject, error) {
	return g.service.ListRecentProjects()
}

// RemoveRecentProject rimuove una voce recente senza modificare il filesystem.
func (g *GoIDE) RemoveRecentProject(path string) error {
	return g.service.RemoveRecentProject(path)
}

// SetToolAuthorization registra il consenso esplicito all'uso degli strumenti.
func (g *GoIDE) SetToolAuthorization(id string, allowed bool) (codestudio.Session, error) {
	return g.service.SetToolAuthorization(id, allowed)
}

// CloseSession chiude una sessione senza modificare la cartella del progetto.
func (g *GoIDE) CloseSession(id string) error {
	return g.service.CloseSession(id)
}

// GetSessionView restituisce layout e tab ripristinabili della sessione.
func (g *GoIDE) GetSessionView(sessionID string) (codestudio.SessionView, error) {
	return g.service.GetSessionView(sessionID)
}

// SaveSessionView registra layout e tab della sessione, senza contenuti dei file.
func (g *GoIDE) SaveSessionView(sessionID string, view codestudio.SessionView) error {
	return g.service.SaveSessionView(sessionID, view)
}

// RememberBuffer conserva un buffer non salvato nello store di recupero locale.
func (g *GoIDE) RememberBuffer(sessionID, relativePath, content, diskToken string) error {
	return g.service.RememberBuffer(sessionID, relativePath, content, diskToken)
}

// ForgetBuffer scarta un buffer dallo store di recupero.
func (g *GoIDE) ForgetBuffer(sessionID, relativePath string) error {
	return g.service.ForgetBuffer(sessionID, relativePath)
}

// ListRecoveredBuffers elenca i buffer non salvati ritrovati dopo un riavvio.
func (g *GoIDE) ListRecoveredBuffers(sessionID string) ([]codestudio.RecoveredBuffer, error) {
	return g.service.ListRecoveredBuffers(sessionID)
}

// PruneMissingSessions rimuove le sessioni la cui cartella non esiste più.
func (g *GoIDE) PruneMissingSessions() ([]codestudio.Session, error) {
	return g.service.PruneMissingSessions()
}

// FindSessionsForPath elenca le altre sessioni che contengono lo stesso file.
func (g *GoIDE) FindSessionsForPath(sessionID, relativePath string) ([]codestudio.Session, error) {
	return g.service.FindSessionsForPath(sessionID, relativePath)
}

// ListStudioWorkspaces elenca i workspace Code Studio, separati dai workspace API di adOmnia.
func (g *GoIDE) ListStudioWorkspaces() (codestudio.StudioWorkspaces, error) {
	return g.service.ListStudioWorkspaces()
}

// CreateStudioWorkspace crea un workspace Code Studio vuoto e lo rende attivo.
func (g *GoIDE) CreateStudioWorkspace(name string) (codestudio.StudioWorkspaces, error) {
	return g.service.CreateStudioWorkspace(name)
}

// RenameStudioWorkspace rinomina un workspace Code Studio.
func (g *GoIDE) RenameStudioWorkspace(id, name string) (codestudio.StudioWorkspaces, error) {
	return g.service.RenameStudioWorkspace(id, name)
}

// DeleteStudioWorkspace elimina un workspace Code Studio senza progetti aperti.
func (g *GoIDE) DeleteStudioWorkspace(id string) (codestudio.StudioWorkspaces, error) {
	return g.service.DeleteStudioWorkspace(id)
}

// SetActiveStudioWorkspace cambia il workspace Code Studio mostrato.
func (g *GoIDE) SetActiveStudioWorkspace(id string) (codestudio.StudioWorkspaces, error) {
	return g.service.SetActiveStudioWorkspace(id)
}
