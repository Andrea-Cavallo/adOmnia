package agentspace

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/hubagent"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/terminal"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

// Full access always ends: the user picks how long, within these bounds.
const (
	minFullMinutes = 5
	maxFullMinutes = 8 * 60
)

// deniedByDefault are the operations on real systems, each authorized apart from the file profile.
var deniedByDefault = []string{"api", "kafka"}

// Terminals is the PTY owner (the Code Studio service).
type Terminals interface {
	OpenAgentTerminal(sessionID string, request terminal.TerminalRequest, environment []string) (terminal.TerminalSession, error)
	ListAgentTerminals(sessionID string) []terminal.TerminalSession
	CloseTerminal(terminalID string) error
}

// Planner builds the command of an agent: hubagent.NewLaunchPlan with the app's own paths.
type Planner func(launch hubagent.Launch) (hubagent.Plan, error)

// Running is an agent whose terminal exists, also after its process ended.
type Running struct {
	AgentID  string                   `json:"agentId"`
	Terminal terminal.TerminalSession `json:"terminal"`
	Profile  hubagent.Profile         `json:"profile"`
	Folder   string                   `json:"folder"`
	Command  string                   `json:"command"`
	// Until is when full access ends and the agent is stopped.
	Until *time.Time `json:"until,omitempty"`
}

// Opened is a session with everything needed to show it. Nothing runs because of it.
type Opened struct {
	Project ProjectView `json:"project"`
	Session Session     `json:"session"`
	Content Content     `json:"content"`
	Running []Running   `json:"running"`
}

type live struct {
	Running
	timer *time.Timer
}

// Manager owns the records and the agents of the open sessions.
type Manager struct {
	terminals Terminals
	plan      Planner
	changed   func(sessionID string)

	mu         sync.Mutex
	opened     map[string]bool
	live       map[string]map[string]*live // session id, agent id
	activities map[string][]Activity
}

// NewManager wires the manager; changed is called after every change of a session's agents, so that
// each window showing them can align.
func NewManager(terminals Terminals, plan Planner, changed func(sessionID string)) *Manager {
	return &Manager{terminals: terminals, plan: plan, changed: changed, opened: map[string]bool{}, live: map[string]map[string]*live{}, activities: map[string][]Activity{}}
}

