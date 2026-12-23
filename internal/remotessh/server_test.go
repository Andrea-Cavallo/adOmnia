package remotessh

import (
	"context"
	"encoding/json/jsontext"
	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"net"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

func TestCancelActiveRequest(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	if err := client.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		defer server.Close()
		done <- serve(server, server, "test", func(*codestudio.Service) invokeFunc {
			return func(ctx context.Context, _ string, _ jsontext.Value) (jsontext.Value, error) {
				close(started)
				<-ctx.Done()
				return nil, ctx.Err()
			}
		})
	}()
	stream := protocol.Stream{Reader: client, Writer: client}
	write := func(kind protocol.Kind, id string) {
		t.Helper()
		if err := stream.Write(protocol.Frame{Version: protocol.Version, Kind: kind, ID: id, Generation: 1}); err != nil {
			t.Fatal(err)
		}
	}
	write(protocol.Handshake, "")
	if _, err := stream.Read(); err != nil {
		t.Fatal(err)
	}
	write(protocol.Request, "active")
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("request not started")
	}
	write(protocol.Cancel, "active")
	frame, err := stream.Read()
	if err != nil || frame.Kind != protocol.Error || frame.ID != "active" || string(frame.Payload) != `{"code":"cancelled","message":"request cancelled"}` {
		t.Fatalf("cancel result: %+v %v", frame, err)
	}
	write(protocol.Close, "")
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("helper leaked worker")
	}
}

func TestHelperHandshakeDispatchAndClose(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	if err := client.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { defer server.Close(); done <- Serve(server, server, "test-build") }()
	stream := protocol.Stream{Reader: client, Writer: client}
	write := func(kind protocol.Kind, id, method string, payload jsontext.Value) {
		t.Helper()
		if err := stream.Write(protocol.Frame{Version: protocol.Version, Kind: kind, Generation: 7, ID: id, Method: method, Payload: payload}); err != nil {
			t.Fatal(err)
		}
	}
	write(protocol.Handshake, "", "", nil)
	hello, err := stream.Read()
	if err != nil || hello.Kind != protocol.Handshake {
		t.Fatalf("hello: %+v %v", hello, err)
	}
	write(protocol.Cancel, "absent", "", nil) // Cancellation of a completed/unknown id is idempotent.
	write(protocol.Request, "1", "ListSessions", jsontext.Value(`{"args":[]}`))
	response, err := stream.Read()
	if err != nil || response.Kind != protocol.Response || string(response.Payload) != "[]" || response.Generation != 7 || response.ID != "1" {
		t.Fatalf("response: %+v %v", response, err)
	}
	write(protocol.Request, "2", "ConfigureToolchainStorage", jsontext.Value(`{"args":[]}`))
	response, err = stream.Read()
	if err != nil || response.Kind != protocol.Error {
		t.Fatalf("unsupported: %+v %v", response, err)
	}
	write(protocol.Close, "", "", nil)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("helper did not stop")
	}
}
