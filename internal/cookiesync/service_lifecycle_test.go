package cookiesync

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// failingListener reports a permanent accept failure. The public listener only
// fails at bind time, which Start already reports, so the serve loop's runtime
// failure path needs a listener that fails on Accept.
type failingListener struct{ err error }

func (l *failingListener) Accept() (net.Conn, error) { return nil, l.err }
func (l *failingListener) Close() error              { return nil }
func (l *failingListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: DefaultPort}
}

func TestNilServiceAnswersEveryLifecycleCall(t *testing.T) {
	var service *Service
	if status := service.Status(t.Context()); status.Error != "cookie sync is unavailable" {
		t.Fatalf("nil Status = %+v", status)
	}
	if status := service.Start(t.Context(), Config{}); status.Error != "cookie sync is unavailable" {
		t.Fatalf("nil Start = %+v", status)
	}
	if status := service.Stop(t.Context()); status.Error != "" || status.Running || status.Port != 0 {
		t.Fatalf("nil Stop = %+v", status)
	}
	if err := service.Close(t.Context()); err != nil {
		t.Fatalf("nil Close = %v", err)
	}
	if status := service.SetDomains(t.Context(), []string{"example.com"}); status.Error != "cookie sync is unavailable" {
		t.Fatalf("nil SetDomains = %+v", status)
	}
	if status := service.SetWorkspace("ws-1"); status.Error != "" || status.Running || status.Port != 0 {
		t.Fatalf("nil SetWorkspace = %+v", status)
	}
	if status := service.RevokePairing(t.Context()); status.Error != "cookie sync is unavailable" {
		t.Fatalf("nil RevokePairing = %+v", status)
	}
}

func TestStoreFailuresSurfaceAsStatusErrors(t *testing.T) {
	for _, test := range []struct {
		name  string
		store *fakeStore
	}{
		{name: "load preferences", store: &fakeStore{loadPreferencesError: errors.New("disk unreadable")}},
		{name: "load token", store: &fakeStore{loadTokenError: errors.New("disk unreadable")}},
		{name: "save token", store: &fakeStore{saveTokenError: errors.New("keychain locked")}},
	} {
		t.Run(test.name, func(t *testing.T) {
			service := NewService(Dependencies{Store: test.store})
			if status := service.Status(t.Context()); status.Error != "cookie sync settings could not be loaded" {
				t.Fatalf("Status error = %q", status.Error)
			}
			if status := service.Start(t.Context(), Config{Port: freeLoopbackPort(t)}); status.Error != "cookie sync settings could not be loaded" {
				t.Fatalf("Start error = %q", status.Error)
			}
			if status := service.SetDomains(t.Context(), []string{"example.com"}); status.Error != "cookie sync settings could not be loaded" {
				t.Fatalf("SetDomains error = %q", status.Error)
			}
			_ = service.Close(context.Background())
		})
	}
}

func TestPreferenceSaveFailuresAreReportedWithoutLosingState(t *testing.T) {
	store := &fakeStore{token: testPairingToken, savePreferencesError: errors.New("disk full")}
	service := NewService(Dependencies{Store: store})
	if status := service.Status(t.Context()); status.Error != "cookie sync settings could not be saved" {
		t.Fatalf("hydration persist failure = %q", status.Error)
	}
	started := service.Start(t.Context(), Config{Port: freeLoopbackPort(t), Domains: []string{"example.com"}})
	if !started.Running || started.Error != "cookie sync settings could not be saved" {
		t.Fatalf("start with failing persist = %+v", started)
	}
	domains := service.SetDomains(t.Context(), []string{"app.example.com"})
	if domains.Error != "cookie sync settings could not be saved" || strings.Join(domains.Domains, ",") != "app.example.com" {
		t.Fatalf("SetDomains with failing persist = %+v", domains)
	}
	stopped := service.Stop(t.Context())
	if stopped.Running || stopped.Error != "cookie sync settings could not be saved" {
		t.Fatalf("Stop with failing persist = %+v", stopped)
	}
	_ = service.Close(context.Background())
}

