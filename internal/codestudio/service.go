// Package codestudio is the host of Code Studio, adOmnia's integrated IDE: it composes the language-agnostic core in internal/ide with the language adapters in internal/languages and exposes them to the frontend through a single Service facade.
package codestudio

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/flight"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/preview"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/systemtool"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/terminal"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/golang"
)

type Service struct {
	// refuseRunTargets is set in the Remote SSH helper (RefuseRunTargets).
	refuseRunTargets atomic.Bool
	// serviceTaps raccoglie l'output dei servizi avviati dalle verifiche dei task (SessionID → *serviceTap).
	serviceTaps sync.Map
	// unitRedetect raggruppa i cambi di struttura di una sessione in un solo nuovo rilevamento (SessionID → *time.Timer).
	unitRedetect sync.Map
	// installing holds the tool folders an install is writing (InstallPlan.Folder → struct{}).
	installing sync.Map
	// agentWorktrees è la cartella dei worktree dei task: aprirne uno in Code Studio
	// eredita la fiducia del progetto da cui è stato creato.
	agentWorktrees atomic.Value
	// trustRevoked è chiamata quando l'utente revoca la fiducia di un progetto: gli Agent
	// Task di quel progetto fermano agenti, verifiche e servizi avviati.
	trustRevoked atomic.Value
	loadPerf     loadPerformance
	warmer       *indexWarmer
	vcsMu        sync.Mutex
	vcsSelected  map[SessionID]string
	extensions   extensionHost
	workspace    *WorkspaceManager
	// studioWorkspaces raggruppa le sessioni in workspace Code Studio, separati da quelli di adOmnia.
	studioWorkspaces *studioWorkspaceRegistry
	documents        *DocumentManager
	toolchain        *ToolchainManager
	installer        *ToolchainInstaller
	processes        *ProcessManager
	lsp              *LSPManager
	terminal         *TerminalManager
	debug            *DebugManager
	tests            *TestManager
	verifications    golang.Verifications
	runConfigs       *RunConfigManager
	recovery         *RecoveryManager
	supervisor       *ProcessSupervisor
	crashMu          sync.Mutex
	crash            CrashStatus
	history          *LocalHistory
	persistence      *Persistence
	viewMu           sync.RWMutex
	views            map[SessionID]SessionView
	restoreMu        sync.Mutex
	restored         atomic.Bool
	saveMu           sync.Mutex
	recentMu         sync.RWMutex
	recent           []RecentProject
	trusted          []string // protetto da recentMu
	// recentChecks limita i controlli di esistenza dei progetti recenti.
	recentChecks  recentAvailabilityCache
	runMu         sync.RWMutex
	runRequests   map[RunID]RunRequest
	sharedEnv     sharedEnvironment
	eventMu       sync.RWMutex
	eventSink     func(EventEnvelope)
	sequence      atomic.Uint64
	toolsRoot     string
	goplsMu       sync.RWMutex
	goplsBinaries map[SessionID]string
	delveBinaries map[SessionID]string
	makeBinaries  map[SessionID]string
	lint          lintRegistry
	lintFixes     languageLintFixes
	sonar         sonarRegistry
	watcher       *WatchManager
	// searches are the streaming Find in Files jobs (search_stream.go).
	searchesMu sync.Mutex
	searches   map[string]searchJob
	// previews è il Live Server: server statici e dev server dei progetti web, uno per anteprima e sessione.
	previews       *preview.Manager
	previewConfigs previewConfigStore
	// windows registra le sessioni spostate in finestre separate.
	windows *windowRegistry
	// documentObserver riceve apertura, modifiche, salvataggi e chiusure (es. GitHub Copilot).
	documentObserver observerSlot
	// graphState è il Semantic Workspace Graph per sessione (workspace_graph.go).
	graphOnce  sync.Once
	graphState *workspaceGraphs
	// depGraph è la cache del grafo dipendenze (dependencygraph_cache.go).
	depGraph *dependencyGraphCache
	// analysis caches architecture and documentation per session (analysis_cache.go).
	analysis analysisCaches
	// vcsRoots caches repository discovery per session (vcs_repositories.go).
	vcsRoots repositoryRootsCache
	// depFlights unifica i calcoli concorrenti dello stesso grafo (più pannelli che lo chiedono insieme).
	depFlights flight.Group[DependencyGraphReport]
}

