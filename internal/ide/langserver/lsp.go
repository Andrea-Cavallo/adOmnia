package langserver

import (
	"context"
	"crypto/sha256"
	"io"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/activity"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	ideprocess "github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
)

// terminateProcessTree is a variable so the tests can inject a failing tree kill.
var terminateProcessTree = ideprocess.TerminateTree

const (
	MaxPendingLSPRequests = 128
	maxLanguageServerLog  = 500
	maxCrashRestarts      = 3
	crashWindow           = 2 * time.Minute
	initializeTimeout     = 60 * time.Second
	shutdownTimeout       = 2 * time.Second
	// exitNoticeDelay: tempo concesso a Wait per registrare un'uscita avvenuta durante la terminazione.
	exitNoticeDelay         = 250 * time.Millisecond
	defaultRequestTimeout   = 15 * time.Second
	maxCodeActionCacheItems = 64
	// diagnosticsThrottle raggruppa le raffiche di publishDiagnostics di gopls in un solo aggiornamento per file.
	diagnosticsThrottle   = 150 * time.Millisecond
	maxDiagnosticsPerFile = 1000
	// maxRetainedDiagnostics bounds the diagnostics retained across all URIs.
	maxRetainedDiagnostics = 50_000
	// maxUnitServers è il numero massimo di language server avviati insieme da un linguaggio con
	// server per unità (o per gruppo di unità): oltre, l'unità resta elencata e non parte.
	maxUnitServers = 8
)

// LanguageServerOptions è la spec del server prodotta dal language adapter (per Go: gopls).
type LanguageServerOptions = lsp.ServerSpec

type lspEmitter func(eventType string, sessionID SessionID, resourceID string, payload any)

type serverProcess struct {
	syncKind int
	// capabilities is the initialize answer, set before the server becomes ready.
	capabilities serverCapabilities
	command      *exec.Cmd
	stdin        io.WriteCloser
	conn         *lsp.Conn
	exited       chan struct{}
}

type trackedDocument struct {
	id         DocumentID
	uri        string
	path       string
	languageID string
	version    int
	text       string
	readOnly   bool
	// unsettled is set by a change and cleared by the next diagnostics of the file (see waitSettled).
	unsettled bool
}

type lspSession struct {
	// documentsMu orders didOpen/change/close without holding mu during pipe writes.
	documentsMu   sync.Mutex
	idleEpoch     uint64
	lifecycle     sync.Mutex
	inactiveSince time.Time
	startedAt     time.Time
	suspended     bool
	userInitiated bool
	restartEpoch  uint64 // invalidates crash retries after an explicit lifecycle change

	mu       sync.Mutex
	id       SessionID
	language string
	root     string
	rootURI  string
	name     string
	// folders are the unit roots given to the server instead of the project root (see workspaceFolderRoots).
	folders []string
	// unit è la radice dell'unità servita da questo server: vuota per i linguaggi con un solo server
	// per sessione, valorizzata quando l'adapter dichiara un server per unità (language.UnitServers).
	unit    string
	options LanguageServerOptions
	status  LanguageServerStatus
	process *serverProcess
	// synced è il processo che ha completato initialize/initialized: solo lui riceve i documenti.
	// Un didOpen durante l'handshake fa creare a gopls una vista prima dell'avvio
	// ("addView called before server initialized").
	synced      *serverProcess
	stopping    bool
	launching   bool
	crashes     []time.Time
	documents   map[DocumentID]*trackedDocument
	byURI       map[string]DocumentID
	log         []string
	codeActions map[string]lsp.CodeAction
	applyEdits  []lsp.WorkspaceEdit
	diagnostics map[string][]lsp.Diagnostic
	// Diagnostica in attesa di essere inviata alla UI: gopls ne pubblica a raffiche durante
	// il type-check, si invia solo l'ultima per file dopo diagnosticsThrottle.
	pendingDiagnostics map[string]DiagnosticsReport
	// Only non-empty normalized reports are retained; empty reports evict their URI.
	diagnosticSignatures map[string][sha256.Size]byte
	diagnosticsTimer     *time.Timer
	closed               bool
	// virtualURIs: percorso del file salvato → URI originale (non-file) del documento virtuale del server.
	virtualURIs map[string]string
	// progress: fasi $/progress aperte, per misurarne la durata nel log (lsp_trace.go).
	progress map[string]progressTrace
	// repairs counts the DiagnosticsRepair commands run per key and process (lsp_repair.go).
	repairs map[repairKey]int
	// searches are the running references fallbacks, by number (references_fallback.go).
	searches map[int]context.CancelCauseFunc
	searchID int
}

// lspKey identifica un language server: uno per linguaggio in ogni sessione, e uno per unità
// quando il linguaggio dichiara un server per unità (environment diverso per servizio).
type lspKey struct {
	session  SessionID
	language string
	// unit è la radice dell'unità: vuota per i linguaggi con un solo server per sessione.
	unit string
}

type LSPManager struct {
	memoryBudget        *lspMemoryBudget
	unsubscribeActivity func()
	activity            *activity.Manager
	mu                  sync.Mutex
	sessions            map[lspKey]*lspSession
	emit                lspEmitter
	languages           *language.Registry
	// readyObserver misura il tempo da avvio a pronto del language server.
	readyObserver func(elapsed time.Duration)
}

