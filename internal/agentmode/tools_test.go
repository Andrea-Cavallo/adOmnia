package agentmode

import (
	"context"
	jsonv1 "encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/collectionfs"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

type toolFixtureOptions struct {
	thread    Thread
	snapshot  WorkspaceSnapshot
	source    WorkspaceSource
	prepare   ToolRequestPreparer
	transport http.RoundTripper
}

type toolFixture struct {
	bridge  *ScopedToolBridge
	history *History
	thread  Thread
	ref     ThreadRef
}

func newToolFixture(t *testing.T, options toolFixtureOptions) toolFixture {
	t.Helper()
	openTestStorage(t)
	history := &History{}
	scope := defaultTestScope()
	options.thread.Workspace = scope.Workspace
	options.thread.WorkspaceID = scope.WorkspaceID
	if options.thread.ID == "" {
		options.thread.ID = "thread-tools"
	}
	if options.thread.Collection == "" {
		options.thread.Collection = "collection-1"
	}
	created, err := history.StartThread(options.thread)
	if err != nil {
		t.Fatalf("start tool thread: %v", err)
	}
	ref := refForScope(created.ID, scope)
	if options.snapshot.Ref.ThreadID == "" {
		options.snapshot.Ref = ref
	}
	if options.snapshot.CollectionRef == "" {
		options.snapshot.CollectionRef = created.Collection
	}
	if options.snapshot.Collection.ID == "" {
		options.snapshot.Collection.ID = created.Collection
	}
	if options.snapshot.Collection.Name == "" {
		options.snapshot.Collection.Name = "Orders"
	}
	source := options.source
	if source == nil {
		source = workspaceSourceFunc(func(context.Context, ThreadRef, Thread) (WorkspaceSnapshot, error) {
			return options.snapshot, nil
		})
	}
	bridge, err := NewScopedToolBridge(ToolBridgeConfig{
		History: history, Workspace: source, Prepare: options.prepare, Transport: options.transport,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bridge.Close() })
	return toolFixture{bridge: bridge, history: history, thread: created, ref: ref}
}

func toolTestCollection(t *testing.T, request requestcontract.Request) collectionfs.Collection {
	t.Helper()
	raw, err := jsonutil.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	return collectionfs.Collection{
		ID: "collection-1", Name: "Orders",
		Children: []collectionfs.Node{{
			ID: request.ID, Name: request.Name, Type: "request", Raw: jsonv1.RawMessage(raw),
		}},
	}
}

func toolTestCall(ref ThreadRef, name, input string) ToolCall {
	return ToolCall{Ref: ref, TurnID: "turn-1", ID: "call-1", Name: name, Input: input}
}

func TestScopedToolBridgeRunsSavedSafeRequestWithRedaction(t *testing.T) {
	const secret = "saved-environment-secret"
	requestSeen := make(chan *http.Request, 1)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requestSeen <- request.Clone(request.Context())
		writer.Header().Set("Set-Cookie", "session="+secret)
		if _, err := writer.Write([]byte("health " + secret)); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	defer server.Close()
	saved := requestcontract.Request{
		ID: "req-1", Name: "Health", Type: "request", Method: http.MethodGet, URL: "{{baseUrl}}/health",
		Auth:    requestcontract.Auth{Type: "bearer", Token: "{{token}}"},
		Headers: []requestcontract.KVRow{{Key: "X-Ordinary", Value: "visible", Enabled: true}},
	}
	collection := toolTestCollection(t, saved)
	fixture := newToolFixture(t, toolFixtureOptions{
		thread: Thread{Title: "tools", Environment: "dev", AllowedHosts: []string{destinationHost(server.URL)}},
		snapshot: WorkspaceSnapshot{
			Collection: collection,
			Environments: []collectionfs.Environment{{
				Name: "dev", Variables: []requestcontract.Variable{
					{Key: "baseUrl", Value: server.URL, Enabled: true},
					{Key: "token", Value: secret, Enabled: true, Secret: true},
				},
			}},
		},
	})

	definitions, err := fixture.bridge.ListTools(t.Context(), fixture.ref)
	if err != nil || len(definitions) != 5 {
		t.Fatalf("list tools = %d, %v", len(definitions), err)
	}
	for _, definition := range definitions {
		if !jsonv1.Valid([]byte(definition.InputSchema)) {
			t.Errorf("tool %s schema is invalid: %s", definition.Name, definition.InputSchema)
		}
	}
	result, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolRunRequest, `{"requestId":"req-1"}`))
	if err != nil {
		t.Fatalf("run saved request: %v", err)
	}
	if result.IsError || strings.Contains(result.Text, secret) || !strings.Contains(result.Text, "health [secret]") {
		t.Fatalf("tool result = %+v", result)
	}
	if strings.Contains(result.Text, "Set-Cookie") {
		t.Fatalf("response cookie was returned: %s", result.Text)
	}
	seen := <-requestSeen
	if seen.Header.Get("Authorization") != "Bearer "+secret || seen.URL.Path != "/health" {
		t.Fatalf("saved request reached server incorrectly: %s, %v", seen.URL.Path, seen.Header)
	}

	for _, call := range []ToolCall{
		toolTestCall(fixture.ref, ToolListRequests, `{}`),
		toolTestCall(fixture.ref, ToolGetRequest, `{"requestId":"req-1"}`),
		toolTestCall(fixture.ref, ToolListEnvironments, `{}`),
	} {
		inspection, err := fixture.bridge.CallTool(t.Context(), call)
		if err != nil {
			t.Fatalf("inspect with %s: %v", call.Name, err)
		}
		if strings.Contains(inspection.Text, secret) {
			t.Fatalf("%s leaked a secret: %s", call.Name, inspection.Text)
		}
	}
}

