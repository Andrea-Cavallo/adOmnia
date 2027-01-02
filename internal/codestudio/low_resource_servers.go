package codestudio

import (
	"sync"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

// lowResourceServers keeps Low-Resource Mode for the language servers that take it only while they start. The mode
// belongs to the app and the interface remembers it: here it lives with the session, never in the project's files.
type lowResourceServers struct {
	mu    sync.Mutex
	state map[lowResourceKey]*lowResourceState
}

type lowResourceKey struct {
	session  SessionID
	language string
}

type lowResourceState struct {
	low bool
	// launched is the value each server started with, by the root it serves.
	launched map[string]bool
}

// of needs r.mu.
func (r *lowResourceServers) of(key lowResourceKey) *lowResourceState {
	state := r.state[key]
	if state == nil {
		state = &lowResourceState{launched: map[string]bool{}}
		if r.state == nil {
			r.state = map[lowResourceKey]*lowResourceState{}
		}
		r.state[key] = state
	}
	return state
}

// set stores the value and reports whether a server of the session started with the other one and must restart.
func (r *lowResourceServers) set(key lowResourceKey, low bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	state := r.of(key)
	state.low = low
	for _, launched := range state.launched {
		if launched != low {
			return true
		}
	}
	return false
}

func (r *lowResourceServers) wanted(key lowResourceKey) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	state := r.state[key]
	return state != nil && state.low
}

func (r *lowResourceServers) recordLaunch(key lowResourceKey, root string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	state := r.of(key)
	state.launched[root] = state.low
}

// stopped forgets the servers of a language: the next ones start with the current value.
func (r *lowResourceServers) stopped(key lowResourceKey) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if state := r.state[key]; state != nil {
		clear(state.launched)
	}
}

func (r *lowResourceServers) forgetSession(id SessionID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key := range r.state {
		if key.session == id {
			delete(r.state, key)
		}
	}
}

// apply gives the mode to every server the spec starts, now or later: a resume and a restart after a crash ask the
// same spec again. Languages whose server has nothing to leave out keep their spec.
func (r *lowResourceServers) apply(session Session, adapter any, spec lsp.ServerSpec) lsp.ServerSpec {
	server, ok := adapter.(language.LowResourceServer)
	if !ok || spec.PerUnitSpec == nil {
		return spec
	}
	key := lowResourceKey{session.ID, spec.Language}
	perUnit := spec.PerUnitSpec
	spec.PerUnitSpec = func(root string) (lsp.ServerSpec, error) {
		unit, err := perUnit(root)
		if err != nil {
			return unit, err
		}
		unit = server.LowResourceSpec(unit, session.Project.RealPath, func() bool { return r.wanted(key) })
		options := unit.InitializationOptionsAtLaunch
		unit.InitializationOptionsAtLaunch = func() any {
			// Recorded first: a change in between asks for one restart too many, never for one too few.
			r.recordLaunch(key, root)
			return options()
		}
		return unit, nil
	}
	return spec
}