func TestStopReportsHydrationFailure(t *testing.T) {
	service := NewService(Dependencies{Store: &fakeStore{loadPreferencesError: errors.New("disk unreadable")}})
	stopped := service.Stop(t.Context())
	if stopped.Error != "cookie sync settings could not be loaded" {
		t.Fatalf("Stop error = %q", stopped.Error)
	}
	_ = service.Close(context.Background())
}

func TestStartRefusesAClosedService(t *testing.T) {
	service := NewService(Dependencies{Store: &fakeStore{token: testPairingToken}})
	started := service.Start(t.Context(), Config{Port: freeLoopbackPort(t)})
	if started.Error != "" {
		t.Fatalf("start = %+v", started)
	}
	if err := service.Close(context.Background()); err != nil {
		t.Fatalf("close = %v", err)
	}
	again := service.Start(t.Context(), Config{Port: freeLoopbackPort(t)})
	if again.Running || again.Error != "cookie sync is closed" {
		t.Fatalf("restart on closed service = %+v", again)
	}
}

func TestStartWithoutPortUsesDefaultPort(t *testing.T) {
	probe, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(DefaultPort)))
	if err != nil {
		t.Skipf("default port %d is occupied on this machine", DefaultPort)
	}
	_ = probe.Close()
	service := NewService(Dependencies{Store: &fakeStore{token: testPairingToken}})
	status := service.Start(t.Context(), Config{Domains: []string{"example.com"}})
	if status.Error != "" || !status.Running || status.Port != DefaultPort {
		t.Fatalf("default port start = %+v", status)
	}
	if status.URL != fmt.Sprintf("http://127.0.0.1:%d", DefaultPort) {
		t.Fatalf("default port URL = %q", status.URL)
	}
	_ = service.Close(context.Background())
}

func TestStartReportsPortAlreadyInUse(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve loopback port: %v", err)
	}
	defer func() { _ = occupied.Close() }()
	port := occupied.Addr().(*net.TCPAddr).Port
	store := &fakeStore{token: testPairingToken}
	service := NewService(Dependencies{Store: store})
	status := service.Start(t.Context(), Config{Port: port, Domains: []string{"example.com"}})
	if status.Running || !strings.Contains(status.Error, "already in use") {
		t.Fatalf("port-in-use start = %+v", status)
	}
	if !status.Enabled || status.Port != port {
		t.Fatalf("port-in-use status = %+v", status)
	}
	preferences, _, _, _ := store.snapshot()
	if !preferences.Enabled || preferences.Port != port {
		t.Fatalf("port-in-use preferences = %+v", preferences)
	}
	_ = service.Close(context.Background())
}

func TestListenErrorExplainsPortFailures(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
		port int
		want string
	}{
		{name: "linux address in use", err: errors.New("listen tcp 127.0.0.1:3199: bind: address already in use"), port: 3199, want: "port 3199 is already in use; pick another one"},
		{name: "windows address in use", err: errors.New("listen tcp 127.0.0.1:3199: bind: Only one usage of each socket address (protocol/network address/port) is normally permitted."), port: 3199, want: "port 3199 is already in use; pick another one"},
		{name: "linux permission", err: errors.New("listen tcp 127.0.0.1:80: bind: permission denied"), port: 80, want: "port 80 needs elevated permissions; pick one above 1024"},
		{name: "windows permission", err: errors.New("listen tcp 127.0.0.1:80: bind: An attempt was made to access a socket in a way forbidden by its access permissions."), port: 80, want: "port 80 needs elevated permissions; pick one above 1024"},
		{name: "unknown failure", err: errors.New("listen tcp: too many open files"), port: 3199, want: "could not listen on loopback port 3199"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := listenError(test.err, test.port); got != test.want {
				t.Fatalf("listenError = %q, want %q", got, test.want)
			}
		})
	}
}

