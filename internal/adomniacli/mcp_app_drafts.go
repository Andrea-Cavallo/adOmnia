package adomniacli

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/docker"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/agentcontrol"
)

// Tools that change what the open app shows (Database Studio, API collections) through the app lane:
// the renderer stores the change, so this process never opens the app's database. Plus the read-only
// Docker tools.

// databaseDrivers are the engines Database Studio can create a connection for.
var databaseDrivers = []string{"postgres", "mysql", "sqlserver", "oracle", "cassandra", "mongodb", "redis", "elasticsearch"}

const (
	defaultDockerLogLines = 200
	maxDockerLogLines     = 1000
)

func mcpAppDraftTools() []mcpTool {
	str := func(description string) map[string]any {
		return map[string]any{"type": "string", "description": description}
	}
	write := map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}
	return []mcpTool{
		{"database_prepare", "Prepare a database connection", "Add a connection to Database Studio in the open adOmnia app and show it. Credentials are not accepted: the user types the password there. A connection to the same server and database is reused. Requires --write and the app open.", map[string]any{"type": "object", "properties": map[string]any{
			"name": str("Connection name."), "driver": map[string]any{"type": "string", "enum": databaseDrivers},
			"host": str("Server host (default 127.0.0.1)."), "port": map[string]any{"type": "integer", "description": "Server port."},
			"database": str("Database name."), "user": str("User name."),
		}, "required": []string{"name", "driver", "port"}}, write},
		{"app_open_view", "Show a module of the open app", "Show one module of the open adOmnia app to the user. It only changes what is on screen: no request, query or connection is started.", map[string]any{"type": "object", "properties": map[string]any{
			"view": map[string]any{"type": "string", "enum": agentcontrol.AppViews, "description": "Module to show."},
		}, "required": []string{"view"}}, map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}},
		{"app_upsert_request", "Create or update a request in the open app", "Create a request in a collection of the open adOmnia app, or replace the one with the same id (or name and method); a missing collection is created. The user sees it at once in API Core. For a collection folder on disk use collection_upsert_request. Requires --write and the app open.", map[string]any{"type": "object", "properties": map[string]any{
			"collection": str("Collection name in the app."),
			"request":    map[string]any{"type": "object", "description": "adOmnia request: name, method and url are required; params, headers, bodies, auth and scripts as in collection_get_request. Use {{variables}}, never literal secrets."},
		}, "required": []string{"collection", "request"}}, write},
	}
}

func appDraftTool(name string) bool {
	return name == "app_open_view" || name == "database_prepare" || name == "app_upsert_request"
}

func (s *mcpServer) callAppDraftTool(name string, raw jsonv1.RawMessage) (string, error) {
	var args map[string]any
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	operation := "collections_upsert"
	if name == "app_open_view" {
		operation = "open_view"
	}
	if name == "database_prepare" {
		operation = "database_draft"
		if driver, _ := args["driver"].(string); !slices.Contains(databaseDrivers, driver) {
			return "", fmt.Errorf("driver must be one of %s", strings.Join(databaseDrivers, ", "))
		}
		for _, secret := range []string{"password", "dsn"} {
			if _, sent := args[secret]; sent {
				return "", fmt.Errorf("%s is not accepted: the user enters credentials in Database Studio", secret)
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	result, err := appCall(ctx, operation, args)
	if err != nil {
		return "", err
	}
	return jsonText(result)
}

func mcpDockerTools() []mcpTool {
	readOnly := map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}
	none := map[string]any{"type": "object", "properties": map[string]any{}}
	return []mcpTool{
		{"docker_containers", "List Docker containers", "List the containers of this machine (running or not) with image, state, health and ports. Read-only.", none, readOnly},
		{"docker_labs", "List Docker Lab projects", "List the Compose projects started from adOmnia's Docker Lab. Read-only.", none, readOnly},
		{"docker_lab_logs", "Read Docker Lab logs", "Read the last log lines of one Docker Lab project (see docker_labs). Read-only.", map[string]any{"type": "object", "properties": map[string]any{
			"project": map[string]any{"type": "string", "description": "Project name from docker_labs (adomnia-…)."},
			"lines":   map[string]any{"type": "integer", "description": "Lines per service (1–1000, default 200)."},
		}, "required": []string{"project"}}, readOnly},
	}
}

func dockerTool(name string) bool { return strings.HasPrefix(name, "docker_") }

func callDockerTool(name string, raw jsonv1.RawMessage) (string, error) {
	var args struct {
		Project string `json:"project"`
		Lines   int    `json:"lines"`
	}
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &args); err != nil {
			return "", fmt.Errorf("invalid arguments: %w", err)
		}
	}
	lab := docker.NewDockerLab()
	var value any
	var err error
	switch name {
	case "docker_containers":
		value, err = lab.Containers()
	case "docker_labs":
		value, err = lab.LabList()
	case "docker_lab_logs":
		if !docker.IsLab(args.Project) {
			return "", fmt.Errorf("%q is not a Docker Lab project (see docker_labs)", args.Project)
		}
		if args.Lines <= 0 {
			args.Lines = defaultDockerLogLines
		}
		return lab.LabLogs(args.Project, min(args.Lines, maxDockerLogLines))
	default:
		return "", fmt.Errorf("unknown tool %q", name)
	}
	if err != nil {
		return "", err
	}
	return jsonText(value)
}
