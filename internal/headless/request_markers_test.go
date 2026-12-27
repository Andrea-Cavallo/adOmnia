package headless

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func TestExecuteResolvesSavedRequestBeforePayloadValidation(t *testing.T) {
	const marker = "{{adomniaRef:encoded}}"
	req := requestcontract.Request{Method: "GET", URL: "http://example.test/" + marker}
	var sentURL string
	result := Execute(context.Background(), req, map[string]string{}, Options{
		ResolveRequestMarkers: func(_ context.Context, req *requestcontract.Request, _ map[string]string) error {
			req.URL = strings.ReplaceAll(req.URL, marker, "resolved")
			return nil
		},
		Send: func(_ context.Context, payload httpexec.HTTPExecRequest) (httpexec.HTTPExecResponse, time.Duration) {
			sentURL = payload.URL
			return httpexec.HTTPExecResponse{Status: 200}, time.Millisecond
		},
	})
	if result.Error != "" || !result.Sent || sentURL != "http://example.test/resolved" {
		t.Fatalf("result = %+v, sent URL = %q", result, sentURL)
	}
}

func TestExecuteMarkerFailuresHaveStableErrorCode(t *testing.T) {
	for _, test := range []struct {
		name    string
		options Options
	}{
		{
			name: "before payload build",
			options: Options{ResolveRequestMarkers: func(context.Context, *requestcontract.Request, map[string]string) error {
				return errors.New("provider unavailable")
			}},
		},
		{
			name: "after payload build",
			options: Options{ResolvePayloadMarkers: func(*httpexec.HTTPExecRequest) error {
				return errors.New("provider unavailable")
			}},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			sent := false
			options := test.options
			options.Send = func(context.Context, httpexec.HTTPExecRequest) (httpexec.HTTPExecResponse, time.Duration) {
				sent = true
				return httpexec.HTTPExecResponse{Status: 200}, time.Millisecond
			}
			result := Execute(context.Background(), requestcontract.Request{Method: "GET", URL: "http://example.test"}, nil, options)
			if sent || result.Sent || result.Response.Error == nil || result.Response.Error.Code != SecretResolveErrorCode {
				t.Fatalf("result = %+v, sent = %v", result, sent)
			}
		})
	}
}
