package agentspace

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/aipolicy"
	"github.com/Andrea-Cavallo/adOmnia/internal/hubagent"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/terminal"
	"github.com/shirou/gopsutil/v4/process"
)

// demoted is the agent with no right to change anything, keeping only the given conversation.
func (a Agent) demoted(conversation string) Agent {
	a.Profile = hubagent.AbilitiesOf(a.CLI).Profiles[0]
	a.Deny = slices.Clone(deniedByDefault)
	a.Conversation = conversation
	return a
}

func (a Agent) launch(folder string) hubagent.Launch {
	return hubagent.Launch{Agent: a.CLI, Folder: folder, Profile: a.Profile, Model: a.Model, LocalURL: a.LocalURL, Deny: a.Deny}
}

// SaveAgent adds an agent (empty ID) or changes a stopped one. A new folder brings it back to read-only,
// and a conversation belongs to one CLI in one folder.
func (m *Manager) SaveAgent(sessionID string, agent Agent) (Session, error) {
	defer m.changed(sessionID)
	name, err := cleanName(agent.Name)
	if err != nil {
		return Session{}, err
	}
	agent.Name = name
	if err := agent.launch("").Validate(); err != nil {
		return Session{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if agent.Folder != "" {
		if agent.Folder, err = approvedFolder(agent.Folder); err != nil {
			return Session{}, err
		}
	}
	return m.updateSession(sessionID, func(session *Session) error {
		if agent.ID == "" {
			agent.ID, agent.Conversation = newID(), ""
			session.Agents = append(session.Agents, agent)
			return nil
		}
		index := indexOf(session.Agents, agent.ID)
		if index < 0 {
			return errNotFound
		}
		if m.isRunning(sessionID, agent.ID) {
			return fmt.Errorf("%s is running: stop it to change it", agent.Name)
		}
		before := session.Agents[index]
		agent.Conversation = before.Conversation
		if agent.CLI != before.CLI {
			agent.Conversation = ""
		}
		if agent.Folder != before.Folder {
			agent = agent.demoted("")
		}
		session.Agents[index] = agent
		return nil
	})
}

func (m *Manager) RemoveAgent(sessionID, agentID string) (Session, error) {
	defer m.changed(sessionID)
	if err := m.StopAgent(sessionID, agentID); err != nil {
		return Session{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.updateSession(sessionID, func(session *Session) error {
		session.Agents = slices.DeleteFunc(session.Agents, func(agent Agent) bool { return agent.ID == agentID })
		return nil
	})
}

// ForgetConversation makes the next start a new conversation.
func (m *Manager) ForgetConversation(sessionID, agentID string) (Session, error) {
	defer m.changed(sessionID)
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.updateSession(sessionID, func(session *Session) error {
		if index := indexOf(session.Agents, agentID); index >= 0 {
			session.Agents[index].Conversation = ""
		}
		return nil
	})
}

// StartAgent runs an agent of an open session, closing the terminal of its previous run. fullMinutes is
// the duration of full access and is required for that profile only.
func (m *Manager) StartAgent(sessionID, agentID string, columns, rows, fullMinutes int) (Running, error) {
	defer m.changed(sessionID)
	if err := m.StopAgent(sessionID, agentID); err != nil {
		return Running{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.opened[sessionID] {
		return Running{}, errors.New("open the session before starting its agents")
	}
	if m.live[sessionID][agentID] != nil {
		return Running{}, errors.New("the agent is already starting")
	}
	session, err := load[Session](sessionPrefix + sessionID)
	if err != nil {
		return Running{}, err
	}
	index := indexOf(session.Agents, agentID)
	if index < 0 {
		return Running{}, errNotFound
	}
	agent := session.Agents[index]
	full := agent.Profile == hubagent.ProfileFull
	if full && (fullMinutes < minFullMinutes || fullMinutes > maxFullMinutes) {
		return Running{}, fmt.Errorf("full access lasts from %d to %d minutes", minFullMinutes, maxFullMinutes)
	}
	launch, err := m.launchOf(session, agent)
	if err != nil {
		return Running{}, err
	}
	plan, err := m.plan(launch)
	if err != nil {
		return Running{}, err
	}
	opened, err := m.terminals.OpenAgentTerminal(sessionID, terminal.TerminalRequest{
		Name: agent.Name, Shell: plan.Executable, ShellArguments: plan.Arguments,
		WorkingDirectory: plan.Workspace, Columns: columns, Rows: rows,
	}, plan.Environ())
	if err != nil {
		return Running{}, fmt.Errorf("%s did not start: %w", agent.Name, err)
	}
	current := &live{AgentID: agentID, Terminal: opened, Profile: agent.Profile, Folder: launch.Folder, Command: plan.Command}
	if full {
		duration := time.Duration(fullMinutes) * time.Minute
		until := time.Now().Add(duration).UTC()
		current.Until = &until
		current.timer = time.AfterFunc(duration, func() { m.endFullAccess(sessionID, agentID, opened.ID) })
	}
	if m.live[sessionID] == nil {
		m.live[sessionID] = map[string]*live{}
	}
	m.live[sessionID][agentID] = current
	if launch.Conversation != agent.Conversation {
		_, err = m.updateSession(sessionID, func(session *Session) error {
			session.Agents[index].Conversation = launch.Conversation
			return nil
		})
	}
	return current.Running, err
}

// launchOf checks folder and AI policy, and picks the conversation to create or resume.
func (m *Manager) launchOf(session Session, agent Agent) (hubagent.Launch, error) {
	folder := agent.Folder
	if folder == "" {
		project, err := load[Project](projectPrefix + session.ProjectID)
		if err != nil {
			return hubagent.Launch{}, err
		}
		folder = project.Folder
	}
	folder, err := approvedFolder(folder)
	if err != nil {
		return hubagent.Launch{}, err
	}
	if policy := aipolicy.Load(folder); !aipolicy.Allows(policy, agent.LocalURL != "") {
		return hubagent.Launch{}, fmt.Errorf("the AI policy of this folder is %q: it does not allow this agent", policy)
	}
	launch := agent.launch(folder)
	launch.Identity = session.ID + "." + agent.ID
	if hubagent.AbilitiesOf(agent.CLI).Resumes {
		launch.Conversation, launch.Resume = agent.Conversation, agent.Conversation != ""
		if !launch.Resume {
			launch.Conversation = newID()
		}
	}
	return launch, nil
}

// StopAgent ends one agent with its whole process tree; the others keep running.
func (m *Manager) StopAgent(sessionID, agentID string) error {
	defer m.changed(sessionID)
	m.mu.Lock()
	current := m.live[sessionID][agentID]
	delete(m.live[sessionID], agentID)
	m.mu.Unlock()
	if current == nil {
		return nil
	}
	if current.timer != nil {
		current.timer.Stop()
	}
	return m.terminals.CloseTerminal(string(current.Terminal.ID))
}

// RevokeAgent stops the agent and takes back every right. The right goes first, so a stop that fails
// cannot leave an agent that would restart with it.
func (m *Manager) RevokeAgent(sessionID, agentID string) (Session, error) {
	defer m.changed(sessionID)
	m.mu.Lock()
	session, err := m.updateSession(sessionID, func(session *Session) error {
		if index := indexOf(session.Agents, agentID); index >= 0 {
			session.Agents[index] = session.Agents[index].demoted(session.Agents[index].Conversation)
		}
		return nil
	})
	m.mu.Unlock()
	return session, errors.Join(err, m.StopAgent(sessionID, agentID))
}

func (m *Manager) endFullAccess(sessionID, agentID string, id terminal.TerminalID) {
	m.mu.Lock()
	current := m.live[sessionID][agentID]
	m.mu.Unlock()
	if current == nil || current.Terminal.ID != id {
		return // stopped, or started again with its own duration
	}
	_, _ = m.RevokeAgent(sessionID, agentID) // the terminal is closed even when the record cannot be saved
}

// Running lists the agents of a session that have a terminal.
func (m *Manager) Running(sessionID string) []Running {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running(sessionID)
}

func (m *Manager) running(sessionID string) []Running {
	list := make([]Running, 0, len(m.live[sessionID]))
	for _, opened := range m.terminals.ListAgentTerminals(sessionID) {
		for _, current := range m.live[sessionID] {
			if current.Terminal.ID == opened.ID {
				item := current.Running
				item.Terminal = opened
				list = append(list, item)
			}
		}
	}
	slices.SortFunc(list, func(a, b Running) int { return a.Terminal.StartedAt.Compare(b.Terminal.StartedAt) })
	return list
}

func (m *Manager) isRunning(sessionID, agentID string) bool {
	return slices.ContainsFunc(m.running(sessionID), func(item Running) bool {
		return item.AgentID == agentID && item.Terminal.Status == "running"
	})
}

func indexOf(agents []Agent, id string) int {
	return slices.IndexFunc(agents, func(agent Agent) bool { return agent.ID == id })
}

// Processes names what an agent has running under its terminal, for the user to see before a stop.
func (m *Manager) Processes(sessionID, agentID string) []string {
	names := []string{}
	for _, item := range m.Running(sessionID) {
		if item.AgentID != agentID || item.Terminal.Status != "running" {
			continue
		}
		root, err := process.NewProcess(int32(item.Terminal.PID)) // #nosec G115 -- a process id of this system
		if err != nil {
			continue
		}
		pending := []*process.Process{root}
		for len(pending) > 0 {
			current := pending[0]
			children, _ := current.Children() // an exited process has none
			pending = append(pending[1:], children...)
			if name, err := current.Name(); err == nil {
				names = append(names, name)
			}
		}
	}
	return names
}
