package codestudio

import (
	"fmt"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

// Language server gestiti da adOmnia (web, Java, …): localizzazione, installazione e ciclo di vita
// sono uguali per ogni linguaggio che implementa lsp.ServerProvider; qui non c'è codice per linguaggio.

type (
	// LanguageServerInfo descrive la disponibilità del server di un linguaggio.
	LanguageServerInfo = lsp.ServerInfo
	// ServerInstallPreview è ciò che la UI mostra prima di chiedere conferma: il comando esatto.
	ServerInstallPreview = lsp.InstallPlan
)

func (s *Service) serverProvider(languageID string) (lsp.ServerProvider, error) {
	adapter, ok := s.workspace.languages.Get(languageID)
	if !ok {
		return nil, fmt.Errorf("unknown language %q", languageID)
	}
	provider, ok := adapter.(language.ServerProvider)
	if !ok {
		return nil, fmt.Errorf("%s has no managed language server", adapter.Name())
	}
	return provider, nil
}

func (s *Service) locateServer(session Session, provider lsp.ServerProvider) LanguageServerInfo {
	info := provider.LocateServer(session.Project.RealPath, s.toolsRoot)
	// A server that cannot model this project is not "missing" and must not be started: the
	// adapter explains why and the UI shows that reason (never an Install… button).
	if blocker, ok := provider.(language.ServerBlocker); ok {
		if reason := blocker.ServerBlocked(session.Project.RealPath); reason != "" {
			info.Available = false
			info.Installable = false
			info.Error = reason
			return info
		}
	}
	if perUnit, ok := provider.(language.UnitServers); ok && perUnit.ServersPerUnit() && !info.Available {
		for _, unit := range session.Project.Units {
			if unit.Language == info.Language {
				if candidate := provider.LocateServer(unit.Root, s.toolsRoot); candidate.Available {
					info = candidate
					break
				}
			}
		}
	}
	if !info.Available {
		_, err := provider.InstallPlan(s.toolsRoot)
		info.Installable = err == nil
	}
	return info
}

func (s *Service) providedServers(session Session, languageIDs []string) []LanguageServerInfo {
	servers := make([]LanguageServerInfo, 0, len(languageIDs))
	for _, id := range languageIDs {
		if provider, err := s.serverProvider(id); err == nil {
			servers = append(servers, s.locateServer(session, provider))
		}
	}
	return servers
}

// ProvidedLanguageServers restituisce la disponibilità dei server gestiti di tutti i linguaggi registrati.
func (s *Service) ProvidedLanguageServers(sessionID string) ([]LanguageServerInfo, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, adapter := range s.workspace.languages.All() {
		if _, ok := adapter.(language.ServerProvider); ok {
			ids = append(ids, adapter.ID())
		}
	}
	return s.providedServers(session, ids), nil
}

// StartProvidedLanguageServer avvia il server di un linguaggio per un progetto autorizzato. Se manca
// l'errore lo dice: l'editor continua con le funzioni di Monaco.
func (s *Service) StartProvidedLanguageServer(sessionID, languageID string) (LanguageServerStatus, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return LanguageServerStatus{}, err
	}
	if session.Project.Authorization != AuthorizationPermitted {
		return LanguageServerStatus{}, fmt.Errorf("trust the project before starting a language server")
	}
	provider, err := s.serverProvider(languageID)
	if err != nil {
		return LanguageServerStatus{}, err
	}
	// Defence in depth: a debug launch or a stale UI can still ask for it.
	if blocker, ok := provider.(language.ServerBlocker); ok {
		if reason := blocker.ServerBlocked(session.Project.RealPath); reason != "" {
			return LanguageServerStatus{Language: languageID, State: LanguageServerStopped, Error: reason}, nil
		}
	}
	spec := lsp.ServerSpec{Language: languageID}
	if factory := s.perUnitSpec(languageID, session.Project.RealPath); factory != nil {
		spec.PerUnitSpec = factory
		spec = s.lowResources.apply(session, provider, spec)
	} else {
		spec, err = provider.ServerSpec(session.Project.RealPath, s.toolsRoot)
		if err != nil {
			return LanguageServerStatus{}, err
		}
	}
	s.trackLanguageDocuments(session, languageID)
	return s.lsp.Start(session, spec)
}

// perUnitSpec restituisce la factory con cui l'host avvia un server per ogni unità del linguaggio,
// o nil se il linguaggio ne vuole uno solo per progetto. È l'unico punto in cui il core decide: la
// risposta viene dall'adapter (language.UnitServers), mai da un elenco di linguaggi qui dentro.
func (s *Service) perUnitSpec(languageID, projectRoot string) func(string) (lsp.ServerSpec, error) {
	adapter, ok := s.workspace.languages.Get(languageID)
	if !ok {
		return nil
	}
	perUnit, ok := adapter.(language.UnitServers)
	if !ok || !perUnit.ServersPerUnit() {
		return nil
	}
	return func(root string) (lsp.ServerSpec, error) {
		return perUnit.UnitServerSpec(projectRoot, root, s.toolsRoot)
	}
}

