package dap

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

const (
	debugRequestTimeout = 15 * time.Second
	// debugDisconnectTimeout è il tempo concesso a debug adapter per fermare e chiudere il programma debuggato.
	debugDisconnectTimeout = 5 * time.Second
	// debugLaunchTimeout copre la compilazione del programma fatta da debug adapter durante launch.
	debugLaunchTimeout = 3 * time.Minute
	maxDebugVariables  = 500
	maxDebugFrames     = 200
	maxDisassembly     = 200
)

// debugAddressTimeout è il tempo concesso a un debug adapter per aprire l'endpoint DAP:
// variabile per i test (PY-6.5), che devono farlo scattare senza aspettare venti secondi.
var debugAddressTimeout = 20 * time.Second

// Stati di una sessione di debug.
const (
	DebugStarting   = "starting"
	DebugRunning    = "running"
	DebugStopped    = "stopped"
	DebugTerminated = "terminated"
)

// DebugSessionInfo è lo stato pubblicato con l'evento debug.state.
type DebugSessionInfo struct {
	ID         DebugSessionID `json:"id"`
	SessionID  SessionID      `json:"sessionId"`
	State      string         `json:"state"`
	Title      string         `json:"title"`
	StopReason string         `json:"stopReason,omitempty"`
	ThreadID   int            `json:"threadId,omitzero"`
	Error      string         `json:"error,omitempty"`
	StartedAt  time.Time      `json:"startedAt"`
	// PID is the debugged program, when the adapter names it and it runs on this computer; 0 otherwise.
	PID int `json:"pid,omitzero"`
}

// DebugOutput è una riga della console di debug (stdout/stderr del programma o messaggi di debug adapter).
type DebugOutput struct {
	DebugID  DebugSessionID `json:"debugId"`
	Category string         `json:"category"`
	Text     string         `json:"text"`
}

type DebugThread struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type DebugFrame struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Path         string `json:"path,omitempty"`
	RelativePath string `json:"relativePath,omitempty"`
	Line         int    `json:"line"`
	Column       int    `json:"column"`
	// InstructionPointer è l'indirizzo dell'istruzione corrente, da usare con DebugDisassemble.
	InstructionPointer string `json:"instructionPointer,omitempty"`
}

// DebugInstruction è un'istruzione macchina con la riga sorgente che l'ha generata, se nota.
type DebugInstruction struct {
	Address      string `json:"address"`
	Bytes        string `json:"bytes,omitempty"`
	Instruction  string `json:"instruction"`
	Symbol       string `json:"symbol,omitempty"`
	Path         string `json:"path,omitempty"`
	RelativePath string `json:"relativePath,omitempty"`
	Line         int    `json:"line,omitzero"`
	// Current marca l'istruzione su cui il frame è fermo.
	Current bool `json:"current,omitzero"`
}

type DebugScope struct {
	Name               string `json:"name"`
	VariablesReference int    `json:"variablesReference"`
	Expensive          bool   `json:"expensive"`
}

type DebugVariable struct {
	Name               string `json:"name"`
	Value              string `json:"value"`
	Type               string `json:"type,omitempty"`
	VariablesReference int    `json:"variablesReference"`
}

type EvaluateResult struct {
	Result             string `json:"result"`
	Type               string `json:"type,omitempty"`
	VariablesReference int    `json:"variablesReference"`
}

type debugger struct {
	mu     sync.Mutex
	exited chan struct{}
	info   DebugSessionInfo
	root   string
	// functionBreakpoints: the adapter declares setFunctionBreakpoints. js-debug does not, and never answers it.
	functionBreakpoints bool
	// buildDir ospita il binario compilato da debug adapter, fuori dal progetto; si elimina all'uscita di adapter.
	buildDir string
	// detach: allo Stop debug adapter si stacca senza terminare il programma (attach e remote).
	detach  bool
	command *exec.Cmd
	conn    io.Closer
	spec    AdapterSpec
	client  *Client
	closed  bool
	// children sono le connessioni figlie aperte su richiesta dell'adapter (startDebugging) e active
	// è quella che controlla il programma fermo: i comandi vanno lì, gli eventi arrivano da lì.
	children []*childSession
	active   *childSession
	// runTo è il breakpoint temporaneo di Run to Cursor: si rimuove alla prima fermata.
	runTo *runToCursor
}

