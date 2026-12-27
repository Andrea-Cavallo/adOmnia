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

func TestExecuteResolvePayloadMarkersHook(t *testing.T) {
	req := requestcontract.Request{Method: "GET", URL: "http://example.test/items"}

	t.Run("success resolves before send", func(t *testing.T) {
		var seen httpexec.HTTPExecRequest
		got := Execute(context.Background(), req, map[string]string{}, Options{
			Send: func(_ context.Context, payload httpexec.HTTPExecRequest) (httpexec.HTTPExecResponse, time.Duration) {
				seen = payload
				return httpexec.HTTPExecResponse{Status: 200, Body: `{}`}, time.Millisecond
			},
			ResolvePayloadMarkers: func(payload *httpexec.HTTPExecRequest) error {
				payload.Headers = map[string]string{"X-Token": "resolved"}
				return nil
			},
		})
		if !got.Sent || got.Error != "" {
			t.Fatalf("result = %+v", got)
		}
		if seen.Headers["X-Token"] != "resolved" {
			t.Errorf("sent headers = %v", seen.Headers)
		}
	})

	t.Run("failure aborts the send", func(t *testing.T) {
		sent := false
		got := Execute(context.Background(), req, map[string]string{}, Options{
			Send: func(_ context.Context, payload httpexec.HTTPExecRequest) (httpexec.HTTPExecResponse, time.Duration) {
				sent = true
				return httpexec.HTTPExecResponse{Status: 200}, time.Millisecond
			},
			ResolvePayloadMarkers: func(*httpexec.HTTPExecRequest) error {
				return errors.New("vault unreachable")
			},
		})
		if sent {
			t.Error("request must not be sent when marker resolution fails")
		}
		if !strings.Contains(got.Error, "vault unreachable") {
			t.Errorf("error = %q", got.Error)
		}
	})
}