// StopProvidedLanguageServer ferma il server gestito del linguaggio.
func (s *Service) StopProvidedLanguageServer(sessionID, languageID string) error {
	if _, err := s.session(sessionID); err != nil {
		return err
	}
	s.lsp.Stop(SessionID(sessionID), languageID)
	s.lowResources.stopped(lowResourceKey{SessionID(sessionID), languageID})
	return nil
}

// ProvidedLanguageServerStatus restituisce lo stato del server gestito del linguaggio.
func (s *Service) ProvidedLanguageServerStatus(sessionID, languageID string) (LanguageServerStatus, error) {
	if _, err := s.session(sessionID); err != nil {
		return LanguageServerStatus{}, err
	}
	return s.lsp.Status(SessionID(sessionID), languageID), nil
}

// PreviewServerInstall dice cosa farebbe l'installazione (comando incluso), senza eseguire nulla.
func (s *Service) PreviewServerInstall(sessionID, languageID string) (ServerInstallPreview, error) {
	if _, err := s.session(sessionID); err != nil {
		return ServerInstallPreview{}, err
	}
	provider, err := s.serverProvider(languageID)
	if err != nil {
		return ServerInstallPreview{}, err
	}
	return provider.InstallPlan(s.toolsRoot)
}

// InstallProvidedLanguageServer installa il server nella cartella strumenti di adOmnia (mai nel
// progetto), solo dopo conferma esplicita. Il comando gira nella console Run, visibile.
func (s *Service) InstallProvidedLanguageServer(sessionID, languageID string, confirmed bool) (Execution, error) {
	if !confirmed {
		return Execution{}, fmt.Errorf("explicit confirmation required before downloading the tools")
	}
	session, err := s.session(sessionID)
	if err != nil {
		return Execution{}, err
	}
	if session.Project.Authorization != AuthorizationPermitted {
		return Execution{}, fmt.Errorf("trust the project before installing tools")
	}
	plan, err := s.PreviewServerInstall(sessionID, languageID)
	if err != nil {
		return Execution{}, err
	}
	return s.runInstallPlan(session, plan)
}

// installRunKind è il tipo delle esecuzioni che installano un tool.
const installRunKind = "install"

// runExited è lo stato di un'esecuzione riuscita.
const runExited = "exited"

// runInstallPlan esegue un'installazione già confermata, nella console Run e senza shell dell'utente.
func (s *Service) runInstallPlan(session Session, plan ServerInstallPreview) (Execution, error) {
	return s.runPlan(session, plan, CommandSpec{Environment: environmentWith(plan.Environment)})
}

// runPlan runs a confirmed plan in the Run console. spec gives the environment, and what follows the output and
// the end of the command; its OnExit runs before another command can use the folder of the plan.
func (s *Service) runPlan(session Session, plan ServerInstallPreview, spec CommandSpec) (Execution, error) {
	release, err := s.reserveToolFolder(plan.Folder)
	if err != nil {
		return Execution{}, err
	}
	if plan.Prepare != nil {
		if err := plan.Prepare(); err != nil {
			release()
			return Execution{}, fmt.Errorf("could not prepare the command: %w", err)
		}
	}
	exited, follow := make(chan struct{}), spec.OnExit
	spec.SessionID, spec.Kind, spec.DisplayCommand = session.ID, installRunKind, plan.Command
	spec.Executable, spec.Arguments, spec.WorkingDirectory = plan.Executable, plan.Arguments, plan.Directory
	spec.OnExit = func(finished Execution) {
		if follow != nil {
			follow(finished)
		}
		release()
		close(exited)
	}
	execution, err := s.processes.Start(spec)
	if err != nil {
		release()
		return Execution{}, err
	}
	if plan.Timeout > 0 {
		go s.stopAfter(execution, plan.Timeout, exited)
	}
	return execution, nil
}

// reserveToolFolder refuses a second command that writes a folder until release is called.
func (s *Service) reserveToolFolder(folder string) (release func(), err error) {
	if folder == "" {
		return func() {}, nil
	}
	if _, busy := s.installing.LoadOrStore(folder, struct{}{}); busy {
		return nil, fmt.Errorf("another install or change of these files is running: wait until it ends")
	}
	return func() { s.installing.Delete(folder) }, nil
}

// stopAfter stops a run that is still active after limit, and says so in its console.
func (s *Service) stopAfter(execution Execution, limit time.Duration, exited <-chan struct{}) {
	select {
	case <-exited:
	case <-time.After(limit):
		s.processes.Notice(execution, fmt.Sprintf("stopped: the command did not finish in %s", limit))
		_ = s.processes.Stop(execution.ID) // best effort: the user still has the Stop button
	}
}