func NewLSPManager(languages *language.Registry) *LSPManager {
	m := &LSPManager{sessions: make(map[lspKey]*lspSession), languages: languages}
	m.SetActivityManager(activity.NewManager())
	return m
}

// SetEmitter collega gli eventi LSP al proprietario applicativo.
func (m *LSPManager) SetEmitter(emit lspEmitter) {
	m.mu.Lock()
	m.emit = emit
	m.mu.Unlock()
}

// SetReadyObserver misura il tempo che un language server mette da avvio a
// pronto, per ogni avvio (inclusi i riavvii automatici).
func (m *LSPManager) SetReadyObserver(observer func(elapsed time.Duration)) {
	m.mu.Lock()
	m.readyObserver = observer
	m.mu.Unlock()
}

// noteReady notifica l'osservatore di load performance senza mai rallentare il server.
func (m *LSPManager) noteReady(elapsed time.Duration) {
	m.mu.Lock()
	observer := m.readyObserver
	m.mu.Unlock()
	if observer != nil {
		observer(elapsed)
	}
}

func (m *LSPManager) publish(eventType string, sessionID SessionID, resourceID string, payload any) {
	m.mu.Lock()
	emit := m.emit
	m.mu.Unlock()
	if emit != nil {
		emit(eventType, sessionID, resourceID, payload)
	}
}

// Status restituisce lo stato del linguaggio nella sessione. Con un server per unità lo stato è
// aggregato: pronto appena un'unità lo è; l'errore di un'unità che non parte resta nel suo log.
func (m *LSPManager) Status(sessionID SessionID, languageID string) LanguageServerStatus {
	return aggregateStatus(sessionID, languageID, m.statesOf(sessionID, languageID))
}

// Log restituisce il log del linguaggio: con più unità ogni riga porta il nome dell'unità, così
// l'avvio e gli errori di una unità restano distinguibili.
func (m *LSPManager) Log(sessionID SessionID, languageID string) []string {
	states := m.statesOf(sessionID, languageID)
	if len(states) == 0 {
		return []string{}
	}
	var lines []string
	for _, state := range states {
		state.mu.Lock()
		root, log := state.root, state.log
		state.mu.Unlock()
		prefix := ""
		if len(states) > 1 || state.unit != "" {
			prefix = "[" + filepath.Base(root) + "] "
		}
		for _, line := range log {
			lines = append(lines, prefix+line)
		}
	}
	if overflow := len(lines) - maxLanguageServerLog; overflow > 0 {
		lines = lines[overflow:]
	}
	return lines
}

// Start avvia il server di options.Language per la sessione se non è già attivo; i documenti
// tracciati per quel linguaggio vengono riaperti.
func (m *LSPManager) Start(session Session, options LanguageServerOptions) (LanguageServerStatus, error) {
	return m.start(session, options, launchReasonStart)
}

// Stop chiude i language server del linguaggio (tutte le unità) con shutdown/exit e termina il
// process tree se non rispondono.
func (m *LSPManager) Stop(sessionID SessionID, languageID string) {
	for _, state := range m.statesOf(sessionID, languageID) {
		m.stop(state)
	}
}

// Restart arresta e riavvia i server del linguaggio (tutte le unità) azzerando il contatore dei crash.
func (m *LSPManager) Restart(session Session, options LanguageServerOptions) (LanguageServerStatus, error) {
	explicit := false
	for _, state := range m.statesOf(session.ID, options.Language) {
		state.mu.Lock()
		explicit = explicit || state.userInitiated
		state.mu.Unlock()
	}
	m.Stop(session.ID, options.Language)
	for _, state := range m.statesOf(session.ID, options.Language) {
		state.mu.Lock()
		state.userInitiated = explicit
		state.crashes = nil
		state.mu.Unlock()
	}
	return m.start(session, options, launchReasonRestart)
}

// StopSession arresta tutti i language server della sessione.
func (m *LSPManager) StopSession(sessionID SessionID) {
	for _, state := range m.servers(sessionID) {
		m.stop(state)
	}
}

// CloseSession arresta i language server della sessione e ne dimentica documenti e diagnostica.
func (m *LSPManager) CloseSession(sessionID SessionID) {
	for _, state := range m.servers(sessionID) {
		m.stopState(state, true)
	}
	m.mu.Lock()
	for key, state := range m.sessions {
		if key.session != sessionID {
			continue
		}
		state.mu.Lock()
		state.closed = true
		if state.diagnosticsTimer != nil {
			state.diagnosticsTimer.Stop()
		}
		state.pendingDiagnostics, state.diagnosticsTimer = nil, nil
		state.mu.Unlock()
		delete(m.sessions, key)
	}
	m.mu.Unlock()
}

// Shutdown arresta tutti i language server posseduti dal manager.
func (m *LSPManager) Shutdown() {
	m.stopMemoryBudget()
	if m.unsubscribeActivity != nil {
		m.unsubscribeActivity()
	}
	m.mu.Lock()
	states := make([]*lspSession, 0, len(m.sessions))
	for _, state := range m.sessions {
		states = append(states, state)
	}
	m.mu.Unlock()
	var group sync.WaitGroup
	for _, state := range states {
		group.Go(func() { m.stopState(state, true) })
	}
	group.Wait()
}
