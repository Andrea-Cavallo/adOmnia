package lsp

import (
	"bytes"
	"encoding/json"
	"strings"
)

// SetURIMapper must be called before Run. Local connections skip this entirely.
func (c *Conn) SetURIMapper(mapper func(string, bool) string) { c.mapURI = mapper }

// Translate structured URI fields and WorkspaceEdit.changes keys, never
// arbitrary document text. Preserve JSON-RPC ids without float conversion.
func mapFrameURIs(data []byte, mapper func(string, bool) string, outbound bool) ([]byte, error) {
	if !bytes.Contains(data, []byte("file:")) {
		return data, nil
	}
	var message any
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := d.Decode(&message); err != nil {
		return nil, err
	}
	var walk func(any, string) any
	walk = func(value any, key string) any {
		switch v := value.(type) {
		case map[string]any:
			for k, item := range v {
				name := k
				if key == "changes" && strings.HasPrefix(k, "file:") {
					name = mapper(k, outbound)
					if name != k {
						delete(v, k)
					}
				}
				v[name] = walk(item, k)
			}
		case []any:
			for i, item := range v {
				v[i] = walk(item, key)
			}
		case string:
			if strings.HasPrefix(v, "file:") && (strings.HasSuffix(strings.ToLower(key), "uri") || key == "arguments" || key == "uris") {
				return mapper(v, outbound)
			}
		}
		return value
	}
	return json.Marshal(walk(message, ""))
}
