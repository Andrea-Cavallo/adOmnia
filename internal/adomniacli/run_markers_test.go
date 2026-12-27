package adomniacli

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/collectionfs"
	"github.com/Andrea-Cavallo/adOmnia/internal/headless"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func TestExecuteCollectionResolvesMarkersThroughRunHooks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/resolved/probe" {
			t.Errorf("request path = %q", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	root := exportTestCollection(t, server.URL+"/{{adomniaRef:encoded}}", "200")
	collection, err := collectionfs.ImportCollection(root)
	if err != nil {
		t.Fatal(err)
	}
	summary := executeCollection(collection, collectionRunOptions{
		vars: map[string]string{},
		markerHooks: headless.MarkerHooks{ResolveRequest: func(_ context.Context, req *requestcontract.Request, _ map[string]string) error {
			req.URL = strings.ReplaceAll(req.URL, "{{adomniaRef:encoded}}", "resolved")
			return nil
		}},
	})
	if summary.Failed != 0 || summary.Passed != 1 {
		t.Fatalf("summary = %+v", summary)
	}
}

func TestExecuteCollectionRedactsMarkerErrorsAndKeepsCode(t *testing.T) {
	collection := collectionfs.Collection{Name: "secret failure", Children: []collectionfs.Node{{
		ID: "request", Name: "request", Type: "request", Raw: []byte(`{"id":"request","name":"request","type":"request","method":"GET","url":"http://example.test","headers":[],"bodies":[],"auth":{"type":"none"}}`),
	}}}
	summary := executeCollection(collection, collectionRunOptions{
		vars: map[string]string{},
		markerHooks: headless.MarkerHooks{
			ResolveRequest: func(context.Context, *requestcontract.Request, map[string]string) error {
				return errors.New("provider rejected s3cr3t")
			},
			Redact: func(text string) string {
				return strings.ReplaceAll(text, "s3cr3t", "[secret]")
			},
		},
	})
	if summary.Failed != 1 || len(summary.Results) != 1 {
		t.Fatalf("summary = %+v", summary)
	}
	result := summary.Results[0]
	if result.ErrorCode != headless.SecretResolveErrorCode || strings.Contains(result.Message, "s3cr3t") || !strings.Contains(result.Message, "[secret]") {
		t.Fatalf("result = %+v", result)
	}
}