func TestScopedToolBridgeDestinationAndMethodFailClosed(t *testing.T) {
	for _, test := range []struct {
		name        string
		method      string
		allowedHost []string
		input       string
		want        error
		wantText    string
	}{
		{
			name: "foreign call override", method: http.MethodGet,
			allowedHost: []string{"known.example", "foreign.example"},
			input:       `{"requestId":"req-1","variables":{"baseUrl":"https://foreign.example"}}`,
			want:        ErrDestinationDenied,
		},
		{
			name: "known but untrusted host", method: http.MethodGet,
			input: `{"requestId":"req-1"}`, want: ErrDestinationDenied,
		},
		{
			name: "unsafe saved method", method: http.MethodPost,
			allowedHost: []string{"known.example"}, input: `{"requestId":"req-1"}`, wantText: "read-only",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls atomic.Int32
			saved := requestcontract.Request{ID: "req-1", Name: "Health", Type: "request", Method: test.method, URL: "{{baseUrl}}/health"}
			collection := toolTestCollection(t, saved)
			collection.Variables = []requestcontract.Variable{{Key: "baseUrl", Value: "https://known.example", Enabled: true}}
			fixture := newToolFixture(t, toolFixtureOptions{
				thread:   Thread{Title: "policy", AllowedHosts: test.allowedHost},
				snapshot: WorkspaceSnapshot{Collection: collection},
				transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					calls.Add(1)
					return adapterTestResponse(http.StatusOK, `{}`), nil
				}),
			})
			result, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolRunRequest, test.input))
			if err == nil || !result.IsError {
				t.Fatalf("call = %+v, %v", result, err)
			}
			if test.want != nil && !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
			if test.wantText != "" && !strings.Contains(err.Error(), test.wantText) {
				t.Fatalf("error = %v, want text %q", err, test.wantText)
			}
			if calls.Load() != 0 {
				t.Fatalf("transport was called %d times", calls.Load())
			}
		})
	}
}

func TestScopedToolBridgeRejectsCrossScopeSnapshot(t *testing.T) {
	saved := requestcontract.Request{ID: "req-1", Name: "Health", Type: "request", Method: http.MethodGet, URL: "https://known.example/health"}
	fixture := newToolFixture(t, toolFixtureOptions{
		thread: Thread{Title: "scope", AllowedHosts: []string{"known.example"}},
		snapshot: WorkspaceSnapshot{
			Ref:        ThreadRef{ThreadID: "thread-tools", Workspace: "/other", WorkspaceID: "other"},
			Collection: toolTestCollection(t, saved),
		},
	})
	result, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolListRequests, `{}`))
	if !errors.Is(err, ErrToolScope) || !result.IsError {
		t.Fatalf("cross-scope result = %+v, %v", result, err)
	}
}

func TestScopedToolBridgeRejectsAdHocCredentials(t *testing.T) {
	for _, test := range []struct {
		name     string
		input    string
		wantText string
	}{
		{
			name:     "credential header",
			input:    `{"url":"https://known.example/health","headers":{"Authorization":"Bearer literal"}}`,
			wantText: "credential header",
		},
		{
			name:     "secret override",
			input:    `{"url":"https://known.example/health","variables":{"token":"literal"}}`,
			wantText: "secret variable",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls atomic.Int32
			saved := requestcontract.Request{ID: "req-1", Name: "Health", Type: "request", Method: http.MethodGet, URL: "https://known.example/health"}
			fixture := newToolFixture(t, toolFixtureOptions{
				thread:   Thread{Title: "ad-hoc", AllowedHosts: []string{"known.example"}},
				snapshot: WorkspaceSnapshot{Collection: toolTestCollection(t, saved)},
				transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					calls.Add(1)
					return adapterTestResponse(http.StatusOK, `{}`), nil
				}),
			})
			_, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolSendRequest, test.input))
			if err == nil || !strings.Contains(err.Error(), test.wantText) || calls.Load() != 0 {
				t.Fatalf("error = %v, calls=%d", err, calls.Load())
			}
		})
	}
}

func TestScopedToolBridgeDefaultPreparerRejectsMarkers(t *testing.T) {
	var calls atomic.Int32
	saved := requestcontract.Request{
		ID: "req-1", Name: "Health", Type: "request", Method: http.MethodGet, URL: "https://known.example/health",
		Headers: []requestcontract.KVRow{{Key: "X-Token", Value: "{{adomniaRef:secret}}", Enabled: true}},
	}
	fixture := newToolFixture(t, toolFixtureOptions{
		thread:   Thread{Title: "markers", AllowedHosts: []string{"known.example"}},
		snapshot: WorkspaceSnapshot{Collection: toolTestCollection(t, saved)},
		transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			calls.Add(1)
			return adapterTestResponse(http.StatusOK, `{}`), nil
		}),
	})
	_, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolRunRequest, `{"requestId":"req-1"}`))
	if err == nil || !strings.Contains(err.Error(), "unresolved") || calls.Load() != 0 {
		t.Fatalf("marker error = %v, calls=%d", err, calls.Load())
	}
}

func TestToolRequestInputRejectsUnknownFields(t *testing.T) {
	saved := requestcontract.Request{ID: "req-1", Name: "Health", Type: "request", Method: http.MethodGet, URL: "https://known.example"}
	fixture := newToolFixture(t, toolFixtureOptions{
		thread: Thread{Title: "input"}, snapshot: WorkspaceSnapshot{Collection: toolTestCollection(t, saved)},
	})
	_, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolGetRequest, `{"requestId":"req-1","admin":true}`))
	if err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("unknown field error = %v", err)
	}
}
