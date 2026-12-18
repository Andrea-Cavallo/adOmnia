package pi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// The test binary doubles as the external tools: with PI_FAKE set it behaves
// as `pi --version`, as `node npm-cli.js install …` or as Pi's RPC mode.
const (
	envFake        = "PI_FAKE"         // "tool" | "rpc"
	envFakeVersion = "PI_FAKE_VERSION" // what `--version` prints
	envFakeFail    = "PI_FAKE_FAIL"    // "1": the tool exits 1
	envFakeVision  = "PI_FAKE_VISION"  // "1": the model accepts images
	envFakeBroken  = "PI_FAKE_BROKEN"  // RPC call kind that answers success=false
)

func TestMain(m *testing.M) {
	switch os.Getenv(envFake) {
	case "tool":
		os.Exit(fakeTool(os.Args[1:]))
	case "rpc":
		os.Exit(fakeRPC())
	}
	os.Exit(m.Run())
}

func fakeTool(args []string) int {
	if os.Getenv(envFakeFail) == "1" {
		fmt.Println("npm ERR! 403 Forbidden")
		return 1
	}
	if len(args) > 0 && args[len(args)-1] == "--version" {
		fmt.Println(os.Getenv(envFakeVersion))
	}
	return 0
}

// fakeRPC answers the JSONL RPC protocol; the prompt text picks the scenario.
func fakeRPC() int {
	scanner := bufio.NewScanner(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	emit := func(v any) { _ = enc.Encode(v) } // stdout closed = bridge gone
	inputs := []string{"text"}
	if os.Getenv(envFakeVision) == "1" {
		inputs = append(inputs, "image")
	}
	broken := strings.Split(os.Getenv(envFakeBroken), ",")
	for scanner.Scan() {
		var request map[string]any
		if json.Unmarshal(scanner.Bytes(), &request) != nil {
			continue
		}
		kind, _ := request["type"].(string)
		if kind == "extension_ui_response" {
			emit(map[string]any{"type": "extension_error", "error": fmt.Sprintf("ui cancelled=%v", request["cancelled"])})
			emit(map[string]any{"type": "agent_settled"})
			continue
		}
		if containsString(broken, kind) {
			emit(map[string]any{"type": "response", "id": request["id"], "success": false, "error": kind + " refused"})
			continue
		}
		data := any(map[string]any{})
		switch kind {
		case "get_state":
			data = map[string]any{"model": map[string]any{"provider": "test", "id": "model", "name": "Test", "input": inputs}, "thinkingLevel": "off"}
		case "get_available_models":
			data = map[string]any{"models": []any{map[string]any{"provider": "test", "id": "model", "name": "Test"}}}
		case "get_available_thinking_levels":
			data = map[string]any{"levels": []string{"off", "high"}}
		case "prompt":
			if request["message"] == "handled" {
				data = map[string]any{"disposition": "handled"}
			}
		}
		emit(map[string]any{"type": "response", "id": request["id"], "success": true, "data": data})
		if kind == "prompt" {
			if fakeTurn(emit, request["message"]) {
				return 0
			}
		}
	}
	return 0
}

// fakeTurn plays one turn; true means the process exits mid-turn.
func fakeTurn(emit func(any), message any) bool {
	switch message {
	case "handled":
	case "die":
		return true
	case "fail":
		emit(map[string]any{"type": "message_end", "message": map[string]string{"stopReason": "error", "errorMessage": "rate limited"}})
		emit(map[string]any{"type": "agent_settled"})
	case "events":
		emit("not an object")
		emit(map[string]any{"type": "message_update", "assistantMessageEvent": map[string]string{"type": "thinking_delta", "delta": "Pondering"}})
		emit(map[string]any{"type": "message_update", "assistantMessageEvent": map[string]string{"type": "text_delta", "delta": ""}})
		emit(map[string]any{"type": "tool_execution_start", "toolCallId": "t1", "toolName": "bash", "args": map[string]string{"command": "ls"}})
		emit(map[string]any{"type": "tool_execution_update", "toolCallId": "t1", "toolName": "bash", "partialResult": "partial-out"})
		emit(map[string]any{"type": "tool_execution_end", "toolCallId": "t1", "toolName": "bash", "result": "final-out", "isError": true})
		emit(map[string]any{"type": "auto_retry_start"})
		emit(map[string]any{"type": "message_end", "message": map[string]string{"stopReason": "stop"}})
		emit(map[string]any{"type": "agent_settled"})
	case "ui":
		emit(map[string]any{"type": "extension_ui_request", "id": "ui-1", "method": "select", "title": "Pick"})
		// The bridge cancels unsupported UI; its answer arrives as extension_error,
		// which turns into the turn's error once the agent settles.
	case "extension":
		emit(map[string]any{"type": "extension_error", "error": "boom"})
		emit(map[string]any{"type": "agent_settled"})
	default:
		emit(map[string]any{"type": "agent_settled"})
	}
	return false
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value != "" && value == want {
			return true
		}
	}
	return false
}

func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// installFake copies the test binary to dir/name(.exe) and returns its path.
func installFake(t *testing.T, dir, name string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }() // read-only
	path := filepath.Join(dir, exeName(name))
	dst, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close() // the copy error is the one reported
		t.Fatal(err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// syncBuffer collects what the bridge streams to the host from several goroutines.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
