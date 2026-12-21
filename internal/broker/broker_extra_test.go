package broker

import (
	"net/http"
	"testing"
)

func TestExtraMQTTClientDefaults(t *testing.T) {
	broker := startFakeMQTT(t)
	// Empty ClientID and Username exercise the generated client id and no-auth branches.
	body := mustJSON(t, MQTTPublishRequest{Config: MQTTConfig{Broker: broker.url()}, Topic: "defaults/t", Payload: "p"})
	code, out := call(t, mqttPublishHandler, http.MethodPost, "/", body)
	if code != http.StatusOK || out["topic"] != "defaults/t" {
		t.Fatalf("publish defaults = %d %v", code, out)
	}
	if got := broker.waitMessages(1); len(got) != 1 || got[0] != "defaults/t=p" {
		t.Fatalf("messages = %v", got)
	}
	// Redis client default address constructor is pure; check non-nil without dialing.
	if rdb := redisClient(RedisConfig{}); rdb == nil {
		t.Fatal("redisClient returned nil")
	}
}
