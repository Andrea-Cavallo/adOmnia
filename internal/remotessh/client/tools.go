package client

import (
	"context"
	"encoding/json/v2"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh"
)

const connectionLost = "The connection to the server was lost before this finished."

// noteWork follows runs and downloads on the server, so a lost connection can end them on the desktop.
func (s *remoteSession) noteWork(kind, remoteID string, payload any) {
	state, _ := payload.(map[string]any)
	status, _ := state["status"].(string)
	switch kind {
	case "tests.updated":
		if status == "running" {
			// The desktop has the results already: only the end of the run is missing.
			state = maps.Clone(state)
			state["results"], state["partial"] = []any{}, true
			s.work["tests:"+remoteID] = remoteWork{kind: kind, remoteID: remoteID, state: state}
			return
		}
		delete(s.work, "tests:"+remoteID)
	case "run.started", "toolchain.install.progress":
		if status == "running" || status == "downloading" || status == "extracting" {
			s.work[remoteID] = remoteWork{kind: kind, remoteID: remoteID, state: state, since: time.Now()}
			return
		}
		delete(s.work, remoteID)
	case "run.finished":
		delete(s.work, remoteID)
	case "debug.state":
		if state["state"] == "terminated" {
			delete(s.work, remoteID)
			return
		}
		s.work[remoteID] = remoteWork{kind: kind, remoteID: remoteID, state: state}
	}
}

// endWork builds the closing events of the work that stopped with the helper.
func (s *remoteSession) endWork(sessionID string) []map[string]any {
	events := make([]map[string]any, 0, len(s.work))
	for _, work := range s.work {
		id := work.remoteID
		now := time.Now().UTC()
		payload := maps.Clone(work.state)
		payload["sessionId"], payload["status"] = sessionID, "failed"
		kind := work.kind
		switch kind {
		case "run.started":
			kind, id = "run.finished", sessionID+"~"+id
			payload["id"], payload["error"], payload["finishedAt"] = id, connectionLost, now
			payload["durationMillis"] = time.Since(work.since).Milliseconds()
		case "tests.updated":
			id = sessionID + "~" + id
			payload["runId"], payload["diagnostics"], payload["finishedAt"] = id, connectionLost, now
		case "debug.state":
			id = sessionID + "~" + id
			payload["id"], payload["state"], payload["error"] = id, "terminated", connectionLost
		default:
			payload["message"] = connectionLost
		}
		events = append(events, map[string]any{"version": 1, "type": kind, "sessionId": sessionID, "resourceId": id, "sequence": 0, "timestamp": now, "payload": payload})
	}
	clear(s.work)
	return events
}

// ServerTools detects the tools on the server of a remote session.
func (m *Manager) ServerTools(ctx context.Context, sessionID string) (remotessh.ServerTools, error) {
	id, session, err := m.remote(sessionID)
	if err != nil {
		return remotessh.ServerTools{}, err
	}
	raw, err := m.call(ctx, id, "DetectServerTools", session.remoteID)
	if err != nil {
		return remotessh.ServerTools{}, err
	}
	var tools remotessh.ServerTools
	return tools, json.Unmarshal(raw, &tools)
}

// SetServerTool chooses the binary of a tool for this host ("" = automatic), in all its open folders. A path
// that does not work on the server is refused and the previous choice stays.
func (m *Manager) SetServerTool(ctx context.Context, sessionID, tool, path string) (remotessh.ServerTools, error) {
	id, _, err := m.remote(sessionID)
	if err != nil {
		return remotessh.ServerTools{}, err
	}
	previous, err := m.toolOverrides(id)
	if err != nil {
		return remotessh.ServerTools{}, err
	}
	next := maps.Clone(previous)
	if path = strings.TrimSpace(path); path == "" {
		delete(next, tool)
	} else {
		next[tool] = path
	}
	apply := func(overrides map[string]string) error {
		for _, remoteID := range m.trustedSessions(id) {
			if _, err := m.call(ctx, id, "ConfigureServerTools", remoteID, overrides); err != nil {
				return err
			}
		}
		return nil
	}
	if err := apply(next); err != nil {
		return remotessh.ServerTools{}, err
	}
	tools, err := m.ServerTools(ctx, sessionID)
	if err != nil {
		return remotessh.ServerTools{}, err
	}
	for _, found := range tools.Tools {
		if found.Name == tool && path != "" && !found.Available {
			if err := apply(previous); err != nil {
				return remotessh.ServerTools{}, err
			}
			return remotessh.ServerTools{}, &Error{Code: CodeInvalidTool, Message: found.Error}
		}
	}
	if m.Store != nil {
		return tools, m.Store.SetToolOverrides(id, next)
	}
	return tools, nil
}

// pushTools sends the saved overrides to a session just trusted on the helper.
func (m *Manager) pushTools(ctx context.Context, id, remoteID string) error {
	overrides, err := m.toolOverrides(id)
	if err != nil || len(overrides) == 0 {
		return err
	}
	_, err = m.call(ctx, id, "ConfigureServerTools", remoteID, overrides)
	return err
}

func (m *Manager) toolOverrides(id string) (map[string]string, error) {
	if m.Store == nil {
		return map[string]string{}, nil
	}
	return m.Store.ToolOverrides(id)
}

func (m *Manager) trustedSessions(id string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []string
	if current := m.conns[id]; current != nil {
		for _, session := range current.sessions {
			if session.trusted {
				ids = append(ids, session.remoteID)
			}
		}
	}
	slices.Sort(ids)
	return ids
}

// remote finds an open remote session by its desktop id.
func (m *Manager) remote(sessionID string) (string, *remoteSession, error) {
	id, ok := ConnectionOf(sessionID)
	if !ok {
		return "", nil, &Error{Code: CodeUnsupported, Message: "Not a remote session."}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if current := m.conns[id]; current != nil && current.sessions[sessionID] != nil {
		return id, current.sessions[sessionID], nil
	}
	return "", nil, &Error{Code: CodeDisconnected, Message: "This remote session is closed. Reopen the folder."}
}
