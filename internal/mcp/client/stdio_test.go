package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	ideproject "github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/workspace"
)

func stdioTestCommand(t *testing.T) string {
	t.Helper()
	command, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	return command
}

func stdioTestRequest(t *testing.T, root, method string) HTTPRequest {
	t.Helper()
	return HTTPRequest{
		Transport: TransportStdio,
		Stdio: &StdioConfig{
			SessionID:        "session",
			Command:          stdioTestCommand(t),
			Args:             []string{"-test.run=^TestMCPStdioHelperProcess$"},
			Env:              StdioEnvironment{stdioHelperEnv: "1"},
			WorkingDirectory: root,
		},
		MCPMethod: method,
		Client:    ClientInfo{Name: "adOmnia", Version: "test"},
		TimeoutMs: 10000,
	}
}

func stdioTestResolver(root string, authorization workspace.AuthorizationState) SessionResolver {
	return func(sessionID string) (workspace.Session, error) {
		if sessionID != "session" {
			return workspace.Session{}, fmt.Errorf("unknown session %q", sessionID)
		}
		return workspace.Session{
			ID: "session",
			Project: workspace.Project{
				RealPath:      root,
				Authorization: authorization,
			},
		}, nil
	}
}

func newStdioTestRuntime(t *testing.T, resolver SessionResolver) *Client {
	t.Helper()
	client := NewClient(SenderFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
		return HTTPResponse{}, fmt.Errorf("unexpected HTTP sender call")
	}), ClientOptions{ResolveSession: resolver, Timeout: 5 * time.Second})
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("close client: %v", err)
		}
	})
	return client
}

