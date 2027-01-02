package dap

import (
	"context"
	"encoding/json/v2"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
)

func (m *DebugManager) readEvents(session *debugger, client *Client, initialized chan<- struct{}) {
	m.readConnectionEvents(session, client, initialized, nil)
}

// readConnectionEvents legge gli eventi di una connessione (principale o figlia). Una figlia che si
// ferma diventa la connessione attiva e i suoi comandi dell'adapter restano quelli della figlia; la
// sua fine non chiude la sessione locale, che ha ancora la connessione principale.
func (m *DebugManager) readConnectionEvents(session *debugger, client *Client, initialized chan<- struct{}, child *childSession) {
	signalled := false
	for event := range client.Events() {
		if m.isClosed(session) {
			continue
		}
		switch event.Event {
		case "initialized":
			if !signalled {
				signalled = true
				close(initialized)
			}
		case "process":
			m.programStarted(session, event.Body, child)
		case "stopped":
			var body struct {
				Reason   string `json:"reason"`
				ThreadID int    `json:"threadId"`
			}
			_ = json.Unmarshal(event.Body, &body)
			if child != nil {
				session.mu.Lock()
				session.active = child
				session.mu.Unlock()
			}
			// Il Java Debug Server riporta "function breakpoint" anche per i breakpoint di riga: senza funzioni impostate è una riga.
			if _, projectID := session.identity(); body.Reason == "function breakpoint" && len(m.functionsFor(projectID).Functions) == 0 {
				body.Reason = "breakpoint"
			}
			session.mu.Lock()
			session.info.State, session.info.StopReason, session.info.ThreadID = DebugStopped, body.Reason, body.ThreadID
			finished := session.runTo
			session.runTo = nil
			session.mu.Unlock()
			m.publishState(session)
			if finished != nil {
				// Fuori dal ciclo degli eventi: la risposta di setBreakpoints passa da qui.
				go m.resendFile(session, finished.path)
			}
		case "continued":
			if child != nil && !m.isActiveChild(session, child) {
				continue
			}
			session.mu.Lock()
			session.info.State, session.info.StopReason = DebugRunning, ""
			session.mu.Unlock()
			m.publishState(session)
		case "output":
			var body struct {
				Category string `json:"category"`
				Output   string `json:"output"`
			}
			_ = json.Unmarshal(event.Body, &body)
			if body.Category == "" {
				body.Category = "console"
			}
			m.output(session, body.Category, body.Output)
		case "terminated", "exited":
			if child != nil {
				m.dropChild(session, child)
				return
			}
			go m.terminate(session, "")
		}
	}
	if child != nil {
		m.dropChild(session, child)
		return
	}
	// Connessione chiusa dall'altra parte (es. server remoto fermato): la sessione finisce.
	go m.terminate(session, "")
}

// isActiveChild dice se la connessione indicata è quella che controlla il programma fermo.
func (m *DebugManager) isActiveChild(session *debugger, child *childSession) bool {
	session.mu.Lock()
	defer session.mu.Unlock()
	return session.active == child
}

// dropChild toglie una connessione figlia conclusa: la sessione resta viva sulla connessione
// principale (js-debug manda lì "terminated" quando il programma finisce davvero).
func (m *DebugManager) dropChild(session *debugger, child *childSession) {
	session.mu.Lock()
	for index, candidate := range session.children {
		if candidate == child {
			session.children = append(session.children[:index], session.children[index+1:]...)
			break
		}
	}
	if session.active == child {
		session.active = nil
	}
	session.mu.Unlock()
	_ = child.conn.Close()
}

func (m *DebugManager) output(session *debugger, category, text string) {
	if text == "" || m.isClosed(session) {
		return
	}
	id, sessionID := session.identity()
	m.publish("debug.output", sessionID, string(id), DebugOutput{DebugID: id, Category: category, Text: text})
}

// identity restituisce gli identificativi, immutabili dopo la creazione ma letti sotto lock per coerenza.
func (session *debugger) identity() (DebugSessionID, SessionID) {
	session.mu.Lock()
	defer session.mu.Unlock()
	return session.info.ID, session.info.SessionID
}

