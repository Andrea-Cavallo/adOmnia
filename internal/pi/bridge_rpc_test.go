package pi

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/milk"
)

// newFakeBridge starts sessions against the fake Pi RPC process; env vars set
// before session/new reach that process.
func newFakeBridge(t *testing.T) (*bridge, *syncBuffer) {
	t.Helper()
	t.Setenv(envFake, "rpc")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b := &bridge{command: []string{self}, extension: "unused.ts", sessions: map[string]*piSession{}}
	streamed := &syncBuffer{}
	b.conn = milk.NewConn(nil, streamed, b)
	t.Cleanup(b.close)
	return b, streamed
}

func request(t *testing.T, b *bridge, method string, params map[string]any) (any, error) {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return b.HandleRequest(ctx, method, raw)
}

func openSession(t *testing.T, b *bridge) (string, []milk.SessionControl) {
	t.Helper()
	result, err := request(t, b, "session/new", map[string]any{"cwd": t.TempDir()})
	if err != nil {
		t.Fatalf("session/new: %v", err)
	}
	fields := result.(map[string]any)
	return fields["sessionId"].(string), fields["configOptions"].([]milk.SessionControl)
}

func prompt(t *testing.T, b *bridge, session string, blocks ...map[string]string) (any, error) {
	t.Helper()
	return request(t, b, "session/prompt", map[string]any{"sessionId": session, "prompt": blocks})
}

func text(value string) map[string]string { return map[string]string{"type": "text", "text": value} }

func TestBridgeTurns(t *testing.T) {
	b, streamed := newFakeBridge(t)
	t.Setenv(envFakeVision, "1")
	session, _ := openSession(t, b)

	cases := []struct {
		message, stop, wantErr string
	}{
		{message: "handled", stop: "end_turn"},
		{message: "fail", stop: "end_turn", wantErr: "rate limited"},
		{message: "events", stop: "end_turn"},
		{message: "extension", stop: "end_turn", wantErr: "Pi extension: boom"},
		{message: "ui", stop: "end_turn", wantErr: "ui cancelled=true"},
	}
	for _, c := range cases {
		result, err := prompt(t, b, session, text(c.message))
		if (c.wantErr == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.wantErr)) {
			t.Fatalf("%s: want error %q, got %v", c.message, c.wantErr, err)
		}
		if got := result.(map[string]string)["stopReason"]; got != c.stop {
			t.Fatalf("%s: stop reason %q", c.message, got)
		}
	}
	for _, want := range []string{"Pondering", "agent_thought_chunk", `"status":"failed"`, "final-out", "retrying or compacting", "unsupported UI: select"} {
		if !strings.Contains(streamed.String(), want) {
			t.Fatalf("streamed updates miss %q:\n%s", want, streamed.String())
		}
	}

	// A vision model accepts images; unknown blocks are rejected.
	if _, err := prompt(t, b, session, text("hi"), map[string]string{"type": "image", "mimeType": "image/png", "data": "AA=="}); err != nil {
		t.Fatalf("image prompt: %v", err)
	}
	if _, err := prompt(t, b, session, map[string]string{"type": "audio"}); err == nil || !strings.Contains(err.Error(), "audio") {
		t.Fatalf("audio block: %v", err)
	}

	// Pi dying mid-turn ends the turn and every later call.
	b.mu.Lock()
	live := b.sessions[session]
	b.mu.Unlock()
	if _, err := prompt(t, b, session, text("die")); err == nil {
		t.Fatal("expected the turn to fail when Pi exits")
	}
	<-live.done
	if _, err := prompt(t, b, session, text("hi")); err == nil {
		t.Fatal("a call after Pi exited must fail")
	}
}

