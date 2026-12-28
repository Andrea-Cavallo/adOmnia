package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/agentcontrol"
	"github.com/Andrea-Cavallo/adOmnia/internal/loadtest"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// Agent operations on the whole app (the app lane of the desktop bridge, `adomnia mcp` tools):
// an external agent prepares Broker Studio connections and runs load tests the user watches live.

const (
	// EventBrokerAgentDraft carries a Broker Studio connection prepared by an agent; save=true stores it.
	EventBrokerAgentDraft = "broker:agent-draft"
	// EventLoadTestAgentStarted opens the Performance Lab on a run an agent started.
	EventLoadTestAgentStarted = "loadtest:agent-started"
	// EventWorkspaceAgentImport carries collections, environments and flows an agent imports.
	EventWorkspaceAgentImport = "workspace:agent-import"
	// EventDatabaseAgentDraft adds a Database Studio connection (never with a password) and opens it.
	EventDatabaseAgentDraft = "database:agent-draft"
	// EventCollectionsAgentUpsert creates or replaces one request in the app's collections.
	EventCollectionsAgentUpsert = "collections:agent-upsert"
	// EventAgentOpenView shows a module, by its name in agentcontrol.AppViews.
	EventAgentOpenView = "app:agent-open-view"
	maxAgentRunResults = 20
)

// agentRunResults remembers the last finished runs, oldest dropped first.
type agentRunResults struct {
	mu    sync.Mutex
	order []string
	byID  map[string]loadtest.Finished
}

func (r *agentRunResults) put(finished loadtest.Finished) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byID == nil {
		r.byID = map[string]loadtest.Finished{}
	}
	if _, known := r.byID[finished.RunID]; !known {
		r.order = append(r.order, finished.RunID)
	}
	r.byID[finished.RunID] = finished
	for len(r.order) > maxAgentRunResults {
		delete(r.byID, r.order[0])
		r.order = r.order[1:]
	}
}

func (r *agentRunResults) get(id string) (loadtest.Finished, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	finished, ok := r.byID[id]
	return finished, ok
}

type agentLoadTestStart struct {
	Scenario loadtest.Scenario `json:"scenario"`
}

type agentOpenView struct {
	View string `json:"view"`
}

type agentRunRef struct {
	RunID string `json:"runId"`
}

// brokerAgentDraft is what the agent sends; the renderer validates it again and stores secrets through
// the Vault, as for a connection typed by hand.
type brokerAgentDraft struct {
	Name     string           `json:"name"`
	Protocol string           `json:"protocol"`
	Config   map[string]any   `json:"config"`
	Topics   []map[string]any `json:"topics,omitempty"`
	Save     bool             `json:"save"`
}

// workspaceAgentImport is what app_import_workspace sends (already normalized by the MCP server);
// the renderer merges it into the stores, as Workspace → Import does.
type workspaceAgentImport struct {
	Collections         []map[string]any `json:"collections"`
	Environments        []map[string]any `json:"environments"`
	ActiveEnvID         string           `json:"activeEnvId"`
	Flows               []map[string]any `json:"flows"`
	ReplaceEnvironments bool             `json:"replaceEnvironments"`
}

func (w workspaceAgentImport) validate() error {
	if len(w.Collections) == 0 && len(w.Environments) == 0 && len(w.Flows) == 0 {
		return errors.New("nothing to import")
	}
	if w.ReplaceEnvironments && len(w.Environments) == 0 {
		return errors.New("replaceEnvironments needs at least one environment")
	}
	for _, env := range w.Environments {
		if name, _ := env["name"].(string); strings.TrimSpace(name) == "" {
			return errors.New("every environment needs a name")
		}
		if _, ok := env["variables"].([]any); !ok {
			return errors.New("environment variables must be an array")
		}
	}
	return nil
}

