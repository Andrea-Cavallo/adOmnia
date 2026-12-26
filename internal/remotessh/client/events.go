package client

import (
	"context"
	"encoding/json/v2"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
)

// eventPayloads are the events of a remote session other desktop services follow, with their local type.
var eventPayloads = map[string]func([]byte) (any, error){
	"run.started": decode[codestudio.Execution], "run.finished": decode[codestudio.Execution],
	"run.output":  decode[codestudio.ProcessOutput],
	"debug.state": decode[codestudio.DebugSessionInfo], "debug.output": decode[codestudio.DebugOutput],
	"document.saved": decode[codestudio.Document],
}

func decode[T any](raw []byte) (any, error) {
	var value T
	err := json.Unmarshal(raw, &value)
	return value, err
}

// ServiceEvent turns an emitted "code-studio:event" into the event a local project would send; false for the
// events no desktop service follows. The process id is dropped: it belongs to the server.
func ServiceEvent(payload any) (codestudio.EventEnvelope, bool) {
	event, _ := payload.(map[string]any)
	kind, _ := event["type"].(string)
	sessionID, _ := event["sessionId"].(string)
	out := codestudio.EventEnvelope{Type: kind, SessionID: codestudio.SessionID(sessionID)}
	if kind == "session.closed" {
		return out, true
	}
	read := eventPayloads[kind]
	if read == nil {
		return out, false
	}
	raw, err := json.Marshal(event["payload"])
	if err != nil {
		return out, false
	}
	out.Payload, err = read(raw)
	if execution, ok := out.Payload.(codestudio.Execution); ok {
		execution.PID = 0
		out.Payload = execution
	}
	return out, err == nil
}

// Call is Invoke with a typed result, for the desktop services that follow a remote session.
func Call[T any](m *Manager, method string, args ...any) (T, error) {
	var out T
	ctx, cancel := context.WithTimeout(context.Background(), InvokeTimeout(method))
	defer cancel()
	// The arguments take the shape they have when the frontend sends them.
	raw, err := json.Marshal(args)
	if err != nil {
		return out, err
	}
	var plain []any
	if err := json.Unmarshal(raw, &plain); err != nil {
		return out, err
	}
	result, err := m.Invoke(ctx, method, plain)
	if err != nil {
		return out, err
	}
	if raw, err = json.Marshal(result); err != nil {
		return out, err
	}
	return out, json.Unmarshal(raw, &out)
}

// SessionRoot is the folder of a remote session on its server, "" when the session is closed.
func (m *Manager) SessionRoot(sessionID string) string {
	id, _ := ConnectionOf(sessionID)
	m.mu.Lock()
	defer m.mu.Unlock()
	if current := m.conns[id]; current != nil && current.sessions[sessionID] != nil {
		return current.sessions[sessionID].root
	}
	return ""
}

// LocalPort is the local end of the tunnel to a port of the server, 0 while it is not forwarded.
func (m *Manager) LocalPort(sessionID string, remotePort int) int {
	id, _ := ConnectionOf(sessionID)
	if tunnel := m.findTunnel(id, sessionID, remotePort); tunnel != nil {
		return tunnel.LocalPort
	}
	return 0
}
