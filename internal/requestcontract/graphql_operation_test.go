package requestcontract

import (
	jsonv1 "encoding/json"
	"strings"
	"testing"
)

func TestGraphQLBodyOperationNameAndSubscriptionGuard(t *testing.T) {
	t.Run("operation name is preserved", func(t *testing.T) {
		req := Request{Bodies: []Body{{
			Type:                 "graphql",
			Raw:                  "query A { a } query B { b }",
			GraphqlVariables:     "{}",
			GraphqlOperationName: "B",
		}}}
		body, contentType, skip := RequestBodyString(req, nil)
		if skip != "" {
			t.Fatal(skip)
		}
		if contentType != "application/json" {
			t.Fatalf("content type = %q", contentType)
		}
		var payload map[string]any
		if err := jsonv1.Unmarshal([]byte(body), &payload); err != nil {
			t.Fatal(err)
		}
		if payload["operationName"] != "B" {
			t.Fatalf("payload = %s", body)
		}
	})

	t.Run("subscription needs the websocket client", func(t *testing.T) {
		req := Request{Bodies: []Body{{Type: "graphql", Raw: "subscription Viewer { viewer { id } }"}}}
		_, _, skip := RequestBodyString(req, nil)
		if !strings.Contains(skip, "WebSocket client") {
			t.Fatalf("skip = %q", skip)
		}
	})
}
