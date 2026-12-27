// Package client implements the portable MCP JSON-RPC protocol over HTTP and authorized stdio.
// The runtime correlates response IDs, negotiates sessions, bounds retained HTTP endpoints,
// and owns cancellation and child processes. Wire helpers retain encoding/json/v1 for RawMessage
// and number compatibility with existing MCP payloads.
package client