func TestFormatPairingCodeValidatesInput(t *testing.T) {
	for _, test := range []struct {
		port  int
		token string
		want  string
	}{
		{port: 0, token: "abc", want: ""},
		{port: -1, token: "abc", want: ""},
		{port: 65536, token: "abc", want: ""},
		{port: 3199, token: "", want: ""},
		{port: 3199, token: "abc", want: "adomnia-3199-abc"},
	} {
		if got := FormatPairingCode(test.port, test.token); got != test.want {
			t.Errorf("FormatPairingCode(%d, %q) = %q, want %q", test.port, test.token, got, test.want)
		}
	}
}

func TestNilContextBehavesLikeBackground(t *testing.T) {
	service := NewService(Dependencies{Store: &fakeStore{token: testPairingToken}})
	if status := service.Status(nilContext); status.Error != "" {
		t.Fatalf("Status(nil) = %+v", status)
	}
	started := service.Start(nilContext, Config{Port: freeLoopbackPort(t), Domains: []string{"example.com"}})
	if started.Error != "" || !started.Running {
		t.Fatalf("Start(nil) = %+v", started)
	}
	if revoked := service.RevokePairing(nilContext); revoked.Error != "" {
		t.Fatalf("RevokePairing(nil) = %+v", revoked)
	}
	if stopped := service.Stop(nilContext); stopped.Error != "" || stopped.Running {
		t.Fatalf("Stop(nil) = %+v", stopped)
	}
	if err := service.Close(nilContext); err != nil {
		t.Fatalf("Close(nil) = %v", err)
	}
}

func TestServiceWithoutStoreKeepsOneEphemeralToken(t *testing.T) {
	service := NewService(Dependencies{})
	first := service.Start(t.Context(), Config{Port: freeLoopbackPort(t), Domains: []string{"example.com"}})
	if first.Error != "" || first.PairingCode == "" {
		t.Fatalf("ephemeral start = %+v", first)
	}
	if stopped := service.Stop(t.Context()); stopped.Error != "" {
		t.Fatalf("ephemeral stop = %+v", stopped)
	}
	second := service.Start(t.Context(), Config{Port: freeLoopbackPort(t), Domains: []string{"example.com"}})
	if second.Error != "" || second.PairingCode == "" {
		t.Fatalf("ephemeral restart = %+v", second)
	}
	firstToken := strings.TrimPrefix(first.PairingCode, fmt.Sprintf("adomnia-%d-", first.Port))
	secondToken := strings.TrimPrefix(second.PairingCode, fmt.Sprintf("adomnia-%d-", second.Port))
	if firstToken != secondToken {
		t.Fatalf("ephemeral token changed across restarts: %q then %q", firstToken, secondToken)
	}
	if revoked := service.RevokePairing(t.Context()); revoked.Error != "" {
		t.Fatalf("ephemeral revoke = %+v", revoked)
	}
	_ = service.Close(context.Background())
}

func TestStatusChangesArePublishedToTheEmitter(t *testing.T) {
	var emitted []Status
	store := &fakeStore{token: testPairingToken}
	service := NewService(Dependencies{
		Store: store,
		Emit:  func(status Status) { emitted = append(emitted, status) },
	})
	revoked := service.RevokePairing(t.Context())
	if revoked.Error != "" {
		t.Fatalf("revoke = %+v", revoked)
	}
	if len(emitted) != 1 {
		t.Fatalf("published %d statuses, want 1", len(emitted))
	}
	if emitted[0].Paired {
		t.Fatalf("published status = %+v", emitted[0])
	}
	_, saved, _, _ := store.snapshot()
	if saved == testPairingToken || saved == "" {
		t.Fatalf("rotated token was not persisted: %q", saved)
	}
	_ = service.Close(context.Background())
}

