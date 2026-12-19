package logstream

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeModeEnv trasforma il binario di test in un finto docker/kubectl/oc.
const fakeModeEnv = "LOGSTREAM_FAKE_TOOL_MODE"

func TestMain(m *testing.M) {
	switch os.Getenv(fakeModeEnv) {
	case "":
		os.Exit(m.Run())
	case "lines":
		fmt.Println("args:" + strings.Join(os.Args[1:], " "))
		fmt.Println("alpha")
		fmt.Println("beta")
		os.Exit(0)
	case "fail":
		fmt.Println("boom")
		os.Exit(3)
	case "block":
		fmt.Println("waiting")
		time.Sleep(time.Minute) // terminato da stop()
		os.Exit(0)
	}
}

// installFakeTools mette sul PATH (e solo lì) copie del binario di test chiamate come i tool reali.
func installFakeTools(t *testing.T, mode string, names ...string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, name := range names {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv(fakeModeEnv, mode)
}

func waitStopped(t *testing.T, session *Session) PollResult {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if result := session.Poll(-1); !result.Running {
			return result
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("session still running")
	return PollResult{}
}

func TestTailCommandStreamsAndSuppressesRepeatsOnResume(t *testing.T) {
	installFakeTools(t, "lines", "docker")
	session, err := Start(Config{Kind: KindDocker, Container: "api", Since: 30})
	if err != nil {
		t.Fatal(err)
	}
	defer Close(session.ID)
	if session.Label != "docker:api" {
		t.Fatalf("label = %q", session.Label)
	}
	first := waitStopped(t, session)
	if first.Error != "" || len(first.Lines) != 3 || first.Lines[0] != "args:logs -f --since=30s api" || first.Lines[2] != "beta" {
		t.Fatalf("first run = %+v", first)
	}

	// Il runtime rimanda le stesse righe: alla ripresa non vanno duplicate.
	session.start()
	second := waitStopped(t, session)
	if len(second.Lines) != 3 {
		t.Fatalf("resume duplicated lines: %v", second.Lines)
	}
}

func TestTailCommandReportsFailures(t *testing.T) {
	installFakeTools(t, "fail", "kubectl")
	session, err := Start(Config{Kind: KindKubectl, Pod: "p1", Namespace: "ns"})
	if err != nil {
		t.Fatal(err)
	}
	defer Close(session.ID)
	if session.Label != "kubectl:ns/p1" {
		t.Fatalf("label = %q", session.Label)
	}
	result := waitStopped(t, session)
	if !strings.Contains(result.Error, "kubectl stopped") || len(result.Lines) != 1 || result.Lines[0] != "boom" {
		t.Fatalf("result = %+v", result)
	}
}

func TestTailCommandMissingTool(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	session, err := Start(Config{Kind: KindOc, Pod: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	defer Close(session.ID)
	result := waitStopped(t, session)
	if !strings.Contains(result.Error, "oc is not installed") {
		t.Fatalf("error = %q", result.Error)
	}
}

func TestTailCommandStopKillsProcessWithoutError(t *testing.T) {
	installFakeTools(t, "block", "docker")
	session, err := Start(Config{Kind: KindDocker, Container: "api"})
	if err != nil {
		t.Fatal(err)
	}
	waitForLines(t, session, -1, 1)
	Close(session.ID)
	result := waitStopped(t, session)
	if result.Error != "" {
		t.Fatalf("a requested stop is not a failure: %q", result.Error)
	}
}

func TestStartValidation(t *testing.T) {
	cases := []struct {
		name   string
		config Config
		want   string
	}{
		{"file without path", Config{Kind: KindFile}, "select a file"},
		{"missing file", Config{Kind: KindFile, Path: filepath.Join(t.TempDir(), "nope.log")}, "cannot read"},
		{"pod required", Config{Kind: KindKubectl}, "select a pod"},
		{"container required", Config{Kind: KindDocker}, "select a container"},
		{"unknown kind", Config{Kind: "ssh"}, "unsupported source kind"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Start(tc.config); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestCapacityBounds(t *testing.T) {
	cases := map[int]int{0: defaultBufferLines, -3: defaultBufferLines, 10: 10, maxBufferLines + 1: maxBufferLines}
	for in, want := range cases {
		if got := (&Session{Config: Config{BufferLines: in}}).capacity(); got != want {
			t.Errorf("capacity(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestToolsReportsPath(t *testing.T) {
	installFakeTools(t, "lines", "docker")
	tools := Tools()
	if !tools["docker"] || tools["kubectl"] || tools["oc"] {
		t.Fatalf("tools = %v", tools)
	}
}

func getJSON(t *testing.T, url string, body io.Reader, out any) int {
	t.Helper()
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := json.UnmarshalRead(resp.Body, out); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode
}

func TestHTTPHandlersLifecycle(t *testing.T) {
	mux := http.NewServeMux()
	RegisterHandlers(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	defer CloseAll()

	var tools map[string]bool
	if getJSON(t, srv.URL+"/logstream/tools", nil, &tools) != http.StatusOK || len(tools) != 3 {
		t.Fatalf("tools = %v", tools)
	}

	var bad map[string]string
	if status := getJSON(t, srv.URL+"/logstream/start", strings.NewReader("{"), &bad); status != http.StatusBadRequest {
		t.Fatalf("bad JSON status = %d", status)
	}
	var invalid map[string]string
	getJSON(t, srv.URL+"/logstream/start", strings.NewReader(`{"kind":"file"}`), &invalid)
	if invalid["error"] != "select a file" {
		t.Fatalf("invalid start = %v", invalid)
	}

	path := filepath.Join(t.TempDir(), "h.log")
	if err := os.WriteFile(path, []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(Config{Kind: KindFile, Path: path, FromStart: true})
	if err != nil {
		t.Fatal(err)
	}
	var started map[string]string
	getJSON(t, srv.URL+"/logstream/start", bytes.NewReader(payload), &started)
	id := started["id"]
	if id == "" || started["label"] != "h.log" {
		t.Fatalf("started = %v", started)
	}

	var poll PollResult
	deadline := time.Now().Add(5 * time.Second)
	for len(poll.Lines) < 2 && time.Now().Before(deadline) {
		getJSON(t, srv.URL+"/logstream/poll?id="+id+"&cursor=0", nil, &poll)
		time.Sleep(30 * time.Millisecond)
	}
	if len(poll.Lines) != 2 || poll.Lines[1] != "two" {
		t.Fatalf("poll = %+v", poll)
	}
	getJSON(t, srv.URL+"/logstream/poll?id="+id+"&cursor=bad", nil, &poll)
	if len(poll.Lines) != 2 {
		t.Fatalf("a bad cursor restarts from the buffer: %+v", poll)
	}

	var ack map[string]string
	getJSON(t, srv.URL+"/logstream/stop?id="+id, nil, &ack)
	getJSON(t, srv.URL+"/logstream/resume?id="+id, nil, &ack)
	if ack["error"] != "" {
		t.Fatalf("resume = %v", ack)
	}
	getJSON(t, srv.URL+"/logstream/close?id="+id, nil, &ack)

	var gone PollResult
	getJSON(t, srv.URL+"/logstream/poll?id="+id, nil, &gone)
	if gone.Error == "" {
		t.Fatal("poll on a closed session must report it")
	}
	getJSON(t, srv.URL+"/logstream/resume?id="+id, nil, &ack)
	if ack["error"] == "" {
		t.Fatal("resume on a closed session must report it")
	}
}

func TestCloseAllStopsEverySession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "all.log")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	session, err := Start(Config{Kind: KindFile, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	CloseAll()
	if lookup(session.ID) != nil {
		t.Fatal("CloseAll must forget sessions")
	}
	waitStopped(t, session)
}
