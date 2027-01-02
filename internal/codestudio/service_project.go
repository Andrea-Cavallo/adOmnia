package codestudio

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/git"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/sdk"
	"github.com/Andrea-Cavallo/adOmnia/internal/startupperf"
)

const maxRecentProjects = 20

var modulePathPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._~/-]*$`)

// OpenProject apre una sessione non autorizzata all'esecuzione e non avvia alcuno strumento.
func (s *Service) OpenProject(path string) (Session, error) {
	started, cpuStarted := time.Now(), startupperf.ProcessCPU()
	defer func() {
		s.noteLoad("openProject", started)
		s.noteLoadElapsed("openProjectCpu", startupperf.ProcessCPU()-cpuStarted)
	}()
	s.IDEContributions()
	if err := s.restore(); err != nil {
		return Session{}, err
	}
	// Le unità rilevate dopo la risposta arrivano con session.updated, mai prima di session.opened.
	opened := make(chan struct{})
	defer close(opened)
	session, err := s.workspace.OpenProject(path, s.studioWorkspaces.activeID(), func(id SessionID) {
		<-opened
		s.unitsDetected(id)
	})
	if err != nil {
		return Session{}, err
	}
	s.rememberProject(session.Project, session.UpdatedAt)
	if session.Project.Authorization != AuthorizationPermitted && (s.isTrusted(session.Project.RealPath) || s.worktreeTrusted(session.Project.RealPath)) {
		if session, err = s.workspace.SetToolAuthorization(session.ID, true); err != nil {
			return Session{}, err
		}
	}
	if err := s.saveState(); err != nil {
		return Session{}, err
	}
	s.watchSession(session)
	s.emit("session.opened", session.ID, string(session.ID), session)
	return session, nil
}

// unitsDetected pubblica le unità di un progetto grande, rilevate dopo che l'apertura ha già risposto.
func (s *Service) unitsDetected(id SessionID) {
	session, err := s.workspace.GetSession(id)
	if err != nil {
		return
	}
	// Best effort: un salvataggio fallito qui viene ripetuto dal prossimo cambio di stato.
	_ = s.saveState()
	s.emit("session.updated", session.ID, string(session.ID), session)
}

// CreateProject crea una cartella, inizializza il modulo e applica il template scelto
// soltanto dopo conferma esplicita. Se un passo fallisce la cartella appena creata viene rimossa.
func (s *Service) CreateProject(request CreateProjectRequest) (CreateProjectResult, error) {
	sources, template, err := s.resolveProjectTemplate(request.Template)
	if err != nil {
		return CreateProjectResult{}, err
	}
	var warning string
	if template.Language != "" {
		// Progetti non Go: nessun comando da confermare, solo i file del template.
		target, err := s.workspace.CreateProjectDirectory(request.ParentPath, request.Name)
		if err != nil {
			return CreateProjectResult{}, err
		}
		name := strings.TrimSpace(request.Name)
		if _, err := applyResolvedProjectTemplate("", target, name, name, sources, template); err != nil {
			_ = os.RemoveAll(target)
			return CreateProjectResult{}, err
		}
		session, err := s.OpenProject(target)
		return CreateProjectResult{Session: session}, err
	}
	if !request.Confirmed {
		return CreateProjectResult{}, fmt.Errorf("explicit confirmation required before running go mod init")
	}
	modulePath := strings.TrimSpace(request.ModulePath)
	if !modulePathPattern.MatchString(modulePath) || strings.Contains(modulePath, "//") {
		return CreateProjectResult{}, fmt.Errorf("invalid module path")
	}
	target, err := s.workspace.CreateProjectDirectory(request.ParentPath, request.Name)
	if err != nil {
		return CreateProjectResult{}, err
	}
	binary, err := exec.LookPath("go")
	if err != nil {
		_ = os.Remove(target)
		return CreateProjectResult{}, errors.New("go not found: install it or configure PATH before creating a module")
	}
	if err := runGoCommand(binary, target, 20*time.Second, "mod", "init", modulePath); err != nil {
		_ = os.RemoveAll(target)
		return CreateProjectResult{}, fmt.Errorf("go mod init fallito: %w", err)
	}
	warning, err = applyResolvedProjectTemplate(binary, target, modulePath, strings.TrimSpace(request.Name), sources, template)
	if err != nil {
		_ = os.RemoveAll(target)
		return CreateProjectResult{}, err
	}
	session, err := s.OpenProject(target)
	if err != nil {
		return CreateProjectResult{}, err
	}
	return CreateProjectResult{Session: session, Warning: warning}, nil
}

// SessionRoot returns the real folder of an open session.
func (s *Service) SessionRoot(sessionID string) (string, error) {
	sessions, err := s.ListSessions()
	if err != nil {
		return "", err
	}
	for _, session := range sessions {
		if string(session.ID) == sessionID {
			if session.Project.RealPath != "" {
				return session.Project.RealPath, nil
			}
			return session.Project.RootPath, nil
		}
	}
	return "", fmt.Errorf("session %s is not open", sessionID)
}

func (s *Service) ListSessions() ([]Session, error) {
	if err := s.restore(); err != nil {
		return nil, err
	}
	return s.workspace.ListSessions(), nil
}

// ListRecentProjects restituisce i progetti recenti verificandone la disponibilità locale.
func (s *Service) ListRecentProjects() ([]RecentProject, error) {
	if err := s.restore(); err != nil {
		return nil, err
	}
	s.recentMu.RLock()
	items := slices.Clone(s.recent)
	s.recentMu.RUnlock()
	// La disponibilità è dato derivato: ogni percorso è controllato al più ogni
	// recentCheckTTL e la sua variazione non riscrive lo stato. Il chiamante
	// riceve una copia, mai lo slice interno.
	for index := range items {
		items[index].Available = s.recentAvailability(items[index].RealPath)
	}
	s.recentMu.Lock()
	for index := range s.recent {
		s.recent[index].Available = items[index].Available
	}
	s.recentMu.Unlock()
	return items, nil
}

// RemoveRecentProject rimuove una voce recente senza toccare cartelle o altre sessioni.
func (s *Service) RemoveRecentProject(path string) error {
	if err := s.restore(); err != nil {
		return err
	}
	s.recentMu.Lock()
	filtered := make([]RecentProject, 0, len(s.recent))
	for _, project := range s.recent {
		if !samePath(project.RealPath, path) && !samePath(project.RootPath, path) {
			filtered = append(filtered, project)
		}
	}
	s.recent = append([]RecentProject(nil), filtered...)
	s.recentMu.Unlock()
	s.forgetRecentAvailability(path)
	return s.saveState()
}

// SetToolAuthorization registra un consenso esplicito senza avviare processi.
func (s *Service) SetToolAuthorization(id string, allowed bool) (Session, error) {
	if err := s.restore(); err != nil {
		return Session{}, err
	}
	session, err := s.workspace.SetToolAuthorization(SessionID(id), allowed)
	if err != nil {
		return Session{}, err
	}
	if !allowed {
		// Revocare la fiducia ferma tutto ciò che lancia processi: anche shell e debug, come la chiusura della sessione.
		s.previews.StopSession(string(session.ID))
		s.processes.StopSession(session.ID)
		s.lsp.StopSession(session.ID)
		s.terminal.CloseSession(session.ID)
		s.debug.StopSession(session.ID)
		s.verifications.Stop(id)
		if revoked, ok := s.trustRevoked.Load().(func(string)); ok {
			revoked(session.Project.RealPath)
		}
	}
	s.setTrusted(session.Project.RealPath, allowed)
	if err := s.saveState(); err != nil {
		return Session{}, err
	}
	s.emit("session.authorization-changed", session.ID, string(session.ID), map[string]any{"authorization": session.Project.Authorization})
	return session, nil
}

// CloseSession chiude una sessione soltanto quando non possiede processi attivi.
func (s *Service) CloseSession(id string) error {
	if err := s.restore(); err != nil {
		return err
	}
	sessionID := SessionID(id)
	// Le anteprime appartengono alla sessione: chiuderla le libera, senza chiedere di fermare il dev server a mano.
	s.previews.StopSession(id)
	if s.processes.HasActiveSession(sessionID) {
		return fmt.Errorf("the session has running processes: stop them before closing it")
	}
	// I buffer non salvati di una finestra separata vivono solo lì: il progetto si chiude
	// dopo averlo riportato nella finestra principale, che passa dalla conferma.
	if owner := s.windows.owner(sessionID); owner != MainWindowID {
		return fmt.Errorf("%w: bring it back to the main window before closing it", ErrSessionInOtherWindow)
	}
	closing, lookupErr := s.workspace.GetSession(sessionID)
	if !s.workspace.CloseSession(sessionID) {
		return nil
	}
	if lookupErr == nil {
		// Senza watcher l'elenco invecchia: alla riapertura si ricostruisce.
		s.documents.InvalidateFileIndex(closing.Project.RealPath)
		if !s.rootStillOpen(closing.Project.RealPath) {
			s.documents.CancelFileIndexBuild(closing.Project.RealPath)
		}
	}
	s.cancelSearches(func(_ string, job searchJob) bool { return job.sessionID == sessionID })
	s.warmer.stop(sessionID)
	s.depGraph.invalidateSession(sessionID)
	s.analysis.forget(id)
	s.invalidateOsgiExplorer(sessionID)
	s.invalidateFlow(sessionID)
	s.forgetRustDocs(sessionID)
	s.vcsRoots.forget(sessionID)
	graphs := s.graphs()
	graphs.mu.Lock()
	delete(graphs.cached, id)
	graphs.fresh.forget(id)
	delete(graphs.building, id)
	graphs.mu.Unlock()

	s.vcsMu.Lock()
	delete(s.vcsSelected, sessionID)
	s.vcsMu.Unlock()
	s.terminal.CloseSession(sessionID)
	s.debug.StopSession(sessionID)
	s.verifications.Stop(id)
	s.watcher.Stop(sessionID)
	s.documents.CloseSession(sessionID)
	s.lsp.CloseSession(sessionID)
	s.lowResources.forgetSession(sessionID)
	s.toolchain.CloseSession(sessionID)
	s.goplsMu.Lock()
	delete(s.goplsBinaries, sessionID)
	s.goplsMu.Unlock()
	s.lint.mu.Lock()
	delete(s.lint.custom, sessionID)
	s.lint.mu.Unlock()
	s.lintFixes.forget(sessionID)
	s.sonar.mu.Lock()
	delete(s.sonar.custom, sessionID)
	delete(s.sonar.configs, sessionID)
	delete(s.sonar.tokens, sessionID)
	s.sonar.mu.Unlock()
	s.runConfigs.CloseSession(sessionID)
	s.tests.CloseSession(sessionID)
	_ = s.history.ForgetSession(sessionID)
	s.windows.forget(sessionID)
	// Best-effort come history: la sessione è già rimossa, un errore qui non deve saltare viste, stato ed evento di chiusura.
	_ = s.recovery.ForgetSession(sessionID)
	s.viewMu.Lock()
	delete(s.views, sessionID)
	s.viewMu.Unlock()
	s.persistence.DeleteSessionView(sessionID)
	if err := s.saveState(); err != nil {
		return err
	}
	s.emit("session.closed", sessionID, id, nil)
	return nil
}

// restore carica lo stato persistito alla prima chiamata. A differenza di
// sync.Once un errore non è definitivo (es. store non ancora pronto): la
// chiamata successiva riprova invece di lasciare Code Studio inutilizzabile.
func (s *Service) restore() error {
	if s.restored.Load() {
		return nil
	}
	started := time.Now()
	s.restoreMu.Lock()
	defer s.restoreMu.Unlock()
	if s.restored.Load() {
		return nil
	}
	state, err := s.persistence.LoadState()
	if err != nil {
		return err
	}
	if err := s.recovery.Load(); err != nil {
		return err
	}
	s.studioWorkspaces.replace(state.Workspaces, state.ActiveWorkspace)
	sessions := s.studioWorkspaces.assignSessions(state.Sessions)
	s.workspace.ReplaceSessions(sessions)
	s.recentMu.Lock()
	s.recent = slices.Clone(state.Recent)
	s.trusted = slices.Clone(state.TrustedPaths)
	s.recentMu.Unlock()
	s.runConfigs.Replace(state.RunConfigs)
	s.previewConfigs.replace(state.PreviewConfigs)
	s.sonar.replaceConfigs(state.SonarConfigs)
	globalToolchain := ToolchainConfiguration{}
	if state.GlobalToolchain != nil {
		globalToolchain = *state.GlobalToolchain
	}
	s.toolchain.Replace(state.Toolchains, globalToolchain)
	s.toolchain.RestoreDetected(state.DetectedToolchains)
	sdk.RestoreVersions(state.ToolVersions)
	views := maps.Clone(state.SessionUI)
	if views == nil {
		views = make(map[SessionID]SessionView)
	}
	s.viewMu.Lock()
	s.views = views
	s.viewMu.Unlock()
	s.restored.Store(true)
	s.noteLoad("restore", started)
	if restoredDetectionDelay > 0 && len(sessions) > 0 {
		go s.refreshRestoredUnits(sessionIDs(sessions))
	}
	return nil
}

// restoredDetectionDelay keeps the re-detection of restored projects off the startup path.
var restoredDetectionDelay = 2 * time.Second

// refreshRestoredUnits re-detects the restored projects (static manifest reads, no commands) and
// publishes session.updated only for those whose units changed.
func (s *Service) refreshRestoredUnits(ids []SessionID) {
	time.Sleep(restoredDetectionDelay)
	for _, id := range ids {
		if s.workspace.RedetectUnits(context.Background(), id) {
			s.unitsDetected(id)
		}
	}
}

func sessionIDs(sessions []Session) []SessionID {
	ids := make([]SessionID, 0, len(sessions))
	for _, session := range sessions {
		ids = append(ids, session.ID)
	}
	return ids
}

// saveState persiste uno snapshot coerente. saveMu copre snapshot e scrittura
// insieme: senza, due salvataggi concorrenti potrebbero scrivere per ultimo lo
// snapshot più vecchio.
func (s *Service) saveState() error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.recentMu.RLock()
	recent := slices.Clone(s.recent)
	trusted := slices.Clone(s.trusted)
	s.recentMu.RUnlock()
	s.viewMu.RLock()
	views := maps.Clone(s.views)
	s.viewMu.RUnlock()
	workspaces, activeWorkspace := s.studioWorkspaces.snapshot()
	toolchains, globalToolchain := s.toolchain.Snapshot()
	return s.persistence.SaveState(persistedState{
		Toolchains:         toolchains,
		GlobalToolchain:    &globalToolchain,
		DetectedToolchains: s.toolchain.DetectedSnapshot(),
		ToolVersions:       sdk.VersionsSnapshot(),
		Sessions:           persistableSessions(s.workspace.ListSessions()),
		Recent:             recent,
		RunConfigs:         s.runConfigs.Snapshot(),
		SessionUI:          views,
		Workspaces:         workspaces,
		ActiveWorkspace:    activeWorkspace,
		TrustedPaths:       trusted,
		SonarConfigs:       s.sonar.configSnapshot(),
		PreviewConfigs:     s.previewConfigs.snapshot(),
	})
}

func (s *Service) isTrusted(realPath string) bool {
	s.recentMu.RLock()
	defer s.recentMu.RUnlock()
	return slices.ContainsFunc(s.trusted, func(path string) bool { return samePath(path, realPath) })
}

// setTrusted ricorda (o dimentica) il consenso per la cartella, così vale anche alle riaperture.
func (s *Service) setTrusted(realPath string, allowed bool) {
	s.recentMu.Lock()
	defer s.recentMu.Unlock()
	s.trusted = slices.DeleteFunc(slices.Clone(s.trusted), func(path string) bool { return samePath(path, realPath) })
	if allowed {
		s.trusted = append(s.trusted, realPath)
	}
}

func (s *Service) rememberProject(project Project, openedAt time.Time) {
	s.recentMu.Lock()
	items := make([]RecentProject, 0, min(len(s.recent)+1, maxRecentProjects))
	items = append(items, RecentProject{Name: project.Name, RootPath: project.RootPath, RealPath: project.RealPath, Available: true, OpenedAt: openedAt})
	for _, item := range s.recent {
		if samePath(item.RealPath, project.RealPath) {
			continue
		}
		items = append(items, item)
		if len(items) == maxRecentProjects {
			break
		}
	}
	s.recent = items
	s.recentMu.Unlock()
}

// watchSession avvia in background l'osservazione della cartella del progetto: niente viene eseguito.
// Se il progetto viene chiuso mentre il watcher parte, il controllo finale lo ferma.
func (s *Service) watchSession(session Session) {
	go func() {
		started := time.Now()
		alreadyWatching := s.watcher.Watching(session.ID)
		stillOpen := func() bool {
			_, err := s.workspace.GetSession(session.ID)
			return err == nil
		}
		if err := s.watcher.Watch(session.ID, session.Project.RealPath, stillOpen); err == nil && !alreadyWatching && s.watcher.Watching(session.ID) {
			s.noteLoad("watcherReady", started)
			s.warmFileIndex(session.ID)
		}
		if _, err := s.workspace.GetSession(session.ID); err != nil {
			s.watcher.Stop(session.ID)
		}
	}()
}

// filesChanged inoltra le modifiche su disco al frontend e a gopls, che così vede anche i file non aperti.
func (s *Service) filesChanged(sessionID SessionID, batch FilesChanged) {
	// I cambiamenti ai sorgenti alterano anche l'analisi -deps del grafo dipendenze.
	s.depGraph.invalidateSession(sessionID)
	if session, err := s.workspace.GetSession(sessionID); err == nil {
		if changesFileList(batch) {
			s.documents.ApplyFileChanges(session.Project.RealPath, batch)
		}
		// The VCS bar caches the Git status for a second: a save must show up now.
		git.InvalidateRepository(session.Project.RealPath)
	}
	if changesFileList(batch) {
		s.scheduleUnitRedetect(sessionID)
	}
	s.noteGraphChanges(sessionID, batch)
	s.lsp.NotifyWatchedFiles(sessionID, batch.Changes)
	s.notifyPreviews(sessionID, batch)
	s.emit("files.changed", sessionID, string(sessionID), batch)
}

// unitRedetectDelay raggruppa i file di un `cargo new` o di una copia in una sola scansione.
var unitRedetectDelay = time.Second

// scheduleUnitRedetect rileva di nuovo le unità quando file o cartelle compaiono o spariscono: un
// Cargo.toml, go.mod o pom.xml creato a progetto aperto diventa subito un'unità (badge, Run, LSP).
// La scansione è statica e session.updated parte solo se le unità cambiano.
func (s *Service) scheduleUnitRedetect(id SessionID) {
	timer := time.AfterFunc(unitRedetectDelay, func() {
		if s.workspace.RedetectUnits(context.Background(), id) {
			s.unitsDetected(id)
		}
	})
	if previous, loaded := s.unitRedetect.Swap(id, timer); loaded {
		previous.(*time.Timer).Stop()
	}
}

// changesFileList è vero se il batch crea o elimina file: le sole modifiche non cambiano l'elenco.
func changesFileList(batch FilesChanged) bool {
	if batch.Overflow {
		return true
	}
	for _, change := range batch.Changes {
		if change.Kind != FileChanged {
			return true
		}
	}
	return false
}

// rootStillOpen dice se un'altra sessione aperta usa la stessa cartella: la sua ricerca aspetta ancora l'indice.
func (s *Service) rootStillOpen(root string) bool {
	for _, session := range s.workspace.ListSessions() {
		if session.Project.RealPath == root {
			return true
		}
	}
	return false
}
