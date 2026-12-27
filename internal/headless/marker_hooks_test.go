package headless

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func TestDefaultMarkerHooksCoverRunnersAndRedactResults(t *testing.T) {
	previous := SetMarkerHooks(MarkerHooks{
		ResolveRequest: func(_ context.Context, req *requestcontract.Request, _ map[string]string) error {
			req.URL = strings.ReplaceAll(req.URL, "{{adomniaRef:encoded}}", "resolved")
			return nil
		},
		Redact: func(text string) string {
			return strings.ReplaceAll(text, "s3cr3t", "[secret]")
		},
	})
	defer SetMarkerHooks(previous)

	var sentURL string
	result := Execute(context.Background(), requestcontract.Request{Method: "GET", URL: "http://example.test/{{adomniaRef:encoded}}"}, nil, Options{
		Send: func(_ context.Context, payload httpexec.HTTPExecRequest) (httpexec.HTTPExecResponse, time.Duration) {
			sentURL = payload.URL
			return httpexec.HTTPExecResponse{
				Status: 200,
				Body:   "s3cr3t",
				Headers: map[string]string{
					"X-Token": "s3cr3t",
				},
			}, time.Millisecond
		},
	})
	if result.Error != "" || sentURL != "http://example.test/resolved" {
		t.Fatalf("result = %+v, sent URL = %q", result, sentURL)
	}
	if result.Response.Body != "[secret]" || result.Response.Headers["X-Token"] != "[secret]" {
		t.Fatalf("unredacted response = %+v", result.Response)
	}
}

func TestExplicitMarkerHooksOverrideDefaults(t *testing.T) {
	previous := SetMarkerHooks(MarkerHooks{
		ResolveRequest: func(context.Context, *requestcontract.Request, map[string]string) error {
			t.Fatal("default resolver must be overridden")
			return nil
		},
	})
	defer SetMarkerHooks(previous)

	called := false
	result := Execute(context.Background(), requestcontract.Request{Method: "GET", URL: "http://example.test"}, nil, Options{
		ResolveRequestMarkers: func(context.Context, *requestcontract.Request, map[string]string) error {
			called = true
			return nil
		},
		Send: func(context.Context, httpexec.HTTPExecRequest) (httpexec.HTTPExecResponse, time.Duration) {
			return httpexec.HTTPExecResponse{Status: 204}, time.Millisecond
		},
	})
	if !called || result.Error != "" {
		t.Fatalf("called = %v, result = %+v", called, result)
	}
}
