package langserver

import (
	"context"
	"errors"
	"fmt"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

// Answers of a server that is loading or whose sources changed meanwhile: asking again works.
const (
	codeContentModified = -32801
	codeServerCancelled = -32802
)

const notOnMacroMessage = "Place the cursor on a macro call."

// MacroExpansion is the code a macro call expands to. Expansion is empty when the macro expands to nothing.
type MacroExpansion struct {
	Name      string `json:"name"`
	Expansion string `json:"expansion"`
}

// ExpandMacro asks the document's server what the macro call at the position expands to. A missing expansion is
// an error whose text tells the user why: no macro there, a project setting, or a server still loading.
func (m *LSPManager) ExpandMacro(ctx context.Context, sessionID SessionID, documentID DocumentID, line, column int) (MacroExpansion, error) {
	document, process, err := m.snapshot(sessionID, documentID)
	if err != nil {
		return MacroExpansion{}, err
	}
	state, ok := m.forDocument(sessionID, documentID)
	if !ok {
		return MacroExpansion{}, fmt.Errorf("document no longer synchronized with a language server")
	}
	state.mu.Lock()
	spec := state.options
	state.mu.Unlock()
	if spec.MacroExpansionMethod == "" {
		return MacroExpansion{}, fmt.Errorf("%s cannot expand macros", spec.DisplayName())
	}
	ctx, cancel := withRequestTimeout(ctx)
	defer cancel()
	var answer *MacroExpansion
	if err := process.conn.Call(ctx, spec.MacroExpansionMethod, positionParams(document, line, column), &answer); err != nil {
		if refused, ok := errors.AsType[*lsp.ResponseError](err); ok && (refused.Code == codeContentModified || refused.Code == codeServerCancelled) {
			return MacroExpansion{}, fmt.Errorf("%s is still loading the project: try again in a moment", spec.DisplayName())
		}
		return MacroExpansion{}, err
	}
	if answer == nil {
		return MacroExpansion{}, errors.New(missingExpansionMessage(state, spec))
	}
	if answer.Expansion == "" {
		return *answer, nil
	}
	if reason := expansionRefusal(spec, answer.Expansion); reason != "" {
		return MacroExpansion{}, errors.New(reason)
	}
	return *answer, nil
}

// missingExpansionMessage explains a server that found no macro: it may also not know it yet, or not be allowed to.
func missingExpansionMessage(state *lspSession, spec lsp.ServerSpec) string {
	message := notOnMacroMessage
	if phase := state.openPhase(); phase != "" {
		message += fmt.Sprintf(" %s is still working (%s), so the macro may not be known yet: try again when it finishes.", spec.DisplayName(), phase)
	}
	if reason := expansionRefusal(spec, ""); reason != "" {
		message += " " + reason
	}
	return message
}

func expansionRefusal(spec lsp.ServerSpec, expansion string) string {
	if spec.MacroExpansionRefusal == nil {
		return ""
	}
	return spec.MacroExpansionRefusal(expansion)
}

// openPhase is the title of the oldest $/progress phase the running server has not finished, "" when it is idle.
// Phases left open by a process that died are older than the current start and do not count.
func (s *lspSession) openPhase() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var oldest progressTrace
	for _, phase := range s.progress {
		if phase.started.Before(s.startedAt) {
			continue
		}
		if oldest.started.IsZero() || phase.started.Before(oldest.started) {
			oldest = phase
		}
	}
	return oldest.title
}
