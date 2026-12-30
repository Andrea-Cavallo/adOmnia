package langserver

import (
	"context"
	jsonv1 "encoding/json"
	"io"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

// scriptedServer is an in-process language server on pipes: each request method answers with its handler,
// every notification is recorded. It lets the editor features run end to end without a real server.
type scriptedServer struct {
	mu            sync.Mutex
	handlers      map[string]func(params jsonv1.RawMessage) (any, error)
	notifications []recordedNotification
	conn          *lsp.Conn
	exited        chan struct{}
	exitOnce      sync.Once
}

type recordedNotification struct {
	method string
	params jsonv1.RawMessage
}

func (s *scriptedServer) HandleRequest(_ context.Context, method string, params jsonv1.RawMessage) (any, error) {
	s.mu.Lock()
	handler := s.handlers[method]
	s.mu.Unlock()
	if handler == nil {
		return nil, nil
	}
	return handler(params)
}

func (s *scriptedServer) HandleNotification(method string, params jsonv1.RawMessage) {
	s.mu.Lock()
	s.notifications = append(s.notifications, recordedNotification{method, append(jsonv1.RawMessage(nil), params...)})
	s.mu.Unlock()
	if method == "exit" {
		s.exitOnce.Do(func() { close(s.exited) })
	}
}

func (s *scriptedServer) handle(method string, handler func(params jsonv1.RawMessage) (any, error)) {
	s.mu.Lock()
	s.handlers[method] = handler
	s.mu.Unlock()
}

// answer registers a constant answer for method.
func (s *scriptedServer) answer(method string, result any) {
	s.handle(method, func(jsonv1.RawMessage) (any, error) { return result, nil })
}

// received returns the params of every notification of method so far.
func (s *scriptedServer) received(method string) []jsonv1.RawMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	var found []jsonv1.RawMessage
	for _, notification := range s.notifications {
		if notification.method == method {
			found = append(found, notification.params)
		}
	}
	return found
}

// waitNotification waits for a notification of method and returns its params.
func (s *scriptedServer) waitNotification(t *testing.T, method string) jsonv1.RawMessage {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		for _, notification := range s.notifications {
			if notification.method == method {
				s.mu.Unlock()
				return notification.params
			}
		}
		s.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("notification %s never reached the server", method)
	return nil
}

type serverHarness struct {
	manager *LSPManager
	session Session
	state   *lspSession
	process *serverProcess
	server  *scriptedServer
	root    string
}

// newServerHarness wires a ready language server for languageID into a manager, connected to a scripted
// in-process server: the same state a successful launch leaves behind.
func newServerHarness(t *testing.T, spec lsp.ServerSpec) *serverHarness {
	t.Helper()
	if spec.Language == "" {
		spec.Language = goID
	}
	root := t.TempDir()
	manager := NewLSPManager(newLanguageRegistry())
	session := Session{ID: "s1", Project: Project{Name: "demo", RootPath: root, RealPath: root}}
	state := manager.ensure(session, spec.Language)
	clientToServerReader, clientToServerWriter := io.Pipe()
	serverToClientReader, serverToClientWriter := io.Pipe()
	server := &scriptedServer{handlers: map[string]func(jsonv1.RawMessage) (any, error){}, exited: make(chan struct{})}
	server.conn = lsp.NewConn(clientToServerReader, serverToClientWriter, server)
	process := &serverProcess{syncKind: 1, command: &exec.Cmd{}, stdin: clientToServerWriter, exited: server.exited}
	process.conn = lsp.NewConn(serverToClientReader, clientToServerWriter, &lspHandler{manager: manager, session: state, process: process})
	go server.conn.Run()
	go process.conn.Run()
	state.mu.Lock()
	state.options = spec
	state.process = process
	state.synced = process
	state.status.State = LanguageServerReady
	state.mu.Unlock()
	t.Cleanup(func() {
		// Closing the pipes ends both read loops.
		_ = clientToServerWriter.Close()
		_ = serverToClientWriter.Close()
		_ = clientToServerReader.Close()
		_ = serverToClientReader.Close()
	})
	return &serverHarness{manager: manager, session: session, state: state, process: process, server: server, root: root}
}

// open tracks a Go document of the project and returns its id.
func (h *serverHarness) open(t *testing.T, name, text string) (DocumentID, string) {
	t.Helper()
	path := filepath.Join(h.root, name)
	writeFixtureFile(t, h.root, name, text)
	id := DocumentID("doc-" + name)
	h.manager.TrackDocument(h.session, Document{ID: id, URI: lsp.FileURI(path), Path: path}, text, false)
	h.server.waitNotification(t, "textDocument/didOpen")
	return id, path
}

func lspRange(startLine, startCharacter, endLine, endCharacter int) lsp.Range {
	return lsp.Range{Start: lsp.Position{Line: startLine, Character: startCharacter}, End: lsp.Position{Line: endLine, Character: endCharacter}}
}
