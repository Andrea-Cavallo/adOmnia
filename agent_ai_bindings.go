package main

import (
	"context"
	"encoding/json/v2"
	"errors"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/agentmode"
	"github.com/Andrea-Cavallo/adOmnia/internal/collectionsstore"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/agentcontrol"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// Agent operations for the AI features (the app lane of the desktop bridge,
// `adomnia mcp` ai_* tools): an external agent pilots saved AI connections,
// saved AI requests, the AI stress runner and agent-mode threads through the
// running app, the same services the AI Studio panel uses. Credentials never
// cross the bridge: connection keys stay in the OS keyring and secret values
// are resolved inside the app.

// aiScopeArgs carries the workspace scope agent-mode threads belong to. The
// ai_context operation tells the caller the current values.
type aiScopeArgs struct {
	Workspace   string `json:"workspace,omitempty"`
	WorkspaceID string `json:"workspaceId,omitempty"`
}

// scope fills what the caller left out with the values AI Studio itself uses:
// a thread created with the defaults must be found with the defaults.
func (a aiScopeArgs) scope() agentmode.ThreadScope {
	scope := agentmode.ThreadScope{Workspace: strings.TrimSpace(a.Workspace), WorkspaceID: strings.TrimSpace(a.WorkspaceID)}
	if scope.Workspace == "" {
		scope.Workspace = "api"
	}
	if scope.WorkspaceID == "" {
		scope.WorkspaceID = loadCollectionsIndex().ActiveWorkspaceID
	}
	return scope
}

func (a aiScopeArgs) thread(chatID string) agentmode.ThreadRef {
	scope := a.scope()
	return agentmode.ThreadRef{ThreadID: strings.TrimSpace(chatID), Workspace: scope.Workspace, WorkspaceID: scope.WorkspaceID}
}

func loadCollectionsIndex() collectionsstore.Index {
	var index collectionsstore.Index
	if raw, err := storage.Get(collectionsstore.Bucket, collectionsstore.IndexKey); err == nil && len(raw) > 0 {
		if json.Unmarshal(raw, &index) != nil {
			return collectionsstore.Index{}
		}
	}
	return index
}

type aiIDArgs struct {
	ID string `json:"id"`
}

type aiConnectionSaveArgs struct {
	Connection map[string]any `json:"connection"`
}

type aiRequestSaveArgs struct {
	Request map[string]any `json:"request"`
}

type aiRunArgs struct {
	RequestID     string `json:"requestId"`
	WorkspaceID   string `json:"workspaceId,omitempty"`
	EnvironmentID string `json:"environmentId,omitempty"`
}

type aiStressStartArgs struct {
	RequestID     string `json:"requestId"`
	Runs          int    `json:"runs"`
	Concurrency   int    `json:"concurrency"`
	WorkspaceID   string `json:"workspaceId,omitempty"`
	EnvironmentID string `json:"environmentId,omitempty"`
}

type aiStressRefArgs struct {
	RunID string `json:"runId"`
}

type aiThreadCreateArgs struct {
	Title          string   `json:"title"`
	Workspace      string   `json:"workspace"`
	WorkspaceID    string   `json:"workspaceId"`
	Collection     string   `json:"collection"`
	Environment    string   `json:"environment"`
	ConnectionID   string   `json:"connectionId"`
	Model          string   `json:"model"`
	Mode           string   `json:"mode,omitempty"`
	AllowedTools   []string `json:"allowedTools,omitempty"`
	AllowedHosts   []string `json:"allowedHosts,omitempty"`
	BudgetTokens   int64    `json:"budgetTokens,omitempty"`
	BudgetRequests int      `json:"budgetRequests,omitempty"`
}

type aiThreadRefArgs struct {
	ChatID      string `json:"chatId"`
	Workspace   string `json:"workspace"`
	WorkspaceID string `json:"workspaceId"`
}

type aiTurnStartArgs struct {
	ChatID       string `json:"chatId"`
	Workspace    string `json:"workspace"`
	WorkspaceID  string `json:"workspaceId"`
	Prompt       string `json:"prompt"`
	SystemPrompt string `json:"systemPrompt,omitempty"`
	MaxSteps     int    `json:"maxSteps,omitempty"`
}

type aiApprovalResolveArgs struct {
	ChatID      string `json:"chatId"`
	Workspace   string `json:"workspace"`
	WorkspaceID string `json:"workspaceId"`
	TurnID      string `json:"turnId"`
	ToolUseID   string `json:"toolUseId"`
	Allow       bool   `json:"allow"`
}

// aiJSON decodes one JSON-string reply of the AIRequests facade into the
// generic bridge value.
func aiJSON(raw string, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return nil, errors.New("could not decode the AI service reply")
	}
	return value, nil
}

