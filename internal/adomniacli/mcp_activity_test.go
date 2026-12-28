package adomniacli

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// An app that is closed for a while gets every event once, in order, when it comes back.
func TestActivityIsResentNotRepeated(t *testing.T) {
	var mu sync.Mutex
	online := false
	var got []string
	reporter := newActivityReporter("session.agent", "")
	reporter.send = func(_ context.Context, event map[string]any) error {
		mu.Lock()
		defer mu.Unlock()
		if !online {
			return errors.New("closed")
		}
		got = append(got, event["tool"].(string)+":"+event["phase"].(string))
		return nil
	}
	go reporter.run()
	reporter.begin("kafka_browse", []byte(`{"topic":"payments"}`))("[]", nil)
	reporter.begin("kafka_produce", nil)("", errors.New("denied"))
	time.Sleep(20 * time.Millisecond)
	mu.Lock()
	online = true
	mu.Unlock()
	reporter.close()
	want := []string{"kafka_browse:started", "kafka_browse:finished", "kafka_produce:started", "kafka_produce:failed", ":disconnected"}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != len(want) {
		t.Fatalf("events = %v", got)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("events = %v", got)
		}
	}
}
