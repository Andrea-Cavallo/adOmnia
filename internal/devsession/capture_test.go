package devsession

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/browser"
	"github.com/Andrea-Cavallo/adOmnia/internal/proxy"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	"github.com/IBM/sarama"
)

// kafkaMock is a one-broker cluster holding topic "orders" with one partition.
func kafkaMock(t *testing.T, fetch sarama.MockResponse) *sarama.MockBroker {
	t.Helper()
	broker := sarama.NewMockBroker(t, 1)
	t.Cleanup(broker.Close)
	keys := make([]sarama.ApiVersionsResponseKey, 0, 70)
	for key := range int16(70) {
		keys = append(keys, sarama.ApiVersionsResponseKey{ApiKey: key, MaxVersion: 20})
	}
	handlers := map[string]sarama.MockResponse{
		"ApiVersionsRequest": sarama.NewMockApiVersionsResponse(t).SetApiKeys(keys),
		"MetadataRequest":    sarama.NewMockMetadataResponse(t).SetBroker(broker.Addr(), broker.BrokerID()).SetLeader("orders", 0, broker.BrokerID()),
		"OffsetRequest":      sarama.NewMockOffsetResponse(t).SetOffset("orders", 0, sarama.OffsetNewest, 5).SetOffset("orders", 0, sarama.OffsetOldest, 0),
	}
	if fetch != nil {
		handlers["FetchRequest"] = fetch
	}
	broker.SetHandlerByMap(handlers)
	return broker
}

func liveRun(t *testing.T) (*Manager, string) {
	t.Helper()
	manager, _ := testManager(Hooks{})
	manager.RunStarted("go-1", "r1", "run", "go run .", 0)
	return manager, sessionKey("run", "r1")
}

func TestCaptureToolsRefuseStoppedSessions(t *testing.T) {
	manager, _ := testManager(Hooks{})
	tools := NewCaptureTools(manager)
	if _, err := tools.WatchKafka("ghost", []string{"b"}, []string{"t"}); !errors.Is(err, errNotRunning) {
		t.Fatalf("WatchKafka err = %v", err)
	}
	if _, err := tools.StartSQL("ghost", "postgres", "127.0.0.1:5432", 0); !errors.Is(err, errNotRunning) {
		t.Fatalf("StartSQL err = %v", err)
	}
	if got := tools.Get("ghost"); got.Kafka != nil || got.SQL != nil {
		t.Fatalf("tools = %+v", got)
	}
}

func TestCaptureToolsSQLProxyLifecycle(t *testing.T) {
	manager, id := liveRun(t)
	tools := NewCaptureTools(manager)
	upstream, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = upstream.Close() }() // test listener

	got, err := tools.StartSQL(id, "postgres", upstream.Addr().String(), 0)
	if err != nil || got.SQL == nil || got.SQL.Listen == "" {
		t.Fatalf("StartSQL = %+v, %v", got, err)
	}
	// A second start replaces the first proxy.
	second, err := tools.StartSQL(id, "postgres", upstream.Addr().String(), 0)
	if err != nil || second.SQL == got.SQL {
		t.Fatalf("restart = %+v, %v", second, err)
	}
	if _, err := tools.StartSQL(id, "oracle", upstream.Addr().String(), 0); err == nil {
		t.Fatal("an unknown kind must be refused")
	}
	if after := tools.StopSQL(id); after.SQL != nil {
		t.Fatalf("after stop = %+v", after)
	}
	tools.StopAll(id)
	if !manager.IsLive(id) {
		t.Fatal("tools must not stop the session")
	}
	manager.RunFinished("r1", "")
	if manager.IsLive(id) {
		t.Fatal("finished run must not be live")
	}
}