func NewService(store Store, eventSink func(EventEnvelope)) *Service {
	languages := newLanguageRegistry()
	service := &Service{
		workspace:        NewWorkspaceManager(languages),
		studioWorkspaces: newStudioWorkspaceRegistry(),
		documents:        NewDocumentManager(),
		warmer:           newIndexWarmer(),
		toolchain:        NewToolchainManager(),
		processes:        NewProcessManager(),
		lsp:              NewLSPManager(languages),
		terminal:         terminal.NewTerminalManager(),
		debug:            NewDebugManager(),
		tests:            NewTestManager(),
		runConfigs:       NewRunConfigManager(),
		persistence:      NewPersistence(store),
		views:            make(map[SessionID]SessionView),
		runRequests:      make(map[RunID]RunRequest),
		eventSink:        eventSink,
		goplsBinaries:    make(map[SessionID]string),
		delveBinaries:    make(map[SessionID]string),
		makeBinaries:     make(map[SessionID]string),
		lint:             lintRegistry{custom: make(map[SessionID]string)},
		sonar:            sonarRegistry{custom: make(map[SessionID]string), configs: make(map[SessionID]SonarConfig), tokens: make(map[SessionID]string)},
		windows:          newWindowRegistry(),
		depGraph:         newDependencyGraphCache(),
	}
	service.recovery = NewRecoveryManager(nil)
	service.workspace.onDetected = func(started time.Time) { service.noteLoad("detectUnits", started) }
	service.documents.onIndexBuilt = func(elapsed time.Duration, entries int) {
		service.noteLoadElapsed("fileIndexBuild", elapsed)
		service.loadPerf.set("fileIndexEntries", float64(entries))
	}
	// La copertura di un adapter (pytest-cov) ha bisogno della radice del progetto per i token.
	service.tests.SetProjectRoot(func(id SessionID) string {
		session, err := service.session(string(id))
		if err != nil {
			return ""
		}
		return session.Project.RealPath
	})
	// Language-server readiness: from process start to the ready state, for every start.
	service.lsp.SetReadyObserver(func(elapsed time.Duration) { service.noteLoadElapsed("lspReady", elapsed) })
	service.supervisor = NewProcessSupervisor()
	service.history = NewLocalHistory(nil)
	service.watcher = NewWatchManager(service.filesChanged)
	service.previews = preview.NewManager(service.processes, service.previewChanged)
	service.previews.SetProcessHooks(registerManagedChild, releaseManagedChild)
	service.lsp.SetEmitter(service.emit)
	// go env finisce in background: il rilevamento aggiornato va alla UI e nella cache salvata.
	service.toolchain.SetNotifier(func(sessionID SessionID, info ToolchainInfo) {
		service.emit("toolchain.detected", sessionID, string(sessionID), info)
		_ = service.saveState()
	})
	service.debug.SetEmitter(service.emit)
	service.installer = NewToolchainInstaller(func(eventType string, installation ToolchainInstallation) {
		service.emit(eventType, SessionID(installation.SessionID), installation.ID, installation)
	})
	service.processes.SetEventSink(func(eventType string, execution Execution, payload any) {
		if eventType == "run.finished" {
			service.supervisor.Finish(execution.ID)
			if execution.Kind == installRunKind {
				systemtool.RefreshPath() // the new tool is usable at once, without restarting adOmnia
			}
		}
		service.tapServiceOutput(eventType, execution.SessionID, payload)
		service.emit(eventType, execution.SessionID, string(execution.ID), payload)
		if eventType == "run.finished" && execution.Diagnostics != nil {
			service.publishBuildDiagnostics(execution)
		}
	})
	service.terminal.SetEventSink(func(eventType string, terminal TerminalSession, payload any) {
		if payload == nil {
			payload = terminal
		}
		service.emit(eventType, terminal.SessionID, string(terminal.ID), payload)
	})
	return service
}