func TestLogKeepsOnlyTheNewestEntries(t *testing.T) {
	service := NewService(Dependencies{Store: &fakeStore{token: testPairingToken}})
	for index := range maxLogEntries + 10 {
		service.record(LogEntry{Timestamp: int64(index), Message: fmt.Sprintf("entry-%d", index)})
	}
	status := service.Status(t.Context())
	if len(status.Log) != maxLogEntries {
		t.Fatalf("log length = %d, want %d", len(status.Log), maxLogEntries)
	}
	if status.Log[0].Message != "entry-10" {
		t.Fatalf("oldest retained entry = %q, want entry-10", status.Log[0].Message)
	}
	if want := fmt.Sprintf("entry-%d", maxLogEntries+9); status.Log[maxLogEntries-1].Message != want {
		t.Fatalf("newest entry = %q, want %q", status.Log[maxLogEntries-1].Message, want)
	}
	_ = service.Close(context.Background())
}

func TestServeFailureStopsTheBridgeAndReportsThePort(t *testing.T) {
	service := NewService(Dependencies{Store: &fakeStore{token: testPairingToken}})
	if status := service.Status(t.Context()); status.Error != "" {
		t.Fatalf("hydrate = %+v", status)
	}
	server := &http.Server{Handler: http.HandlerFunc(service.handleHTTP)}
	done := make(chan struct{})
	service.mu.Lock()
	service.server = server
	service.running = true
	service.port = DefaultPort
	service.mu.Unlock()
	go service.serve(server, &failingListener{err: errors.New("accept failed")}, done)
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("serve did not return after the accept failure")
	}
	status := service.Status(t.Context())
	if status.Running {
		t.Fatalf("bridge still running after serve failure: %+v", status)
	}
	if !strings.Contains(status.Error, fmt.Sprintf("could not listen on loopback port %d", DefaultPort)) {
		t.Fatalf("serve failure error = %q", status.Error)
	}
	_ = service.Close(context.Background())
}

// openHangingRequest returns a connection the server is still reading, so a
// shutdown with a short deadline cannot drain it in time. The partial request
// keeps the connection active until the server's ReadHeaderTimeout expires.
func openHangingRequest(t *testing.T, url string) net.Conn {
	t.Helper()
	address := strings.TrimPrefix(url, "http://")
	conn, err := net.DialTimeout("tcp", address, 2*time.Second)
	if err != nil {
		t.Fatalf("dial bridge: %v", err)
	}
	if _, err := fmt.Fprintf(conn, "GET /discover HTTP/1.1\r\nHost: %s\r\n", address); err != nil {
		_ = conn.Close()
		t.Fatalf("write partial request: %v", err)
	}
	// Give the server time to accept the connection and start reading headers
	// before a shutdown scans the connection table.
	time.Sleep(200 * time.Millisecond)
	return conn
}

func TestStopReportsFailureWhenAConnectionCannotDrain(t *testing.T) {
	bridge := newTestBridge(t, nil, nil, nil, "example.com")
	conn := openHangingRequest(t, bridge.status.URL)
	defer func() { _ = conn.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	stopped := bridge.service.Stop(ctx)
	if !strings.Contains(stopped.Error, "could not be closed cleanly") {
		t.Fatalf("stop with hanging connection = %+v", stopped)
	}
	if stopped.Running {
		t.Fatalf("bridge still running after failed stop: %+v", stopped)
	}
	address := strings.TrimPrefix(bridge.status.URL, "http://")
	if retry, err := net.DialTimeout("tcp", address, 300*time.Millisecond); err == nil {
		_ = retry.Close()
		t.Fatal("listener still accepts connections after the failed stop")
	}
}

func TestStartReportsFailureWhenThePreviousBridgeCannotClose(t *testing.T) {
	bridge := newTestBridge(t, nil, nil, nil, "example.com")
	conn := openHangingRequest(t, bridge.status.URL)
	defer func() { _ = conn.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	restarted := bridge.service.Start(ctx, Config{Port: freeLoopbackPort(t), Domains: []string{"example.com"}})
	if !strings.Contains(restarted.Error, "previous cookie sync bridge could not be closed") {
		t.Fatalf("restart with hanging connection = %+v", restarted)
	}
	if restarted.Running {
		t.Fatalf("bridge running after failed restart: %+v", restarted)
	}
}
