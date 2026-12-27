package oassync

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// serverPlaceholder matches a {variable} placeholder inside a server URL.
var serverPlaceholder = regexp.MustCompile(`\{([^{}]+)\}`)

// ServerVariable is one base URL alternative mapped from a spec server: a
// variable row like the collection variables it feeds. The first row of a group
// is Enabled, the alternatives are not.
type ServerVariable struct {
	Key         string `json:"key"`
	Value       string `json:"value"`
	Enabled     bool   `json:"enabled"`
	Description string `json:"description,omitempty"`
}

// OperationServers maps one operation to its base URL template and, when the
// operation declares its own servers, the alternative rows that override the
// collection variables.
type OperationServers struct {
	// Base is the "{{baseUrl}}"-style template prepended to the operation path,
	// or "" when the spec declares no server for the operation at all.
	Base string
	// Alternatives is set only when the operation's own server rows differ from
	// ServerMapping.Variables; nil means "inherit the collection variables".
	Alternatives []ServerVariable
}

// ServerMapping is the result of mapping the servers of a spec: the collection
// level base URL variables and the per-operation overrides, keyed by
// OperationKey.
type ServerMapping struct {
	Variables  []ServerVariable
	Operations map[string]OperationServers
}

// specServer is one server declaration of a spec: a URL template, with the
// {variables} already substituted, and its description.
type specServer struct {
	url         string
	description string
}

// MapServers maps the servers declared by a spec to base URL variables.
// Document-level servers become the collection variables; operation-level (or
// path-item-level) servers become per-operation alternatives, keyed by
// OperationKey. sourceURL, when non-empty, resolves relative server URLs
// against the address the spec was read from; pass "" for a local file.
// Swagger documents without servers fall back to scheme://host+basePath.
// Variable names are baseUrl, baseUrl2, ... skipping names already used by
// path or server templates.
func MapServers(spec map[string]any, sourceURL string) ServerMapping {
	rootServers := declaredServers(spec)
	if len(rootServers) == 0 {
		host, basePath := stringValue(spec, "host"), stringValue(spec, "basePath")
		base := basePath
		if host != "" {
			scheme := "https"
			if schemes := arrayValue(spec["schemes"]); len(schemes) > 0 {
				scheme = textValue(schemes[0])
			}
			base = scheme + "://" + host + basePath
		}
		if base != "" {
			rootServers = []specServer{{url: base}}
		}
	}
	groups := [][]specServer{rootServers}
	operationGroups := map[string]int{}
	reserved := map[string]bool{}
	reserve := func(text string) {
		for _, match := range serverPlaceholder.FindAllStringSubmatch(text, -1) {
			reserved[match[1]] = true
		}
	}
	paths := nestedMap(spec, "paths")
	for _, path := range sortedKeys(paths) {
		reserve(path)
		item := resolveRefObject(spec, paths[path])
		for _, method := range operationMethods {
			operation := resolveRefObject(spec, item[method])
			if operation == nil {
				continue
			}
			group := declaredServers(operation)
			if len(group) == 0 {
				group = declaredServers(item)
			}
			index := 0
			if len(group) > 0 {
				index = len(groups)
				groups = append(groups, group)
			}
			operationGroups[OperationKey(method, path)] = index
		}
	}
	for _, group := range groups {
		for _, server := range group {
			reserve(server.url)
		}
	}
	key := "baseUrl"
	for sequence := 2; reserved[key]; sequence++ {
		key = fmt.Sprintf("baseUrl%d", sequence)
	}
	rowsFor := func(group []specServer) []ServerVariable {
		var rows []ServerVariable
		labels := map[string][]string{}
		seen := map[string]bool{}
		for _, server := range group {
			target := server.url
			if sourceURL != "" {
				if base, err := url.Parse(sourceURL); err == nil {
					target = resolveServerURL(base, target)
				}
			}
			target = strings.TrimRight(target, "/")
			if !seen[target] {
				seen[target] = true
				rows = append(rows, ServerVariable{Key: key, Value: target, Enabled: len(rows) == 0})
			}
			if server.description != "" && !slices.Contains(labels[target], server.description) {
				labels[target] = append(labels[target], server.description)
			}
		}
		for i := range rows {
			if names := labels[rows[i].Value]; len(names) > 0 {
				rows[i].Description = strings.Join(names, ", ") + " server from the spec"
			} else {
				rows[i].Description = "Server from the spec"
			}
		}
		return rows
	}
	sameRows := func(left, right []ServerVariable) bool {
		if len(left) != len(right) {
			return false
		}
		for i := range left {
			if left[i].Value != right[i].Value {
				return false
			}
		}
		return true
	}
	mapping := ServerMapping{Variables: rowsFor(groups[0]), Operations: map[string]OperationServers{}}
	for operation, index := range operationGroups {
		rows := rowsFor(groups[index])
		if len(rows) == 0 {
			continue
		}
		servers := OperationServers{Base: "{{" + key + "}}"}
		if index != 0 && !sameRows(rows, mapping.Variables) {
			servers.Alternatives = rows
		}
		mapping.Operations[operation] = servers
	}
	return mapping
}

// declaredServers returns the servers declared on item (a document, path item
// or operation), with {variable} placeholders substituted from the server
// variables: the default wins, then the first enum value, then a {{variable}}
// template is kept. Servers with an empty URL are skipped.
func declaredServers(item map[string]any) []specServer {
	var servers []specServer
	for _, server := range mapSlice(item["servers"]) {
		variables := nestedMap(server, "variables")
		target := serverPlaceholder.ReplaceAllStringFunc(stringValue(server, "url"), func(match string) string {
			key := match[1 : len(match)-1]
			variable, _ := variables[key].(map[string]any)
			if value := variable["default"]; value != nil {
				return textValue(value)
			}
			if values := arrayValue(variable["enum"]); len(values) > 0 && values[0] != nil {
				return textValue(values[0])
			}
			return "{{" + key + "}}"
		})
		if target = strings.TrimSpace(target); target != "" {
			servers = append(servers, specServer{url: target, description: strings.TrimSpace(stringValue(server, "description"))})
		}
	}
	return servers
}

// resolveServerURL resolves a possibly relative server URL against the URL the
// spec was read from. Absolute URLs and {{variable}} templates stay untouched;
// the template braces escaped by url.String are put back.
func resolveServerURL(base *url.URL, target string) string {
	if strings.HasPrefix(target, "{{") {
		return target
	}
	parsed, err := url.Parse(target)
	if err != nil || parsed.IsAbs() {
		return target
	}
	return strings.NewReplacer("%7B", "{", "%7D", "}").Replace(base.ResolveReference(parsed).String())
}
