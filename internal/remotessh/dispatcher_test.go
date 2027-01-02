package remotessh

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

func TestAllowlistAndNilSlices(t *testing.T) {
	service := codestudio.NewService(&MemoryStore{}, nil)
	defer service.Shutdown()
	dispatcher := NewDispatcher(service)
	for _, method := range []string{"ConfigureToolchainStorage", "PreviewVerification", "RunVerification", "StopVerification", "UsedDefinitions"} {
		_, err := dispatcher.Invoke(t.Context(), method, jsontext.Value(`{"args":[]}`))
		var failure *protocol.Failure
		if !errors.As(err, &failure) || failure.Code != "unsupported" {
			t.Fatalf("unlisted method %s: %v", method, err)
		}
	}
	result, err := dispatcher.Invoke(t.Context(), "ListSessions", jsontext.Value(`{"args":[]}`))
	if err != nil || string(result) != "[]" {
		t.Fatalf("sessions: %s %v", result, err)
	}
	for _, args := range []string{`{"args":[1]}`, `{"args":[]}`, `{"args":[null]}`} {
		// Null cannot stand in for a path; it must never open a project.
		_, err := dispatcher.Invoke(t.Context(), "OpenProject", jsontext.Value(args))
		if err == nil {
			t.Fatalf("accepted %s", args)
		}
	}
}
func TestGoplsNeedsTrust(t *testing.T) {
	service := codestudio.NewService(&MemoryStore{}, nil)
	defer service.Shutdown()
	session, err := service.OpenProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for method := range needsToolchain {
		_, err := NewDispatcher(service).Invoke(t.Context(), method, jsontext.Value(`{"args":["`+string(session.ID)+`"]}`))
		if err == nil || !strings.Contains(err.Error(), "trust this remote folder") {
			t.Fatalf("%s before trust: %v", method, err)
		}
	}
}
func TestCancelPreventsServiceCall(t *testing.T) {
	service := codestudio.NewService(&MemoryStore{}, nil)
	defer service.Shutdown()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := NewDispatcher(service).Invoke(ctx, "OpenProject", jsontext.Value(`{"args":["/should-not-be-opened"]}`))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	sessions, err := service.ListSessions()
	if err != nil || len(sessions) != 0 {
		t.Fatal("cancelled call changed sessions")
	}
}
func TestMemoryStoreOwnsSnapshots(t *testing.T) {
	store := &MemoryStore{}
	input := []byte("abc")
	if err := store.Save(input); err != nil {
		t.Fatal(err)
	}
	input[0] = 'x'
	output, _ := store.Load()
	output[1] = 'x'
	got, _ := store.Load()
	if string(got) != "abc" {
		t.Fatalf("aliased snapshot: %s", got)
	}
}