// DebugManager possiede i processi adapter e i breakpoint dei progetti; ogni evento porta l'id della sessione di debug.
type DebugManager struct {
	mu          sync.Mutex
	sessions    map[DebugSessionID]*debugger
	breakpoints map[SessionID]map[string][]Breakpoint
	functions   map[SessionID]FunctionBreakpointSettings
	exceptions  map[SessionID]ExceptionBreakpointSettings
	emit        func(eventType string, sessionID SessionID, resourceID string, payload any)
}

func NewDebugManager() *DebugManager {
	return &DebugManager{sessions: make(map[DebugSessionID]*debugger), breakpoints: make(map[SessionID]map[string][]Breakpoint), functions: make(map[SessionID]FunctionBreakpointSettings), exceptions: make(map[SessionID]ExceptionBreakpointSettings)}
}

// SetEmitter collega gli eventi del debugger al servizio.
func (m *DebugManager) SetEmitter(emit func(string, SessionID, string, any)) {
	m.mu.Lock()
	m.emit = emit
	m.mu.Unlock()
}

func (m *DebugManager) publish(eventType string, sessionID SessionID, resourceID string, payload any) {
	m.mu.Lock()
	emit := m.emit
	m.mu.Unlock()
	if emit != nil {
		emit(eventType, sessionID, resourceID, payload)
	}
}

func (m *DebugManager) get(id DebugSessionID) (*debugger, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	session, ok := m.sessions[id]
	if !ok {
		return nil, fmt.Errorf("debug session not found or finished")
	}
	return session, nil
}

// Start avvia adapter dap e restituisce subito la sessione in stato starting; il resto procede in background.
// Con Address ed Executable insieme il processo parte e ci si collega all'endpoint già noto: è il
// caso dei debugger che aprono una porta scelta da chi avvia (es. debugpy), senza un indirizzo da
// leggere nell'output.
func (m *DebugManager) Start(launch Launch) (DebugSessionInfo, error) {
	keepEndpoint := false
	defer func() {
		if !keepEndpoint && launch.Spec.Cleanup != nil {
			launch.Spec.Cleanup()
		}
	}()
	if launch.Spec.AdapterID == "" || launch.Spec.Launch == nil {
		return DebugSessionInfo{}, errors.New("incomplete debug adapter specification")
	}
	if launch.Spec.Executable == "" {
		if launch.Spec.Address == "" {
			return DebugSessionInfo{}, errors.New("debug adapter executable missing")
		}
		keepEndpoint = true
		return m.startRemote(launch), nil
	}
	if launch.Spec.Address == "" {
		switch launch.Spec.Transport {
		case Stdio:
		case TCPListen:
			ready, err := regexp.Compile(launch.Spec.ReadyPattern)
			if err != nil || ready.NumSubexp() < 1 {
				return DebugSessionInfo{}, errors.New("the DAP pattern must capture the TCP address")
			}
		default:
			return DebugSessionInfo{}, fmt.Errorf("unsupported DAP transport: %s", launch.Spec.Transport)
		}
	}
	buildDir, err := os.MkdirTemp("", "adomnia-debug-")
	if err != nil {
		return DebugSessionInfo{}, fmt.Errorf("temporary debug folder unavailable: %w", err)
	}
	session := &debugger{spec: launch.Spec, exited: make(chan struct{}), root: launch.Root, buildDir: buildDir, detach: launch.Spec.Detach, info: DebugSessionInfo{
		ID: DebugSessionID(newID("debug")), SessionID: launch.SessionID, State: DebugStarting, Title: launch.Spec.Title, StartedAt: time.Now().UTC(),
	}}
	command := procutil.Command(launch.Spec.Executable, launch.Spec.Arguments...)
	command.Dir = launch.Spec.WorkingDirectory
	command.Env = launch.Spec.Environment
	process.Configure(command, false)
	stdout, err := command.StdoutPipe()
	if err != nil {
		_ = os.RemoveAll(buildDir)
		return DebugSessionInfo{}, err
	}
	var stdin io.WriteCloser
	var stderr io.ReadCloser
	if launch.Spec.Transport == Stdio {
		stdin, err = command.StdinPipe()
		if err == nil {
			stderr, err = command.StderrPipe()
		}
		if err != nil {
			_ = stdout.Close()
			if stdin != nil {
				_ = stdin.Close()
			}
			_ = os.RemoveAll(buildDir)
			return DebugSessionInfo{}, err
		}
	} else {
		command.Stderr = command.Stdout
	}
	if err := command.Start(); err != nil {
		_ = os.RemoveAll(buildDir)
		return DebugSessionInfo{}, fmt.Errorf("avvio di debug adapter fallito: %w", err)
	}
	session.command = command
	// Il debug adapter è un figlio gestito: dopo un crash lo sweep dell'avvio
	// successivo lo ritrova e lo termina (internal/ide/process/managed.go).
	process.RegisterManagedChild(command.Process.Pid, filepath.Base(launch.Spec.Executable))
	m.mu.Lock()
	m.sessions[session.info.ID] = session
	m.mu.Unlock()
	m.publishState(session)
	// Copia presa prima di avviare la goroutine che aggiorna lo stato: leggerla dopo sarebbe un data race.
	info := session.info
	if launch.Spec.Address != "" {
		go m.readProcessOutput(session, stdout, nil)
		go m.waitAdapter(session)
		go m.connect(session, launch, launch.Spec.Address)
	} else if launch.Spec.Transport == Stdio {
		stream := &stdioStream{Reader: stdout, Writer: stdin, reader: stdout, writer: stdin}
		go m.readProcessOutput(session, stderr, nil)
		go m.waitAdapter(session)
		go m.connectStream(session, launch, stream, stream)
	} else {
		go m.run(session, launch, stdout)
	}
	keepEndpoint = true
	return info, nil
}

