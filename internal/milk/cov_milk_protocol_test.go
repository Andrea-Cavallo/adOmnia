package milk

import (
	"context"
	jsonv1 "encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

type covMilkErrorWriter struct{}

func (covMilkErrorWriter) Write([]byte) (int, error) {
	return 0, errors.New("write failed")
}

func TestCovMilkConnDoneClosesAtEOF(t *testing.T) {
	conn := NewConn(strings.NewReader(""), io.Discard, nil)
	done := conn.Done()
	conn.Run()

	select {
	case <-done:
	default:
		t.Fatal("Done() remained open after Run returned at EOF")
	}
	if err := conn.Err(); err != nil {
		t.Fatalf("Err() after clean EOF = %v", err)
	}
}

func TestCovMilkConnCallWriteFailureDropsPendingRequest(t *testing.T) {
	conn := NewConn(strings.NewReader(""), covMilkErrorWriter{}, nil)
	if err := conn.Call(context.Background(), "session/new", map[string]any{}, nil); !errors.Is(err, ErrClosed) {
		t.Fatalf("Call() error = %v, want ErrClosed", err)
	}
	conn.mu.Lock()
	pending := len(conn.pending)
	conn.mu.Unlock()
	if pending != 0 {
		t.Fatalf("pending requests after write failure = %d", pending)
	}
}

func TestCovMilkConnShutdownReleasesPendingCallAndDone(t *testing.T) {
	conn := NewConn(strings.NewReader(""), io.Discard, nil)
	t.Cleanup(func() { conn.shutdown(io.EOF) })
	result := make(chan error, 1)
	go func() {
		result <- conn.Call(context.Background(), "session/prompt", map[string]any{}, nil)
	}()
	waitUntil(t, "pending JSON-RPC call", func() bool {
		conn.mu.Lock()
		defer conn.mu.Unlock()
		return len(conn.pending) == 1
	})

	conn.shutdown(errors.New("read failed"))
	select {
	case err := <-result:
		if !errors.Is(err, ErrClosed) {
			t.Fatalf("pending Call() error = %v, want ErrClosed", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pending Call() was not released by shutdown")
	}
	select {
	case <-conn.Done():
	default:
		t.Fatal("Done() remained open after shutdown")
	}
	if err := conn.Err(); err == nil || err.Error() != "read failed" {
		t.Fatalf("Err() = %v, want read failure", err)
	}
}

func TestCovMilkSessionControlRejectsMalformedJSON(t *testing.T) {
	var control SessionControl
	if err := control.UnmarshalJSON([]byte(`{"id":`)); err == nil {
		t.Fatal("SessionControl accepted malformed JSON")
	}
}

func TestCovMilkHandlerIgnoresMalformedSessionUpdates(t *testing.T) {
	manager := NewManager(NewSettingsStore(t.TempDir()))
	events := &recorder{}
	manager.SetEmitter(events.emit)
	manager.turns["session"] = "token"
	manager.rootBySession["session"] = t.TempDir()
	handler := &handler{manager: manager}

	handler.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"session","update":"bad"}`))
	handler.HandleNotification("session/update", jsonv1.RawMessage(`{"sessionId":"session","update":{"sessionUpdate":"state_update","state":{"bad":true}}}`))

	events.mu.Lock()
	count := len(events.events)
	events.mu.Unlock()
	if count != 0 {
		t.Fatalf("malformed updates published %d events", count)
	}
}

func TestCovMilkPermissionCancellationUsesSubjectAndCleansPending(t *testing.T) {
	manager := NewManager(NewSettingsStore(t.TempDir()))
	events := &recorder{}
	manager.SetEmitter(events.emit)
	handler := &handler{manager: manager}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cancel()

	result, err := handler.HandleRequest(ctx, "session/request_permission", jsonv1.RawMessage(`{
		"sessionId":"session",
		"subject":{"toolCall":{"toolCallId":"subject-1","kind":"execute"}},
		"options":[
			{"optionId":"yes","kind":"allow_once"},
			{"optionId":"no","kind":"reject_once"}
		]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	outcome := result.(map[string]any)["outcome"].(map[string]any)
	if outcome["optionId"] != "no" {
		t.Fatalf("cancellation response = %+v, want deny option", outcome)
	}
	payload, ok := events.find(manager.agent.Event + ".permission")
	if !ok {
		t.Fatal("permission request was not published")
	}
	event := payload.(PermissionEvent)
	if event.ToolCallID != "subject-1" || event.Category != PermissionShell {
		t.Fatalf("subject permission event = %+v", event)
	}
	resolved, ok := events.find(manager.agent.Event + ".permissionResolved")
	if !ok || resolved.(map[string]string)["outcome"] != "cancelled" {
		t.Fatalf("permission resolution = %+v, %v", resolved, ok)
	}
	manager.mu.Lock()
	pending := len(manager.pending)
	manager.mu.Unlock()
	if pending != 0 {
		t.Fatalf("pending permissions after cancellation = %d", pending)
	}
}

func TestCovMilkPermissionDenyReturnsAdvertisedOption(t *testing.T) {
	manager := NewManager(NewSettingsStore(t.TempDir()))
	events := &recorder{}
	manager.SetEmitter(events.emit)
	handler := &handler{manager: manager}
	type handleResult struct {
		value any
		err   error
	}
	done := make(chan handleResult, 1)
	go func() {
		value, err := handler.HandleRequest(context.Background(), "session/request_permission", jsonv1.RawMessage(`{
			"sessionId":"session",
			"toolCall":{"toolCallId":"tool-1","title":"Read file","kind":"read"},
			"options":[
				{"optionId":"yes","kind":"allow_once"},
				{"optionId":"no","kind":"reject_once"}
			]
		}`))
		done <- handleResult{value: value, err: err}
	}()

	waitUntil(t, "permission request", func() bool {
		_, ok := events.find(manager.agent.Event + ".permission")
		return ok
	})
	payload, _ := events.find(manager.agent.Event + ".permission")
	manager.RespondPermission(payload.(PermissionEvent).RequestID, false)
	select {
	case result := <-done:
		if result.err != nil {
			t.Fatal(result.err)
		}
		outcome := result.value.(map[string]any)["outcome"].(map[string]any)
		if outcome["outcome"] != "selected" || outcome["optionId"] != "no" {
			t.Fatalf("deny response = %+v", outcome)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("denied permission request did not return")
	}
}

type covMilkBlockingHandler struct {
	started chan struct{}
}

func TestCovMilkPermissionChoiceReturnsTheExactOption(t *testing.T) {
	manager := NewManager(NewSettingsStore(t.TempDir()))
	events := &recorder{}
	manager.SetEmitter(events.emit)
	handler := &handler{manager: manager}
	type handleResult struct {
		value any
		err   error
	}
	done := make(chan handleResult, 1)
	go func() {
		value, err := handler.HandleRequest(context.Background(), "session/request_permission", jsonv1.RawMessage(`{
			"sessionId":"session",
			"toolCall":{"toolCallId":"tool-1","title":"Run command","kind":"execute"},
			"options":[
				{"optionId":"a1","kind":"allow_once"},
				{"optionId":"a2","kind":"allow_always"},
				{"optionId":"d1","kind":"reject_once"},
				{"optionId":"d2","kind":"reject_always"}
			]
		}`))
		done <- handleResult{value: value, err: err}
	}()

	waitUntil(t, "permission request", func() bool {
		_, ok := events.find(manager.agent.Event + ".permission")
		return ok
	})
	payload, _ := events.find(manager.agent.Event + ".permission")
	requestID := payload.(PermissionEvent).RequestID
	if options := payload.(PermissionEvent).Options; len(options) != 4 {
		t.Fatalf("advertised options = %+v, want the agent's four", options)
	}
	manager.RespondPermissionChoice(requestID, "a2")
	select {
	case result := <-done:
		if result.err != nil {
			t.Fatal(result.err)
		}
		outcome := result.value.(map[string]any)["outcome"].(map[string]any)
		if outcome["outcome"] != "selected" || outcome["optionId"] != "a2" {
			t.Fatalf("choice response = %+v", outcome)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("chosen permission request did not return")
	}
	resolved, ok := events.find(manager.agent.Event + ".permissionResolved")
	if !ok || resolved.(map[string]string)["outcome"] != "allowed" {
		t.Fatalf("permission resolution = %+v, %v", resolved, ok)
	}
}

func TestCovMilkPermissionChoiceRejectsUnknownOption(t *testing.T) {
	manager := NewManager(NewSettingsStore(t.TempDir()))
	events := &recorder{}
	manager.SetEmitter(events.emit)
	handler := &handler{manager: manager}
	type handleResult struct {
		value any
		err   error
	}
	done := make(chan handleResult, 1)
	go func() {
		value, err := handler.HandleRequest(context.Background(), "session/request_permission", jsonv1.RawMessage(`{
			"sessionId":"session",
			"options":[
				{"optionId":"a1","kind":"allow_once"},
				{"optionId":"d1","kind":"reject_once"}
			]
		}`))
		done <- handleResult{value: value, err: err}
	}()

	waitUntil(t, "permission request", func() bool {
		_, ok := events.find(manager.agent.Event + ".permission")
		return ok
	})
	payload, _ := events.find(manager.agent.Event + ".permission")
	manager.RespondPermissionChoice(payload.(PermissionEvent).RequestID, "not-an-option")
	select {
	case result := <-done:
		if result.err != nil {
			t.Fatal(result.err)
		}
		outcome := result.value.(map[string]any)["outcome"].(map[string]any)
		if outcome["outcome"] != "cancelled" {
			t.Fatalf("unknown-option response = %+v, want cancelled", outcome)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("unknown-option permission request did not return")
	}
}

func (h *covMilkBlockingHandler) HandleNotification(string, jsonv1.RawMessage) {}

func (h *covMilkBlockingHandler) HandleRequest(ctx context.Context, _ string, _ jsonv1.RawMessage) (any, error) {
	close(h.started)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestCovMilkConnDoneCancelsAgentRequest(t *testing.T) {
	handler := &covMilkBlockingHandler{started: make(chan struct{})}
	pair := newConnPair(t, handler)
	t.Cleanup(func() { pair.conn.shutdown(io.EOF) })
	writeLine(t, pair.agentToClient, map[string]any{
		"jsonrpc": "2.0", "id": "1", "method": "wait", "params": map[string]any{},
	})
	select {
	case <-handler.started:
	case <-time.After(2 * time.Second):
		t.Fatal("agent request did not start")
	}

	pair.conn.shutdown(io.EOF)
	reply := pair.readClientLine(t)
	var rpcErr rpcError
	if err := jsonv1.Unmarshal(reply["error"], &rpcErr); err != nil {
		t.Fatalf("cancelled request reply = %s, %v", reply["error"], err)
	}
	if rpcErr.Code != -32603 || !strings.Contains(rpcErr.Message, context.Canceled.Error()) {
		t.Fatalf("cancelled request error = %+v", rpcErr)
	}
}

func TestCovMilkNotificationToastIsPublished(t *testing.T) {
	manager := NewManager(NewSettingsStore(t.TempDir()))
	events := &recorder{}
	manager.SetEmitter(events.emit)
	handler := &handler{manager: manager}

	handler.HandleNotification("_milk/notification", jsonv1.RawMessage(`{"id":"n1","severity":"warning","command_hint":"/notifications","body":"quota low"}`))
	handler.HandleNotification("_milk/notification", jsonv1.RawMessage(`{bad`))
	handler.HandleNotification("_milk/notification", jsonv1.RawMessage(`{"body":""}`))

	payload, ok := events.find(manager.agent.Event + ".notification")
	if !ok {
		t.Fatal("notification toast was not published")
	}
	toast := payload.(NotificationToast)
	if toast.Body != "quota low" || toast.Severity != "warning" || toast.CommandHint != "/notifications" {
		t.Fatalf("toast = %+v", toast)
	}
	// Malformed and empty-body payloads publish nothing else.
	events.mu.Lock()
	count := len(events.events)
	events.mu.Unlock()
	if count != 1 {
		t.Fatalf("published %d events, want 1", count)
	}
}
