package adomniacli

import (
	"fmt"
	"slices"
	"strings"
)

// Tool groups `adomnia mcp --deny=<group>+<group>` refuses, whatever --write says: file access and
// reaching real systems are separate decisions.
const (
	// GroupAPI sends HTTP requests or generates load.
	GroupAPI = "api"
	// GroupKafka publishes messages or creates topics.
	GroupKafka = "kafka"
)

var toolGroups = map[string][]string{
	GroupAPI:   {"collection_run", "collection_benchmark", "stress_run", "performance_report", "ai_request_run", "ai_stress_start", "ai_agent_turn_start", "ai_agent_approval_resolve"},
	GroupKafka: {"kafka_produce", "kafka_create_topics", "kafka_load_test"},
}

// parseDeniedGroups reads "api+kafka". An unknown group is an error: ignoring it would allow what the
// user meant to refuse.
func parseDeniedGroups(value string) (map[string]bool, error) {
	denied := map[string]bool{}
	for group := range strings.SplitSeq(value, "+") {
		if group == "" {
			continue
		}
		if _, known := toolGroups[group]; !known {
			return nil, fmt.Errorf("unknown group %q in --deny", group)
		}
		denied[group] = true
	}
	return denied, nil
}

// compactTools are the families a model with a small context can afford: the full list alone is about
// 25,000 tokens.
var compactTools = []string{"workspace_", "project_", "collection_", "kafka_", "ide_database_", "ide_open_file"}

// listedTools leaves out what this agent may not call and, with --compact, what it can do without.
func (s *mcpServer) listedTools(tools []mcpTool) []mcpTool {
	return slices.DeleteFunc(slices.Clone(tools), func(tool mcpTool) bool {
		if s.checkDenied(tool.Name) != nil {
			return true
		}
		return s.compact && !slices.ContainsFunc(compactTools, func(prefix string) bool { return strings.HasPrefix(tool.Name, prefix) })
	})
}

func (s *mcpServer) checkDenied(tool string) error {
	for group := range s.denied {
		if slices.Contains(toolGroups[group], tool) {
			return fmt.Errorf("%s is not allowed for this agent: the user has not authorized the %q operations in adOmnia", tool, group)
		}
	}
	return nil
}
