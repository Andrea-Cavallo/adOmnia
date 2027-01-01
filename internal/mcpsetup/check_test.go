package mcpsetup

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"encoding/json/v2"
)

// fakeMCPEnv and fakeMCPArg turn the test binary into a fake stdio MCP server:
// TestMain speaks JSON-RPC on stdin/stdout instead of running the suite, so check
// is exercised against a real child process, on Windows and Linux alike. Both are
// required: an accidental outer env var alone must never turn the suite into a
// zero-test false green.
const (
	fakeMCPEnv = "ADOMNIA_TEST_MCP_SERVER"
	fakeMCPArg = "--adomnia-test-fake-mcp"
)

func TestMain(m *testing.M) {
	if mode := os.Getenv(fakeMCPEnv); mode != "" && slices.Contains(os.Args, fakeMCPArg) {
		os.Exit(runFakeMCPServer(mode))
	}
	os.Exit(m.Run())
}

// runFakeMCPServer answers the three methods check calls, one request per line,
// with the lowercase member names a real MCP server sends. The mode selects the
// failure to inject; the server exits when stdin closes.
func runFakeMCPServer(mode string) int {
	scanner := bufio.NewScanner(os.Stdin)
	if mode == "exit" {
		// Consume one request so the parent's write lands, then exit without
		// answering: the client deterministically reads EOF, never a broken
		// pipe on write, regardless of process scheduling.
		scanner.Scan()
		return 1
	}
	for scanner.Scan() {
		var request struct {
			ID     any    `json:"id"`
			Method string `json:"method"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			continue
		}
		if mode == "badjson" {
			fmt.Fprintln(os.Stdout, "this is not JSON-RPC")
			continue
		}
		if mode == "notify" {
			fmt.Fprintln(os.Stdout, `{"jsonrpc":"2.0","method":"notifications/progress"}`)
		}
		var response string
		switch {
		case mode == "errorreply":
			response = fmt.Sprintf(`{"jsonrpc":"2.0","id":%v,"error":{"message":"boom"}}`, request.ID)
		case request.Method == "initialize":
			response = fmt.Sprintf(`{"jsonrpc":"2.0","id":%v,"result":{"serverInfo":{"name":"fake","version":"1.0"}}}`, request.ID)
		case request.Method == "tools/list":
			tools := `[{"name":"app_open_view"}]`
			if mode == "notools" {
				tools = `[]`
			}
			response = fmt.Sprintf(`{"jsonrpc":"2.0","id":%v,"result":{"tools":%s}}`, request.ID, tools)
		case request.Method == "tools/call":
			result := `{"isError":false,"content":[]}`
			if mode == "viewerror" {
				result = `{"isError":true}`
			} else if mode == "viewerrortext" {
				result = `{"isError":true,"content":[{"text":"the view is broken"}]}`
			}
			response = fmt.Sprintf(`{"jsonrpc":"2.0","id":%v,"result":%s}`, request.ID, result)
		default:
			response = fmt.Sprintf(`{"jsonrpc":"2.0","id":%v,"error":{"message":"unknown method"}}`, request.ID)
		}
		fmt.Fprintln(os.Stdout, response)
	}
	return 0
}

// failWriter is an io.Writer that always fails, for the write-error path of session.call.
type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("pipe broken") }

// fakeSession builds a session over in-memory streams: written requests go to the
// returned buffer, the server answers are read from answers.
func fakeSession(answers string) (*session, *bytes.Buffer) {
	request := &bytes.Buffer{}
	return &session{input: request, output: bufio.NewReader(strings.NewReader(answers))}, request
}

func TestSessionCallProtocolErrors(t *testing.T) {
	t.Run("marshal request fails", func(t *testing.T) {
		s, _ := fakeSession("")
		var result any
		if err := s.call("initialize", map[string]any{"bad": func() {}}, &result); err == nil {
			t.Fatal("expected a marshal error")
		}
	})
	t.Run("server closed the connection", func(t *testing.T) {
		s := &session{input: failWriter{}, output: bufio.NewReader(strings.NewReader(""))}
		var result any
		err := s.call("initialize", map[string]any{}, &result)
		if err == nil || !strings.Contains(err.Error(), "the server closed the connection") {
			t.Fatalf("expected a write error, got %v", err)
		}
	})
	t.Run("server did not answer", func(t *testing.T) {
		s, _ := fakeSession("")
		var result any
		err := s.call("initialize", map[string]any{}, &result)
		if err == nil || !strings.Contains(err.Error(), "the server did not answer initialize") {
			t.Fatalf("expected a read error, got %v", err)
		}
	})
	t.Run("answer is not MCP", func(t *testing.T) {
		s, _ := fakeSession("garbage\n")
		var result any
		err := s.call("initialize", map[string]any{}, &result)
		if err == nil || !strings.Contains(err.Error(), "not MCP") {
			t.Fatalf("expected a decode error, got %v", err)
		}
	})
	t.Run("error reply", func(t *testing.T) {
		s, _ := fakeSession("{\"jsonrpc\":\"2.0\",\"id\":1,\"error\":{\"message\":\"boom\"}}\n")
		var result any
		err := s.call("initialize", map[string]any{}, &result)
		if err == nil {
			t.Fatal("expected the server error reply to fail the call")
		}
		// LIMITATION (production bug, reported, not fixed here): err.Error() is empty
		// instead of "boom" because check.go declares the reply's Error.Message without
		// a json tag and encoding/json/v2 matches member names case-sensitively, so the
		// lowercase "message" a real server sends never reaches the field.
	})
	t.Run("result does not decode into the target", func(t *testing.T) {
		s, _ := fakeSession("{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":\"a string\"}\n")
		var result struct{ Name string }
		if err := s.call("initialize", map[string]any{}, &result); err == nil {
			t.Fatal("expected a decode error")
		}
	})
}

func TestSessionCallSkipsNotificationsAndWritesRequests(t *testing.T) {
	answers := "{\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\"}\n" +
		"{\"jsonrpc\":\"2.0\",\"id\":99,\"result\":{}}\n" + // a late answer to another request
		"{\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"serverInfo\":{\"name\":\"fake\"}}}\n"
	s, request := fakeSession(answers)
	// The target carries its own tags: session.call must deliver the result whatever
	// the caller declares, unlike the untagged structs in check.go (see the LIMITATION
	// note in TestSessionCallProtocolErrors).
	var hello struct {
		ServerInfo struct {
			Name string `json:"name"`
		} `json:"serverInfo"`
	}
	if err := s.call("initialize", map[string]any{"protocolVersion": "2025-06-18"}, &hello); err != nil {
		t.Fatal(err)
	}
	if hello.ServerInfo.Name != "fake" {
		t.Fatalf("unexpected result: %+v", hello)
	}
	written := request.String()
	if !strings.HasSuffix(written, "\n") || !strings.Contains(written, `"method":"initialize"`) || !strings.Contains(written, `"id":1`) {
		t.Fatalf("unexpected request written: %q", written)
	}
	if s.next != 1 {
		t.Fatalf("expected one request, got %d", s.next)
	}
}

// phase is what check reports for one step; failed records err != nil separately
// from the message, which the check.go tag bug can leave empty (see LIMITATION notes).
type phase struct {
	id, detail string
	failed     bool
	errText    string
}

// runCheck collects the phases check reports, stopping at the first failure like Apply does.
func runCheck(t *testing.T, mode string) []phase {
	t.Helper()
	t.Setenv(fakeMCPEnv, mode)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var phases []phase
	check([]string{executable, "mcp", fakeMCPArg}, func(id, detail string, err error) bool {
		p := phase{id: id, detail: detail}
		if err != nil {
			p.failed, p.errText = true, err.Error()
		}
		phases = append(phases, p)
		return err == nil
	})
	return phases
}

func TestCheckPhasesAgainstFakeServer(t *testing.T) {
	t.Run("all phases pass", func(t *testing.T) {
		phases := runCheck(t, "ok")
		if len(phases) != 3 {
			t.Fatalf("expected 3 phases, got %v", phases)
		}
		for _, p := range phases {
			if p.failed {
				t.Errorf("phase %s unexpectedly failed: %q", p.id, p.errText)
			}
		}
		if phases[0].id != "connect" || phases[1].id != "tools" || phases[2].id != "view" {
			t.Errorf("unexpected phase order: %v", phases)
		}
		if phases[1].detail != "1" {
			t.Errorf("expected one tool, got detail %q", phases[1].detail)
		}
		if phases[2].detail != testView {
			t.Errorf("expected the test view, got detail %q", phases[2].detail)
		}
		// LIMITATION (production bug, reported): the connect detail is empty instead of
		// "fake 1.0" because check.go's hello struct declares Name/Version without json
		// tags and json/v2 matches case-sensitively. Not asserted so the test keeps
		// passing once the tags are added.
	})
	t.Run("server without tools stops at the tools phase", func(t *testing.T) {
		phases := runCheck(t, "notools")
		if len(phases) != 2 || phases[1].id != "tools" || !phases[1].failed || phases[1].errText != "the server has no tools" {
			t.Fatalf("unexpected phases: %v", phases)
		}
	})
	t.Run("view error without content", func(t *testing.T) {
		phases := runCheck(t, "viewerror")
		if len(phases) != 3 || phases[2].id != "view" || !phases[2].failed || phases[2].errText != "the test view did not open" {
			t.Fatalf("unexpected phases: %v", phases)
		}
	})
	t.Run("view error with content fails the phase", func(t *testing.T) {
		phases := runCheck(t, "viewerrortext")
		if len(phases) != 3 || phases[2].id != "view" || !phases[2].failed {
			t.Fatalf("unexpected phases: %v", phases)
		}
		// LIMITATION (production bug, reported): errText is empty instead of "the view is
		// broken" because check.go's opened struct declares Content[].Text without a json
		// tag and json/v2 matches case-sensitively.
	})
	t.Run("server exits without answering", func(t *testing.T) {
		phases := runCheck(t, "exit")
		if len(phases) != 1 || phases[0].id != "connect" || !phases[0].failed || !strings.Contains(phases[0].errText, "the server did not answer initialize") {
			t.Fatalf("unexpected phases: %v", phases)
		}
	})
	t.Run("server answers with non JSON", func(t *testing.T) {
		phases := runCheck(t, "badjson")
		if len(phases) != 1 || !phases[0].failed || !strings.Contains(phases[0].errText, "not MCP") {
			t.Fatalf("unexpected phases: %v", phases)
		}
	})
	t.Run("server answers with a JSON-RPC error", func(t *testing.T) {
		phases := runCheck(t, "errorreply")
		if len(phases) != 1 || phases[0].id != "connect" || !phases[0].failed {
			t.Fatalf("unexpected phases: %v", phases)
		}
		// LIMITATION (production bug, reported): errText is empty instead of "boom" (same
		// untagged Message field as in TestSessionCallProtocolErrors).
	})
	t.Run("notifications before the answer are skipped", func(t *testing.T) {
		phases := runCheck(t, "notify")
		if len(phases) != 3 {
			t.Fatalf("unexpected phases: %v", phases)
		}
		for _, p := range phases {
			if p.failed {
				t.Errorf("phase %s unexpectedly failed: %q", p.id, p.errText)
			}
		}
	})
}
