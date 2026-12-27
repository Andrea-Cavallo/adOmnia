package client

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"testing"
	"time"
)

const (
	stdioHelperEnv         = "ADOMNIA_MCP_TEST_HELPER"
	stdioHelperModeEnv     = "ADOMNIA_MCP_TEST_MODE"
	stdioHelperLogEnv      = "ADOMNIA_MCP_TEST_LOG"
	stdioHelperVersionEnv  = "ADOMNIA_MCP_TEST_VERSION"
	stdioHelperAmbientEnv  = "ADOMNIA_MCP_TEST_AMBIENT"
	stdioHelperExplicitEnv = "ADOMNIA_MCP_TEST_EXPLICIT"
)

type stdioHelperEvent struct {
	Method    string `json:"method"`
	Ambient   string `json:"ambient"`
	Explicit  string `json:"explicit"`
	Directory string `json:"directory"`
}

func TestMCPStdioHelperProcess(t *testing.T) {
	if os.Getenv(stdioHelperEnv) != "1" {
		return
	}
	if err := runStdioHelper(); err != nil {
		if _, printErr := fmt.Fprintln(os.Stderr, err); printErr != nil {
			os.Exit(3)
		}
		os.Exit(2)
	}
	os.Exit(0)
}

func runStdioHelper() error {
	defer func() {
		_ = writeStdioHelperEvent("shutdown") // best-effort evidence during helper shutdown
	}()
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), maxStdoutLineBytes+1)
	for scanner.Scan() {
		var request envelope
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil || request.Method == "" {
			continue
		}
		if err := writeStdioHelperEvent(request.Method); err != nil {
			return err
		}
		if err := serveStdioHelperMessage(request); err != nil {
			return err
		}
		if os.Getenv(stdioHelperModeEnv) == "stderr" && request.Method == methodToolsList {
			return nil
		}
	}
	return scanner.Err()
}

func writeStdioHelperEvent(method string) error {
	path := os.Getenv(stdioHelperLogEnv)
	if path == "" {
		return nil
	}
	directory, cwdErr := os.Getwd()
	if cwdErr != nil {
		directory = ""
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	event := stdioHelperEvent{
		Method:    method,
		Ambient:   os.Getenv(stdioHelperAmbientEnv),
		Explicit:  os.Getenv(stdioHelperExplicitEnv),
		Directory: directory,
	}
	encodeErr := json.NewEncoder(file).Encode(event)
	closeErr := file.Close()
	if encodeErr != nil {
		return encodeErr
	}
	return closeErr
}

func serveStdioHelperMessage(request envelope) error {
	mode := os.Getenv(stdioHelperModeEnv)
	switch request.Method {
	case "initialize":
		if mode == "hang-initialize" {
			time.Sleep(time.Minute)
		}
		if err := writeStdioHelperJSON(map[string]any{
			"jsonrpc": "2.0", "method": "notifications/progress", "params": map[string]any{"progress": 1},
		}); err != nil {
			return err
		}
		if err := writeStdioHelperJSON(map[string]any{"jsonrpc": "2.0", "id": "server-ping", "method": "ping"}); err != nil {
			return err
		}
		if err := writeStdioHelperJSON(map[string]any{"jsonrpc": "2.0", "id": "server-sampling", "method": "sampling/createMessage"}); err != nil {
			return err
		}
		version := os.Getenv(stdioHelperVersionEnv)
		if version == "" {
			version = latestSessionProtocolVersion
		}
		return replyStdioHelper(request.ID, map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "fake-stdio", "version": "1.0"},
			"instructions":    "Use the echo tool.",
		})
	case "notifications/initialized":
		return nil
	case methodToolsList:
		switch mode {
		case "hang":
			time.Sleep(time.Minute)
		case "oversize":
			line := append(bytes.Repeat([]byte("x"), maxStdoutLineBytes+1), '\n')
			return writeStdioHelperBytes(os.Stdout, line)
		case "stderr":
			if _, err := fmt.Fprintln(os.Stderr, "STDERR-START"); err != nil {
				return err
			}
			if err := writeStdioHelperBytes(os.Stderr, bytes.Repeat([]byte("x"), 70*1024)); err != nil {
				return err
			}
			_, err := fmt.Fprintln(os.Stderr, "STDERR-END")
			return err
		}
		if err := writeStdioHelperJSON(map[string]any{
			"jsonrpc": "2.0", "method": "notifications/progress", "params": map[string]any{"progress": 2},
		}); err != nil {
			return err
		}
		return replyStdioHelper(request.ID, map[string]any{
			"tools":      []any{map[string]any{"name": "echo", "inputSchema": map[string]any{"type": "object"}}},
			"serverInfo": map[string]any{"name": "fake-stdio", "version": "1.0"},
		})
	case methodToolsCall:
		var params struct {
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return err
		}
		text := fmt.Sprint(params.Arguments["text"])
		if mode == "redaction" {
			text = os.Getenv("API_TOKEN")
			if _, err := fmt.Fprintf(os.Stderr, "token=%s\n", text); err != nil {
				return err
			}
		}
		return replyStdioHelper(request.ID, map[string]any{
			"content": []any{map[string]any{"type": "text", "text": text}},
		})
	default:
		return replyStdioHelper(request.ID, map[string]any{"resultType": "complete"})
	}
}

func replyStdioHelper(id json.RawMessage, result any) error {
	return writeStdioHelperJSON(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func writeStdioHelperJSON(value any) error {
	return json.NewEncoder(os.Stdout).Encode(value)
}

func writeStdioHelperBytes(file *os.File, data []byte) error {
	written, err := file.Write(data)
	if err != nil {
		return err
	}
	if written != len(data) {
		return io.ErrShortWrite
	}
	return nil
}