// Overview lists the projects with their sessions, last changed first.
func (m *Manager) Overview() ([]ProjectView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	projects, err := loadAll[Project](projectPrefix)
	if err != nil {
		return nil, err
	}
	sessions, err := loadAll[Session](sessionPrefix)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(sessions, func(a, b Session) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	slices.SortFunc(projects, func(a, b Project) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	views := make([]ProjectView, 0, len(projects))
	for _, project := range projects {
		view := viewOf(project)
		for _, session := range sessions {
			if session.ProjectID == project.ID {
				view.Sessions = append(view.Sessions, session)
			}
		}
		views = append(views, view)
	}
	return views, nil
}

func viewOf(project Project) ProjectView {
	_, err := canonicalFolder(project.Folder)
	return ProjectView{Project: project, FolderMissing: err != nil, Sessions: []Session{}}
}

// CreateProject needs a folder approved with ApproveFolder.
func (m *Manager) CreateProject(name, folder string) (Project, error) {
	name, err := cleanName(name)
	if err != nil {
		return Project{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if folder, err = approvedFolder(folder); err != nil {
		return Project{}, err
	}
	project := Project{ID: newID(), Name: name, Folder: folder, UpdatedAt: time.Now().UTC()}
	return project, save(projectPrefix+project.ID, project)
}

func (m *Manager) updateProject(id string, change func(*Project) error) (Project, error) {
	project, err := load[Project](projectPrefix + id)
	if err != nil {
		return Project{}, err
	}
	if err := change(&project); err != nil {
		return Project{}, err
	}
	project.UpdatedAt = time.Now().UTC()
	return project, save(projectPrefix+id, project)
}

func (m *Manager) RenameProject(id, name string) (Project, error) {
	name, err := cleanName(name)
	if err != nil {
		return Project{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.updateProject(id, func(project *Project) error { project.Name = name; return nil })
}

func (m *Manager) SetProjectRefs(id string, refs Refs) (Project, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.updateProject(id, func(project *Project) error { project.Refs = refs; return nil })
}

// SetProjectFolder moves the project and the agents that follow it, which go back to read-only. It refuses
// while one of them runs: the user lets it finish or stops it first.
func (m *Manager) SetProjectFolder(id, folder string) (Project, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	folder, err := approvedFolder(folder)
	if err != nil {
		return Project{}, err
	}
	sessions, err := loadAll[Session](sessionPrefix)
	if err != nil {
		return Project{}, err
	}
	sessions = slices.DeleteFunc(sessions, func(session Session) bool { return session.ProjectID != id })
	for _, session := range sessions {
		for _, agent := range session.Agents {
			if agent.Folder == "" && m.isRunning(session.ID, agent.ID) {
				return Project{}, fmt.Errorf("%s is running in the project folder: let it finish or stop it first", agent.Name)
			}
		}
	}
	// The agents lose their rights before the folder moves, so a failure in between is on the safe side.
	for _, session := range sessions {
		for index, agent := range session.Agents {
			if agent.Folder == "" {
				session.Agents[index] = agent.demoted("")
			}
		}
		if err := save(sessionPrefix+session.ID, session); err != nil {
			return Project{}, err
		}
	}
	return m.updateProject(id, func(project *Project) error { project.Folder = folder; return nil })
}

// RemoveProject forgets a project and its sessions, stopping their agents. Files stay where they are.
func (m *Manager) RemoveProject(id string) error {
	sessions, err := loadAll[Session](sessionPrefix)
	if err != nil {
		return err
	}
	for _, session := range sessions {
		if session.ProjectID == id {
			if err := m.RemoveSession(session.ID); err != nil {
				return err
			}
		}
	}
	return storage.Delete(bucket, projectPrefix+id)
}

func (m *Manager) CreateSession(projectID, name string) (Session, error) {
	name, err := cleanName(name)
	if err != nil {
		return Session{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := load[Project](projectPrefix + projectID); err != nil {
		return Session{}, err
	}
	session := Session{ID: newID(), ProjectID: projectID, Name: name, Agents: []Agent{}, UpdatedAt: time.Now().UTC()}
	return session, save(sessionPrefix+session.ID, session)
}

// OpenSession returns a session without starting anything. The first time in this run of the app, every
// agent goes back to read-only.
func (m *Manager) OpenSession(id string) (Opened, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	session, err := load[Session](sessionPrefix + id)
	if err != nil {
		return Opened{}, err
	}
	project, err := load[Project](projectPrefix + session.ProjectID)
	if err != nil {
		return Opened{}, err
	}
	content, err := loadContent(id)
	if err != nil {
		return Opened{}, err
	}
	if !m.opened[id] {
		for index, agent := range session.Agents {
			session.Agents[index] = agent.demoted(agent.Conversation)
		}
		if err := save(sessionPrefix+id, session); err != nil {
			return Opened{}, err
		}
		m.opened[id] = true
	}
	return Opened{Project: viewOf(project), Session: session, Content: content, Running: m.running(id)}, nil
}

func (m *Manager) updateSession(id string, change func(*Session) error) (Session, error) {
	session, err := load[Session](sessionPrefix + id)
	if err != nil {
		return Session{}, err
	}
	if err := change(&session); err != nil {
		return Session{}, err
	}
	session.UpdatedAt = time.Now().UTC()
	return session, save(sessionPrefix+id, session)
}

func (m *Manager) RenameSession(id, name string) (Session, error) {
	name, err := cleanName(name)
	if err != nil {
		return Session{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.updateSession(id, func(session *Session) error { session.Name = name; return nil })
}

// SaveSession is the autosave: layout, state (empty keeps the stored one) and agent transcripts.
func (m *Manager) SaveSession(id, layout, state string, transcripts map[string]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	content, err := loadContent(id)
	if err != nil {
		return err
	}
	_, err = m.updateSession(id, func(session *Session) error {
		if content, err = content.merge(state, transcripts, session.Agents); err != nil {
			return err
		}
		session.Layout = layout
		return save(contentPrefix+id, content)
	})
	return err
}

// DuplicateSession copies a session; the copies of its agents start new conversations.
func (m *Manager) DuplicateSession(id, name string) (Session, error) {
	name, err := cleanName(name)
	if err != nil {
		return Session{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	session, err := load[Session](sessionPrefix + id)
	if err != nil {
		return Session{}, err
	}
	content, err := loadContent(id)
	if err != nil {
		return Session{}, err
	}
	transcripts := map[string]string{}
	for index, agent := range session.Agents {
		copied := agent.demoted("")
		copied.ID = newID()
		if text := content.Transcripts[agent.ID]; text != "" {
			transcripts[copied.ID] = text
		}
		// The layout names agents by id.
		session.Layout = strings.ReplaceAll(session.Layout, agent.ID, copied.ID)
		session.Agents[index] = copied
	}
	session.ID, session.Name, session.UpdatedAt = newID(), name, time.Now().UTC()
	if err := save(contentPrefix+session.ID, Content{State: content.State, Transcripts: transcripts}); err != nil {
		return Session{}, err
	}
	return session, save(sessionPrefix+session.ID, session)
}

// CloseSession stops every agent of the session.
func (m *Manager) CloseSession(id string) error {
	m.mu.Lock()
	agents := make([]string, 0, len(m.live[id]))
	for agentID := range m.live[id] {
		agents = append(agents, agentID)
	}
	delete(m.opened, id)
	m.mu.Unlock()
	var failures []error
	for _, agentID := range agents {
		failures = append(failures, m.StopAgent(id, agentID))
	}
	return errors.Join(failures...)
}

func (m *Manager) RemoveSession(id string) error {
	if err := m.CloseSession(id); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.activities, id)
	return errors.Join(storage.Delete(bucket, contentPrefix+id), storage.Delete(bucket, sessionPrefix+id))
}