// databaseAgentDraft is a connection without credentials: the user types the password in Database Studio.
type databaseAgentDraft struct {
	Name     string `json:"name"`
	Driver   string `json:"driver"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Database string `json:"database"`
	User     string `json:"user"`
}

func (d databaseAgentDraft) validate() error {
	if strings.TrimSpace(d.Name) == "" || strings.TrimSpace(d.Driver) == "" {
		return errors.New("name and driver are required")
	}
	if d.Port < 0 || d.Port > 65535 {
		return errors.New("port must be between 0 and 65535")
	}
	return nil
}

type collectionsAgentUpsert struct {
	Collection string         `json:"collection"`
	Request    map[string]any `json:"request"`
}

func (u collectionsAgentUpsert) validate() error {
	if strings.TrimSpace(u.Collection) == "" {
		return errors.New("collection is required")
	}
	for _, field := range []string{"name", "method", "url"} {
		if value, _ := u.Request[field].(string); strings.TrimSpace(value) == "" {
			return errors.New("the request needs a " + field)
		}
	}
	return nil
}

func agentAppOperations(desktop *application.App, lt *LoadTest) map[string]agentcontrol.Operation {
	return map[string]agentcontrol.Operation{
		"open_view": agentcontrol.Typed(func(_ context.Context, _ string, args agentOpenView) (any, error) {
			if !slices.Contains(agentcontrol.AppViews, args.View) {
				return nil, errors.New("unknown view")
			}
			desktop.Event.Emit(EventAgentOpenView, args.View)
			return map[string]any{"shown": args.View}, nil
		}),
		"loadtest_start": agentcontrol.Typed(func(_ context.Context, _ string, args agentLoadTestStart) (any, error) {
			id, err := lt.manager.Start(args.Scenario)
			if err != nil {
				return nil, err
			}
			desktop.Event.Emit(EventLoadTestAgentStarted, map[string]any{"runId": id, "scenario": args.Scenario})
			return map[string]any{"runId": id}, nil
		}),
		"loadtest_status": agentcontrol.Typed(func(_ context.Context, _ string, args agentRunRef) (any, error) {
			if finished, ok := lt.finished.get(args.RunID); ok {
				return map[string]any{"running": false, "finished": finished}, nil
			}
			if lt.manager.Running() == args.RunID {
				return map[string]any{"running": true}, nil
			}
			return nil, errors.New("unknown load test run")
		}),
		"loadtest_stop": agentcontrol.Typed(func(_ context.Context, _ string, args agentRunRef) (any, error) {
			lt.manager.Stop(args.RunID)
			return map[string]any{"stopped": args.RunID}, nil
		}),
		"broker_draft": agentcontrol.Typed(func(_ context.Context, _ string, draft brokerAgentDraft) (any, error) {
			draft.Name = strings.TrimSpace(draft.Name)
			if draft.Name == "" {
				return nil, errors.New("name is required")
			}
			if draft.Protocol == "" {
				draft.Protocol = "kafka"
			}
			if draft.Protocol != "kafka" {
				return nil, errors.New("only Kafka connections can be prepared by an agent for now")
			}
			if len(draft.Config) == 0 {
				return nil, errors.New("config is required")
			}
			desktop.Event.Emit(EventBrokerAgentDraft, draft)
			return map[string]any{"shownInBrokerStudio": true, "saveRequested": draft.Save, "name": draft.Name}, nil
		}),
		"database_draft": agentcontrol.Typed(func(_ context.Context, _ string, draft databaseAgentDraft) (any, error) {
			if err := draft.validate(); err != nil {
				return nil, err
			}
			desktop.Event.Emit(EventDatabaseAgentDraft, draft)
			return map[string]any{"sentToDatabaseStudio": true, "name": draft.Name, "next": "the user enters the password in Database Studio and connects"}, nil
		}),
		"collections_upsert": agentcontrol.Typed(func(_ context.Context, _ string, upsert collectionsAgentUpsert) (any, error) {
			if err := upsert.validate(); err != nil {
				return nil, err
			}
			desktop.Event.Emit(EventCollectionsAgentUpsert, upsert)
			return map[string]any{"sentToApp": true, "collection": upsert.Collection, "name": upsert.Request["name"]}, nil
		}),
		"workspace_import": agentcontrol.Typed(func(_ context.Context, _ string, payload workspaceAgentImport) (any, error) {
			if err := payload.validate(); err != nil {
				return nil, err
			}
			desktop.Event.Emit(EventWorkspaceAgentImport, payload)
			return map[string]any{
				"collections":              len(payload.Collections),
				"environments":             len(payload.Environments),
				"flows":                    len(payload.Flows),
				"replaceEnvironments":      payload.ReplaceEnvironments,
				"awaitingUserConfirmation": payload.ReplaceEnvironments,
			}, nil
		}),
	}
}
