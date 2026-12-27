package agentmode

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func TestScopedToolBridgeInjectedPreparerRedactsResolvedSecrets(t *testing.T) {
	const secret = "resolved-by-parent-secret"
	saved := requestcontract.Request{ID: "req-1", Name: "Health", Type: "request", Method: http.MethodGet, URL: "https://known.example/health"}
	fixture := newToolFixture(t, toolFixtureOptions{
		thread:   Thread{Title: "prepared", AllowedHosts: []string{"known.example"}},
		snapshot: WorkspaceSnapshot{Collection: toolTestCollection(t, saved)},
		prepare: toolRequestPreparerFunc(func(_ context.Context, _ ThreadRef, _ requestcontract.Request, _ map[string]string) (httpexec.HTTPExecRequest, []string, error) {
			return httpexec.HTTPExecRequest{
				Method: http.MethodGet, URL: "https://known.example/health", TimeoutMs: 1000,
				Headers: map[string]string{"Authorization": secret}, FollowRedirects: true,
			}, []string{secret}, nil
		}),
		transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			if request.Header.Get("Authorization") != secret {
				t.Errorf("resolved credential was not sent: %v", request.Header)
			}
			response := adapterTestResponse(http.StatusOK, "token="+secret)
			response.Header.Set("X-Secret", secret)
			return response, nil
		}),
	})
	result, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolRunRequest, `{"requestId":"req-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError || strings.Contains(result.Text, secret) || !strings.Contains(result.Text, "[secret]") {
		t.Fatalf("prepared result = %+v", result)
	}
}

func TestScopedToolBridgeInjectedPreparerCannotBypassDestination(t *testing.T) {
	var calls atomic.Int32
	saved := requestcontract.Request{ID: "req-1", Name: "Health", Type: "request", Method: http.MethodGet, URL: "https://known.example/health"}
	fixture := newToolFixture(t, toolFixtureOptions{
		thread:   Thread{Title: "prepared policy", AllowedHosts: []string{"known.example", "foreign.example"}},
		snapshot: WorkspaceSnapshot{Collection: toolTestCollection(t, saved)},
		prepare: toolRequestPreparerFunc(func(context.Context, ThreadRef, requestcontract.Request, map[string]string) (httpexec.HTTPExecRequest, []string, error) {
			return httpexec.HTTPExecRequest{Method: http.MethodGet, URL: "https://foreign.example/health", TimeoutMs: 1000}, nil, nil
		}),
		transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			calls.Add(1)
			return adapterTestResponse(http.StatusOK, `{}`), nil
		}),
	})
	_, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolRunRequest, `{"requestId":"req-1"}`))
	if !errors.Is(err, ErrDestinationDenied) || calls.Load() != 0 {
		t.Fatalf("prepared destination error = %v, calls=%d", err, calls.Load())
	}
}

func TestScopedToolBridgeBoundsResponseText(t *testing.T) {
	saved := requestcontract.Request{ID: "req-1", Name: "Health", Type: "request", Method: http.MethodGet, URL: "https://known.example/health"}
	fixture := newToolFixture(t, toolFixtureOptions{
		thread:   Thread{Title: "bounded", AllowedHosts: []string{"known.example"}},
		snapshot: WorkspaceSnapshot{Collection: toolTestCollection(t, saved)},
		prepare: toolRequestPreparerFunc(func(context.Context, ThreadRef, requestcontract.Request, map[string]string) (httpexec.HTTPExecRequest, []string, error) {
			return httpexec.HTTPExecRequest{Method: http.MethodGet, URL: "https://known.example/health", TimeoutMs: 1000}, nil, nil
		}),
		transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return adapterTestResponse(http.StatusOK, strings.Repeat("x", maxToolResponseBytes+1024)), nil
		}),
	})
	result, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolRunRequest, `{"requestId":"req-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Text) > maxStoredToolResultBytes+200 || !strings.Contains(result.Text, "not kept") {
		t.Fatalf("unbounded tool result: %d bytes", len(result.Text))
	}
}

func TestScopedToolBridgeCloseCancelsWorkspaceCall(t *testing.T) {
	started := make(chan struct{})
	var startOnce sync.Once
	source := workspaceSourceFunc(func(ctx context.Context, _ ThreadRef, _ Thread) (WorkspaceSnapshot, error) {
		startOnce.Do(func() { close(started) })
		<-ctx.Done()
		return WorkspaceSnapshot{}, ctx.Err()
	})
	fixture := newToolFixture(t, toolFixtureOptions{thread: Thread{Title: "close"}, source: source})
	callDone := make(chan error, 1)
	go func() {
		_, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolListRequests, `{}`))
		callDone <- err
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("workspace call did not start")
	}
	closeDone := make(chan error, 1)
	go func() { closeDone <- fixture.bridge.Close() }()
	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatalf("close: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("bridge close did not finish")
	}
	if err := <-callDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("workspace call error = %v", err)
	}
	if _, err := fixture.bridge.CallTool(t.Context(), toolTestCall(fixture.ref, ToolListRequests, `{}`)); !errors.Is(err, ErrAdapterClosed) {
		t.Fatalf("call after close = %v", err)
	}
}

func TestScopedToolBridgeHonorsCallerCancellation(t *testing.T) {
	started := make(chan struct{})
	var startOnce sync.Once
	source := workspaceSourceFunc(func(ctx context.Context, _ ThreadRef, _ Thread) (WorkspaceSnapshot, error) {
		startOnce.Do(func() { close(started) })
		<-ctx.Done()
		return WorkspaceSnapshot{}, ctx.Err()
	})
	fixture := newToolFixture(t, toolFixtureOptions{thread: Thread{Title: "cancel"}, source: source})
	ctx, cancel := context.WithCancel(t.Context())
	callDone := make(chan error, 1)
	go func() {
		_, err := fixture.bridge.CallTool(ctx, toolTestCall(fixture.ref, ToolListRequests, `{}`))
		callDone <- err
	}()
	<-started
	cancel()
	select {
	case err := <-callDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("caller cancellation = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("caller cancellation did not reach workspace source")
	}
}
