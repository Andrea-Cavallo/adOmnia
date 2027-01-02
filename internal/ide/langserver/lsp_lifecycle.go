package langserver

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	ideprocess "github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

// startState avvia il server di uno stato già identificato (il linguaggio, o una sua unità).
func (m *LSPManager) startState(session Session, state *lspSession, options LanguageServerOptions, reason string) (LanguageServerStatus, error) {
	state.lifecycle.Lock()
	defer state.lifecycle.Unlock()
	state.mu.Lock()
	if state.closed {
		state.mu.Unlock()
		return LanguageServerStatus{}, fmt.Errorf("language server session is closed")
	}
	state.idleEpoch++
	state.suspended = false
	m.activity.Track(lspActivityID(state), "code-studio:"+string(session.ID))
	if state.process != nil || state.launching {
		status := state.status
		state.mu.Unlock()
		m.armIdle(state)
		return status, nil
	}
	state.launching = true
	state.restartEpoch++
	state.options = options
	if options.DiscoversNestedUnits {
		state.folders = nil
	}
	state.stopping = false
	state.status = LanguageServerStatus{SessionID: session.ID, Language: options.Language, State: LanguageServerStarting, Binary: options.Binary, Version: options.Version, Restarts: state.status.Restarts}
	state.mu.Unlock()
	m.publishStatus(state)
	if err := m.launch(state, reason); err != nil {
		m.setState(state, LanguageServerCrashed, err.Error())
		return m.Status(session.ID, options.Language), err
	}
	m.armIdle(state)
	return m.Status(session.ID, options.Language), nil
}

// launch avvia il processo; il chiamante deve aver impostato launching, che viene sempre azzerato.
// reason finisce nel log: spiega perché il server ricarica il workspace.
func (m *LSPManager) launch(state *lspSession, reason string) error {
	defer func() {
		state.mu.Lock()
		state.launching = false
		state.mu.Unlock()
	}()
	state.mu.Lock()
	options := state.options
	root := state.root
	state.mu.Unlock()
	name := options.DisplayName()
	m.traceLaunch(state, reason)
	launchedAt := time.Now()

	command := procutil.Command(options.Binary, options.Arguments...)
	command.Dir = root
	if options.LauncherDir != "" {
		command.Dir = options.LauncherDir
	}
	command.Env = options.Environment
	ideprocess.Configure(command, false)
	stdin, err := command.StdinPipe()
	if err != nil {
		return fmt.Errorf("could not attach stdin of %s: %w", name, err)
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		return fmt.Errorf("could not attach stdout of %s: %w", name, err)
	}
	stderr, err := command.StderrPipe()
	if err != nil {
		return fmt.Errorf("could not attach stderr of %s: %w", name, err)
	}
	if err := command.Start(); err != nil {
		return fmt.Errorf("avvio %s fallito: %w", name, err)
	}
	process := &serverProcess{command: command, stdin: stdin, exited: make(chan struct{})}
	process.conn = lsp.NewConn(stdout, stdin, &lspHandler{manager: m, session: state, process: process})
	// Backpressure: oltre MaxPendingLSPRequests le nuove richieste falliscono
	// subito invece di accumularsi ed esaurire i timeout.
	process.conn.SetURIMapper(options.MapURI)
	process.conn.SetPendingLimit(MaxPendingLSPRequests)
	go process.conn.Run()
	go m.collectStderr(state, process, stderr)
	go m.watch(state, process)

	state.mu.Lock()
	state.process = process
	state.status.PID = command.Process.Pid
	state.startedAt = time.Now()
	state.mu.Unlock()
	// Il server language è un figlio gestito: dopo un crash lo sweep dell'avvio
	// successivo lo ritrova e lo termina (managedchildren.go).
	ideprocess.RegisterManagedChild(command.Process.Pid, filepath.Base(options.Binary))
	m.trace(state, "process started, PID %d (%s)", command.Process.Pid, round(time.Since(launchedAt)))

	ctx, cancel := context.WithTimeout(context.Background(), initializeTimeout)
	defer cancel()
	var initialized initializeResult
	initializeAt := time.Now()
	if err := process.conn.Call(ctx, "initialize", initializeParams(state), &initialized); err != nil {
		m.trace(state, "initialize failed after %s: %v", round(time.Since(initializeAt)), err)
		m.abandon(state, process)
		return fmt.Errorf("inizializzazione %s fallita: %w", name, err)
	}
	m.trace(state, "initialize answered in %s", round(time.Since(initializeAt)))
	features := initialized.Capabilities.features()
	process.syncKind = initialized.Capabilities.syncKind()
	process.capabilities = initialized.Capabilities
	state.mu.Lock()
	state.status.Features = &features
	state.mu.Unlock()
	if err := process.conn.Notify("initialized", map[string]any{}); err != nil {
		m.abandon(state, process)
		return err
	}
	// Da qui i documenti aperti dall'utente vanno al server; quelli aperti durante l'handshake li riapre reopenDocuments.
	m.reopenDocuments(state, process)
	m.trace(state, "ready in %s; the server now loads the workspace in the background (phases below)", round(time.Since(launchedAt)))
	m.noteReady(time.Since(launchedAt))
	m.setState(state, LanguageServerReady, "")
	m.signalMemoryBudget()
	return nil
}

