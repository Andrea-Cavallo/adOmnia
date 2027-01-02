package codestudio

import (
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/terminal"
)

// ListTerminalProfiles lists the shells of the machine this service runs on. The session only routes
// the call: for a Remote SSH project the desktop forwards it to the server.
func (s *Service) ListTerminalProfiles(sessionID string) ([]TerminalProfile, error) {
	if _, err := s.session(sessionID); err != nil {
		return nil, err
	}
	return terminal.ListTerminalProfiles(), nil
}

// OpenTerminal apre una shell interattiva nella working directory del progetto.
// Richiede l'autorizzazione esplicita agli strumenti: aprire un progetto non
// basta a poter avviare processi.
func (s *Service) OpenTerminal(request TerminalRequest) (TerminalSession, error) {
	session, err := s.session(string(request.SessionID))
	if err != nil {
		return TerminalSession{}, err
	}
	if session.Project.Authorization != AuthorizationPermitted {
		return TerminalSession{}, fmt.Errorf("explicitly authorize the tools for this project")
	}
	workingDirectory, err := s.documents.resolveDirectory(session.Project, request.WorkingDirectory)
	if err != nil {
		return TerminalSession{}, err
	}
	environment, err := s.terminalEnvironment(session.ID, request.Environment)
	if err != nil {
		return TerminalSession{}, err
	}
	// La shell arriva solo da un profilo rilevato: la UI non può chiedere un eseguibile arbitrario.
	profile, err := terminal.ResolveTerminalProfile(request.Profile)
	if err != nil {
		return TerminalSession{}, err
	}
	request.Shell, request.ShellArguments = profile.Shell, profile.Arguments
	if strings.TrimSpace(request.Name) == "" {
		request.Name = profile.Name
	}
	request.SessionID = session.ID
	request.WorkingDirectory = workingDirectory
	return s.terminal.Open(request, environment)
}

// terminalEnvironment dà alla shell lo stesso Go di Build e gopls (primo nel PATH)
// e dichiara un terminale a colori, così `go`, i test e i tool interattivi si
// comportano come in un terminale esterno.
func (s *Service) terminalEnvironment(sessionID SessionID, overrides map[string]string) ([]string, error) {
	environment, err := s.languageServerEnvironment(sessionID)
	if err != nil {
		return nil, err
	}
	if len(overrides) > 0 {
		merged, err := s.toolchain.Environment(sessionID, overrides)
		if err != nil {
			return nil, err
		}
		environment = mergeEnvironment(environment, merged)
	}
	environment = withDefaultEnvironment(environment, map[string]string{"TERM": "xterm-256color", "COLORTERM": "truecolor"})
	if runtime.GOOS == "linux" && !definesLocale(environment) {
		// sshd passes no locale from a Windows client: without one shells and TUIs fall back to ASCII.
		environment = append(environment, "LANG=C.UTF-8")
	}
	return environment, nil
}

func definesLocale(environment []string) bool {
	return slices.ContainsFunc(environment, func(entry string) bool {
		name, value, _ := strings.Cut(entry, "=")
		return value != "" && (name == "LANG" || name == "LC_ALL" || name == "LC_CTYPE")
	})
}

// mergeEnvironment applica le voci di overrides sopra base, per nome variabile.
func mergeEnvironment(base, overrides []string) []string {
	index := make(map[string]int, len(base))
	result := append([]string(nil), base...)
	for position, entry := range result {
		name, _, _ := strings.Cut(entry, "=")
		index[strings.ToUpper(name)] = position
	}
	for _, entry := range overrides {
		name, _, _ := strings.Cut(entry, "=")
		if position, ok := index[strings.ToUpper(name)]; ok {
			result[position] = entry
			continue
		}
		result = append(result, entry)
	}
	return result
}

// withDefaultEnvironment aggiunge le variabili indicate solo se l'ambiente non le definisce già.

// WriteTerminal inoltra l'input dell'utente alla shell indicata.
func (s *Service) WriteTerminal(terminalID, data string) error {
	return s.terminal.Write(TerminalID(terminalID), data)
}

// ResizeTerminal adegua il PTY alle dimensioni correnti del pannello.
func (s *Service) ResizeTerminal(terminalID string, columns, rows int) error {
	return s.terminal.Resize(TerminalID(terminalID), columns, rows)
}

// RenameTerminal cambia il nome mostrato nel tab del terminale.
func (s *Service) RenameTerminal(terminalID, name string) (TerminalSession, error) {
	return s.terminal.Rename(TerminalID(terminalID), name)
}

// CloseTerminal termina shell e albero di processi del terminale indicato.
func (s *Service) CloseTerminal(terminalID string) error {
	return s.terminal.Close(TerminalID(terminalID))
}

// ListTerminals elenca i terminali della sola sessione indicata.
func (s *Service) ListTerminals(sessionID string) ([]TerminalSession, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return nil, err
	}
	return s.terminal.List(session.ID), nil
}

// HasActiveTerminals indica se la sessione ha ancora shell vive.
func (s *Service) HasActiveTerminals(sessionID string) bool {
	return s.terminal.HasActiveSession(SessionID(sessionID))
}

// HubTerminalSession owns the agent terminals of the Hub: they belong to no Code Studio project and
// survive closing one.
const HubTerminalSession SessionID = "hub"

// AuthorizedProjectRoot is the folder of an open project whose tools the user has authorized.
func (s *Service) AuthorizedProjectRoot(sessionID string) (string, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return "", err
	}
	if session.Project.Authorization != AuthorizationPermitted {
		return "", fmt.Errorf("authorize the tools of %s in Code Studio before starting an agent in it", session.Project.Name)
	}
	return session.Project.RealPath, nil
}

// OpenHubTerminal starts a Hub agent. The caller resolves executable and folder (internal/hubagent
// allowlist, AuthorizedProjectRoot): neither ever comes from the UI.
func (s *Service) OpenHubTerminal(request TerminalRequest, environment []string) (TerminalSession, error) {
	request.SessionID = HubTerminalSession
	return s.terminal.Open(request, environment)
}

// ListHubTerminals lists the Hub's agent terminals, exited ones included until they are closed.
func (s *Service) ListHubTerminals() []TerminalSession {
	return s.terminal.List(HubTerminalSession)
}

// agentTerminalOwner keeps the terminals of an Agent Workspace session apart from projects and from the Hub.
func agentTerminalOwner(sessionID string) SessionID { return SessionID("agentspace:" + sessionID) }

// OpenAgentTerminal starts an agent of an Agent Workspace session. As for OpenHubTerminal, the caller has
// resolved the executable and checked the folder.
func (s *Service) OpenAgentTerminal(sessionID string, request TerminalRequest, environment []string) (TerminalSession, error) {
	request.SessionID = agentTerminalOwner(sessionID)
	return s.terminal.Open(request, environment)
}

// ListAgentTerminals lists the agents of an Agent Workspace session, exited ones included.
func (s *Service) ListAgentTerminals(sessionID string) []TerminalSession {
	return s.terminal.List(agentTerminalOwner(sessionID))
}

// AttachTerminal shows a shell that runs on a server. owner keeps it apart from projects, Hub and agents.
func (s *Service) AttachTerminal(owner, name string, remote terminal.Remote) (TerminalSession, error) {
	return s.terminal.Attach(SessionID(owner), name, remote)
}
