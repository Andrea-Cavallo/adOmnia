package agentspace

import (
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

const maxActivities = 200

// Activity is one adOmnia tool call of an agent, as its MCP server reports it.
type Activity struct {
	ID         string         `json:"id"`
	SessionID  string         `json:"sessionId"`
	ProjectID  string         `json:"projectId"`
	AgentID    string         `json:"agentId"`
	AgentName  string         `json:"agentName"`
	Workspace  string         `json:"workspace"`
	Tool       string         `json:"tool"`
	Phase      string         `json:"phase"` // connected, started, finished, failed, disconnected
	Arguments  map[string]any `json:"arguments"`
	Result     string         `json:"result"`
	StartedAt  time.Time      `json:"startedAt"`
	ReceivedAt time.Time      `json:"receivedAt"`
	DurationMs int64          `json:"durationMs"`
}

// ReportedActivity is what `adomnia mcp --agent=<session>.<agent>` sends over the desktop bridge.
type ReportedActivity struct {
	Agent      string         `json:"agent"`
	ID         string         `json:"id"`
	Workspace  string         `json:"workspace"`
	Tool       string         `json:"tool"`
	Phase      string         `json:"phase"`
	Arguments  map[string]any `json:"arguments"`
	Result     string         `json:"result"`
	StartedAt  time.Time      `json:"startedAt"`
	DurationMs int64          `json:"durationMs"`
}

// Record keeps a reported event, without secrets, if it comes from an agent running now.
func (m *Manager) Record(reported ReportedActivity) (Activity, error) {
	sessionID, agentID, _ := strings.Cut(reported.Agent, ".")
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.live[sessionID][agentID] == nil {
		return Activity{}, errors.New("this agent is not running in adOmnia")
	}
	session, err := load[Session](sessionPrefix + sessionID)
	if err != nil {
		return Activity{}, err
	}
	index := indexOf(session.Agents, agentID)
	if index < 0 {
		return Activity{}, errNotFound
	}
	activity := Activity{
		ID: reported.ID, SessionID: sessionID, ProjectID: session.ProjectID, AgentID: agentID, AgentName: session.Agents[index].Name,
		Workspace: reported.Workspace, Tool: reported.Tool, Phase: reported.Phase, Arguments: redactArguments(reported.Arguments),
		Result: redactText(reported.Result), StartedAt: reported.StartedAt, ReceivedAt: time.Now().UTC(), DurationMs: reported.DurationMs,
	}
	list := m.activities[sessionID]
	if at := slices.IndexFunc(list, func(known Activity) bool { return known.ID == activity.ID }); at >= 0 {
		list[at] = activity
	} else {
		list = append(list, activity)
	}
	if len(list) > maxActivities {
		list = slices.Clone(list[len(list)-maxActivities:])
	}
	m.activities[sessionID] = list
	return activity, nil
}

func redactArguments(arguments map[string]any) map[string]any {
	redacted := map[string]any{}
	raw, err := json.Marshal(arguments)
	if err != nil {
		return redacted
	}
	if json.Unmarshal([]byte(storage.RedactValueForExport(raw)), &redacted) != nil {
		return map[string]any{}
	}
	return redacted
}

// Activities returns what the agents of a session did in this run of the app, oldest first: a view that
// opens late, or was disconnected, aligns on it.
func (m *Manager) Activities(sessionID string) []Activity {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Activity{}, m.activities[sessionID]...)
}