// Stop termina la sessione di debug indicata.
func (m *DebugManager) Stop(id DebugSessionID) error {
	session, err := m.get(id)
	if err != nil {
		return nil
	}
	m.terminate(session, "")
	return nil
}

// StopSession termina tutte le sessioni di debug di un progetto.
func (m *DebugManager) StopSession(sessionID SessionID) {
	for _, session := range m.list(sessionID) {
		m.terminate(session, "")
	}
	m.mu.Lock()
	delete(m.breakpoints, sessionID)
	delete(m.functions, sessionID)
	delete(m.exceptions, sessionID)
	m.mu.Unlock()
}

func (m *DebugManager) list(sessionID SessionID) []*debugger {
	m.mu.Lock()
	defer m.mu.Unlock()
	sessions := make([]*debugger, 0, len(m.sessions))
	for _, session := range m.sessions {
		if sessionID == "" || session.info.SessionID == sessionID {
			sessions = append(sessions, session)
		}
	}
	return sessions
}

// Active restituisce le sessioni di debug in corso del progetto.
func (m *DebugManager) Active(sessionID SessionID) []DebugSessionInfo {
	sessions := m.list(sessionID)
	result := make([]DebugSessionInfo, 0, len(sessions))
	for _, session := range sessions {
		session.mu.Lock()
		result = append(result, session.info)
		session.mu.Unlock()
	}
	sort.Slice(result, func(left, right int) bool { return result[left].StartedAt.Before(result[right].StartedAt) })
	return result
}

// Shutdown termina tutte le sessioni di debug.
func (m *DebugManager) Shutdown() {
	for _, session := range m.list("") {
		m.terminate(session, "")
	}
}

func newID(prefix string) string {
	random := make([]byte, 12)
	if _, err := rand.Read(random); err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	return prefix + "-" + hex.EncodeToString(random)
}

func relativeWithin(root, path string) string {
	relative, err := filepath.Rel(root, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return ""
	}
	return relative
}