func aiMarshal(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", errors.New("could not encode the AI operation arguments")
	}
	return string(data), nil
}

// aiContextArgs is empty: ai_context takes no arguments.
type aiContextArgs struct{}

// agentAIOperations registers the AI operations on the app lane of the
// desktop bridge. The composition root merges them into goIDE.appOperations.
func agentAIOperations(ai *AIRequests, agent *AgentMode, desktop *application.App) map[string]agentcontrol.Operation {
	operations := map[string]agentcontrol.Operation{}
	if ai == nil || agent == nil {
		return operations
	}

	operations["ai_context"] = agentcontrol.Typed(func(_ context.Context, _ string, _ aiContextArgs) (any, error) {
		return buildAIContext(ai)
	})
	operations["ai_connections_list"] = agentcontrol.Typed(func(_ context.Context, _ string, _ aiContextArgs) (any, error) {
		return aiJSON(ai.ListConnections())
	})
	operations["ai_connection_save"] = agentcontrol.Typed(func(_ context.Context, _ string, args aiConnectionSaveArgs) (any, error) {
		if len(args.Connection) == 0 {
			return nil, errors.New("connection is required")
		}
		input, err := aiMarshal(args.Connection)
		if err != nil {
			return nil, err
		}
		return aiJSON(ai.SaveConnection(input))
	})
	operations["ai_connection_delete"] = agentcontrol.Typed(func(_ context.Context, _ string, args aiIDArgs) (any, error) {
		if strings.TrimSpace(args.ID) == "" {
			return nil, errors.New("id is required")
		}
		return aiJSON(ai.DeleteConnection(args.ID))
	})
	operations["ai_connection_default"] = agentcontrol.Typed(func(_ context.Context, _ string, args aiIDArgs) (any, error) {
		if strings.TrimSpace(args.ID) == "" {
			return nil, errors.New("id is required")
		}
		return aiJSON(ai.SetDefaultConnection(args.ID))
	})
	operations["ai_connection_models"] = agentcontrol.Typed(func(_ context.Context, _ string, args aiIDArgs) (any, error) {
		if strings.TrimSpace(args.ID) == "" {
			return nil, errors.New("id is required")
		}
		return aiJSON(ai.GetConnectionModels(args.ID))
	})
	operations["ai_models_discover"] = agentcontrol.Typed(func(_ context.Context, _ string, _ aiContextArgs) (any, error) {
		return aiJSON(ai.DiscoverLocalModels())
	})
	operations["ai_requests_list"] = agentcontrol.Typed(func(_ context.Context, _ string, _ aiContextArgs) (any, error) {
		return aiJSON(ai.ListRequests())
	})
	operations["ai_request_save"] = agentcontrol.Typed(func(_ context.Context, _ string, args aiRequestSaveArgs) (any, error) {
		if len(args.Request) == 0 {
			return nil, errors.New("request is required")
		}
		input, err := aiMarshal(args.Request)
		if err != nil {
			return nil, err
		}
		return aiJSON(ai.SaveRequest(input))
	})
	operations["ai_request_delete"] = agentcontrol.Typed(func(_ context.Context, _ string, args aiIDArgs) (any, error) {
		if strings.TrimSpace(args.ID) == "" {
			return nil, errors.New("id is required")
		}
		return aiJSON(ai.DeleteRequest(args.ID))
	})
	operations["ai_request_run"] = agentcontrol.Typed(func(_ context.Context, _ string, args aiRunArgs) (any, error) {
		if strings.TrimSpace(args.RequestID) == "" {
			return nil, errors.New("requestId is required")
		}
		input, err := aiMarshal(map[string]any{
			"requestId": args.RequestID, "workspaceId": args.WorkspaceID, "environmentId": args.EnvironmentID,
		})
		if err != nil {
			return nil, err
		}
		return aiJSON(ai.ExecuteRequest(input))
	})
	operations["ai_stress_start"] = agentcontrol.Typed(func(_ context.Context, _ string, args aiStressStartArgs) (any, error) {
		if strings.TrimSpace(args.RequestID) == "" {
			return nil, errors.New("requestId is required")
		}
		input, err := aiMarshal(map[string]any{
			"requestId": args.RequestID, "runs": args.Runs, "concurrency": args.Concurrency,
			"workspaceId": args.WorkspaceID, "environmentId": args.EnvironmentID,
		})
		if err != nil {
			return nil, err
		}
		return aiJSON(ai.StartStress(input))
	})
	operations["ai_stress_status"] = agentcontrol.Typed(func(_ context.Context, _ string, args aiStressRefArgs) (any, error) {
		if strings.TrimSpace(args.RunID) == "" {
			return nil, errors.New("runId is required")
		}
		return aiJSON(ai.GetStress(args.RunID))
	})
	operations["ai_stress_cancel"] = agentcontrol.Typed(func(_ context.Context, _ string, args aiStressRefArgs) (any, error) {
		if strings.TrimSpace(args.RunID) == "" {
			return nil, errors.New("runId is required")
		}
		return map[string]any{"cancelled": ai.CancelStress(args.RunID)}, nil
	})

	operations["ai_agent_threads"] = agentcontrol.Typed(func(_ context.Context, _ string, args aiScopeArgs) (any, error) {
		return agent.ListThreads(args.scope())
	})
	operations["ai_agent_thread_create"] = agentcontrol.Typed(func(_ context.Context, _ string, args aiThreadCreateArgs) (any, error) {
		scope := aiScopeArgs{Workspace: args.Workspace, WorkspaceID: args.WorkspaceID}.scope()
		if scope.WorkspaceID == "" || strings.TrimSpace(args.Collection) == "" {
			return nil, errors.New("workspaceId and collection are required (see ai_context)")
		}
		thread := agentmode.Thread{
			ID:             newAIThreadID(),
			Workspace:      scope.Workspace,
			WorkspaceID:    scope.WorkspaceID,
			Title:          strings.TrimSpace(args.Title),
			Collection:     strings.TrimSpace(args.Collection),
			Environment:    strings.TrimSpace(args.Environment),
			ConnectionID:   strings.TrimSpace(args.ConnectionID),
			Model:          strings.TrimSpace(args.Model),
			Mode:           strings.TrimSpace(args.Mode),
			AllowedTools:   args.AllowedTools,
			AllowedHosts:   args.AllowedHosts,
			BudgetTokens:   args.BudgetTokens,
			BudgetRequests: args.BudgetRequests,
		}
		if thread.Title == "" {
			thread.Title = "MCP agent thread"
		}
		created, err := agent.CreateThread(thread)
		if err != nil {
			return nil, err
		}
		if desktop != nil {
			desktop.Event.Emit("ai:agent-thread-created", map[string]any{"chatId": created.ID, "title": created.Title})
		}
		return created, nil
	})
	operations["ai_agent_thread_delete"] = agentcontrol.Typed(func(_ context.Context, _ string, args aiThreadRefArgs) (any, error) {
		ref := aiScopeArgs{Workspace: args.Workspace, WorkspaceID: args.WorkspaceID}.thread(args.ChatID)
		if ref.ThreadID == "" {
			return nil, errors.New("chatId is required")
		}
		if err := agent.RemoveThread(ref); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": ref.ThreadID}, nil
	})
	operations["ai_agent_turns"] = agentcontrol.Typed(func(_ context.Context, _ string, args aiThreadRefArgs) (any, error) {
		ref := aiScopeArgs{Workspace: args.Workspace, WorkspaceID: args.WorkspaceID}.thread(args.ChatID)
		if ref.ThreadID == "" {
			return nil, errors.New("chatId is required")
		}
		return agent.GetTurns(ref)
	})
	operations["ai_agent_turn_start"] = agentcontrol.Typed(func(_ context.Context, _ string, args aiTurnStartArgs) (any, error) {
		if strings.TrimSpace(args.ChatID) == "" || strings.TrimSpace(args.Prompt) == "" {
			return nil, errors.New("chatId and prompt are required")
		}
		ref := aiScopeArgs{Workspace: args.Workspace, WorkspaceID: args.WorkspaceID}.thread(args.ChatID)
		// The turn is asynchronous: an unknown thread would fail where the caller cannot see it.
		if _, err := agent.GetThread(ref); err != nil {
			return nil, err
		}
		handle, err := agent.StartTurn(agentmode.TurnRequest{
			Ref: ref, Prompt: args.Prompt, SystemPrompt: args.SystemPrompt, MaxSteps: args.MaxSteps,
		})
		if err != nil {
			return nil, err
		}
		return handle, nil
	})
	operations["ai_agent_turn_cancel"] = agentcontrol.Typed(func(_ context.Context, _ string, args aiThreadRefArgs) (any, error) {
		ref := aiScopeArgs{Workspace: args.Workspace, WorkspaceID: args.WorkspaceID}.thread(args.ChatID)
		if ref.ThreadID == "" {
			return nil, errors.New("chatId is required")
		}
		return map[string]any{"cancelled": agent.CancelTurn(ref)}, nil
	})
	operations["ai_agent_approvals"] = agentcontrol.Typed(func(_ context.Context, _ string, args aiScopeArgs) (any, error) {
		return agent.PendingApprovals(args.scope())
	})
	operations["ai_agent_approval_resolve"] = agentcontrol.Typed(func(_ context.Context, _ string, args aiApprovalResolveArgs) (any, error) {
		ref := aiScopeArgs{Workspace: args.Workspace, WorkspaceID: args.WorkspaceID}.thread(args.ChatID)
		if ref.ThreadID == "" || strings.TrimSpace(args.TurnID) == "" || strings.TrimSpace(args.ToolUseID) == "" {
			return nil, errors.New("chatId, turnId and toolUseId are required")
		}
		decision := agentmode.ApprovalDeny
		if args.Allow {
			decision = agentmode.ApprovalAllow
		}
		if err := agent.ResolveApproval(ref, args.TurnID, args.ToolUseID, decision); err != nil {
			return nil, err
		}
		return map[string]any{"resolved": args.ToolUseID, "allow": args.Allow}, nil
	})
	return operations
}

