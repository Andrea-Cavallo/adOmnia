package oassync

import (
	"errors"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// AsyncAPIOutline is the readable summary of an AsyncAPI document. Version is
// info.version; FormatVersion is the asyncapi declaration itself.
type AsyncAPIOutline struct {
	Kind          string   `json:"kind"`
	FormatVersion string   `json:"formatVersion"`
	Title         string   `json:"title"`
	Version       string   `json:"version"`
	Operations    int      `json:"operations"`
	Protocols     []string `json:"protocols"`
}

// AsyncAPIIssue is one structural validation finding. Path uses the document
// field names, for example channels.orders.address.
type AsyncAPIIssue struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// AsyncAPIValidation contains structural findings and the outline of the same
// document. It checks required fields and local links, not the full AsyncAPI
// meta-schema. A parseable non-AsyncAPI document returns Valid=false; malformed
// input returns an error.
type AsyncAPIValidation struct {
	Valid   bool            `json:"valid"`
	Outline AsyncAPIOutline `json:"outline"`
	Errors  []AsyncAPIIssue `json:"errors"`
}

// OutlineAsyncAPI parses content and summarizes an AsyncAPI document.
func OutlineAsyncAPI(content string) (AsyncAPIOutline, error) {
	root, err := parseAsyncAPIDocument(content)
	if err != nil {
		return AsyncAPIOutline{}, err
	}
	return outlineAsyncAPIRoot(root), nil
}

// ValidateAsyncAPI parses content and reports structural AsyncAPI findings.
func ValidateAsyncAPI(content string) (AsyncAPIValidation, error) {
	root, err := parseSpecText(content)
	if err != nil {
		return AsyncAPIValidation{}, err
	}
	if SpecKind(root) != "asyncapi" {
		return AsyncAPIValidation{
			Valid:   false,
			Outline: AsyncAPIOutline{Protocols: []string{}},
			Errors:  []AsyncAPIIssue{{Path: "asyncapi", Message: "the document is not an AsyncAPI spec"}},
		}, nil
	}
	issues := validateAsyncAPIRoot(root)
	return AsyncAPIValidation{Valid: len(issues) == 0, Outline: outlineAsyncAPIRoot(root), Errors: issues}, nil
}

func parseAsyncAPIDocument(content string) (*yaml.Node, error) {
	root, err := parseSpecText(content)
	if err != nil {
		return nil, err
	}
	if SpecKind(root) != "asyncapi" {
		return nil, errors.New("the document is not an AsyncAPI spec")
	}
	return root, nil
}

func outlineAsyncAPIRoot(root *yaml.Node) AsyncAPIOutline {
	operations, protocols := OutlineAsyncAPINode(root)
	if protocols == nil {
		protocols = []string{}
	}
	info := nodeMapGet(root, "info")
	return AsyncAPIOutline{
		Kind:          "asyncapi",
		FormatVersion: nodeScalar(root, "asyncapi"),
		Title:         nodeScalar(info, "title"),
		Version:       nodeScalar(info, "version"),
		Operations:    operations,
		Protocols:     protocols,
	}
}

func validateAsyncAPIRoot(root *yaml.Node) []AsyncAPIIssue {
	issues := []AsyncAPIIssue{}
	format := nodeScalar(root, "asyncapi")
	if format == "" {
		issues = append(issues, AsyncAPIIssue{Path: "asyncapi", Message: "the AsyncAPI version is required"})
	} else if major, _, _ := strings.Cut(format, "."); major != "2" && major != "3" {
		issues = append(issues, AsyncAPIIssue{Path: "asyncapi", Message: "only AsyncAPI 2.x and 3.x documents are supported"})
	}
	info := nodeMapGet(root, "info")
	if info == nil || info.Kind != yaml.MappingNode {
		issues = append(issues, AsyncAPIIssue{Path: "info", Message: "the info object is required"})
	} else {
		issues = appendRequiredScalar(issues, info, "info", "title")
		issues = appendRequiredScalar(issues, info, "info", "version")
	}
	issues = append(issues, validateAsyncAPIServers(root, format)...)
	issues = append(issues, validateAsyncAPIChannels(root, format)...)
	issues = append(issues, validateAsyncAPIOperations(root, format)...)
	sort.Slice(issues, func(i, j int) bool {
		if issues[i].Path == issues[j].Path {
			return issues[i].Message < issues[j].Message
		}
		return issues[i].Path < issues[j].Path
	})
	return issues
}

func appendRequiredScalar(issues []AsyncAPIIssue, node *yaml.Node, parent, key string) []AsyncAPIIssue {
	if nodeScalar(node, key) == "" {
		return append(issues, AsyncAPIIssue{Path: parent + "." + key, Message: key + " is required"})
	}
	return issues
}

func validateAsyncAPIServers(root *yaml.Node, format string) []AsyncAPIIssue {
	servers := nodeMapGet(root, "servers")
	if servers == nil {
		return nil
	}
	if servers.Kind != yaml.MappingNode {
		return []AsyncAPIIssue{{Path: "servers", Message: "servers must be an object"}}
	}
	issues := []AsyncAPIIssue{}
	walkAsyncAPIEntries(root, servers, func(name string, server *yaml.Node) {
		path := "servers." + name
		if server == nil || server.Kind != yaml.MappingNode {
			issues = append(issues, AsyncAPIIssue{Path: path, Message: "the server must be an object"})
			return
		}
		issues = appendRequiredScalar(issues, server, path, "protocol")
		if strings.HasPrefix(format, "2") {
			if nodeScalar(server, "url") == "" && nodeScalar(server, "host") == "" {
				issues = append(issues, AsyncAPIIssue{Path: path + ".url", Message: "url is required for an AsyncAPI 2 server"})
			}
		} else {
			issues = appendRequiredScalar(issues, server, path, "host")
		}
	})
	return issues
}

func validateAsyncAPIChannels(root *yaml.Node, format string) []AsyncAPIIssue {
	channels := nodeMapGet(root, "channels")
	if channels == nil {
		return nil
	}
	if channels.Kind != yaml.MappingNode {
		return []AsyncAPIIssue{{Path: "channels", Message: "channels must be an object"}}
	}
	issues := []AsyncAPIIssue{}
	walkAsyncAPIEntries(root, channels, func(name string, channel *yaml.Node) {
		path := "channels." + name
		if channel == nil || channel.Kind != yaml.MappingNode {
			issues = append(issues, AsyncAPIIssue{Path: path, Message: "the channel must be an object"})
			return
		}
		if !strings.HasPrefix(format, "2") {
			issues = appendRequiredScalar(issues, channel, path, "address")
		}
	})
	return issues
}

func validateAsyncAPIOperations(root *yaml.Node, format string) []AsyncAPIIssue {
	if strings.HasPrefix(format, "2") {
		return nil
	}
	operations := nodeMapGet(root, "operations")
	if operations == nil {
		return nil
	}
	if operations.Kind != yaml.MappingNode {
		return []AsyncAPIIssue{{Path: "operations", Message: "operations must be an object"}}
	}
	issues := []AsyncAPIIssue{}
	walkAsyncAPIEntries(root, operations, func(name string, operation *yaml.Node) {
		path := "operations." + name
		if operation == nil || operation.Kind != yaml.MappingNode {
			issues = append(issues, AsyncAPIIssue{Path: path, Message: "the operation must be an object"})
			return
		}
		action := nodeScalar(operation, "action")
		if action != "send" && action != "receive" {
			issues = append(issues, AsyncAPIIssue{Path: path + ".action", Message: "action must be send or receive"})
		}
		channel := nodeMapGet(operation, "channel")
		if channel == nil {
			issues = append(issues, AsyncAPIIssue{Path: path + ".channel", Message: "channel is required"})
			return
		}
		resolved, ok := resolveAsyncAPIReference(root, channel)
		if !ok || resolved == nil || resolved.Kind != yaml.MappingNode {
			issues = append(issues, AsyncAPIIssue{Path: path + ".channel", Message: "the local channel reference cannot be resolved"})
		}
	})
	return issues
}

func walkAsyncAPIEntries(root, entries *yaml.Node, visit func(string, *yaml.Node)) {
	for i := 0; i+1 < len(entries.Content); i += 2 {
		visit(entries.Content[i].Value, nodeLocalTarget(root, entries.Content[i+1]))
	}
}

func resolveAsyncAPIReference(root, node *yaml.Node) (*yaml.Node, bool) {
	current := nodeDeref(node)
	seen := map[string]bool{}
	for current != nil && current.Kind == yaml.MappingNode {
		ref := nodeScalar(current, "$ref")
		if ref == "" || !strings.HasPrefix(ref, "#/") {
			return current, true
		}
		if seen[ref] || len(seen) >= maxRefHops {
			return nil, false
		}
		seen[ref] = true
		target := nodeDeref(root)
		for part := range strings.SplitSeq(strings.TrimPrefix(ref, "#/"), "/") {
			part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
			target = nodeMapGet(target, part)
			if target == nil {
				return nil, false
			}
		}
		current = target
	}
	return current, current != nil
}
