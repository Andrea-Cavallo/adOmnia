package remotessh

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log"
	"sync"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/tunnel"
)

// Serve runs one negotiated connection. EOF and close cancel all outstanding calls.
// input must unblock Read when closed; the transport owner must also unblock output
// on disconnect. Writes apply backpressure directly: there is no event queue, and tunnel data has a window per stream.
// toolchains is where Go versions are installed (tools go in its sibling "tools"); empty disables installs.
func Serve(input io.ReadCloser, output io.Writer, version, toolchains string) error {
	return serve(input, output, version, func(s *codestudio.Service) invokeFunc {
		if toolchains != "" {
			if err := s.ConfigureToolchainStorage(toolchains); err != nil {
				log.Print(err) // installs will say the folder is not configured; everything else works
			}
		}
		return NewDispatcher(s).Invoke
	})
}

type invokeFunc func(context.Context, string, jsontext.Value) (jsontext.Value, error)

func serve(input io.ReadCloser, output io.Writer, version string, bind func(*codestudio.Service) invokeFunc) error {
	stream := &protocol.Stream{Reader: input, Writer: output}
	hello, err := stream.Read()
	if err != nil {
		return err
	}
	if hello.Kind != protocol.Handshake || hello.Generation == 0 {
		return fmt.Errorf("expected handshake with nonzero generation")
	}
	generation := hello.Generation
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var workers sync.WaitGroup
	var mu sync.Mutex
	pending := map[string]context.CancelFunc{}
	send := func(frame protocol.Frame) {
		err := stream.Write(frame)
		if errors.Is(err, protocol.ErrFrameTooLarge) {
			// Nothing was written: answer the request with an error, drop an oversized event.
			if frame.Kind == protocol.Response {
				frame.Kind = protocol.Error
				frame.Payload, _ = json.Marshal(protocol.Failure{Code: "too_large", Message: "The result is too large to send over the remote connection."})
				err = stream.Write(frame)
			} else {
				err = nil
			}
		}
		if err != nil {
			cancel()
			_ = input.Close()
		}
	}
	service := codestudio.NewService(&MemoryStore{}, func(event codestudio.EventEnvelope) {
		payload, err := json.Marshal(event, jsontext.AllowInvalidUTF8(true)) // a terminal may print any byte
		if err != nil {
			return
		}
		if ctx.Err() == nil {
			send(protocol.Frame{Version: protocol.Version, Kind: protocol.Event, SessionID: string(event.SessionID), Method: event.Type, Generation: generation, Payload: payload})
		}
	})
	// Shutdown first: it also releases a call blocked on a terminal that reads no input.
	defer func() { cancel(); service.Shutdown(); workers.Wait() }()
	tunnels := tunnel.New(func(frame protocol.Frame) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		frame.Version, frame.Generation = protocol.Version, generation
		return stream.Write(frame)
	}, true)
	defer tunnels.Close()
	invoke := bind(service)
	payload, err := json.Marshal(protocol.Hello{Version: version, Protocol: protocol.Version, MaxFrameSize: protocol.MaxFrameSize, MaxPending: protocol.MaxPending})
	if err != nil {
		return err
	}
	if err := stream.Write(protocol.Frame{Version: protocol.Version, Kind: protocol.Handshake, Generation: generation, Payload: payload}); err != nil {
		return err
	}
	fail := func(frame protocol.Frame, code, message string) {
		frame.Kind = protocol.Error
		frame.Payload, _ = json.Marshal(protocol.Failure{Code: code, Message: message})
		send(frame)
	}
	for {
		frame, err := stream.Read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if frame.Generation != generation {
			return fmt.Errorf("connection generation mismatch")
		}
		switch frame.Kind {
		case protocol.Close:
			return nil
		case protocol.Cancel:
			mu.Lock()
			stop := pending[frame.ID]
			if stop != nil {
				stop()
			}
			mu.Unlock()
		case protocol.Chunk:
			tunnels.Handle(frame)
		case protocol.Request:
			mu.Lock()
			if frame.ID == "" || pending[frame.ID] != nil || len(pending) >= protocol.MaxPending {
				mu.Unlock()
				fail(frame, "request_limit", "request id missing, duplicated or concurrency limit reached")
				continue
			}
			callCtx, stop := context.WithCancel(ctx)
			pending[frame.ID] = stop
			mu.Unlock()
			workers.Add(1)
			go func() {
				defer workers.Done()
				defer func() { stop(); mu.Lock(); delete(pending, frame.ID); mu.Unlock() }()
				result, err := invoke(callCtx, frame.Method, frame.Payload)
				if ctx.Err() != nil {
					return
				}
				if callCtx.Err() != nil {
					fail(frame, "cancelled", "request cancelled")
					return
				}
				if err != nil {
					var failure *protocol.Failure
					if errors.As(err, &failure) {
						fail(frame, failure.Code, failure.Message)
					} else {
						fail(frame, "service_error", err.Error())
					}
					return
				}
				frame.Kind = protocol.Response
				frame.Payload = result
				send(frame)
			}()
		default:
			return fmt.Errorf("unexpected client frame kind %q", frame.Kind)
		}
	}
}
