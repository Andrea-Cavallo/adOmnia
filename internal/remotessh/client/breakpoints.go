package client

import (
	"context"
	"maps"
)

// savedBreakpoints are the breakpoints of a remote folder as the editor sent them. The helper keeps them in
// memory, so the desktop saves them and gives them to every new helper session.
type savedBreakpoints struct {
	Files      map[string]any `json:"files,omitempty"` // by relative path
	Functions  any            `json:"functions,omitzero"`
	Exceptions any            `json:"exceptions,omitzero"`
}

// noteBreakpoints records a change the helper accepted. It returns false for the other calls.
func (s *remoteSession) noteBreakpoints(method string, args []any) bool {
	switch {
	case method == "SetBreakpoints" && len(args) > 2:
		path, _ := args[1].(string)
		files := maps.Clone(s.breakpoints.Files)
		if files == nil {
			files = map[string]any{}
		}
		if list, _ := args[2].([]any); len(list) == 0 {
			delete(files, path)
		} else {
			files[path] = list
		}
		s.breakpoints.Files = files
	case method == "SetFunctionBreakpoints" && len(args) > 1:
		s.breakpoints.Functions = args[1]
	case method == "SetExceptionBreakpoints" && len(args) > 1:
		s.breakpoints.Exceptions = args[1]
	default:
		return false
	}
	return true
}

// restoreBreakpoints gives them to a new helper session; the file of one may be gone, and the others still count.
func (m *Manager) restoreBreakpoints(ctx context.Context, id string, session *remoteSession) {
	m.mu.Lock()
	saved := session.breakpoints
	m.mu.Unlock()
	restore := func(what, method string, args ...any) {
		if _, err := m.call(ctx, id, method, append([]any{session.remoteID}, args...)...); err != nil {
			m.log(id, "breakpoints of "+what+" not restored: "+err.Error())
		}
	}
	for path, list := range saved.Files {
		restore(path, "SetBreakpoints", path, list)
	}
	if saved.Functions != nil {
		restore("functions", "SetFunctionBreakpoints", saved.Functions)
	}
	if saved.Exceptions != nil {
		restore("exceptions", "SetExceptionBreakpoints", saved.Exceptions)
	}
}
