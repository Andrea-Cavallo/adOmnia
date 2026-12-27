package socketio

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
)

func TestClientQueueEvictsOldestWhenFull(t *testing.T) {
	t.Parallel()
	c := newClient("session", newSecretRedactor(ConnectRequest{}))
	total := maxQueuedEvents + 10
	for i := range total {
		c.push(StreamEvent{Type: StreamTypeEvent, SessionID: "session", Data: Message{EventName: fmt.Sprintf("e%d", i)}})
	}
	if got := c.droppedCount(); got != 10 {
		t.Fatalf("dropped = %d, want 10", got)
	}
	for i := range maxQueuedEvents {
		event, ok := c.next()
		if !ok {
			t.Fatalf("queue drained after %d events, want %d", i, maxQueuedEvents)
		}
		message, ok := event.Data.(Message)
		if !ok {
			t.Fatalf("event %d data type %T, want Message", i, event.Data)
		}
		if want := fmt.Sprintf("e%d", i+10); message.EventName != want {
			t.Fatalf("event %d = %q, want %q (oldest evicted first)", i, message.EventName, want)
		}
	}
	if _, ok := c.next(); ok {
		t.Fatal("queue not empty after draining")
	}
}

func TestClientDrainsQueueAfterDone(t *testing.T) {
	t.Parallel()
	c := newClient("session", newSecretRedactor(ConnectRequest{}))
	for range 3 {
		c.push(StreamEvent{Type: StreamTypeEvent, SessionID: "session"})
	}
	c.markDone()
	if !c.terminated() {
		t.Fatal("terminated() = false after markDone")
	}
	// Terminal draining: queued events still pop after the terminal signal.
	for i := range 3 {
		if _, ok := c.next(); !ok {
			t.Fatalf("queue drained after %d events, want 3", i)
		}
	}
	if _, ok := c.next(); ok {
		t.Fatal("queue not empty after draining")
	}
}

func TestClientAttachSingleStream(t *testing.T) {
	t.Parallel()
	c := newClient("session", newSecretRedactor(ConnectRequest{}))
	if !c.attach() {
		t.Fatal("first attach refused")
	}
	if c.attach() {
		t.Fatal("second concurrent attach accepted")
	}
	c.detach()
	if !c.attach() {
		t.Fatal("attach after detach refused")
	}
	c.detach()
}

func TestClientMarkDoneOnce(t *testing.T) {
	t.Parallel()
	c := newClient("session", newSecretRedactor(ConnectRequest{}))
	c.markDone()
	c.markDone() // must not panic on a double close
	if !c.terminated() {
		t.Fatal("terminated() = false after markDone")
	}
}

func TestClientCallbacksRedactArgs(t *testing.T) {
	t.Parallel()
	redactor := newSecretRedactor(ConnectRequest{
		Headers: map[string]string{"Authorization": "Bearer header-secret"},
		Query:   url.Values{"api_key": {"query-secret"}},
	})
	c := newClient("session", redactor)
	callbacks := c.callbacks()
	callbacks.OnEvent(Message{EventName: "echo", Args: []string{`"header-secret and query-secret"`}, Message: "header-secret"})
	callbacks.OnAck(AckEvent{AckID: 1, Args: []string{`"query-secret"`}})
	callbacks.OnDone()

	event, ok := c.next()
	if !ok {
		t.Fatal("no event queued")
	}
	message, ok := event.Data.(Message)
	if !ok {
		t.Fatalf("event data type %T, want Message", event.Data)
	}
	if strings.Contains(message.Args[0], "header-secret") || strings.Contains(message.Args[0], "query-secret") {
		t.Fatalf("event args not redacted: %q", message.Args[0])
	}
	if !strings.Contains(message.Args[0], "[REDACTED]") {
		t.Fatalf("event args carry no redaction marker: %q", message.Args[0])
	}
	if message.Message != "[REDACTED]" {
		t.Fatalf("event message = %q, want the redaction marker", message.Message)
	}

	ack, ok := c.next()
	if !ok {
		t.Fatal("no ack queued")
	}
	ackEvent, ok := ack.Data.(AckEvent)
	if !ok {
		t.Fatalf("ack data type %T, want AckEvent", ack.Data)
	}
	if strings.Contains(ackEvent.Args[0], "query-secret") || !strings.Contains(ackEvent.Args[0], "[REDACTED]") {
		t.Fatalf("ack args not redacted: %q", ackEvent.Args[0])
	}

	if !c.terminated() {
		t.Fatal("OnDone did not close the terminal signal")
	}
}
