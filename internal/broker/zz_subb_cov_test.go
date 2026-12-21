package broker

import (
	"net/http"
	"strings"
	"testing"
)

func TestSubbBrokerNATSConnectOptions(t *testing.T) {
	// Connection attempts to a closed local port fail fast, but exercise the
	// username/password and token option construction branches.
	addr := closedAddr(t)
	if _, err := natsConnect(NATSConfig{URL: "nats://" + addr, Username: "user", Password: "pass", Token: "tok"}); err == nil {
		t.Fatal("connecting to a closed port must fail")
	}
	// natsPublish with headers on a closed port fails at connect, not validation.
	body := mustJSON(t, NATSPublishRequest{Config: NATSConfig{URL: "nats://" + addr, Username: "u", Password: "p"}, Subject: "s", Payload: "p", Headers: map[string]string{"X": "1"}})
	code, out := call(t, natsPublishHandler, http.MethodPost, "/", body)
	if code != http.StatusBadGateway || !strings.Contains(out["error"].(string), "connect failed") {
		t.Fatalf("nats publish closed = %d %v", code, out)
	}
	// Empty URL falls back to the NATS default URL and fails quickly when nothing is listening
	// (or succeeds if a local server happens to run; either way it must not panic).
	if nc, err := natsConnect(NATSConfig{URL: ""}); err == nil {
		nc.Close()
	}
}
