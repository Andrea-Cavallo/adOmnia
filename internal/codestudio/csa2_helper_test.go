package codestudio

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

const csa2HelperSource = `package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	if os.Getenv("CSA2_ACP") == "1" {
		runACP()
		return
	}
	name := strings.ToLower(filepath.Base(os.Args[0]))
	switch {
	case strings.HasPrefix(name, "devcontainer"):
		if os.Getenv("CSA2_DEVCONTAINER_MODE") == "fail" {
			fmt.Fprintln(os.Stderr, "devcontainer failed")
			os.Exit(1)
		}
		fmt.Println("{\"outcome\":\"success\",\"containerId\":\"cid\",\"remoteUser\":\"vscode\",\"remoteWorkspaceFolder\":\"/workspace\"}")
	case name == "gh" || name == "gh.exe":
		switch os.Getenv("CSA2_GH_MODE") {
		case "fail":
			fmt.Fprintln(os.Stderr, "gh: not logged in")
			os.Exit(1)
		case "bad":
			fmt.Println("unexpected output")
		default:
			fmt.Println("https://gist.github.com/user/abc123")
		}
	case strings.Contains(name, "formatter"):
		data, _ := io.ReadAll(os.Stdin)
		switch os.Getenv("CSA2_FORMATTER_MODE") {
		case "same":
			_, _ = os.Stdout.Write(data)
		case "fail":
			fmt.Fprintln(os.Stderr, "\n  Error: cannot format file")
			os.Exit(2)
		default:
			_, _ = os.Stdout.WriteString(strings.ToUpper(string(data)))
		}
	case strings.Contains(name, "staticcheck"):
		if len(os.Args) > 1 && os.Args[1] == "-version" {
			fmt.Println("staticcheck 2024.1.1 (v0.5.1)")
			return
		}
		fmt.Println("{\"code\":\"U1000\",\"severity\":\"error\",\"location\":{\"file\":\"main.go\",\"line\":2,\"column\":1},\"message\":\"func unused is unused\"}")
	case strings.Contains(name, "golangci"):
		if len(os.Args) > 1 && os.Args[1] == "version" {
			if os.Getenv("CSA2_GOLANGCI_V1") == "1" {
				fmt.Println("golangci-lint has version 1.60.0 built with go1.22")
			} else {
				fmt.Println("golangci-lint has version 2.1.6 built with go1.22")
			}
			return
		}
		fmt.Println("{\"Issues\":[{\"FromLinter\":\"unused\",\"Text\":\"field X is unused\",\"Severity\":\"warning\",\"Pos\":{\"Filename\":\"main.go\",\"Line\":2,\"Column\":1}}]}")
	case strings.Contains(name, "customlint"):
		fmt.Fprintln(os.Stderr, "main.go:2:1: custom issue")
		os.Exit(3)
	case strings.Contains(name, "gopls"):
		if len(os.Args) > 1 && (os.Args[1] == "version" || os.Args[1] == "-version") {
			fmt.Println("golang.org/x/tools/gopls v0.16.1")
			return
		}
		fmt.Println("gopls")
	case strings.Contains(name, "faketool"):
		fmt.Fprintln(os.Stderr, "faketool ok")
	}
}

func runACP() {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(os.Stdout)
	send := func(v any) { _ = enc.Encode(v) }
	nextID := 100
	var pendingPromptID any
	permissionPrompt := ""
	sessionID := "sess-1"
	for scanner.Scan() {
		line := bytesTrim(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var msg map[string]any
		if json.Unmarshal(line, &msg) != nil {
			continue
		}
		method, _ := msg["method"].(string)
		if method == "" {
			continue
		}
		id := msg["id"]
		params, _ := msg["params"].(map[string]any)
		switch method {
		case "initialize":
			result := map[string]any{
				"protocolVersion": 1,
				"agentCapabilities": map[string]any{
					"loadSession": true, "promptCapabilities": map[string]bool{"image": true},
					"sessionCapabilities": map[string]any{"resume": map[string]any{}, "close": map[string]any{}},
				},
				"agentInfo": map[string]string{"version": "1.0.0"},
			}
			if id != nil {
				send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
			}
		case "session/new":
			result := map[string]any{"sessionId": sessionID}
			if id != nil {
				send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
			}
		case "session/close":
			if id != nil {
				send(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{}})
			}
		case "session/prompt":
			prompt := ""
			if blocks, ok := params["prompt"].([]any); ok && len(blocks) > 0 {
				if first, ok := blocks[0].(map[string]any); ok {
					prompt, _ = first["text"].(string)
				}
			}
			sid, _ := params["sessionId"].(string)
			if sid == "" {
				sid = sessionID
			}
			if id != nil {
				pendingPromptID = id
			}
			update := func(update map[string]any) {
				send(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": sid, "update": update}})
			}
			switch {
			case strings.Contains(prompt, "events"):
				update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "hello"}})
				update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "title": "Read", "status": "pending", "rawOutput": map[string]any{"ok": true}})
				update(map[string]any{"sessionUpdate": "plan", "entries": []map[string]string{{"content": "step", "status": "pending", "priority": "high"}}})
				_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "_milk/route", "params": map[string]string{"agent": "a", "target": "b", "reason": "r"}})
				finishPrompt(send, sid, pendingPromptID, "end_turn")
				pendingPromptID = nil
			case strings.Contains(prompt, "refusal"):
				finishPrompt(send, sid, pendingPromptID, "refusal")
				pendingPromptID = nil
			case strings.Contains(prompt, "permission"):
				permissionPrompt = "permission"
				nextID++
				reqID := fmt.Sprintf("%d", nextID)
				send(map[string]any{"jsonrpc": "2.0", "id": reqID, "method": "session/request_permission", "params": map[string]any{
					"sessionId": sid, "toolCall": map[string]string{"toolCallId": "t2", "title": "Run tests", "kind": "execute"},
					"options": []map[string]string{{"optionId": "yes", "name": "Allow", "kind": "allow_once"}, {"optionId": "no", "name": "Deny", "kind": "reject_once"}},
				}})
				// Wait for the permission response before answering the prompt.
				for scanner.Scan() {
					var response map[string]any
					if json.Unmarshal(bytesTrim(scanner.Bytes()), &response) == nil && response["method"] == nil {
						if fmt.Sprintf("%v", response["id"]) == reqID {
							break
						}
					}
				}
				finishPrompt(send, sid, pendingPromptID, "end_turn")
				pendingPromptID = nil
			case strings.Contains(prompt, "autopermission"):
				finishPrompt(send, sid, pendingPromptID, "end_turn")
				pendingPromptID = nil
			default:
				finishPrompt(send, sid, pendingPromptID, "end_turn")
				pendingPromptID = nil
			}
			_ = permissionPrompt
		default:
			if id != nil {
				send(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{}})
			}
		}
	}
}

func finishPrompt(send func(any), sid string, id any, stopReason string) {
	if id == nil {
		return
	}
	send(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"messageId": "msg-1", "stopReason": stopReason}})
}

func bytesTrim(data []byte) []byte {
	for len(data) > 0 && (data[0] == '\n' || data[0] == '\r' || data[0] == ' ' || data[0] == '\t') {
		data = data[1:]
	}
	for len(data) > 0 {
		last := data[len(data)-1]
		if last != '\n' && last != '\r' && last != ' ' && last != '\t' {
			break
		}
		data = data[:len(data)-1]
	}
	return data
}
`

