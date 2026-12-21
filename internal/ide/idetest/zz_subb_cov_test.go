package idetest

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) { Main(m) }

func TestSubbFixtureHelpers(t *testing.T) {
	root := t.TempDir()
	WriteFile(t, root, "a/b/c.txt", "hello world")
	data, err := os.ReadFile(filepath.Join(root, "a", "b", "c.txt"))
	if err != nil || string(data) != "hello world" {
		t.Fatalf("WriteFile content = %q %v", data, err)
	}
	text := "first line\nsecond line\nthird"
	line, col := PositionOf(t, text, "cond", 0)
	if line != 2 || col != 3 {
		t.Fatalf("PositionOf = %d:%d", line, col)
	}
	line, col = PositionOf(t, text, "line", 6) // offset from the first "line" into "second line"
	if line != 2 || col != 2 {
		t.Fatalf("PositionOf offset = %d:%d", line, col)
	}
}

func TestSubbFakeGoplsHandlers(t *testing.T) {
	t.Setenv("ADOMNIA_FAKE_LSP_LOG_BUFFERS", "1")
	t.Setenv("ADOMNIA_FAKE_LSP_ROOT", "/root")
	fake := &fakeGopls{}
	// Notifications before initialized are reported as violations; unknown methods ignored.
	fake.HandleNotification("textDocument/didOpen", []byte(`{"textDocument":{"uri":"file:///a.go","text":"package a","version":1}}`))
	fake.HandleNotification("textDocument/didClose", []byte(`{}`))
	fake.HandleNotification("other", nil)
	fake.HandleNotification("initialized", nil)
	if !fake.initialized.Load() {
		t.Fatal("initialized flag not set")
	}
	fake.HandleNotification("textDocument/didChange", nil)
	fake.HandleNotification("textDocument/didSave", nil)
	fake.HandleNotification("textDocument/didOpen", []byte(`{"textDocument":{"uri":"file:///b.go","text":"package b","version":2}}`))

	result, err := fake.HandleRequest(context.Background(), "workspace/symbol", nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(result)
	if err != nil || !strings.Contains(string(data), "HealthySymbol") {
		t.Fatalf("workspace/symbol = %s %v", data, err)
	}
	if res, err := fake.HandleRequest(context.Background(), "unknown/method", nil); err != nil || res != nil {
		t.Fatalf("unknown method = %v %v", res, err)
	}
}

func TestSubbFakeGoplsProcess(t *testing.T) {
	command := exec.Command(os.Args[0], "-test.run=^$")
	command.Env = append(os.Environ(), FakeGoplsEnv+"=1")
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = command.Process.Kill()
		_ = command.Wait()
	}()
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`
	if _, err := io.WriteString(stdin, "Content-Length: "+strconv.Itoa(len(body))+"\r\n\r\n"+body); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(stdout)
	response := make(chan string, 1)
	go func() {
		length := 0
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				response <- ""
				return
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				break
			}
			if name, value, ok := strings.Cut(line, ":"); ok && strings.EqualFold(name, "Content-Length") {
				length, _ = strconv.Atoi(strings.TrimSpace(value))
			}
		}
		payload := make([]byte, length)
		if _, err := io.ReadFull(reader, payload); err != nil {
			response <- ""
			return
		}
		response <- string(payload)
	}()
	select {
	case got := <-response:
		if !strings.Contains(got, "capabilities") || !strings.Contains(got, `"id":1`) {
			t.Fatalf("initialize response = %q (stderr=%s)", got, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("fake gopls did not answer (stderr=%s)", stderr.String())
	}
	_ = stdin.Close()
	if err := command.Wait(); err != nil {
		t.Fatalf("fake gopls exit: %v stderr=%s", err, stderr.String())
	}
	if !strings.Contains(stderr.String(), "ARGS -test.run=^$") {
		t.Fatalf("fake gopls args log missing: %q", stderr.String())
	}
}