func readStdioHelperEvents(path string) ([]stdioHelperEvent, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	events := make([]stdioHelperEvent, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		var event stdioHelperEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, nil
}

func waitForStdioHelperEvent(t *testing.T, path, method string) stdioHelperEvent {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		events, err := readStdioHelperEvents(path)
		if err == nil {
			for _, event := range events {
				if event.Method == method {
					return event
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("helper did not record %s", method)
	return stdioHelperEvent{}
}

func TestStdioSavedRequestRunsEndToEnd(t *testing.T) {
	root := t.TempDir()
	logPath := filepath.Join(root, "events.jsonl")
	t.Setenv(stdioHelperAmbientEnv, "ambient-secret")
	requestJSON, err := json.Marshal(map[string]any{
		"id":      "saved-1",
		"method":  "POST",
		"url":     "",
		"timeout": 10000,
		"headers": []any{
			map[string]any{"key": "Mcp-Method", "value": "spoofed", "enabled": true},
			map[string]any{"key": "X-Test", "value": "value", "enabled": true},
		},
		"mcp": map[string]any{
			"transport":        TransportStdio,
			"sessionId":        "session",
			"command":          stdioTestCommand(t),
			"args":             []string{"-test.run=^TestMCPStdioHelperProcess$"},
			"workingDirectory": root,
			"env": map[string]string{
				stdioHelperEnv:         "1",
				stdioHelperLogEnv:      logPath,
				stdioHelperExplicitEnv: "explicit-ok",
			},
			"method": methodToolsList,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	req, stdio, err := ParseSavedRequest(string(requestJSON))
	if err != nil {
		t.Fatal(err)
	}
	mapped, err := FromContract(ContractInput{
		Request: req,
		Stdio:   stdio,
		Client:  ClientInfo{Name: "adOmnia", Version: "test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	encodedRequest, err := json.Marshal(mapped)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encodedRequest), logPath) || strings.Contains(string(encodedRequest), "explicit-ok") {
		t.Fatalf("stdio environment leaked into request JSON: %s", encodedRequest)
	}

	client := newStdioTestRuntime(t, stdioTestResolver(root, workspace.AuthorizationPermitted))
	response, err := client.Call(t.Context(), mapped)
	if err != nil {
		t.Fatalf("call: %v, response: %+v", err, response)
	}
	if response.ProtocolVersion != latestSessionProtocolVersion || response.ServerName != "fake-stdio" {
		t.Fatalf("negotiated response = %+v", response)
	}
	if len(response.Tools) != 1 || len(response.Notifications) != 1 {
		t.Fatalf("tools or notifications = %+v", response)
	}
	if !strings.Contains(strings.Join(response.Warnings, "\n"), "MCP reserves") {
		t.Fatalf("reserved-header warning = %v", response.Warnings)
	}

	events, err := readStdioHelperEvents(logPath)
	if err != nil {
		t.Fatal(err)
	}
	methods := make([]string, 0, len(events))
	for _, event := range events {
		methods = append(methods, event.Method)
	}
	wantMethods := "initialize,notifications/initialized,tools/list,shutdown"
	if strings.Join(methods, ",") != wantMethods {
		t.Fatalf("helper methods = %s, want %s", strings.Join(methods, ","), wantMethods)
	}
	if events[0].Ambient != "" || events[0].Explicit != "explicit-ok" {
		t.Fatalf("child environment = %+v", events[0])
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := ideproject.EnsureWithin(resolvedRoot, events[0].Directory); err != nil {
		t.Fatalf("child working directory = %q: %v", events[0].Directory, err)
	}
}

func TestStdioNegotiatesExplicitDefaultProtocolVersion(t *testing.T) {
	root := t.TempDir()
	req := stdioTestRequest(t, root, methodToolsList)
	req.MCPProtocolVersion = DefaultProtocolVersion
	req.Stdio.Env[stdioHelperVersionEnv] = DefaultProtocolVersion
	client := newStdioTestRuntime(t, stdioTestResolver(root, workspace.AuthorizationPermitted))
	response, err := client.Call(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if response.ProtocolVersion != DefaultProtocolVersion {
		t.Fatalf("protocol = %q, want %q", response.ProtocolVersion, DefaultProtocolVersion)
	}
}

func TestStdioRejectsUntrustedProjectBeforeStart(t *testing.T) {
	t.Run("opened project", func(t *testing.T) {
		root := t.TempDir()
		logPath := filepath.Join(root, "events.jsonl")
		req := stdioTestRequest(t, root, methodToolsList)
		req.Stdio.Env[stdioHelperLogEnv] = logPath
		client := newStdioTestRuntime(t, stdioTestResolver(root, workspace.AuthorizationOpened))
		if _, err := client.Call(t.Context(), req); err == nil || !strings.Contains(err.Error(), "authorize") {
			t.Fatalf("error = %v", err)
		}
		if _, err := os.Stat(logPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("untrusted child produced a log: %v", err)
		}
	})
	t.Run("missing resolver", func(t *testing.T) {
		root := t.TempDir()
		req := stdioTestRequest(t, root, methodToolsList)
		client := newStdioTestRuntime(t, nil)
		if _, err := client.Call(t.Context(), req); err == nil || !strings.Contains(err.Error(), "authorize") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("working directory outside project", func(t *testing.T) {
		root := t.TempDir()
		req := stdioTestRequest(t, root, methodToolsList)
		req.Stdio.WorkingDirectory = t.TempDir()
		client := newStdioTestRuntime(t, stdioTestResolver(root, workspace.AuthorizationPermitted))
		if _, err := client.Call(t.Context(), req); err == nil || !strings.Contains(err.Error(), "inside the trusted project") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestStdioCancellationReapsOwnedProcess(t *testing.T) {
	for _, test := range []struct {
		name        string
		byRequestID bool
	}{
		{name: "caller context"},
		{name: "saved request ID", byRequestID: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			logPath := filepath.Join(root, "events.jsonl")
			req := stdioTestRequest(t, root, methodToolsList)
			req.RequestID = "cancel-stdio"
			req.Stdio.Env[stdioHelperLogEnv] = logPath
			req.Stdio.Env[stdioHelperModeEnv] = "hang-initialize"
			client := newStdioTestRuntime(t, stdioTestResolver(root, workspace.AuthorizationPermitted))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := client.Call(ctx, req)
				done <- err
			}()
			waitForStdioHelperEvent(t, logPath, "initialize")
			if test.byRequestID {
				client.Cancel(req.RequestID)
			} else {
				cancel()
			}
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("cancellation error = %v", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("call did not exit after cancellation")
			}
		})
	}
}

func TestStdioStdoutLineBoundary(t *testing.T) {
	for _, test := range []struct {
		name    string
		size    int
		wantErr bool
	}{
		{name: "exact limit", size: maxStdoutLineBytes},
		{name: "one byte over", size: maxStdoutLineBytes + 1, wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			transport := &stdioTransport{}
			line := strings.Repeat("x", test.size) + "\n"
			err := transport.scanStdout(strings.NewReader(line))
			if test.wantErr && !errors.Is(err, errStdoutLineTooLong) {
				t.Fatalf("error = %v, want line cap", err)
			}
			if !test.wantErr && err != nil {
				t.Fatalf("exact-limit line failed: %v", err)
			}
		})
	}
}

func TestStdioEnforcesOutputCaps(t *testing.T) {
	t.Run("stdout line", func(t *testing.T) {
		root := t.TempDir()
		req := stdioTestRequest(t, root, methodToolsList)
		req.Stdio.Env[stdioHelperModeEnv] = "oversize"
		client := newStdioTestRuntime(t, stdioTestResolver(root, workspace.AuthorizationPermitted))
		_, err := client.Call(t.Context(), req)
		if !errors.Is(err, errStdoutLineTooLong) || !strings.Contains(err.Error(), "16 MiB") {
			t.Fatalf("stdout cap error = %v", err)
		}
	})
	t.Run("stderr tail", func(t *testing.T) {
		root := t.TempDir()
		req := stdioTestRequest(t, root, methodToolsList)
		req.Stdio.Env[stdioHelperModeEnv] = "stderr"
		client := newStdioTestRuntime(t, stdioTestResolver(root, workspace.AuthorizationPermitted))
		response, err := client.Call(t.Context(), req)
		if err == nil || !strings.Contains(err.Error(), "STDERR-END") || strings.Contains(err.Error(), "STDERR-START") {
			t.Fatalf("stderr cap error = %v", err)
		}
		if len(err.Error()) > maxStderrBytes+2048 || len(response.Stderr) > maxStderrBytes {
			t.Fatalf("stderr exceeded its cap: error=%d response=%d", len(err.Error()), len(response.Stderr))
		}
	})
}

func TestStdioConcurrentCallsKeepResponsesIsolated(t *testing.T) {
	root := t.TempDir()
	client := newStdioTestRuntime(t, stdioTestResolver(root, workspace.AuthorizationPermitted))
	const callers = 6
	requests := make([]HTTPRequest, callers)
	for index := range requests {
		requests[index] = stdioTestRequest(t, root, methodToolsCall)
		requests[index].RequestID = fmt.Sprintf("concurrent-%d", index)
		requests[index].MCPName = "echo"
		requests[index].MCPArguments = fmt.Sprintf(`{"text":"message-%d"}`, index)
	}
	type result struct {
		index    int
		response MCPResponse
		err      error
	}
	ctx := t.Context()
	start := make(chan struct{})
	results := make(chan result, callers)
	var workers sync.WaitGroup
	workers.Add(callers)
	for index := range requests {
		go func() {
			defer workers.Done()
			<-start
			response, err := client.Call(ctx, requests[index])
			results <- result{index: index, response: response, err: err}
		}()
	}
	close(start)
	workers.Wait()
	close(results)
	for result := range results {
		if result.err != nil {
			t.Errorf("call %d: %v", result.index, result.err)
			continue
		}
		want := fmt.Sprintf("message-%d", result.index)
		if len(result.response.Content) != 1 || result.response.Content[0].Text != want {
			t.Errorf("call %d response = %+v, want %q", result.index, result.response.Content, want)
		}
	}
}

func TestStdioRedactsSensitiveEnvironmentValues(t *testing.T) {
	root := t.TempDir()
	req := stdioTestRequest(t, root, methodToolsCall)
	req.MCPName = "echo"
	req.MCPArguments = `{"text":"hello"}`
	req.Stdio.Env[stdioHelperModeEnv] = "redaction"
	req.Stdio.Env["API_TOKEN"] = "secret-value"
	client := newStdioTestRuntime(t, stdioTestResolver(root, workspace.AuthorizationPermitted))
	response, err := client.Call(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "secret-value") || !strings.Contains(string(encoded), "[secret]") {
		t.Fatalf("redaction failed: %s", encoded)
	}
}

func TestParseSavedRequestAcceptsHistoricalEnvironmentArray(t *testing.T) {
	_, config, err := ParseSavedRequest(`{"mcp":{"transport":"stdio","env":["ONE=1","TWO=two"]}}`)
	if err != nil {
		t.Fatal(err)
	}
	if config == nil || config.Env["ONE"] != "1" || config.Env["TWO"] != "two" {
		t.Fatalf("environment = %+v", config)
	}
}