func (m *LSPManager) reopenDocuments(state *lspSession, process *serverProcess) {
	state.documentsMu.Lock()
	defer state.documentsMu.Unlock()
	state.mu.Lock()
	documents := make([]trackedDocument, 0, len(state.documents))
	for _, document := range state.documents {
		documents = append(documents, *document)
	}
	state.synced = process
	state.mu.Unlock()
	for _, document := range documents {
		_ = process.conn.Notify("textDocument/didOpen", map[string]any{"textDocument": lsp.TextDocumentItem{
			URI: document.uri, LanguageID: document.languageID, Version: document.version, Text: document.text,
		}})
	}
}

func (m *LSPManager) collectStderr(state *lspSession, process *serverProcess, stderr io.Reader) {
	scanner := bufio.NewScanner(stderr)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		if !m.isCurrent(state, process) {
			continue
		}
		m.appendLog(state, "stderr: "+scanner.Text())
	}
	if err := scanner.Err(); err != nil && m.isCurrent(state, process) {
		m.appendLog(state, "stderr: "+err.Error())
	}
}

func (m *LSPManager) watch(state *lspSession, process *serverProcess) {
	err := process.command.Wait()
	// exited si chiude solo dopo l'aggiornamento di stato: chi attende Stop vede già lo stato finale.
	defer close(process.exited)
	// Il processo è morto: esce dal registro dei figli gestiti.
	ideprocess.ReleaseManagedChild(process.command.Process.Pid)
	state.mu.Lock()
	if state.process != process {
		state.mu.Unlock()
		return
	}
	state.process = nil
	state.synced = nil
	stopping := state.stopping
	state.status.PID = 0
	state.mu.Unlock()
	if stopping {
		m.setState(state, LanguageServerStopped, "")
		return
	}
	state.mu.Lock()
	reason := state.options.DisplayName() + " stopped unexpectedly"
	state.mu.Unlock()
	if err != nil {
		reason = fmt.Sprintf("%s: %v", reason, err)
	}
	m.appendLog(state, reason)
	m.withdrawDiagnostics(state)
	m.handleCrash(state, reason)
}

func (m *LSPManager) handleCrash(state *lspSession, reason string) {
	state.mu.Lock()
	if state.closed || state.stopping {
		state.mu.Unlock()
		return
	}
	now := time.Now()
	recent := state.crashes[:0]
	for _, crash := range state.crashes {
		if now.Sub(crash) < crashWindow {
			recent = append(recent, crash)
		}
	}
	state.crashes = append(recent, now)
	epoch := state.restartEpoch
	attempt := len(state.crashes)
	state.status.Restarts++
	state.mu.Unlock()
	if attempt > maxCrashRestarts {
		m.setState(state, LanguageServerCrashed, reason+"; automatic restart suspended, use Restart")
		return
	}
	m.setState(state, LanguageServerStarting, reason+"; restarting")
	go func() {
		time.Sleep(time.Duration(1<<(attempt-1)) * time.Second)
		state.lifecycle.Lock()
		defer state.lifecycle.Unlock()
		state.mu.Lock()
		cancelled := state.restartEpoch != epoch || state.closed || state.stopping || state.process != nil || state.launching
		if !cancelled {
			state.launching = true
		}
		state.mu.Unlock()
		if cancelled {
			return
		}
		if err := m.launch(state, launchReasonCrash); err != nil {
			m.handleCrash(state, err.Error())
		} else {
			m.armIdle(state)
		}
	}()
}