var (
	csa2HelperOnce sync.Once
	csa2HelperPath string
	csa2HelperErr  error
)

// csa2BuildHelper compiles the shared Go helper binary once per test process.
func csa2BuildHelper(t *testing.T) string {
	t.Helper()
	csa2HelperOnce.Do(func() {
		goBinary, err := exec.LookPath("go")
		if err != nil {
			csa2HelperErr = err
			return
		}
		dir, err := os.MkdirTemp("", "csa2-helper-")
		if err != nil {
			csa2HelperErr = err
			return
		}
		source := filepath.Join(dir, "main.go")
		if err := os.WriteFile(source, []byte(csa2HelperSource), 0o644); err != nil {
			csa2HelperErr = err
			return
		}
		name := "helper"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		out := filepath.Join(dir, name)
		cmd := exec.Command(goBinary, "build", "-o", out, "main.go")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GO111MODULE=off", "GOWORK=off")
		if output, err := cmd.CombinedOutput(); err != nil {
			csa2HelperErr = &csa2HelperBuildError{err: err, output: string(output)}
			return
		}
		csa2HelperPath = out
	})
	if csa2HelperErr != nil {
		t.Skipf("cannot build fake tool helper: %v", csa2HelperErr)
	}
	return csa2HelperPath
}

type csa2HelperBuildError struct {
	err    error
	output string
}

func (e *csa2HelperBuildError) Error() string {
	return e.err.Error() + ": " + strings.TrimSpace(e.output)
}

// csa2InstallHelper copies the shared helper binary under a given command name in a temp dir.
func csa2InstallHelper(t *testing.T, name string) string {
	t.Helper()
	helper := csa2BuildHelper(t)
	dir := t.TempDir()
	// Keep the requested base name recognizable to the helper's name switch.
	targetName := name
	if runtime.GOOS == "windows" && !strings.HasSuffix(strings.ToLower(targetName), ".exe") {
		targetName += ".exe"
	}
	target := filepath.Join(dir, targetName)
	data, err := os.ReadFile(helper)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, data, 0o755); err != nil {
		t.Fatal(err)
	}
	return target
}