// newAIThreadID generates a thread id valid for agentmode normalization
// (letters, digits, dash, underscore).
func newAIThreadID() string {
	return "mcp-" + strings.ReplaceAll(newAIStressRunID(), "-", "")
}

// buildAIContext answers ai_context: everything an external agent needs to
// drive the AI features, without credentials.
func buildAIContext(ai *AIRequests) (any, error) {
	context := map[string]any{
		"workspaces":   []any{},
		"environments": []any{},
		"collections":  []any{},
	}
	if index := loadCollectionsIndex(); len(index.Workspaces) > 0 {
		workspaces := make([]any, 0, len(index.Workspaces))
		for _, workspace := range index.Workspaces {
			workspaces = append(workspaces, map[string]any{"id": workspace.ID, "name": workspace.Name, "active": workspace.ID == index.ActiveWorkspaceID})
		}
		context["workspaces"] = workspaces
		context["activeWorkspaceId"] = index.ActiveWorkspaceID
		if payload, err := collectionsstore.LoadWorkspacePayload(index.ActiveWorkspaceID); err == nil {
			context["collections"] = listDesktopCollections(payload.CollectionsJSON)
		}
	}
	if file, err := loadDesktopEnvironments(); err == nil {
		environments := make([]any, 0, len(file.Environments))
		for _, environment := range file.Environments {
			environments = append(environments, map[string]any{
				"id": environment.ID, "name": environment.Name, "active": environment.ID == file.ActiveEnvID,
			})
		}
		context["environments"] = environments
		context["activeEnvironmentId"] = file.ActiveEnvID
	}
	if connections, err := ai.ListConnections(); err == nil {
		var listed []map[string]any
		if json.Unmarshal([]byte(connections), &listed) == nil {
			context["connections"] = listed
		}
	}
	if requests, err := ai.ListRequests(); err == nil {
		var listed []map[string]any
		if json.Unmarshal([]byte(requests), &listed) == nil {
			summary := make([]any, 0, len(listed))
			for _, request := range listed {
				summary = append(summary, map[string]any{
					"id": request["id"], "name": request["name"], "model": request["model"], "connectionId": request["connectionId"],
				})
			}
			context["requests"] = summary
		}
	}
	return context, nil
}

// listDesktopCollections lists the id and name of every collection in a
// workspace payload without decoding request bodies.
func listDesktopCollections(collectionsJSON string) []any {
	var headers []struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Scope string `json:"scope"`
	}
	if err := json.Unmarshal([]byte(collectionsJSON), &headers); err != nil {
		return []any{}
	}
	collections := make([]any, 0, len(headers))
	for _, header := range headers {
		collections = append(collections, map[string]any{"id": header.ID, "name": header.Name, "scope": header.Scope})
	}
	return collections
}
