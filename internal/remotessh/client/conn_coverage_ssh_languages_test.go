package client

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

func TestSSHLanguagesConnCallRoundTripAndRemoteError(t *testing.T) {
	_, conn := localHelper(t)
	result, err := conn.Call(t.Context(), "ListSessions", nil)
	if err != nil || string(result) != "[]" {
		t.Fatalf("ListSessions = %s, %v", result, err)
	}
	_, err = conn.Call(t.Context(), "ConfigureToolchainStorage", nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != CodeUnsupported {
		t.Fatalf("unsupported call = %v", err)
	}
}

func TestSSHLanguagesConnCallRefusesCancelledContextBeforeSending(t *testing.T) {
	_, conn := localHelper(t)
	for range maxInFlight {
		conn.slots <- struct{}{}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := conn.Call(ctx, "ListSessions", nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != CodeCancelled {
		t.Fatalf("cancelled call = %v", err)
	}
}

func TestSSHLanguagesConnCallRejectsOversizeWithoutDroppingTheConnection(t *testing.T) {
	_, conn := localHelper(t)
	oversized := jsontext.Value(`"` + strings.Repeat("a", protocol.MaxFrameSize) + `"`)
	_, err := conn.Call(t.Context(), "OpenDocument", []jsontext.Value{oversized})
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != "too_large" {
		t.Fatalf("oversized call = %v", err)
	}
	result, err := conn.Call(t.Context(), "ListSessions", nil)
	if err != nil || string(result) != "[]" {
		t.Fatalf("call after oversize = %s, %v", result, err)
	}
}

func TestSSHLanguagesConnCallRefusesAClosedConnection(t *testing.T) {
	_, conn := localHelper(t)
	conn.Close()
	_, err := conn.Call(t.Context(), "ListSessions", nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != CodeDisconnected {
		t.Fatalf("closed call = %v", err)
	}
}
