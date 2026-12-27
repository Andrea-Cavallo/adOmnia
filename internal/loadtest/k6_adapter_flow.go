package loadtest

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	k6 "github.com/Andrea-Cavallo/adOmnia/internal/loadtest/k6"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func (b *k6Adapter) mapFlow(flow *Flow) ([]k6.LoadStep, error) {
	if flow == nil {
		return nil, errors.New("flow target is nil")
	}
	if err := flow.validate(); err != nil {
		return nil, err
	}
	nodes := make(map[string]Node, len(flow.Graph.Nodes))
	outgoing := make(map[string][]Edge, len(flow.Graph.Edges))
	for _, node := range flow.Graph.Nodes {
		nodes[node.ID] = node
	}
	for _, edge := range flow.Graph.Edges {
		outgoing[edge.Source] = append(outgoing[edge.Source], edge)
	}
	current := flow.Graph.entry()
	if current == "" {
		return nil, errors.New("the flow has no entry point")
	}
	visited := map[string]bool{}
	steps := []k6.LoadStep{}
	lastRequest := -1
	maxSteps := flow.Graph.Settings.MaxSteps
	if maxSteps <= 0 {
		maxSteps = defaultMaxSteps
	}
	for current != "" {
		if visited[current] {
			return nil, errors.New("flow cycles are not supported by k6 export")
		}
		if len(visited) >= maxSteps {
			return nil, errors.New("the flow exceeds its maximum step count")
		}
		node, ok := nodes[current]
		if !ok {
			return nil, errors.New("the flow references an unknown node")
		}
		visited[current] = true
		edges := outgoing[current]
		if len(edges) > 1 {
			return nil, errors.New("branching flows are not supported by k6 export")
		}
		if len(edges) == 1 && edges[0].Branch != "" && edges[0].Branch != "next" && edges[0].Branch != "else" {
			return nil, errors.New("conditional flow edges are not supported by k6 export")
		}
		switch node.Type {
		case "start":
		case "request":
			if node.Config.Request == nil {
				return nil, fmt.Errorf("request node %q has no request", node.ID)
			}
			if node.Config.RetryCount != 0 || node.Config.DelayMs != 0 || node.Config.Condition != nil {
				return nil, errors.New("request retries, delays and conditions are not supported by k6 export")
			}
			id := b.nextK6RequestID(node)
			mapped, err := b.mapContractRequest(*node.Config.Request, id)
			if err != nil {
				return nil, fmt.Errorf("request node %q: %w", node.ID, err)
			}
			b.plan.Requests[id] = mapped
			step := k6.LoadStep{ID: node.ID, RequestID: id, Name: node.Label}
			step.Extract, err = mapK6Extractions(node.Config.Extractions)
			if err != nil {
				return nil, err
			}
			step.Checks, err = b.mapK6Checks(node.Config.ExpectedStatus, node.Config.Request.Assertions)
			if err != nil {
				return nil, err
			}
			steps = append(steps, step)
			lastRequest = len(steps) - 1
		case "extract":
			if lastRequest < 0 {
				return nil, errors.New("an extract node must follow a request")
			}
			extract, err := mapK6Extractions(node.Config.Extractions)
			if err != nil {
				return nil, err
			}
			steps[lastRequest].Extract = append(steps[lastRequest].Extract, extract...)
		case "end":
			if strings.EqualFold(node.Config.EndState, "failed") {
				return nil, errors.New("failed end states are not supported by k6 export")
			}
			current = ""
			continue
		case "condition":
			return nil, errors.New("condition nodes are not supported by k6 export")
		default:
			return nil, fmt.Errorf("node type %q is not supported by k6 export", node.Type)
		}
		if len(edges) == 0 {
			break
		}
		current = edges[0].Target
	}
	for _, node := range flow.Graph.Nodes {
		if node.Type == "request" && !visited[node.ID] {
			return nil, errors.New("unreachable or branching request nodes are not supported by k6 export")
		}
	}
	return steps, nil
}

func (b *k6Adapter) nextK6RequestID(node Node) string {
	base := strings.TrimSpace(node.Config.Request.ID)
	if base == "" {
		base = node.ID
	}
	if _, exists := b.plan.Requests[base]; !exists {
		return base
	}
	base = node.ID
	if _, exists := b.plan.Requests[base]; !exists {
		return base
	}
	for index := 2; ; index++ {
		candidate := fmt.Sprintf("%s_%d", node.ID, index)
		if _, exists := b.plan.Requests[candidate]; !exists {
			return candidate
		}
	}
}

func mapK6Extractions(mappings []Mapping) ([]k6.LoadExtract, error) {
	out := make([]k6.LoadExtract, 0, len(mappings))
	for _, mapping := range mappings {
		if strings.TrimSpace(mapping.Name) == "" {
			continue
		}
		if strings.Contains(mapping.Name, "{{") || strings.Contains(mapping.Path, "{{") {
			return nil, errors.New("extraction names and paths must be literal for k6 export")
		}
		if mapping.Fallback != "" {
			return nil, errors.New("extraction fallbacks are not represented by k6.Plan")
		}
		from := ""
		switch mapping.Source {
		case "body", "expression":
			from = "json"
		case "header":
			from = "header"
		default:
			return nil, fmt.Errorf("extraction source %q is not supported by k6 export", mapping.Source)
		}
		path := mapping.Path
		if from == "json" {
			path = normalizeK6JSONPath(path)
		}
		out = append(out, k6.LoadExtract{Var: mapping.Name, From: from, Path: path})
	}
	return out, nil
}

func normalizeK6JSONPath(path string) string {
	path = strings.TrimSpace(path)
	switch {
	case path == "":
		return "$"
	case strings.HasPrefix(path, "$"):
		return path
	case strings.HasPrefix(path, "."):
		return "$" + path
	default:
		return "$." + path
	}
}

func (b *k6Adapter) mapK6Checks(expected string, assertions []requestcontract.Assertion) ([]k6.LoadCheck, error) {
	checks := []k6.LoadCheck{}
	expected = strings.TrimSpace(expected)
	if expected != "" && !strings.EqualFold(expected, "2xx") {
		code, err := strconv.Atoi(expected)
		if err != nil || code < 100 || code > 599 {
			return nil, errors.New("only exact expected HTTP status codes map to k6 checks")
		}
		checks = append(checks, k6.LoadCheck{Type: "status", Value: strconv.Itoa(code)})
	}
	for _, assertion := range assertions {
		if !assertion.Enabled {
			continue
		}
		switch assertion.Target {
		case "statusCode":
			if assertion.Operator != "" && assertion.Operator != "eq" {
				return nil, errors.New("only equality status assertions map to k6 checks")
			}
			code, err := strconv.Atoi(assertion.Expected)
			if err != nil || code < 100 || code > 599 {
				return nil, errors.New("status assertion must be between 100 and 599")
			}
			checks = append(checks, k6.LoadCheck{Type: "status", Value: strconv.Itoa(code)})
		case "bodyText":
			if assertion.Operator != "contains" {
				return nil, errors.New("only body-contains assertions map to k6 checks")
			}
			value, err := b.protectK6Text(assertion.Expected, k6SensitiveBody(assertion.Expected))
			if err != nil {
				return nil, err
			}
			checks = append(checks, k6.LoadCheck{Type: "bodyContains", Value: value})
		default:
			return nil, fmt.Errorf("assertion target %q is not supported by k6 export", assertion.Target)
		}
	}
	return checks, nil
}