// ConfigureToolchainStorage imposta lo storage locale isolato per le versioni Go gestite.
func (s *Service) ConfigureToolchainStorage(root string) error {
	if err := s.installer.ConfigureRoot(root); err != nil {
		return err
	}
	s.toolsRoot = filepath.Join(filepath.Dir(filepath.Clean(root)), "tools")
	return nil
}

// GetCapabilities dichiara soltanto le capacità realmente disponibili nello stato corrente.
func (s *Service) GetCapabilities() Capabilities {
	s.IDEContributions()
	return Capabilities{
		SchemaVersion:    3,
		ProjectOpen:      true,
		ProjectCreate:    true,
		Documents:        true,
		Toolchain:        true,
		Processes:        true,
		LSP:              true,
		Terminal:         true,
		MultipleSessions: true,
		Languages:        s.languageInfos(),
	}
}

// GetRunSchema descrive i campi specifici del linguaggio per un kind di configurazione;
// uno schema vuoto significa che il linguaggio non aggiunge campi (o non esiste).
func (s *Service) GetRunSchema(languageID, kind string) run.FieldSchema {
	if languageID == "" {
		languageID = golang.ID // come normalizeConfiguration: una configurazione senza linguaggio è Go
	}
	if adapter, ok := s.workspace.languages.Get(languageID); ok {
		if provider, ok := adapter.(run.SchemaProvider); ok {
			return provider.RunSchema(kind)
		}
	}
	return run.FieldSchema{Language: languageID, Kind: kind, Fields: []run.Field{}}
}

func (s *Service) languageInfos() []language.Info {
	adapters := s.workspace.languages.All()
	infos := make([]language.Info, 0, len(adapters))
	for _, adapter := range adapters {
		infos = append(infos, language.InfoOf(adapter))
	}
	return infos
}

// Shutdown arresta le risorse possedute dal dominio in ordine sicuro.
func (s *Service) Shutdown() {
	s.cancelSearches(func(string, searchJob) bool { return true })
	s.workspace.CancelDetections()
	s.warmer.stopAll()
	s.previews.Shutdown()
	s.watcher.Shutdown()
	s.installer.Shutdown()
	s.debug.Shutdown()
	s.verifications.Shutdown()
	s.terminal.Shutdown()
	s.lsp.Shutdown()
	s.processes.Shutdown()
	// Chiusura pulita: le esecuzioni fermate qui non vanno proposte come interrotte al prossimo avvio.
	s.supervisor.Clear()
}

func (s *Service) session(id string) (Session, error) {
	if err := s.restore(); err != nil {
		return Session{}, err
	}
	return s.workspace.GetSession(SessionID(id))
}

func (s *Service) emit(eventType string, sessionID SessionID, resourceID string, payload any) {
	s.eventMu.RLock()
	sink := s.eventSink
	s.eventMu.RUnlock()
	if sink == nil {
		return
	}
	sink(EventEnvelope{
		Version: 1, Type: eventType, SessionID: sessionID, ResourceID: resourceID,
		Sequence: s.sequence.Add(1), Timestamp: time.Now().UTC(), Payload: payload,
	})
}

func displayCommand(executable string, arguments []string) string {
	parts := []string{executable}
	for _, argument := range arguments {
		if strings.ContainsAny(argument, " \t\"") {
			parts = append(parts, fmt.Sprintf("%q", argument))
		} else {
			parts = append(parts, argument)
		}
	}
	return strings.Join(parts, " ")
}
