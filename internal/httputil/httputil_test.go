package httputil

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestJSONErrorWritesTheStandardPayload(t *testing.T) {
	recorder := httptest.NewRecorder()
	JSONError(recorder, "boom", 418)
	if recorder.Code != 418 || recorder.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status %d, content type %q", recorder.Code, recorder.Header().Get("Content-Type"))
	}
	if body := recorder.Body.String(); !strings.Contains(body, `"ok":false`) || !strings.Contains(body, `"error":"boom"`) {
		t.Fatalf("body %s", body)
	}
}
