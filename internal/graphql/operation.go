// Package graphql provides shared GraphQL document helpers for HTTP and
// WebSocket request pipelines.
package graphql

import (
	"encoding/json"
	"strings"
)

type operation struct {
	kind string
	name string
}

func isNameStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func documentOperations(query string) []operation {
	var ops []operation
	depth := 0
	pending := ""
	expectName := false
	for i := 0; i < len(query); {
		c := query[i]
		switch {
		case c == '#':
			for i < len(query) && query[i] != '\n' {
				i++
			}
			continue
		case strings.HasPrefix(query[i:], `"""`):
			end := strings.Index(query[i+3:], `"""`)
			if end < 0 {
				return ops
			}
			i += end + 6
			continue
		case c == '"':
			i++
			for i < len(query) && query[i] != '"' {
				if query[i] == '\\' {
					i++
				}
				i++
			}
			i++
			continue
		case c == '{':
			if depth == 0 {
				if pending == "" {
					ops = append(ops, operation{kind: "query"})
				}
				pending = ""
				expectName = false
			}
			depth++
		case c == '}':
			if depth > 0 {
				depth--
			}
		case isNameStart(c):
			start := i
			for i < len(query) && (isNameStart(query[i]) || query[i] >= '0' && query[i] <= '9') {
				i++
			}
			word := query[start:i]
			if depth == 0 {
				switch {
				case expectName:
					ops[len(ops)-1].name = word
					expectName = false
				case pending == "" && (word == "query" || word == "mutation" || word == "subscription"):
					ops = append(ops, operation{kind: word})
					pending = word
					expectName = true
				case pending == "" && word == "fragment":
					pending = word
				}
			}
			continue
		case c == '(' || c == '@' || c == '$':
			if depth == 0 {
				expectName = false
			}
		}
		i++
	}
	return ops
}

// OperationKind returns query, mutation or subscription for the selected
// operation in a GraphQL JSON body or raw document. It returns an empty string
// when the operation is ambiguous or cannot be determined. The scanner is a
// heuristic for request routing, not a GraphQL validator.
func OperationKind(body string) string {
	var payload struct {
		Query         string `json:"query"`
		OperationName string `json:"operationName"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(body)), &payload) != nil {
		payload.Query = body
	}
	ops := documentOperations(payload.Query)
	name := strings.TrimSpace(payload.OperationName)
	if name == "" {
		if len(ops) == 1 {
			return ops[0].kind
		}
		return ""
	}
	for _, op := range ops {
		if op.name == name {
			return op.kind
		}
	}
	return ""
}
