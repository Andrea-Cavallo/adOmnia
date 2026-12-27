package main

import (
	"context"
	"errors"
	"os"
	"strings"

	jsonv1 "encoding/json"

	"github.com/Andrea-Cavallo/adOmnia/internal/agentmode"
	"github.com/Andrea-Cavallo/adOmnia/internal/aipolicy"
	"github.com/Andrea-Cavallo/adOmnia/internal/collectionfs"
	"github.com/Andrea-Cavallo/adOmnia/internal/collectionsstore"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

// agentProjectAuthorizer applies the per-project AI policy to agent mode
// provider calls. API-workspace threads carry no project root, so no project
// policy applies to them; threads opened on a Code Studio project directory
// inherit that project's .adomnia/ai-policy.json like every other agent
// launcher (Copilot, milk, Claude Code).
type agentProjectAuthorizer struct{}

func (agentProjectAuthorizer) AuthorizeProjectProvider(ctx context.Context, thread agentmode.Thread, destination agentmode.ProviderDestination) error {
	if ctx == nil {
		return errors.New("agent project authorization context is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	root := strings.TrimSpace(thread.Workspace)
	if root == "" {
		return nil
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil
	}
	if !aipolicy.Allows(aipolicy.Load(root), destination.Local()) {
		return errors.New("the project AI policy does not allow this provider")
	}
	return nil
}

// agentWorkspaceSource loads the collection workspace a thread belongs to from
// the same bbolt store the renderer uses, converting the frontend collection
// shape into the collectionfs contract the tool bridge resolves. Request
// payloads travel as their raw JSON, exactly like a folder import, so
// collectionresolve decodes them with no lossy remapping.
type agentWorkspaceSource struct{}

// desktopCollectionHeader is the frontend collection record persisted in the
// collections workspace payload (frontend/src/lib/types.ts Collection).
type desktopCollectionHeader struct {
	ID       string              `json:"id"`
	Name     string              `json:"name"`
	Color    string              `json:"color"`
	Scope    string              `json:"scope"`
	Children []jsonv1.RawMessage `json:"children"`
}

// desktopNodeHeader peeks at the discriminator of one frontend tree node.
type desktopNodeHeader struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

func (agentWorkspaceSource) LoadWorkspace(ctx context.Context, ref agentmode.ThreadRef, thread agentmode.Thread) (agentmode.WorkspaceSnapshot, error) {
	if ctx == nil {
		return agentmode.WorkspaceSnapshot{}, errors.New("agent workspace context is required")
	}
	if err := ctx.Err(); err != nil {
		return agentmode.WorkspaceSnapshot{}, err
	}
	workspaceID := strings.TrimSpace(thread.WorkspaceID)
	if workspaceID == "" {
		return agentmode.WorkspaceSnapshot{}, errors.New("the agent thread has no collection workspace")
	}
	collectionID := strings.TrimSpace(thread.Collection)
	if collectionID == "" {
		return agentmode.WorkspaceSnapshot{}, errors.New("the agent thread has no collection")
	}
	payload, err := collectionsstore.LoadWorkspacePayload(workspaceID)
	if err != nil {
		return agentmode.WorkspaceSnapshot{}, err
	}
	collection, found, err := convertDesktopCollection(payload.CollectionsJSON, collectionID)
	if err != nil {
		return agentmode.WorkspaceSnapshot{}, err
	}
	if !found {
		return agentmode.WorkspaceSnapshot{}, errors.New("the thread collection no longer exists in this workspace")
	}
	environments, err := loadAgentEnvironments()
	if err != nil {
		return agentmode.WorkspaceSnapshot{}, err
	}
	return agentmode.WorkspaceSnapshot{
		Ref:           ref,
		CollectionRef: collectionID,
		Collection:    collection,
		Environments:  environments,
	}, nil
}

// convertDesktopCollection converts one frontend collection of the workspace
// payload into the collectionfs contract. Unknown node types are skipped so a
// newer frontend shape never breaks the agent tools.
func convertDesktopCollection(collectionsJSON, collectionID string) (collectionfs.Collection, bool, error) {
	var rawCollections []jsonv1.RawMessage
	if err := jsonv1.Unmarshal([]byte(collectionsJSON), &rawCollections); err != nil {
		return collectionfs.Collection{}, false, errors.New("could not read the workspace collections")
	}
	for _, raw := range rawCollections {
		var header desktopCollectionHeader
		if err := jsonv1.Unmarshal(raw, &header); err != nil {
			return collectionfs.Collection{}, false, errors.New("could not read a workspace collection")
		}
		if header.ID != collectionID {
			continue
		}
		children, err := convertDesktopNodes(header.Children)
		if err != nil {
			return collectionfs.Collection{}, false, err
		}
		return collectionfs.Collection{
			ID:       header.ID,
			Name:     header.Name,
			Color:    header.Color,
			Scope:    header.Scope,
			Children: children,
		}, true, nil
	}
	return collectionfs.Collection{}, false, nil
}

func convertDesktopNodes(rawNodes []jsonv1.RawMessage) ([]collectionfs.Node, error) {
	nodes := make([]collectionfs.Node, 0, len(rawNodes))
	for _, raw := range rawNodes {
		var header desktopNodeHeader
		if err := jsonv1.Unmarshal(raw, &header); err != nil {
			return nil, errors.New("could not read a collection node")
		}
		switch header.Type {
		case "folder":
			var folder struct {
				Children []jsonv1.RawMessage `json:"children"`
			}
			if err := jsonv1.Unmarshal(raw, &folder); err != nil {
				return nil, errors.New("could not read a collection folder")
			}
			children, err := convertDesktopNodes(folder.Children)
			if err != nil {
				return nil, err
			}
			nodes = append(nodes, collectionfs.Node{ID: header.ID, Name: header.Name, Type: "folder", Children: children})
		case "request":
			nodes = append(nodes, collectionfs.Node{ID: header.ID, Name: header.Name, Type: "request", Raw: raw})
		}
	}
	return nodes, nil
}

// loadAgentEnvironments converts the shared environment state into the
// collectionfs contract the tool bridge selects the thread environment from.
func loadAgentEnvironments() ([]collectionfs.Environment, error) {
	file, err := loadDesktopEnvironments()
	if err != nil {
		return nil, err
	}
	environments := make([]collectionfs.Environment, 0, len(file.Environments))
	for _, env := range file.Environments {
		variables := make([]requestcontract.Variable, 0, len(env.Variables))
		for _, variable := range env.Variables {
			variables = append(variables, requestcontract.Variable{
				Key:     variable.Key,
				Value:   variable.Value,
				Enabled: variable.Enabled,
				Secret:  variable.Type == "secret",
			})
		}
		environments = append(environments, collectionfs.Environment{
			ID:        env.ID,
			Name:      env.Name,
			Private:   env.Private,
			Variables: variables,
		})
	}
	return environments, nil
}

// newWiredAgentMode constructs the agent mode service on top of the shared AI
// connection store, so connections saved in the AI panel are the ones the
// agent runs with. The composition root registers the service, attaches the
// desktop event stream and shuts it down with the app.
func newWiredAgentMode(aiRequests *AIRequests) (*AgentMode, error) {
	if aiRequests == nil || aiRequests.connectionStore == nil {
		return nil, errors.New("the AI requests service is required before agent mode")
	}
	history := &agentmode.History{}
	connectionResolver, err := agentmode.NewSavedConnectionResolver(aiRequests.connectionStore)
	if err != nil {
		return nil, err
	}
	authorizer, err := agentmode.NewScopedProviderAuthorizer(history, agentProjectAuthorizer{})
	if err != nil {
		return nil, err
	}
	provider, err := agentmode.NewHTTPProvider(agentmode.ProviderConfig{
		Connections: connectionResolver,
		Authorize:   authorizer,
	})
	if err != nil {
		return nil, err
	}
	tools, err := agentmode.NewScopedToolBridge(agentmode.ToolBridgeConfig{
		History:   history,
		Workspace: agentWorkspaceSource{},
	})
	if err != nil {
		return nil, err
	}
	return NewAgentMode(AgentModeConfig{
		Provider: provider,
		History:  history,
		Tools:    tools,
	}), nil
}
