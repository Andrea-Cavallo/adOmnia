package adomniacli

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

// app_import_workspace: an agent loads a `.adomnia` workspace file into the open app, the same
// content Workspace → Import reads, without the user clicking. Collections and flows are merged
// (same id or name replaced, others kept); environments are merged by name, or replaced as a whole
// when replaceEnvironments is set, which is how an agent removes the old ones.

const (
	appWorkspaceImportOperation = "workspace_import"
	maxAppWorkspaceBytes        = 16 << 20
	appWorkspaceImportTimeout   = 30 * time.Second
)

func mcpAppWorkspaceTools() []mcpTool {
	return []mcpTool{{
		"app_import_workspace", "Import a workspace into the open app",
		"Load a .adomnia workspace file (inside the MCP workspace) into the open adOmnia app: its collections, environments and flows. " +
			"Collections and flows with the same id or name are replaced, the others kept. Environments are merged by name; " +
			"with replaceEnvironments=true they replace ALL environments of the app (the old ones are deleted) after the user confirms it in the app. Requires --write and the app open.",
		map[string]any{"type": "object", "properties": map[string]any{
			"file":                map[string]any{"type": "string", "description": "Path of the .adomnia file, relative to the MCP workspace or absolute inside it."},
			"replaceEnvironments": map[string]any{"type": "boolean", "description": "Replace every environment of the app with the file's ones (deletes the old environments)."},
			"activeEnvironment":   map[string]any{"type": "string", "description": "Name of the environment to make active (defaults to the file's activeEnvId)."},
		}, "required": []string{"file"}},
		map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": true, "openWorldHint": false},
	}}
}

func appWorkspaceTool(name string) bool { return name == "app_import_workspace" }

type appWorkspaceArgs struct {
	File                string `json:"file"`
	ReplaceEnvironments bool   `json:"replaceEnvironments"`
	ActiveEnvironment   string `json:"activeEnvironment"`
}

// appWorkspaceFile is the part of a `.adomnia` file the app import uses.
type appWorkspaceFile struct {
	Collections  []map[string]any    `json:"collections"`
	Environments []map[string]any    `json:"environments"`
	ActiveEnvID  string              `json:"activeEnvId"`
	Flows        []jsonv1.RawMessage `json:"flows"`
}

func (s *mcpServer) callAppWorkspaceTool(raw jsonv1.RawMessage) (string, error) {
	if err := s.requireWrite(); err != nil {
		return "", err
	}
	var args appWorkspaceArgs
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &args); err != nil {
			return "", fmt.Errorf("invalid arguments: %w", err)
		}
	}
	payload, err := s.appWorkspacePayload(args)
	if err != nil {
		return "", err
	}
	if !appOpen() {
		return "", errors.New("adOmnia is not open: start the app, then call app_import_workspace again")
	}
	ctx, cancel := context.WithTimeout(context.Background(), appWorkspaceImportTimeout)
	defer cancel()
	result, err := appCall(ctx, appWorkspaceImportOperation, payload)
	if err != nil {
		return "", err
	}
	return jsonText(result)
}

// appWorkspacePayload reads and validates the file and builds the app operation arguments.
func (s *mcpServer) appWorkspacePayload(args appWorkspaceArgs) (map[string]any, error) {
	root, err := s.workspaceRoot("")
	if err != nil {
		return nil, err
	}
	path, err := secureWorkspacePath(root, args.File)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("read workspace file: %w", err)
	}
	if info.Size() > maxAppWorkspaceBytes {
		return nil, fmt.Errorf("workspace file is larger than %d MiB", maxAppWorkspaceBytes>>20)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read workspace file: %w", err)
	}
	var file appWorkspaceFile
	if err := jsonv1.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("%s is not a valid .adomnia workspace: %w", args.File, err)
	}
	if len(file.Collections) == 0 && len(file.Environments) == 0 && len(file.Flows) == 0 {
		return nil, fmt.Errorf("%s has no collections, environments or flows", args.File)
	}
	environments, err := normalizeAppEnvironments(file.Environments)
	if err != nil {
		return nil, err
	}
	if args.ReplaceEnvironments && len(environments) == 0 {
		return nil, errors.New("replaceEnvironments needs at least one environment in the file: refusing to delete them all")
	}
	activeID := file.ActiveEnvID
	if name := strings.TrimSpace(args.ActiveEnvironment); name != "" {
		activeID = ""
		for _, env := range environments {
			if env["name"] == name {
				activeID, _ = env["id"].(string)
			}
		}
		if activeID == "" {
			return nil, fmt.Errorf("environment %q is not in %s", name, args.File)
		}
	}
	for index, collection := range file.Collections {
		if name, _ := collection["name"].(string); strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("collection %d has no name", index+1)
		}
		if err := checkAppTree(collection); err != nil {
			return nil, err
		}
	}
	return map[string]any{
		"collections":         file.Collections,
		"environments":        environments,
		"activeEnvId":         activeID,
		"flows":               file.Flows,
		"replaceEnvironments": args.ReplaceEnvironments,
	}, nil
}

