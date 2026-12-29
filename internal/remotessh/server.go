package remotessh

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/tunnel"
)

// silenceLimit ends a helper that receives nothing for this long, so its runs and terminals do not stay on
// the server after a network that died without closing the channel. The ssh of the desktop gives up after the same time
// (client.Transport), so a helper never leaves a connection the desktop could still use.
var silenceLimit = 4 * protocol.PingInterval // variable for tests

var errSilent = errors.New("the desktop has been silent for too long: the connection is lost")

// watchedInput restarts the silence timer at every byte: a large save on a slow link is not silence.
type watchedInput struct {
	io.Reader
	timer *time.Timer
}

func (w watchedInput) Read(p []byte) (int, error) {
	n, err := w.Reader.Read(p)
	if n > 0 {
		w.timer.Reset(silenceLimit)
	}
	return n, err
}

// Serve runs one negotiated connection. EOF and close cancel all outstanding calls.
// input must unblock Read when closed. output is closed at the end when it is an io.Closer, which must
// unblock Write: a dead connection may leave one waiting for ever. Writes apply backpressure directly: there is no event queue, and tunnel data has a window per stream.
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

func serve(input io.ReadCloser, output io.Writer, version string, bind func(*codestudio.Service) invokeFunc) (err error) {
	stream := &protocol.Stream{Reader: input, Writer: output}
	hello, err := stream.Read()
	if err != nil {
		return err
	}
	if hello.Kind != protocol.Handshake || hello.Generation == 0 {
		return fmt.Errorf("expected handshake with nonzero generation")
	}
	generation := hello.Generation
	var desktop protocol.Hello
	if len(hello.Payload) > 0 && json.Unmarshal(hello.Payload, &desktop) == nil && desktop.Parts {
		stream.EnableParts()
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	closeOutput := func() {
		if closer, ok := output.(io.Closer); ok {
			_ = closer.Close() // the connection is over: nothing to do about a failure
		}
	}
	var silent atomic.Bool
	timer := time.AfterFunc(silenceLimit, func() {
		silent.Store(true)
		cancel()
		_ = input.Close()
		closeOutput() // the read loop itself may be waiting to write an answer
	})
	defer timer.Stop()
	stream.Reader = watchedInput{input, timer}
	defer func() {
		if silent.Load() {
			err = errSilent
		}
	}()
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
	// Output first, or an event nobody reads would block Shutdown; then Shutdown, which also releases a call
	// blocked on a terminal that reads no input.
	defer func() { cancel(); stream.Abort(); closeOutput(); service.Shutdown(); workers.Wait() }()
	tunnels := tunnel.New(func(frame protocol.Frame) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		frame.Version, frame.Generation = protocol.Version, generation
		return stream.Write(frame)
	}, true)
	defer tunnels.Close()
	invoke := bind(service)
	payload, err := json.Marshal(protocol.Hello{Version: version, Protocol: protocol.Version, MaxFrameSize: protocol.MaxFrameSize, MaxPending: protocol.MaxPending, Parts: true})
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
		case protocol.Ping: // reading it restarted the silence timer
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
			workers.Go(func() {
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
					fail(frame, failureCode(err), failureMessage(err))
					return
				}
				frame.Kind = protocol.Response
				frame.Payload = result
				send(frame)
			})
		default:
			return fmt.Errorf("unexpected client frame kind %q", frame.Kind)
		}
	}
}

// failureCode names the errors the desktop has a recovery action for.
func failureCode(err error) string {
	var failure *protocol.Failure
	switch {
	case errors.As(err, &failure):
		return failure.Code
	case errors.Is(err, codestudio.ErrDocumentConflict):
		return protocol.CodeConflict
	case errors.Is(err, exec.ErrNotFound):
		return protocol.CodeMissingTool
	case errors.Is(err, fs.ErrPermission):
		return protocol.CodePermission
	}
	return "service_error"
}

func failureMessage(err error) string {
	if failure, ok := errors.AsType[*protocol.Failure](err); ok {
		return failure.Message
	}
	return err.Error()
}