func (m *LSPManager) stop(state *lspSession) {
	m.stopState(state, false)
}

func (m *LSPManager) stopState(state *lspSession, closeSession bool) {
	state.lifecycle.Lock()
	defer state.lifecycle.Unlock()
	state.mu.Lock()
	state.closed = state.closed || closeSession
	state.stopping = true
	state.stopSearches()
	state.suspended = false
	state.userInitiated = false
	m.activity.Forget(lspActivityID(state))
	state.idleEpoch++
	state.mu.Unlock()
	m.stopLocked(state)
}

func (m *LSPManager) stopLocked(state *lspSession) {
	state.mu.Lock()
	state.stopping = true
	state.restartEpoch++
	process, pid := state.process, state.status.PID
	state.mu.Unlock()
	if process == nil {
		m.setState(state, LanguageServerStopped, "")
		return
	}
	stoppingAt := time.Now()
	m.trace(state, "stopping PID %d", pid)
	defer func() {
		select {
		case <-process.exited:
			m.trace(state, "stopped in %s", round(time.Since(stoppingAt)))
		default:
		}
	}()
	// A server that stops reading stdin can block even a notification write.
	// Closing stdin below releases the protocol writer when the grace period ends.
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	graceful := make(chan struct{})
	go func() {
		defer close(graceful)
		_ = process.conn.Call(ctx, "shutdown", nil, nil)
		_ = process.conn.Notify("exit", nil)
	}()
	select {
	case <-graceful:
	case <-ctx.Done():
	}
	_ = process.stdin.Close()
	select {
	case <-process.exited:
	case <-time.After(shutdownTimeout):
		m.trace(state, "no exit %s after shutdown (server busy): forcing termination", shutdownTimeout)
		// Il server può uscire da solo mentre lo si termina: "processo non trovato" non è un errore.
		if err := terminateProcessTree(process.command); err != nil && !processExited(process) {
			m.appendLog(state, fmt.Sprintf("process tree termination failed: %v", err))
			if process.command.Process != nil {
				if killErr := process.command.Process.Kill(); killErr != nil {
					m.appendLog(state, fmt.Sprintf("direct process termination failed: %v", killErr))
				}
			}
		}
		select {
		case <-process.exited:
		case <-time.After(shutdownTimeout):
			// Keep the process and registry entry until watch's Wait confirms exit.
			message := "language server did not exit after forced termination"
			m.appendLog(state, message)
			m.setState(state, LanguageServerCrashed, message)
		}
	}
}

// processExited dice se il processo è già uscito, lasciando a Wait un attimo per accorgersene.
func processExited(process *serverProcess) bool {
	select {
	case <-process.exited:
		return true
	case <-time.After(exitNoticeDelay):
		return false
	}
}

// abandon stacca il processo dalla sessione prima di terminarlo, così il watcher non lo tratta come crash.
func (m *LSPManager) abandon(state *lspSession, process *serverProcess) {
	state.mu.Lock()
	if state.process == process {
		state.process = nil
		state.synced = nil
		state.status.PID = 0
	}
	state.mu.Unlock()
	_ = process.stdin.Close()
	_ = terminateProcessTree(process.command)
}

func (m *LSPManager) isCurrent(state *lspSession, process *serverProcess) bool {
	state.mu.Lock()
	defer state.mu.Unlock()
	return state.process == process
}

func (m *LSPManager) setState(state *lspSession, value LanguageServerState, message string) {
	state.mu.Lock()
	if value == LanguageServerStopped || value == LanguageServerCrashed {
		state.diagnosticSignatures = nil
	}
	state.status.State = value
	state.status.Error = message
	state.mu.Unlock()
	m.publishStatus(state)
}

func (m *LSPManager) publishStatus(state *lspSession) {
	status := aggregateStatus(state.id, state.language, m.statesOf(state.id, state.language))
	m.publish("lsp.status", status.SessionID, string(status.SessionID), status)
}

func (m *LSPManager) appendLog(state *lspSession, line string) {
	stamped := time.Now().Format("15:04:05.000") + " " + strings.TrimRight(line, "\r\n")
	state.mu.Lock()
	state.log = append(state.log, stamped)
	if overflow := len(state.log) - maxLanguageServerLog; overflow > 0 {
		state.log = append([]string(nil), state.log[overflow:]...)
	}
	state.mu.Unlock()
}
