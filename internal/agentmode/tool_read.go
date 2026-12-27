package agentmode

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/collectionresolve"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

type toolRequestRow struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Method string `json:"method"`
	URL    string `json:"url"`
	Folder string `json:"folder"`
}

type toolRequestDetails struct {
	toolRequestRow
	HeaderNames []string `json:"headerNames"`
	ParamNames  []string `json:"paramNames"`
	BodyType    string   `json:"bodyType,omitempty"`
	AuthType    string   `json:"authType"`
	HasScripts  bool     `json:"hasScripts"`
}

type toolEnvironmentRow struct {
	Name      string   `json:"name"`
	Private   bool     `json:"private"`
	Variables []string `json:"variables"`
}

func (v *workspaceView) listRequests() ToolResult {
	rows := make([]toolRequestRow, 0, len(v.requests))
	for _, request := range v.requests {
		rows = append(rows, toolRequestRow{
			ID: request.Request.ID, Name: request.Request.Name,
			Method: strings.ToUpper(request.Request.Method), URL: request.Request.URL,
			Folder: toolFolderName(request.FolderPath),
		})
	}
	return v.result(rows)
}

func (v *workspaceView) getRequest(input string) (ToolResult, error) {
	var arguments struct {
		RequestID string `json:"requestId"`
	}
	if err := decodeToolInput(input, &arguments); err != nil {
		return ToolResult{}, err
	}
	request, err := v.matchRequest(arguments.RequestID)
	if err != nil {
		return ToolResult{}, err
	}
	details := toolRequestDetails{
		ID: request.Request.ID, Name: request.Request.Name,
		Method: strings.ToUpper(request.Request.Method), URL: request.Request.URL,
		Folder:      toolFolderName(request.FolderPath),
		HeaderNames: toolRowNames(request.Request.Headers),
		ParamNames:  toolRowNames(request.Request.Params),
		AuthType:    request.Request.Auth.Type,
		HasScripts:  request.Request.Scripts.Pre != "" || request.Request.Scripts.Post != "" || request.Request.Scripts.Tests != "",
	}
	if details.AuthType == "" {
		details.AuthType = "none"
	}
	if request.Request.ActiveBodyIdx >= 0 && request.Request.ActiveBodyIdx < len(request.Request.Bodies) {
		details.BodyType = request.Request.Bodies[request.Request.ActiveBodyIdx].Type
	}
	return v.result(details), nil
}

func (v *workspaceView) listEnvironments() ToolResult {
	rows := make([]toolEnvironmentRow, 0, len(v.snapshot.Environments))
	for _, environment := range v.snapshot.Environments {
		names := make([]string, 0, len(environment.Variables))
		for _, variable := range environment.Variables {
			if strings.TrimSpace(variable.Key) != "" {
				names = append(names, variable.Key)
			}
		}
		sort.Strings(names)
		rows = append(rows, toolEnvironmentRow{Name: environment.Name, Private: environment.Private, Variables: names})
	}
	sort.Slice(rows, func(left, right int) bool { return rows[left].Name < rows[right].Name })
	return v.result(rows)
}

func (v *workspaceView) matchRequest(raw string) (*collectionresolve.ResolvedRequest, error) {
	needle := strings.TrimSpace(raw)
	if needle == "" {
		return nil, errors.New("requestId is required")
	}
	for index := range v.requests {
		if v.requests[index].Request.ID == needle {
			return &v.requests[index], nil
		}
	}
	var matches []*collectionresolve.ResolvedRequest
	for index := range v.requests {
		request := &v.requests[index]
		path := toolRequestPath(v.snapshot.Collection.Name, request)
		if strings.EqualFold(strings.TrimSpace(request.Request.Name), needle) || strings.EqualFold(path, needle) {
			matches = append(matches, request)
		}
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("no saved request matches %q", needle)
	}
	if len(matches) > 1 {
		return nil, fmt.Errorf("request name %q is ambiguous; use its id", needle)
	}
	return matches[0], nil
}

func toolRequestPath(collection string, request *collectionresolve.ResolvedRequest) string {
	parts := []string{strings.Trim(collection, "/")}
	if folder := toolFolderName(request.FolderPath); folder != "" {
		parts = append(parts, strings.Trim(folder, "/"))
	}
	parts = append(parts, request.Request.Name)
	return strings.Join(parts, "/")
}

func toolFolderName(path []string) string {
	folders := make([]string, 0, len(path)/2)
	for index := 0; index < len(path); index += 2 {
		folders = append(folders, path[index])
	}
	return strings.Join(folders, "/")
}

func toolRowNames(rows []requestcontract.KVRow) []string {
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		if strings.TrimSpace(row.Key) != "" {
			names = append(names, row.Key)
		}
	}
	return names
}

func (v *workspaceView) result(value any) ToolResult {
	encoded, err := jsonutil.Marshal(value)
	if err != nil {
		return ToolResult{Text: v.redactor.text(err.Error()), IsError: true}
	}
	return ToolResult{Text: boundToolResultText(v.redactor.text(string(encoded)))}
}

func decodeToolInput(input string, target any) error {
	if len(input) > maxToolInputBytes {
		return errors.New("tool arguments exceed the safety limit")
	}
	if strings.TrimSpace(input) == "" {
		input = "{}"
	}
	if err := json.Unmarshal([]byte(input), target, json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("invalid tool arguments: %w", err)
	}
	return nil
}