func TestCaptureToolsWatchKafkaRecordsMessages(t *testing.T) {
	fetch := sarama.NewMockFetchResponse(t, 1).
		SetMessage("orders", 0, 5, sarama.StringEncoder(`{"id":1}`)).
		SetHighWaterMark("orders", 0, 6)
	broker := kafkaMock(t, fetch)
	manager, id := liveRun(t)
	tools := NewCaptureTools(manager)

	got, err := tools.WatchKafka(id, []string{broker.Addr(), " ", broker.Addr()}, []string{"orders", "missing"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Kafka == nil || len(got.Kafka.Brokers) != 1 || len(got.Kafka.Topics) != 2 {
		t.Fatalf("watch = %+v", got.Kafka)
	}
	waitFor(t, "a recorded message", func() bool {
		manager.mu.Lock()
		defer manager.mu.Unlock()
		return len(manager.messages) > 0
	})
	manager.mu.Lock()
	message := manager.messages[0]
	manager.mu.Unlock()
	if message.SessionID != id || message.Topic != "orders" || message.Offset != 5 || message.Preview != `{"id":1}` {
		t.Fatalf("message = %+v", message)
	}
	if after := tools.UnwatchKafka(id); after.Kafka != nil {
		t.Fatalf("after unwatch = %+v", after)
	}
}

func TestStartKafkaWatchErrors(t *testing.T) {
	noop := func(Message) {}
	if _, err := StartKafkaWatch(nil, []string{"t"}, noop); err == nil || !strings.Contains(err.Error(), "at least one broker") {
		t.Fatalf("no brokers err = %v", err)
	}
	many := make([]string, maxWatchedTopics+1)
	for i := range many {
		many[i] = "t" + strconv.Itoa(i)
	}
	if _, err := StartKafkaWatch([]string{"b:9092"}, many, noop); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("too many topics err = %v", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	_ = ln.Close() // a port nobody listens on
	if _, err := StartKafkaWatch([]string{closed}, []string{"t"}, noop); err == nil || !strings.Contains(err.Error(), "cannot reach Kafka") {
		t.Fatalf("unreachable err = %v", err)
	}
	broker := kafkaMock(t, nil)
	if _, err := StartKafkaWatch([]string{broker.Addr()}, []string{"missing"}, noop); err == nil || !strings.Contains(err.Error(), "none of the topics") {
		t.Fatalf("missing topics err = %v", err)
	}
	(&KafkaWatch{}).Close() // a watch that never started closes quietly
}

func TestMessageFromSaramaAndPreview(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	msg := messageFromSarama(&sarama.ConsumerMessage{
		Topic: "orders", Partition: 2, Offset: 9, Key: []byte("k"), Value: []byte("hello"), Timestamp: at,
		Headers: []*sarama.RecordHeader{{Key: []byte("traceparent"), Value: []byte("00-x")}, nil},
	})
	if msg.Broker != "kafka" || msg.Partition != 2 || msg.Key != "k" || msg.Headers["traceparent"] != "00-x" || msg.Preview != "hello" || !msg.At.Equal(at) {
		t.Fatalf("message = %+v", msg)
	}
	if got := preview([]byte{0xff, 0xfe}); got != "(2 bytes, binary)" {
		t.Fatalf("binary preview = %q", got)
	}
	long := preview(bytes.Repeat([]byte("a"), 600))
	if !strings.HasSuffix(long, "…") || len(long) != 500+len("…") {
		t.Fatalf("long preview length = %d", len(long))
	}
}

func TestServiceNamesPersist(t *testing.T) {
	if err := storage.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(storage.Close)
	names := LoadServiceNames()
	if names.Get("/p") != "" {
		t.Fatal("empty store must have no names")
	}
	if err := names.Set("/p", "  users-service "); err != nil {
		t.Fatal(err)
	}
	if got := LoadServiceNames().Get("/p"); got != "users-service" {
		t.Fatalf("reloaded name = %q", got)
	}
	if err := names.Set("/p", ""); err != nil {
		t.Fatal(err)
	}
	if got := LoadServiceNames().Get("/p"); got != "" {
		t.Fatalf("forgotten name = %q", got)
	}
}

func TestListLocalPorts(t *testing.T) {
	ports, err := ListLocalPorts()
	if err != nil {
		t.Skipf("listening sockets unavailable here: %v", err)
	}
	for _, port := range ports {
		if port.Port <= 0 {
			t.Fatalf("invalid port %+v", port)
		}
	}
}

func TestTrafficSourcesTieInterceptorAndBrowserRequests(t *testing.T) {
	manager, events := testManager(Hooks{})
	manager.RunStarted("go-1", "r1", "run", "go run .", 0)
	if err := manager.SetPort(sessionKey("run", "r1"), 8080); err != nil {
		t.Fatal(err)
	}
	AttachTrafficSources(manager)
	t.Cleanup(func() {
		proxy.SetTrafficObserver(nil)
		browser.SetNetworkObserver(nil)
	})
	sources := &trafficSources{manager: manager, browser: map[string]browserRun{}}

	headers, done := sources.Started("GET", "http://localhost:8080/users")
	if headers[CorrelationHeader] == "" || done == nil {
		t.Fatalf("interceptor request not tracked: %v", headers)
	}
	done(201, "")
	if h, d := sources.Started("GET", "https://example.test/"); h != nil || d != nil {
		t.Fatal("a non-local request must not be tracked")
	}

	sources.observeBrowser(browser.NetworkObservation{Kind: "started", RequestID: "1", Method: "GET", URL: "http://127.0.0.1:8080/a"})
	// A redirect reuses the CDP id: the first hop ends.
	sources.observeBrowser(browser.NetworkObservation{Kind: "started", RequestID: "1", Method: "GET", URL: "http://127.0.0.1:8080/b"})
	sources.observeBrowser(browser.NetworkObservation{Kind: "responded", RequestID: "1", Status: 200})
	sources.observeBrowser(browser.NetworkObservation{Kind: "failed", RequestID: "unknown"})
	sources.observeBrowser(browser.NetworkObservation{Kind: "started", RequestID: "x", URL: "https://example.test/"})

	waitFor(t, "every browser run to complete", func() bool {
		snapshot := manager.Snapshot()
		if len(snapshot.Runs) != 3 {
			return false
		}
		for _, run := range snapshot.Runs {
			if run.State == RunSent {
				return false
			}
		}
		return true
	})
	runs := manager.Snapshot().Runs
	if runs[0].Name != "Interceptor" || runs[0].Status != 201 || runs[1].Error != "redirected" || runs[2].Status != 200 {
		t.Fatalf("runs = %+v", runs)
	}
	if !events.has("request.completed") {
		t.Fatal("completion events missing")
	}

	// The browser map is reset when a page never answers.
	for i := range maxBrowserRuns + 1 {
		sources.observeBrowser(browser.NetworkObservation{Kind: "started", RequestID: strconv.Itoa(1000 + i), URL: "http://localhost:8080/x"})
	}
	sources.mu.Lock()
	tracked := len(sources.browser)
	sources.mu.Unlock()
	if tracked > maxBrowserRuns {
		t.Fatalf("tracked %d browser runs", tracked)
	}
}

func TestSessionControls(t *testing.T) {
	var mu sync.Mutex
	stopped := []string{}
	record := func(what string) error {
		mu.Lock()
		stopped = append(stopped, what)
		mu.Unlock()
		return nil
	}
	manager, events := testManager(Hooks{
		StopDebug: func(id string) error { return record("debug:" + id) },
		StopRun:   func(id string) error { return record("run:" + id) },
	})
	manager.RunStarted("go-1", "r1", "run", "go run ./cmd/billing", 42)
	manager.RunStarted("go-1", "r2", "test", "go test", 0) // not a service
	manager.DebugState("go-2", "d1", "starting", "api", "", 0, "")

	if err := manager.Stop(sessionKey("run", "r1")); err != nil {
		t.Fatal(err)
	}
	if err := manager.Stop(sessionKey("debug", "d1")); err != nil {
		t.Fatal(err)
	}
	if err := manager.Stop("missing"); err == nil {
		t.Fatal("stopping a missing session must fail")
	}
	if len(stopped) != 2 || stopped[0] != "run:r1" || stopped[1] != "debug:d1" {
		t.Fatalf("stopped = %v", stopped)
	}
	if err := manager.Step(sessionKey("run", "r1"), "next"); err == nil || !strings.Contains(err.Error(), "not being debugged") {
		t.Fatalf("step on run err = %v", err)
	}
	if err := manager.Step(sessionKey("debug", "d1"), "jump"); err == nil || !strings.Contains(err.Error(), "unknown debugger action") {
		t.Fatalf("bad action err = %v", err)
	}
	if err := manager.Step(sessionKey("debug", "d1"), "next"); err == nil || !strings.Contains(err.Error(), "debugger unavailable") {
		t.Fatalf("no step hook err = %v", err)
	}
	if err := manager.Step("missing", "next"); err == nil {
		t.Fatal("step on a missing session must fail")
	}
	if err := manager.SetPort("missing", 80); err == nil {
		t.Fatal("port on a missing session must fail")
	}
	if err := manager.SetPort(sessionKey("run", "r1"), 70000); err == nil {
		t.Fatal("invalid port accepted")
	}

	manager.RenameService("go-1", "billing")
	if session := manager.Snapshot().Sessions[0]; session.Service != "billing" || !events.has("service.updated") {
		t.Fatalf("renamed = %+v", session)
	}
	ids := manager.GoSessionClosed("go-1")
	if len(ids) != 1 || manager.IsLive(ids[0]) {
		t.Fatalf("closed ids = %v", ids)
	}

	bare, _ := testManager(Hooks{})
	bare.RunStarted("g", "r", "binary", "./svc", 0)
	bare.DebugState("g", "d", "running", "svc", "", 0, "")
	if err := bare.Stop(sessionKey("run", "r")); err == nil || !strings.Contains(err.Error(), "process control unavailable") {
		t.Fatalf("stop run without hook err = %v", err)
	}
	if err := bare.Stop(sessionKey("debug", "d")); err == nil || !strings.Contains(err.Error(), "debugger unavailable") {
		t.Fatalf("stop debug without hook err = %v", err)
	}
}

func TestEndedSessionsArePruned(t *testing.T) {
	manager, _ := testManager(Hooks{})
	for i := range maxEndedSessions + 3 {
		id := "r" + strconv.Itoa(i)
		manager.RunStarted("go", id, "run", "go run .", 0)
		manager.RunFinished(id, "")
	}
	manager.RunStarted("go", "live", "run", "go run .", 0)
	sessions := manager.Snapshot().Sessions
	if len(sessions) != maxEndedSessions+1 {
		t.Fatalf("kept %d sessions", len(sessions))
	}
	if sessions[0].ID != sessionKey("run", "r3") || sessions[len(sessions)-1].EndedAt != nil {
		t.Fatalf("oldest kept = %s", sessions[0].ID)
	}
}

func TestGRPCRunsEndWithProtocolStatus(t *testing.T) {
	manager, _ := testManager(Hooks{})
	manager.RunStarted("go", "r", "run", "go run .", 0)
	id := sessionKey("run", "r")
	if _, err := manager.Begin(BeginRequest{SessionID: id, URL: "http://localhost:1/", Protocol: "soap"}); err == nil {
		t.Fatal("unsupported protocol accepted")
	}
	httpRun, err := manager.Begin(BeginRequest{SessionID: id, URL: "http://localhost:1/"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.EndRPC(httpRun.ID, "OK", 1, ""); err == nil || !strings.Contains(err.Error(), "not a gRPC request") {
		t.Fatalf("EndRPC on HTTP err = %v", err)
	}
	grpcRun, err := manager.Begin(BeginRequest{SessionID: id, URL: "http://localhost:1/svc.Users/Get", Protocol: "grpc"})
	if err != nil {
		t.Fatal(err)
	}
	done, err := manager.EndRPC(grpcRun.ID, "NOT_FOUND", 3, "")
	if err != nil || done.State != RunError || done.Error != "gRPC NOT_FOUND" || done.ProtocolStatus != "NOT_FOUND" {
		t.Fatalf("EndRPC = %+v, %v", done, err)
	}
	if _, err := manager.EndRPC("missing", "OK", 0, ""); err == nil {
		t.Fatal("missing run accepted")
	}
	if _, err := manager.Begin(BeginRequest{URL: " "}); err == nil {
		t.Fatal("empty URL accepted")
	}
	members := make([]string, 17)
	if _, err := manager.Begin(BeginRequest{SessionID: id, URL: "http://localhost:1/", SessionIDs: members}); err == nil || !strings.Contains(err.Error(), "limited to 16") {
		t.Fatalf("too many members err = %v", err)
	}
}

func TestCaptureGoroutinesGuards(t *testing.T) {
	threads := []Thread{{ID: 1, Name: "main"}, {ID: 2, Name: "worker"}}
	manager, _ := testManager(Hooks{
		Threads: func(string) ([]Thread, error) { return threads, nil },
		Stack: func(_ string, thread int) ([]Frame, error) {
			if thread == 2 {
				return nil, errors.New("no stack")
			}
			return []Frame{{Function: "main.main", File: "main.go", Line: 3}}, nil
		},
	})
	manager.DebugState("go", "d", "running", "svc", "", 0, "")
	id := sessionKey("debug", "d")
	run, err := manager.Begin(BeginRequest{SessionID: id, URL: "http://localhost:1/"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.CaptureGoroutines(run.ID, id); err == nil || !strings.Contains(err.Error(), "pause a participating service") {
		t.Fatalf("capture while running err = %v", err)
	}
	manager.DebugState("go", "d", "stopped", "", "breakpoint", 1, "")
	// The pause captures the goroutines of the newest request in flight.
	waitFor(t, "automatic capture", func() bool {
		got, _ := manager.Run(run.ID)
		return len(got.GoroutineCaptures) == 1
	})
	got, err := manager.CaptureGoroutines(run.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	capture := got.GoroutineCaptures[len(got.GoroutineCaptures)-1]
	if capture.Total != 2 || capture.Goroutines[1].Error != "no stack" || capture.StoppedThreadID != 1 {
		t.Fatalf("capture = %+v", capture)
	}
	for range maxGoroutineCaptures + 2 {
		if _, err := manager.CaptureGoroutines(run.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := manager.Run(run.ID); len(got.GoroutineCaptures) != maxGoroutineCaptures {
		t.Fatalf("kept %d captures", len(got.GoroutineCaptures))
	}

	threads = nil
	failing, _ := testManager(Hooks{
		Threads: func(string) ([]Thread, error) { return nil, errors.New("dap down") },
		Stack:   func(string, int) ([]Frame, error) { return nil, nil },
	})
	failing.DebugState("go", "d", "running", "svc", "", 0, "")
	run2, _ := failing.Begin(BeginRequest{SessionID: id, URL: "http://localhost:1/"})
	failing.DebugState("go", "d", "stopped", "", "pause", 4, "")
	waitFor(t, "failed capture", func() bool {
		got, _ := failing.Run(run2.ID)
		return len(got.GoroutineCaptures) == 1
	})
	if got, _ := failing.Run(run2.ID); got.GoroutineCaptures[0].Error != "dap down" {
		t.Fatalf("capture error = %+v", got.GoroutineCaptures[0])
	}

	noHooks, _ := testManager(Hooks{})
	noHooks.DebugState("go", "d", "running", "svc", "", 0, "")
	run3, _ := noHooks.Begin(BeginRequest{SessionID: id, URL: "http://localhost:1/"})
	noHooks.DebugState("go", "d", "stopped", "", "pause", 4, "")
	waitFor(t, "pause", func() bool { return noHooks.Snapshot().Sessions[0].State == StatePaused })
	if _, err := noHooks.CaptureGoroutines(run3.ID, id); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("no hooks err = %v", err)
	}
}

func TestTopFrame(t *testing.T) {
	if topFrame(nil) != nil {
		t.Fatal("nil stack")
	}
	runtimeOnly := []Frame{{Function: "runtime.gopark"}}
	if got := topFrame(runtimeOnly); got.Function != "runtime.gopark" {
		t.Fatalf("runtime-only top = %+v", got)
	}
}

func TestWaitReadyAtHealthPath(t *testing.T) {
	var healthy sync.Mutex
	status := http.StatusServiceUnavailable
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		healthy.Lock()
		defer healthy.Unlock()
		if r.URL.Path != "/healthz" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(status)
	}))
	defer server.Close()
	port := server.Listener.Addr().(*net.TCPAddr).Port

	manager, _ := testManager(Hooks{})
	manager.RunStarted("go", "r", "run", "go run .", 0)
	id := sessionKey("run", "r")
	if err := manager.SetPort(id, port); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	if err := manager.WaitReadyAt(ctx, id, "healthz"); err == nil || !strings.Contains(err.Error(), "did not answer yet") {
		t.Fatalf("unhealthy err = %v", err)
	}
	healthy.Lock()
	status = http.StatusOK
	healthy.Unlock()
	if err := manager.WaitReadyAt(context.Background(), id, "/healthz"); err != nil {
		t.Fatal(err)
	}
	if err := manager.WaitReady(context.Background(), "missing"); err == nil {
		t.Fatal("missing session accepted")
	}
	manager.RunFinished("r", "")
	if err := manager.WaitReady(context.Background(), id); err == nil || !strings.Contains(err.Error(), "stopped before") {
		t.Fatalf("stopped err = %v", err)
	}

	manager.RunStarted("go", "noport", "run", "go run .", 0)
	short, cancelShort := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancelShort()
	// Port detection is off (no hooks): the session never gets a port.
	if err := manager.WaitReady(short, sessionKey("run", "noport")); err == nil || !strings.Contains(err.Error(), "did not open a port") {
		t.Fatalf("no port err = %v", err)
	}
}

func TestPgServerToClientForwardsAndTracks(t *testing.T) {
	tracker, _, recorded := newTestTracker()
	tracker.pgClientMessage('Q', []byte("SELECT 1\x00"))
	stream := append(append(pgMessage('C', "SELECT 1\x00"), pgMessage('Z', "I")...), 'X')
	var client bytes.Buffer
	if err := pgServerToClient(bytes.NewReader(stream), &client, tracker); err == nil {
		t.Fatal("a truncated stream must end with an error")
	}
	if client.Len() != len(stream)-1 {
		t.Fatalf("forwarded %d bytes", client.Len())
	}
	if len(*recorded) != 1 || (*recorded)[0].Rows != 1 {
		t.Fatalf("recorded = %+v", *recorded)
	}
	bad := []byte{'C', 0, 0, 0, 1}
	if err := pgServerToClient(bytes.NewReader(bad), &client, tracker); err == nil || !strings.Contains(err.Error(), "invalid postgres message") {
		t.Fatalf("bad length err = %v", err)
	}
	if got := cString([]byte("no terminator")); got != "no terminator" {
		t.Fatalf("cString = %q", got)
	}
}

func TestLengthEncoded(t *testing.T) {
	cases := []struct {
		in    []byte
		value uint64
		size  int
	}{
		{nil, 0, 0},
		{[]byte{7}, 7, 1},
		{[]byte{0xfc, 0x01, 0x02}, 0x0201, 3},
		{[]byte{0xfc, 0x01}, 0, 0},
		{[]byte{0xfd, 1, 2, 3}, 0x030201, 4},
		{[]byte{0xfe, 1, 0, 0, 0, 0, 0, 0, 0}, 1, 9},
		{[]byte{0xfe, 1}, 0, 0},
		{[]byte{0xfb}, 0, 0},
	}
	for _, c := range cases {
		if value, size := lengthEncoded(c.in); value != c.value || size != c.size {
			t.Errorf("lengthEncoded(%v) = %d,%d", c.in, value, size)
		}
	}
}

func TestRunInModuleFolderNamesTheService(t *testing.T) {
	root := filepath.Join(t.TempDir(), "adomnia-logistics")
	manager := NewManager(Hooks{Project: func(string) (string, string) { return "adomnia-logistics", root }}, func(Event) {})
	manager.RunStartedIn("go", "r1", "run", "uvicorn main:app", filepath.Join(root, "ops-analytics"), 0)
	manager.RunStartedIn("go", "r2", "run", "go run .", root, 0)
	names := map[string]string{}
	for _, session := range manager.Snapshot().Sessions {
		names[session.ResourceID] = session.Service
	}
	if names["r1"] != "ops-analytics" || names["r2"] != "adomnia-logistics" {
		t.Fatalf("services = %v", names)
	}
}

func TestServiceRunDetection(t *testing.T) {
	cases := map[[2]string]bool{
		{"maven", "mvn spring-boot:run"}: true,
		{"maven", "mvnw clean package"}:  false,
		{"main", "java -cp x demo.Main"}: true,
		{"test", "go test ./..."}:        false,
	}
	for input, want := range cases {
		if got := isServiceRun(input[0], input[1]); got != want {
			t.Errorf("isServiceRun%v = %v", input, got)
		}
	}
	if got := packageName("uv run uvicorn main:app"); got != "" {
		t.Errorf("packageName(uv run) = %q", got)
	}
	if got := packageName(`C:\Go\bin\go.exe run ./cmd/billing`); got != "billing" {
		t.Errorf("packageName(go.exe run) = %q", got)
	}
}
