package ws

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestGraphQLSubscriptionPayloadsCompactsOperationAndConnectionPayload(t *testing.T) {
	t.Parallel()
	req := graphqlHTTPRequest{
		Body: ` 
			{"query":"subscription OnTick($n: Int) { tick(n: $n) }","variables":{"n":2},"operationName":"OnTick"}
		`,
		GraphQLConnectionPayload: "{\n  \"authToken\": \"abc\"\n}",
	}
	subscribe, init, err := graphqlSubscriptionPayloads(req)
	if err != nil {
		t.Fatal(err)
	}
	wantSubscribe := `{"query":"subscription OnTick($n: Int) { tick(n: $n) }","variables":{"n":2},"operationName":"OnTick"}`
	if string(subscribe) != wantSubscribe {
		t.Fatalf("subscribe payload = %s, want %s", subscribe, wantSubscribe)
	}
	if string(init) != `{"authToken":"abc"}` {
		t.Fatalf("connection payload = %s, want compact object", init)
	}
}

func TestGraphQLSubscriptionPayloadsWithoutConnectionPayload(t *testing.T) {
	t.Parallel()
	subscribe, init, err := graphqlSubscriptionPayloads(graphqlHTTPRequest{Body: `{"query":"subscription { tick }"}`})
	if err != nil {
		t.Fatal(err)
	}
	if string(subscribe) != `{"query":"subscription { tick }"}` {
		t.Fatalf("subscribe payload = %s", subscribe)
	}
	if init != nil {
		t.Fatalf("connection payload = %s, want nil", init)
	}
}

func TestGraphQLSubscriptionPayloadsRejectsBadPayloads(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		req  graphqlHTTPRequest
		want string
	}{
		{"empty body", graphqlHTTPRequest{}, "GraphQL query is empty"},
		{"empty query", graphqlHTTPRequest{Body: `{"query":"  "}`}, "GraphQL query is empty"},
		{"missing query", graphqlHTTPRequest{Body: `{}`}, "GraphQL query is empty"},
		{"connection payload not an object", graphqlHTTPRequest{Body: `{"query":"subscription { tick }"}`, GraphQLConnectionPayload: `["token"]`}, "GraphQL connection payload must be a JSON object"},
		{"connection payload not JSON", graphqlHTTPRequest{Body: `{"query":"subscription { tick }"}`, GraphQLConnectionPayload: `{token}`}, "GraphQL connection payload must be a JSON object"},
		{"connection payload null", graphqlHTTPRequest{Body: `{"query":"subscription { tick }"}`, GraphQLConnectionPayload: `null`}, "GraphQL connection payload must be a JSON object"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := graphqlSubscriptionPayloads(tc.req)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestGraphQLSubscriptionPayloadsRejectsMalformedOperation(t *testing.T) {
	t.Parallel()
	_, _, err := graphqlSubscriptionPayloads(graphqlHTTPRequest{Body: `{not-json}`})
	if err == nil || !strings.HasPrefix(err.Error(), "GraphQL subscription payload is not valid JSON: ") {
		t.Fatalf("error = %v, want malformed payload error", err)
	}
}

func TestGraphQLSubprotocolsRespectAnExplicitHeader(t *testing.T) {
	t.Parallel()
	headers := http.Header{}
	if got := graphqlSubprotocols(headers); len(got) != 2 || got[0] != graphqlTransportWSProtocol || got[1] != graphqlLegacyWSProtocol {
		t.Fatalf("unexpected default subprotocols: %v", got)
	}
	headers.Set("Sec-WebSocket-Protocol", graphqlLegacyWSProtocol)
	if got := graphqlSubprotocols(headers); got != nil {
		t.Fatalf("expected the user's header to win, got %v", got)
	}
	headers.Set("Sec-WebSocket-Protocol", "  ")
	if got := graphqlSubprotocols(headers); len(got) != 2 {
		t.Fatalf("blank header should use defaults, got %v", got)
	}
}

func TestGraphQLErrorText(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		`[{"message":"a"},{"message":"b"}]`: "a; b",
		`{"message":"denied"}`:              "denied",
		`"plain"`:                           "plain",
		``:                                  "no details",
		`null`:                              "no details",
		`{"code":4}`:                        `{"code":4}`,
		`[{"message":" "},{"message":"b"}]`: "b",
	}
	for raw, want := range cases {
		if got := graphqlErrorText(json.RawMessage(raw)); got != want {
			t.Errorf("graphqlErrorText(%s) = %q, want %q", raw, got, want)
		}
	}
}

func TestGraphQLWSFrameJSON(t *testing.T) {
	t.Parallel()
	frame := graphqlWSFrame{ID: graphqlSubscriptionID, Type: "subscribe", Payload: json.RawMessage(`{"query":"subscription { tick }"}`)}
	data, err := json.Marshal(frame)
	if err != nil {
		t.Fatal(err)
	}
	var decoded graphqlWSFrame
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.ID != frame.ID || decoded.Type != frame.Type || string(decoded.Payload) != string(frame.Payload) {
		t.Fatalf("frame round trip = %+v, want %+v", decoded, frame)
	}
}
