package client

import (
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

// deadNetwork forwards to a fixture port until cut: then it swallows every byte and closes nothing, like an
// unplugged cable. Connections opened before heal stay dead for ever.
type deadNetwork struct {
	mu   sync.Mutex
	down chan struct{} // closed by cut
}

func (n *deadNetwork) cut() { n.mu.Lock(); defer n.mu.Unlock(); close(n.down) }

func (n *deadNetwork) heal() { n.mu.Lock(); defer n.mu.Unlock(); n.down = make(chan struct{}) }

// throughDeadNetwork puts it in front of target b for this test.
func throughDeadNetwork(t *testing.T) *deadNetwork {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	n := &deadNetwork{down: make(chan struct{})}
	original := targetB
	var conns []net.Conn
	t.Cleanup(func() {
		targetB = original
		_ = listener.Close()
		n.mu.Lock()
		defer n.mu.Unlock()
		for _, conn := range conns {
			_ = conn.Close()
		}
	})
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(original.profile.Port))
	targetB.profile.Port = listener.Addr().(*net.TCPAddr).Port
	forward := func(to, from net.Conn, down chan struct{}) {
		buffer := make([]byte, 32<<10)
		for {
			count, err := from.Read(buffer)
			select {
			case <-down:
				return // neither side learns anything
			default:
			}
			if count > 0 {
				_, _ = to.Write(buffer[:count])
			}
			if err != nil {
				_ = to.Close()
				return
			}
		}
	}
	go func() {
		for {
			near, err := listener.Accept()
			if err != nil {
				return
			}
			far, err := net.Dial("tcp", address)
			if err != nil {
				_ = near.Close()
				continue
			}
			n.mu.Lock()
			conns = append(conns, near, far)
			down := n.down
			n.mu.Unlock()
			go forward(far, near, down)
			go forward(near, far, down)
		}
	}()
	return n
}

const countingMain = `package main

import ("fmt"; "os"; "os/exec"; "strings"; "time")

func main() {
	started, _ := os.OpenFile("/home/dev/p44/started", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	fmt.Fprintln(started, os.Getpid())
	_ = exec.Command("sleep", "4343").Start()
	for i := 0; ; i++ { fmt.Println("tick", i, strings.Repeat("x", 200)); time.Sleep(time.Millisecond) }
}
`

