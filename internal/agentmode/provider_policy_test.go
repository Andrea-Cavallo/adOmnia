package agentmode

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
)

type projectProviderAuthorizerFunc func(context.Context, Thread, ProviderDestination) error

func (f projectProviderAuthorizerFunc) AuthorizeProjectProvider(ctx context.Context, thread Thread, destination ProviderDestination) error {
	return f(ctx, thread, destination)
}

func TestScopedProviderAuthorizerChecksThreadAndProject(t *testing.T) {
	openTestStorage(t)
	history := &History{}
	scope := defaultTestScope()
	created, err := history.StartThread(Thread{
		ID: "thread-provider", Workspace: scope.Workspace, WorkspaceID: scope.WorkspaceID,
		Title: "provider", ConnectionID: "connection-1", AllowedHosts: []string{"api.example.com"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ref := refForScope(created.ID, scope)
	projectCalls := 0
	authorizer, err := NewScopedProviderAuthorizer(history, projectProviderAuthorizerFunc(func(_ context.Context, thread Thread, destination ProviderDestination) error {
		projectCalls++
		if thread.ID != created.ID || destination.Local() {
			t.Errorf("unexpected project input: thread=%+v destination=%+v", thread, destination)
		}
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	destination := ProviderDestination{
		Ref: ref, ThreadID: created.ID, TurnID: "turn-1", ConnectionID: "connection-1",
		RequestedConnectionID: "connection-1", Endpoint: "https://api.example.com/v1/chat/completions",
	}
	if err := authorizer.AuthorizeProvider(t.Context(), destination); err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if projectCalls != 1 {
		t.Fatalf("project calls = %d", projectCalls)
	}

	for _, test := range []struct {
		name       string
		mutate     func(*ProviderDestination)
		projectErr error
		want       error
		wantText   string
	}{
		{name: "missing scope", mutate: func(d *ProviderDestination) { d.Ref = ThreadRef{} }, want: ErrDestinationDenied},
		{name: "cross scope", mutate: func(d *ProviderDestination) { d.Ref.WorkspaceID = "other" }, want: ErrDestinationDenied},
		{name: "connection mismatch", mutate: func(d *ProviderDestination) { d.RequestedConnectionID = "other" }, want: ErrDestinationDenied},
		{name: "foreign host", mutate: func(d *ProviderDestination) { d.Endpoint = "https://foreign.example/v1/chat/completions" }, want: ErrDestinationDenied},
		{name: "project off", projectErr: errors.New("off"), wantText: "project AI policy"},
	} {
		t.Run(test.name, func(t *testing.T) {
			candidate := destination
			if test.mutate != nil {
				test.mutate(&candidate)
			}
			calls := 0
			scoped, err := NewScopedProviderAuthorizer(history, projectProviderAuthorizerFunc(func(context.Context, Thread, ProviderDestination) error {
				calls++
				return test.projectErr
			}))
			if err != nil {
				t.Fatal(err)
			}
			err = scoped.AuthorizeProvider(t.Context(), candidate)
			if err == nil {
				t.Fatal("authorization unexpectedly passed")
			}
			if test.want != nil && !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
			if test.wantText != "" && !strings.Contains(err.Error(), test.wantText) {
				t.Fatalf("error = %v, want text %q", err, test.wantText)
			}
			if errors.Is(test.want, ErrDestinationDenied) && calls != 0 {
				t.Fatalf("project policy ran %d times after thread denial", calls)
			}
		})
	}
}

func TestProviderDestinationLocalUsesNetworkPolicy(t *testing.T) {
	local := ProviderDestination{Endpoint: "http://127.0.0.1:1234/v1/chat/completions"}
	remote := ProviderDestination{Endpoint: "https://api.example.com/v1/chat/completions"}
	if !local.Local() || remote.Local() {
		t.Fatalf("local classification: local=%v remote=%v", local.Local(), remote.Local())
	}
}

func TestHTTPProviderDestinationIncludesTurnScope(t *testing.T) {
	ref := ThreadRef{ThreadID: "thread-1", Workspace: "/work/orders", WorkspaceID: "orders"}
	destinationSeen := make(chan ProviderDestination, 1)
	provider, err := NewHTTPProvider(ProviderConfig{
		Connections: connectionResolverFunc(func(context.Context, string) (ProviderConnection, error) {
			return ProviderConnection{
				ID: "connection-1", Kind: connections.KindCompatible, Provider: connections.ProviderOpenAI,
				BaseURL: "https://api.example.com/v1", Model: "model",
			}, nil
		}),
		Authorize: providerAuthorizerFunc(func(_ context.Context, destination ProviderDestination) error {
			destinationSeen <- destination
			return nil
		}),
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return adapterTestResponse(http.StatusOK, `{"choices":[]}`), nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = provider.Close() })
	ctx := withTurnScope(t.Context(), ref)
	_, err = provider.Complete(ctx, ProviderRequest{
		ThreadID: ref.ThreadID, TurnID: "turn-1", ConnectionID: "connection-1", Messages: []Message{userMessage("hello")},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	destination := <-destinationSeen
	if destination.Ref != ref || destination.RequestedConnectionID != "connection-1" {
		t.Fatalf("destination scope = %+v", destination)
	}
}
