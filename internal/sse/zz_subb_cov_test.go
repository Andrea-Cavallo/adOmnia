package sse

import (
	"fmt"
	"net/http"
	"testing"
)

func TestSubbShutdownClosesActiveSessions(t *testing.T) {
	side := sidecar(t)
	up := newUpstream(t)
	code, out := postJSON(t, side.URL+"/sse/connect", fmt.Sprintf(`{"url":%q}`, up.srv.URL))
	if code != http.StatusOK {
		t.Fatalf("connect = %d %v", code, out)
	}
	<-up.headers
	SseShutdown()
	// Calling shutdown again with sessions gone is safe.
	SseShutdown()
}