// NET-01: the network dies during a run without closing anything. The server cleans up by itself, and
// Reconnect starts, saves and commits nothing. Downloads Go on target b.
func TestFixtureNET01NetworkDiesDuringARun(t *testing.T) {
	network := throughDeadNetwork(t)
	m, id, s, r := lspFixture(t, "p44")
	dockerExec(t, targetB, "rm ~/p44/greet.go; cat > ~/p44/main.go <<'EOF'\n"+countingMain+"EOF\ncd ~/p44 && git init -q && git add -A && git -c user.name=f -c user.email=f@localhost commit -qm one")
	installGo(t, s, r)
	opened := s.invoke("OpenDocument", s.session, "main.go").(map[string]any)
	docID, token := opened["document"].(map[string]any)["id"].(string), opened["diskToken"].(string)
	terminal := s.open("")
	s.invoke("WriteTerminal", terminal, "sleep 4344\r")
	run := s.invoke("StartRun", map[string]any{"sessionId": s.session, "kind": "run", "target": "."}).(map[string]any)["id"].(string)
	r.wait("run.output", run, func(map[string]any) bool { return strings.Contains(r.output[run], "tick") })
	s.alive(targetB, "1", "[s]leep 4343", "[s]leep 4344")
	drained := make(chan struct{})
	finished := make(chan map[string]any, 1)
	go func() { // the program floods: keep reading, and catch how the run is reported
		for {
			select {
			case event := <-r.events:
				if event["type"] == "run.finished" && event["resourceId"] == run {
					finished <- event["payload"].(map[string]any)
				}
			case <-drained:
				return
			}
		}
	}()

	network.cut()
	cut := time.Now()
	unsaved := countingMain + "// typed while the network was down\n"
	if _, err := m.Invoke(t.Context(), "SaveDocument", []any{s.session, docID, unsaved, token, false}); err == nil {
		t.Fatal("a save succeeded without a network")
	}
	if done := <-finished; done["status"] != "failed" || done["error"] != connectionLost {
		t.Fatalf("run after the cut = %v", done)
	}
	t.Logf("desktop knows after %s", time.Since(cut).Round(time.Second))
	if state := m.status(id).State; state != StateFailed {
		t.Fatalf("state = %s", state)
	}
	if _, err := m.Invoke(t.Context(), "SaveDocument", []any{s.session, docID, unsaved, token, false}); err == nil {
		t.Fatal("writes are not suspended")
	}
	// Still no network: nothing tells the server. The limit is 4 pings, and stopping may take some seconds.
	for limit := 4*protocol.PingInterval + 15*time.Second; helperProcesses(t, targetB) != ""; time.Sleep(time.Second) {
		if time.Since(cut) > limit {
			t.Fatalf("still on the server %s after the cut: %s", limit, helperProcesses(t, targetB))
		}
	}
	t.Logf("server clean after %s", time.Since(cut).Round(time.Second))
	s.alive(targetB, "0", "[s]leep 4343", "[s]leep 4344")
	close(drained)

	network.heal()
	for len(r.events) > 0 {
		<-r.events
	}
	if _, err := m.Reconnect(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	for len(r.events) > 0 {
		if event := <-r.events; strings.HasPrefix(event["type"].(string), "run.") || strings.HasPrefix(event["type"].(string), "terminal.") {
			t.Fatalf("event after Reconnect: %v", event)
		}
	}
	if runs := s.invoke("ListRuns", s.session).([]any); len(runs) != 0 {
		t.Fatalf("started again: %v", runs)
	}
	s.alive(targetB, "0", "[s]leep 4343", "[s]leep 4344")
	if started := dockerExec(t, targetB, "wc -l < ~/p44/started; git -C ~/p44 status --porcelain; git -C ~/p44 rev-list --count HEAD"); started != "1\n?? started\n1" {
		t.Fatalf("run, saved or committed again: %q", started)
	}
	// The user decides: the same buffer and revision still save.
	s.invoke("SaveDocument", s.session, docID, unsaved, token, false)
	if text := dockerExec(t, targetB, "tail -1 ~/p44/main.go"); !strings.HasPrefix(text, "// typed") {
		t.Fatalf("saved = %q", text)
	}
}

const helloServer = `package main

import ("fmt"; "log"; "net/http")

func main() {
	http.HandleFunc("/hello", func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("name")
		greeting := "hello " + name
		fmt.Fprintln(w, greeting)
	})
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", nil))
}
`

// DBG-01 without the UI: a GET through the tunnel stops in the handler and is answered after Continue.
func TestFixtureDBG01RequestThroughTheTunnelHitsTheBreakpoint(t *testing.T) {
	m, _, s, r := lspFixture(t, "p43")
	dockerExec(t, targetB, "cat > ~/p43/main.go <<'EOF'\n"+helloServer+"EOF\nrm ~/p43/greet.go")
	installDelve(t, s, r)
	s.invoke("SetBreakpoints", s.session, "main.go", []any{map[string]any{"line": 8}})
	debugID := s.invoke("StartDebug", map[string]any{"sessionId": s.session, "mode": "debug", "workingDirectory": "", "target": "."}).(map[string]any)["id"].(string)
	r.wait("debug.state", debugID, debugIn("running"))
	s.until("the program listens", func() bool {
		return dockerExec(t, targetB, "grep -c '0100007F:1F90 .* 0A ' /proc/net/tcp || true") == "1"
	})
	tunnel := mustOpenTunnel(t, m, s.session, 8080)
	type answer struct {
		status int
		body   string
		err    error
	}
	answered := make(chan answer, 1)
	go func() {
		client := http.Client{Timeout: time.Minute}
		response, err := client.Get("http://127.0.0.1:" + strconv.Itoa(tunnel.LocalPort) + "/hello?name=rest")
		if err != nil {
			answered <- answer{err: err}
			return
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		answered <- answer{response.StatusCode, string(body), err}
	}()
	thread := r.wait("debug.state", debugID, debugIn("stopped"))["threadId"]
	top := func() map[string]any {
		return s.invoke("DebugStackTrace", debugID, thread).([]any)[0].(map[string]any)
	}
	if frame := top(); frame["relativePath"] != "main.go" || frame["line"] != float64(8) {
		t.Fatalf("stopped at %v", frame)
	}
	s.invoke("DebugStep", debugID, "next", thread)
	r.wait("debug.state", debugID, debugIn("running"))
	thread = r.wait("debug.state", debugID, debugIn("stopped"))["threadId"]
	if watch := s.invoke("DebugEvaluate", debugID, "greeting", top()["id"], "watch").(map[string]any); watch["result"] != `"hello rest"` {
		t.Fatalf("watch = %v", watch)
	}
	select {
	case early := <-answered:
		t.Fatalf("answered while paused: %+v", early)
	default:
	}
	s.invoke("DebugStep", debugID, "continue", thread)
	if got := <-answered; got.err != nil || got.status != http.StatusOK || got.body != "hello rest\n" {
		t.Fatalf("answer = %+v", got)
	}
	s.invoke("StopDebug", debugID)
}
