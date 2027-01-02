package socketio

import "testing"

func covProtocolSessionForTest(manager *Manager, callbacks Callbacks) *session {
	return &session{
		manager:   manager,
		id:        "cov-session",
		redactor:  newSecretRedactor(ConnectRequest{Headers: map[string]string{"Authorization": "Bearer session-secret"}}),
		callbacks: callbacks,
	}
}

func TestCovProtocolSystemMessagesAndEmitCallbacks(t *testing.T) {
	manager := newTestManager(t, Config{})
	var openCalls, eventCalls, closeCalls, errorCalls, reconnectCalls, ackCalls int
	var gotOpen OpenEvent
	var gotEvent Message
	var gotClose CloseEvent
	var gotError ErrorEvent
	var gotReconnect ReconnectEvent
	var gotAck AckEvent
	s := covProtocolSessionForTest(manager, Callbacks{
		OnOpen:      func(event OpenEvent) { openCalls++; gotOpen = event },
		OnEvent:     func(event Message) { eventCalls++; gotEvent = event },
		OnClose:     func(event CloseEvent) { closeCalls++; gotClose = event },
		OnError:     func(event ErrorEvent) { errorCalls++; gotError = event },
		OnReconnect: func(event ReconnectEvent) { reconnectCalls++; gotReconnect = event },
		OnAck:       func(event AckEvent) { ackCalls++; gotAck = event },
	})

	first := s.newSystemMessage(false, "connected")
	second := s.newSystemMessage(true, "failed")
	if first.ID == "" || first.ID == second.ID || first.Timestamp == 0 {
		t.Fatalf("system message IDs/timestamp = %q, %q, %d", first.ID, second.ID, first.Timestamp)
	}
	if first.Direction != "system" || first.Namespace != "/" || first.EventName != "" || !first.IsSystem || first.IsError || first.Message != "connected" {
		t.Fatalf("unexpected system message: %+v", first)
	}
	if !second.IsError || second.Message != "failed" {
		t.Fatalf("unexpected error system message: %+v", second)
	}

	s.emitOpen(OpenEvent{SessionID: "open"})
	s.emitEvent(Message{EventName: "event", Message: "session-secret"})
	s.emitClose(CloseEvent{SessionID: "close", Message: "session-secret"})
	s.emitError(ErrorEvent{SessionID: "error", Message: "session-secret"})
	s.emitReconnect(ReconnectEvent{SessionID: "reconnect", Attempt: 2})
	s.emitAck(AckEvent{SessionID: "ack", AckID: 7})
	if openCalls != 1 || eventCalls != 1 || closeCalls != 1 || errorCalls != 1 || reconnectCalls != 1 || ackCalls != 1 {
		t.Fatalf("callback counts = %d %d %d %d %d %d", openCalls, eventCalls, closeCalls, errorCalls, reconnectCalls, ackCalls)
	}
	if gotOpen.SessionID != "open" || gotEvent.EventName != "event" || gotClose.SessionID != "close" || gotError.SessionID != "error" || gotReconnect.Attempt != 2 || gotAck.AckID != 7 {
		t.Fatalf("callback payloads were not forwarded: %+v %+v %+v %+v %+v %+v", gotOpen, gotEvent, gotClose, gotError, gotReconnect, gotAck)
	}
	if gotEvent.Message != redactedMarker || gotClose.Message != redactedMarker || gotError.Message != redactedMarker {
		t.Fatalf("emit helpers did not redact messages: %q %q %q", gotEvent.Message, gotClose.Message, gotError.Message)
	}
}

func TestCovProtocolEmitHelpersSkipNilAndStaleCallbacks(t *testing.T) {
	for _, mode := range []string{"nil callbacks", "stale session"} {
		t.Run(mode, func(t *testing.T) {
			manager := newTestManager(t, Config{})
			calls := 0
			s := covProtocolSessionForTest(manager, Callbacks{
				OnOpen:      func(OpenEvent) { calls++ },
				OnEvent:     func(Message) { calls++ },
				OnClose:     func(CloseEvent) { calls++ },
				OnError:     func(ErrorEvent) { calls++ },
				OnReconnect: func(ReconnectEvent) { calls++ },
				OnAck:       func(AckEvent) { calls++ },
			})
			if mode == "nil callbacks" {
				s.callbacks = Callbacks{}
			} else {
				manager.mu.Lock()
				manager.sessions[s.id] = &session{id: s.id}
				manager.mu.Unlock()
				defer func() {
					manager.mu.Lock()
					delete(manager.sessions, s.id)
					manager.mu.Unlock()
				}()
			}

			s.emitOpen(OpenEvent{})
			s.emitEvent(Message{Message: "session-secret"})
			s.emitClose(CloseEvent{Message: "session-secret"})
			s.emitError(ErrorEvent{Message: "session-secret"})
			s.emitReconnect(ReconnectEvent{})
			s.emitAck(AckEvent{})
			if calls != 0 {
				t.Fatalf("%s delivered %d callbacks; want none", mode, calls)
			}
		})
	}
}
