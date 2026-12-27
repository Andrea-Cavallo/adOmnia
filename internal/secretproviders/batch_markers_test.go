package secretproviders

import (
	"context"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
)

func TestResolveBatchMarkersSupportsBothWireShapes(t *testing.T) {
	resolver := envResolver(t, map[string]string{"API_TOKEN": "s3cr3t"}, true)
	marker := secrets.Marker(secrets.Ref{Provider: "envprod", Path: "API_TOKEN"})
	batch := &httpexec.BatchRequest{
		Requests: []httpexec.HTTPExecRequest{{
			Method: "GET", URL: "http://example.test",
			Headers: map[string]string{"Authorization": "Bearer " + marker},
		}},
	}
	if err := ResolveBatchMarkers(context.Background(), resolver, []string{"default"}, batch); err != nil {
		t.Fatal(err)
	}
	if batch.Requests[0].Headers["Authorization"] != "Bearer s3cr3t" {
		t.Fatalf("request headers = %v", batch.Requests[0].Headers)
	}

	base := &httpexec.BatchRequest{
		Request: &httpexec.HTTPExecRequest{Method: "POST", URL: "http://example.test", Headers: map[string]string{"X-Token": marker}},
		Bodies:  []string{`{"token":"` + marker + `"}`},
	}
	if err := ResolveBatchMarkers(context.Background(), resolver, []string{"default"}, base); err != nil {
		t.Fatal(err)
	}
	if base.Request.Headers["X-Token"] != "s3cr3t" || !strings.Contains(base.Bodies[0], "s3cr3t") {
		t.Fatalf("base batch = %+v", base)
	}
}

func TestResolveBatchPayloadMarkersRetainsExtensionFields(t *testing.T) {
	resolver := envResolver(t, map[string]string{"API_TOKEN": "s3cr3t"}, true)
	marker := secrets.Marker(secrets.Ref{Provider: "envprod", Path: "API_TOKEN"})
	input := `{"requests":[{"method":"GET","url":"http://example.test","headers":{"X-Token":"` + marker + `"},"body":""}],"futureField":{"keep":true}}`
	resolved, err := ResolveBatchPayloadMarkers(context.Background(), resolver, []string{"default"}, input)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resolved, `"futureField":{"keep":true}`) || !strings.Contains(resolved, "s3cr3t") {
		t.Fatalf("resolved batch = %s", resolved)
	}
}
