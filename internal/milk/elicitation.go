package milk

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/aipolicy"
)

const (
	// A question waits for a person, so it gets far longer than a permission; stopping the turn ends it at once.
	elicitationTimeout = 30 * time.Minute
	// steerMethod is the ACP steering extension: the message joins the running turn instead of queueing behind it.
	steerMethod  = "_session/steering"
	steerTimeout = 15 * time.Second
)

// ErrNoRunningTurn says that the turn ended before the message could join it: send it as a normal prompt.
var ErrNoRunningTurn = errors.New("the turn has just ended; send the message again")

// ElicitationEvent is a question of the agent, shown as a form. Schema is the agent's JSON Schema as it came:
// its key order is the order of the fields, which a Go map would lose.
type ElicitationEvent struct {
	RequestID string            `json:"requestId"`
	SessionID string            `json:"sessionId"`
	Root      string            `json:"root"`
	Message   string            `json:"message"`
	Schema    jsonv1.RawMessage `json:"schema"`
}

type elicitation struct {
	sessionID string
	answer    chan map[string]any
}

// elicit shows the form of elicitation/create in the chat of its project and waits for the answer.
func (h *handler) elicit(ctx context.Context, params jsonv1.RawMessage) (any, error) {
	var request struct {
		SessionID string            `json:"sessionId"`
		Mode      string            `json:"mode"`
		Message   string            `json:"message"`
		Schema    jsonv1.RawMessage `json:"requestedSchema"`
	}
	if json.Unmarshal(params, &request) != nil || (request.Mode != "" && request.Mode != "form") {
		return nil, ErrMethodNotFound // only forms are announced in initialize
	}
	m := h.manager
	requestID := newRequestID()
	question := &elicitation{sessionID: request.SessionID, answer: make(chan map[string]any, 1)}
	m.mu.Lock()
	root := m.rootBySession[request.SessionID]
	if root == "" || m.scopeBySession[request.SessionID] != "" {
		// An agent task runs with nobody watching its chat: the agent goes on without an answer.
		m.mu.Unlock()
		return map[string]any{"action": "decline"}, nil
	}
	m.questions[requestID] = question
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.questions, requestID)
		m.mu.Unlock()
		m.publish("elicitationResolved", map[string]string{"requestId": requestID})
	}()
	m.publish("elicitation", ElicitationEvent{RequestID: requestID, SessionID: request.SessionID, Root: root, Message: request.Message, Schema: request.Schema})

	timeout := time.NewTimer(elicitationTimeout)
	defer timeout.Stop()
	select {
	case answer := <-question.answer:
		return answer, nil
	case <-ctx.Done():
	case <-timeout.C:
	}
	return map[string]any{"action": "cancel"}, nil
}

// RespondElicitation answers a question: accept carries the form values, decline skips it, anything else cancels.
func (m *Manager) RespondElicitation(requestID, action string, content map[string]any) {
	m.mu.Lock()
	question := m.questions[requestID]
	m.mu.Unlock()
	if question == nil {
		return
	}
	answer := map[string]any{"action": "cancel"}
	switch action {
	case "accept":
		if content == nil {
			content = map[string]any{}
		}
		answer = map[string]any{"action": action, "content": content}
	case "decline":
		answer["action"] = action
	}
	question.send(answer)
}

func (e *elicitation) send(answer map[string]any) {
	select {
	case e.answer <- answer:
	default: // already answered
	}
}

// cancelQuestions closes the open questions of a session whose turn was stopped.
func (m *Manager) cancelQuestions(sessionID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, question := range m.questions {
		if question.sessionID == sessionID {
			question.send(map[string]any{"action": "cancel"})
		}
	}
}

// Steer adds a message to the turn that is running (token), for agents that announce it.
func (m *Manager) Steer(parent context.Context, token, message string) error {
	message = strings.TrimSpace(message)
	if message == "" {
		return errors.New("the message is empty")
	}
	if len(message) > maxPromptBytes {
		return fmt.Errorf("prompt exceeds %d KiB", maxPromptBytes/1024)
	}
	if !m.Status().Capabilities.Steering {
		return fmt.Errorf("%s does not accept messages while it answers", m.agent.Name)
	}
	sessionID, root := m.sessionForToken(token)
	if sessionID == "" {
		return ErrNoRunningTurn
	}
	// The policy can change while a turn runs.
	if !aipolicy.Allows(aipolicy.Load(root), m.agent.Event == "opencode") {
		return errors.New("project AI policy blocks this agent")
	}
	conn, err := m.connection()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(parent, steerTimeout)
	defer cancel()
	var result struct {
		Outcome string `json:"outcome"`
	}
	if err := conn.Call(ctx, steerMethod, map[string]any{
		"sessionId": sessionID,
		"prompt":    []map[string]string{{"type": "text", "text": message}},
		// Without this the agent would start a turn of its own that nobody here follows.
		"_meta": map[string]any{"steering": map[string]string{"idleBehavior": "promptRequired"}},
	}, &result); err != nil {
		return err
	}
	if result.Outcome == "promptRequired" {
		return ErrNoRunningTurn
	}
	return nil
}

func (m *Manager) sessionForToken(token string) (sessionID, root string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, running := range m.turns {
		if token != "" && running == token {
			return id, m.rootBySession[id]
		}
	}
	return "", ""
}