func (m *DebugManager) isClosed(session *debugger) bool {
	session.mu.Lock()
	defer session.mu.Unlock()
	return session.closed
}

func (m *DebugManager) publishState(session *debugger) {
	session.mu.Lock()
	info := session.info
	session.mu.Unlock()
	m.publish("debug.state", info.SessionID, string(info.ID), info)
}

// terminate chiude connessione, adapter e programma debuggato; è idempotente e scarta gli eventi successivi.
func (m *DebugManager) terminate(session *debugger, reason string) {
	session.mu.Lock()
	if session.closed {
		session.mu.Unlock()
		return
	}
	session.closed = true
	session.info.State = DebugTerminated
	if reason != "" {
		session.info.Error = reason
	}
	client, conn, command, info, detach := session.client, session.conn, session.command, session.info, session.detach
	children := session.children
	session.children, session.active = nil, nil
	active := client
	if len(children) > 0 && children[0].client != nil {
		// Il target vive sulla connessione figlia: è lei che deve chiudere il programma.
		active = children[0].client
	}
	session.mu.Unlock()
	if session.spec.Cleanup != nil {
		defer session.spec.Cleanup()
	}
	// debug adapter termina il programma debuggato solo se gli si lascia completare disconnect: prima la
	// richiesta, poi l'attesa della sua uscita, e solo alla fine la chiusura forzata dell'albero.
	if active != nil && detach && session.spec.ResumeBeforeDetach {
		m.releaseBeforeDetach(session, active)
	}
	if active != nil {
		ctx, cancel := context.WithTimeout(context.Background(), debugDisconnectTimeout)
		_ = active.Call(ctx, "disconnect", map[string]any{"terminateDebuggee": !detach}, nil)
		cancel()
	}
	for _, child := range children {
		_ = child.conn.Close()
	}
	if conn != nil {
		_ = conn.Close()
	}
	if command != nil && command.Process != nil {
		select {
		case <-session.exited:
		case <-time.After(debugDisconnectTimeout):
		}
		_ = process.TerminateTree(command)
		process.ReleaseManagedChild(command.Process.Pid)
	}
	m.mu.Lock()
	delete(m.sessions, info.ID)
	m.mu.Unlock()
	m.publish("debug.state", info.SessionID, string(info.ID), info)
}

// releaseBeforeDetach lascia il programma libero prima del distacco: prima toglie i breakpoint (un nuovo
// messaggio non si fermerebbe più su un breakpoint rimasto registrato), poi riprende tutto (continue, threadId 0).
// Best effort: l'adapter è già in chiusura, un errore qui non cambia l'esito.
func (m *DebugManager) releaseBeforeDetach(session *debugger, client *Client) {
	_, projectID := session.identity()
	for path := range m.breakpointsFor(projectID) {
		if session.spec.AcceptsSource == nil || session.spec.AcceptsSource(path) {
			m.sendBreakpointsTo(client, path, nil, 0)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), debugDisconnectTimeout)
	defer cancel()
	_ = client.Call(ctx, "continue", map[string]any{"threadId": 0}, nil)
}

// programStarted takes the pid of the debugged program from the "process" event. Behind npm the program is the
// node process of the child connection; any other later process was started by the program itself. The pid of a
// server adOmnia did not start may belong to another computer.
func (m *DebugManager) programStarted(session *debugger, data []byte, child *childSession) {
	body := struct {
		PID   int  `json:"systemProcessId"`
		Local bool `json:"isLocalProcess"`
	}{Local: true}
	_ = json.Unmarshal(data, &body)
	session.mu.Lock()
	if body.PID <= 0 || !body.Local || session.command == nil || (session.info.PID != 0 && child == nil) {
		session.mu.Unlock()
		return
	}
	session.info.PID = body.PID
	running := session.info.State == DebugRunning
	session.mu.Unlock()
	// Before the start and during a pause the next state carries it: a repeated pause would look like a new one.
	if running {
		m.publishState(session)
	}
}