// checkAppTree refuses a tree the app could not show: the import is applied in the renderer, after the
// reply, so a wrong shape would be lost while the agent reads a success.
func checkAppTree(parent map[string]any) error {
	name, _ := parent["name"].(string)
	children, ok := parent["children"].([]any)
	if !ok {
		return fmt.Errorf(`%q needs a "children" array of folders {"type":"folder","name","children"} and requests {"type":"request","name","method","url"}`, name)
	}
	for index, item := range children {
		node, _ := item.(map[string]any)
		label, _ := node["name"].(string)
		id, _ := node["id"].(string)
		if strings.TrimSpace(label) == "" || strings.TrimSpace(id) == "" {
			return fmt.Errorf("item %d of %q needs an id and a name", index+1, name)
		}
		switch node["type"] {
		case "folder":
			if err := checkAppTree(node); err != nil {
				return err
			}
		case "request":
			method, _ := node["method"].(string)
			if _, hasURL := node["url"].(string); !hasURL || method == "" {
				return fmt.Errorf("request %q needs a method and a url", label)
			}
		default:
			return fmt.Errorf(`%q needs "type": "folder" or "request"`, label)
		}
	}
	return nil
}

// normalizeAppEnvironments returns environments in the app format ({id, name, variables: [{id, key,
// value, enabled, type}]}). Older files wrote variables as a flat {key: value} map: they are converted.
func normalizeAppEnvironments(environments []map[string]any) ([]map[string]any, error) {
	out := make([]map[string]any, 0, len(environments))
	seen := map[string]bool{}
	for index, env := range environments {
		name, _ := env["name"].(string)
		name = strings.TrimSpace(name)
		if name == "" {
			return nil, fmt.Errorf("environment %d has no name", index+1)
		}
		if seen[name] {
			return nil, fmt.Errorf("environment %q appears twice", name)
		}
		seen[name] = true
		id, _ := env["id"].(string)
		if strings.TrimSpace(id) == "" {
			id = "env-" + shortMCPHash(name)
		}
		variables, err := appEnvironmentVariables(id, env["variables"])
		if err != nil {
			return nil, fmt.Errorf("environment %q: %w", name, err)
		}
		normalized := map[string]any{"id": id, "name": name, "variables": variables}
		if private, ok := env["private"].(bool); ok {
			normalized["private"] = private
		}
		out = append(out, normalized)
	}
	return out, nil
}

func appEnvironmentVariables(envID string, raw any) ([]map[string]any, error) {
	switch variables := raw.(type) {
	case nil:
		return []map[string]any{}, nil
	case []any:
		out := make([]map[string]any, 0, len(variables))
		for index, item := range variables {
			variable, ok := item.(map[string]any)
			key, _ := variable["key"].(string)
			if !ok || strings.TrimSpace(key) == "" {
				return nil, fmt.Errorf("variable %d has no key", index+1)
			}
			value, _ := variable["value"].(string)
			enabled, hasEnabled := variable["enabled"].(bool)
			id, _ := variable["id"].(string)
			if id == "" {
				id = envID + "-" + key
			}
			kind, _ := variable["type"].(string)
			if kind != "secret" {
				kind = "text"
			}
			out = append(out, map[string]any{"id": id, "key": key, "value": value, "enabled": enabled || !hasEnabled, "type": kind})
		}
		return out, nil
	case map[string]any: // legacy flat map
		keys := make([]string, 0, len(variables))
		for key := range variables {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		out := make([]map[string]any, 0, len(keys))
		for _, key := range keys {
			out = append(out, map[string]any{"id": envID + "-" + key, "key": key, "value": fmt.Sprint(variables[key]), "enabled": true, "type": "text"})
		}
		return out, nil
	default:
		return nil, errors.New("variables must be an array of {key, value, enabled}")
	}
}
