package mcpsetup

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

const (
	checkTimeout = 30 * time.Second
	// viewTool opens a module of the running app without running anything.
	viewTool = "app_open_view"
	testView = "collections"
)

// check starts the configured server as the client would and reports each phase to done.
func check(server []string, done func(id, detail string, err error) bool) {
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()
	command := procutil.CommandContext(ctx, server[0], server[1:]...)
	input, err := command.StdinPipe()
	if err != nil {
		done("connect", "", err)
		return
	}
	output, err := command.StdoutPipe()
	if err != nil {
		done("connect", "", err)
		return
	}
	if err := command.Start(); err != nil {
		done("connect", "", err)
		return
	}
	defer func() {
		_ = input.Close() // the server ends when its input does
		_ = command.Wait()
	}()
	peer := &session{input: input, output: bufio.NewReader(output)}

	var hello struct {
		ServerInfo struct{ Name, Version string } `json:"serverInfo"`
	}
	err = peer.call("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "adOmnia setup", "version": "1"}}, &hello)
	if !done("connect", hello.ServerInfo.Name+" "+hello.ServerInfo.Version, err) {
		return
	}
	var listed struct {
		Tools []struct{ Name string } `json:"tools"`
	}
	err = peer.call("tools/list", map[string]any{}, &listed)
	if err == nil && len(listed.Tools) == 0 {
		err = errors.New("the server has no tools")
	}
	if !done("tools", fmt.Sprint(len(listed.Tools)), err) {
		return
	}
	var opened struct {
		IsError bool                    `json:"isError"`
		Content []struct{ Text string } `json:"content"`
	}
	err = peer.call("tools/call", map[string]any{"name": viewTool, "arguments": map[string]any{"view": testView}}, &opened)
	if err == nil && opened.IsError {
		err = errors.New("the test view did not open")
		if len(opened.Content) > 0 {
			err = errors.New(opened.Content[0].Text)
		}
	}
	done("view", testView, err)
}

// session is the client side of one stdio MCP server, a request at a time.
type session struct {
	input  io.Writer
	output *bufio.Reader
	next   int
}

func (s *session) call(method string, params, result any) error {
	s.next++
	request, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": s.next, "method": method, "params": params})
	if err != nil {
		return err
	}
	if _, err := s.input.Write(append(request, '\n')); err != nil {
		return fmt.Errorf("the server closed the connection: %w", err)
	}
	for {
		line, err := s.output.ReadBytes('\n')
		if err != nil {
			return fmt.Errorf("the server did not answer %s: %w", method, err)
		}
		var reply struct {
			ID     any                       `json:"id"`
			Result any                       `json:"result"`
			Error  *struct{ Message string } `json:"error"`
		}
		if err := json.Unmarshal(line, &reply); err != nil {
			return fmt.Errorf("the server sent something that is not MCP: %w", err)
		}
		if reply.ID != float64(s.next) {
			continue // a notification
		}
		if reply.Error != nil {
			return errors.New(reply.Error.Message)
		}
		data, err := json.Marshal(reply.Result)
		if err != nil {
			return err
		}
		return json.Unmarshal(data, result)
	}
}