func TestBridgeSessionControls(t *testing.T) {
	b, _ := newFakeBridge(t)
	t.Setenv(envFakeBroken, "set_thinking_level")
	session, controls := openSession(t, b)
	if len(controls) != 2 || controls[1].ID != "thinking" {
		t.Fatalf("controls: %+v", controls)
	}

	if result, err := request(t, b, "session/set_model", map[string]any{"sessionId": session, "modelId": "test/other"}); err != nil || len(result.(map[string]any)["configOptions"].([]milk.SessionControl)) != 2 {
		t.Fatalf("set_model: %v %v", result, err)
	}
	errorCases := []struct {
		method string
		params map[string]any
		want   string
	}{
		{"session/set_model", map[string]any{"modelId": "no-provider"}, "provider/id"},
		{"session/set_config_option", map[string]any{"configId": "thinking", "value": "high"}, "set_thinking_level refused"},
		{"session/set_config_option", map[string]any{"configId": "temperature", "value": "1"}, "unknown Pi session control"},
		{"session/prompt", map[string]any{"prompt": []map[string]string{{"type": "image", "data": "AA=="}}}, "does not accept images"},
	}
	for _, c := range errorCases {
		c.params["sessionId"] = session
		if _, err := request(t, b, c.method, c.params); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s %v: want %q, got %v", c.method, c.params, c.want, err)
		}
	}
	if _, err := request(t, b, "session/unknown", map[string]any{"sessionId": session}); !errors.Is(err, milk.ErrMethodNotFound) {
		t.Fatalf("unknown method: %v", err)
	}
	if _, err := request(t, b, "session/close", map[string]any{"sessionId": session}); err != nil {
		t.Fatal(err)
	}
	if _, err := request(t, b, "session/prompt", map[string]any{"sessionId": session}); err == nil {
		t.Fatal("a closed session must be gone")
	}
}

func TestBridgeRejectsBadSessions(t *testing.T) {
	b, _ := newFakeBridge(t)
	if result, err := request(t, b, "initialize", nil); err != nil || result.(map[string]any)["protocolVersion"] != 1 {
		t.Fatalf("initialize: %v %v", result, err)
	}
	if _, err := b.HandleRequest(context.Background(), "session/new", []byte("not json")); err == nil {
		t.Fatal("invalid params must fail")
	}
	if _, err := request(t, b, "session/new", map[string]any{"cwd": "relative"}); err == nil {
		t.Fatal("a relative project must be rejected")
	}

	t.Setenv(envFakeBroken, "get_state")
	if _, err := request(t, b, "session/new", map[string]any{"cwd": t.TempDir()}); err == nil || !strings.Contains(err.Error(), "get_state refused") {
		t.Fatalf("broken get_state: %v", err)
	}
	t.Setenv(envFakeBroken, "get_available_models")
	if _, err := request(t, b, "session/new", map[string]any{"cwd": t.TempDir()}); err == nil || !strings.Contains(err.Error(), "get_available_models refused") {
		t.Fatalf("broken models: %v", err)
	}
	t.Setenv(envFakeBroken, "get_available_thinking_levels")
	if _, controls := openSession(t, b); len(controls) != 1 {
		t.Fatalf("thinking levels are optional: %+v", controls)
	}
	b.mu.Lock()
	open := len(b.sessions)
	b.mu.Unlock()
	if open != 1 {
		t.Fatalf("failed sessions leaked: %d open", open)
	}

	b.close()
	if _, err := request(t, b, "session/new", map[string]any{"cwd": t.TempDir()}); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("closed bridge: %v", err)
	}
}

func TestBridgeCancelClosesAnUnresponsivePi(t *testing.T) {
	b, _ := newFakeBridge(t)
	t.Setenv(envFakeBroken, "abort")
	session, _ := openSession(t, b)
	b.mu.Lock()
	s := b.sessions[session]
	b.mu.Unlock()

	b.HandleNotification("session/other", nil)
	b.HandleNotification("session/cancel", []byte(`{"sessionId":"missing"}`))
	b.HandleNotification("session/cancel", []byte(`{"sessionId":"`+session+`"}`))
	select {
	case <-s.done:
	case <-time.After(15 * time.Second):
		t.Fatal("a failed abort must stop Pi")
	}
}

func TestSessionEventEdgeCases(t *testing.T) {
	b, streamed := newFakeBridge(t)
	output := &bufferCloser{}
	s := &piSession{id: "s", owner: b, stdin: output, pending: map[string]chan rpcReply{}}
	// Malformed payloads are ignored instead of crashing the reader.
	s.event("message_update", []byte("{"))
	s.event("tool_execution_start", []byte("{"))
	s.ui([]byte("{"))
	if streamed.String() != "" || output.Len() != 0 {
		t.Fatalf("malformed events produced output: %q %q", streamed.String(), output.String())
	}
	// An aborted settle without errors reports cancellation.
	settled := make(chan error, 1)
	s.settled = settled
	s.event("agent_settled", []byte(`{"aborted":true}`))
	if err := <-settled; !errors.Is(err, context.Canceled) {
		t.Fatalf("aborted settle: %v", err)
	}
	// Tool output falls back to the arguments.
	s.event("tool_execution_start", []byte(`{"toolCallId":"t","toolName":"read","args":{"path":"a.go"}}`))
	if !strings.Contains(streamed.String(), "a.go") {
		t.Fatalf("args not used as output: %s", streamed.String())
	}
}
