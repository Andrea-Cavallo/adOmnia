package agentmode

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

type connectionResolverFunc func(context.Context, string) (ProviderConnection, error)

func (f connectionResolverFunc) ResolveConnection(ctx context.Context, id string) (ProviderConnection, error) {
	return f(ctx, id)
}

type providerAuthorizerFunc func(context.Context, ProviderDestination) error

func (f providerAuthorizerFunc) AuthorizeProvider(ctx context.Context, destination ProviderDestination) error {
	return f(ctx, destination)
}

type workspaceSourceFunc func(context.Context, ThreadRef, Thread) (WorkspaceSnapshot, error)

func (f workspaceSourceFunc) LoadWorkspace(ctx context.Context, ref ThreadRef, thread Thread) (WorkspaceSnapshot, error) {
	return f(ctx, ref, thread)
}

type toolRequestPreparerFunc func(context.Context, ThreadRef, requestcontract.Request, map[string]string) (httpexec.HTTPExecRequest, []string, error)

func (f toolRequestPreparerFunc) PrepareToolRequest(ctx context.Context, ref ThreadRef, request requestcontract.Request, variables map[string]string) (httpexec.HTTPExecRequest, []string, error) {
	return f(ctx, ref, request, variables)
}

func adapterTestResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func waitForAdapterCondition(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("condition was not met before the deadline")
		}
		time.Sleep(time.Millisecond)
	}
}
