package startup

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCovStartupHelperProcess(t *testing.T) {
	mode := os.Getenv("ADOMNIA_STARTUP_COV_HELPER")
	if mode == "" {
		return
	}
	switch mode {
	case "sleep":
		fmt.Println("helper started")
		time.Sleep(30 * time.Second)
	case "exit2":
		fmt.Println("helper exiting")
		os.Exit(2)
	case "server":
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			os.Exit(3)
		}
		mux := http.NewServeMux()
		mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
		})
		mux.HandleFunc("/debug/pprof/goroutine", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("goroutine profile: total 1\n"))
		})
		fmt.Println("server ready")
		_ = http.Serve(listener, mux)
	}
}

func covStartupCommand(mode string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^TestCovStartupHelperProcess$")
	cmd.Env = append(os.Environ(), "ADOMNIA_STARTUP_COV_HELPER="+mode)
	return cmd
}

func TestCovStartErrors(t *testing.T) {
	if _, err := Start(context.Background(), exec.Command("adomnia-no-such-binary-xyz"), Options{}); err == nil {
		t.Fatal("starting a missing binary must fail")
	}
	cmd := exec.Command(os.Args[0])
	cmd.Stdout = os.Stdout
	if _, err := Start(context.Background(), cmd, Options{}); err == nil {
		t.Fatal("a command with an existing stdout pipe must fail")
	}
}

func TestCovRunningAddSincePortSnapshotAndExit(t *testing.T) {
	running, err := Start(context.Background(), covStartupCommand("sleep"), Options{Timeout: 5 * time.Second, Poll: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	running.Add("note", "manual event")
	if running.Since() < 0 {
		t.Fatal("Since must be non-negative")
	}
	if running.Port() != 0 {
		t.Fatalf("port = %d", running.Port())
	}
	snap := running.Snapshot()
	found := false
	for _, event := range snap.Events {
		if event.Kind == "note" && event.Detail == "manual event" {
			found = true
		}
	}
	if !found {
		t.Fatalf("manual event missing: %+v", snap.Events)
	}
	// Snapshot copies the event slice: mutating it must not affect the Running.
	snap.Events[0].Detail = "mutated"
	if running.Snapshot().Events[0].Detail == "mutated" {
		t.Fatal("mutating a snapshot must not change the running timeline")
	}
	_ = running.Command.Process.Kill()
	timeline := running.Finish(2 * time.Second)
	if len(timeline.Lines) == 0 || timeline.Lines[0] != "helper started" {
		t.Fatalf("lines = %v", timeline.Lines)
	}

	// A process that exits on its own reports an exit event and is not ready.
	exited, err := Start(context.Background(), covStartupCommand("exit2"), Options{Timeout: 5 * time.Second, Poll: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	timeline = exited.Finish(5 * time.Second)
	if timeline.Ready {
		t.Fatal("an exiting process must not be ready")
	}
	hasExit := false
	for _, event := range timeline.Events {
		if event.Kind == "exit" {
			hasExit = true
		}
	}
	if !hasExit {
		t.Fatalf("exit event missing: %+v", timeline.Events)
	}
}

func TestCovStartCancelledAndTimedOut(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	running, err := Start(ctx, covStartupCommand("sleep"), Options{Timeout: 5 * time.Second, Poll: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if running.Command.Process != nil {
		_ = running.Command.Process.Kill()
	}
	timeline := running.Finish(2 * time.Second)
	cancelled := false
	for _, event := range timeline.Events {
		if event.Kind == "timeout" && event.Detail == "cancelled" {
			cancelled = true
		}
	}
	if !cancelled {
		t.Fatalf("cancelled event missing: %+v", timeline.Events)
	}

	timedOut, err := Start(context.Background(), covStartupCommand("sleep"), Options{Timeout: 100 * time.Millisecond, Poll: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	_ = timedOut.Command.Process.Kill()
	timeline = timedOut.Finish(2 * time.Second)
	timeoutSeen := false
	for _, event := range timeline.Events {
		if event.Kind == "timeout" && strings.Contains(event.Detail, "not ready after") {
			timeoutSeen = true
		}
	}
	if !timeoutSeen {
		t.Fatalf("timeout event missing: %+v", timeline.Events)
	}
	snap := timedOut.Snapshot()
	if snap.Ready {
		t.Fatal("timed out process must not be ready")
	}
}

func TestCovStartReadyWithHealthEndpoint(t *testing.T) {
	running, err := Start(context.Background(), covStartupCommand("server"), Options{Health: "/healthz", Timeout: 10 * time.Second, Poll: 25 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if running.Command.Process != nil {
			_ = running.Command.Process.Kill()
		}
	}()
	snap := running.Snapshot()
	if !snap.Ready || snap.Port == 0 || snap.ReadyMs <= 0 {
		t.Fatalf("server not ready: %+v", snap)
	}
	readyDetail := ""
	for _, event := range snap.Events {
		if event.Kind == "ready" {
			readyDetail = event.Detail
		}
	}
	if !strings.Contains(readyDetail, "/healthz answered 200") {
		t.Fatalf("ready detail = %q", readyDetail)
	}
	_ = running.Command.Process.Kill()
	_ = running.Finish(2 * time.Second)
}

func TestCovObserveSuccessAndError(t *testing.T) {
	timeline, err := Observe(context.Background(), covStartupCommand("sleep"), Options{Timeout: 150 * time.Millisecond, Poll: 20 * time.Millisecond}, func(cmd *exec.Cmd) {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if timeline.Ready {
		t.Fatal("sleeping helper is not ready")
	}
	if _, err := Observe(context.Background(), exec.Command("adomnia-missing-binary-xyz"), Options{}, func(*exec.Cmd) {}); err == nil {
		t.Fatal("Observe on a missing binary must return the start error")
	}
}

func TestCovObserveShutdownExitsOnSignal(t *testing.T) {
	running, err := Start(context.Background(), covStartupCommand("sleep"), Options{Timeout: 5 * time.Second, Poll: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	result := ObserveShutdown(context.Background(), running, func() error {
		return running.Command.Process.Kill()
	}, 3*time.Second, func() {})
	if !result.Exited || result.TimedOut {
		t.Fatalf("shutdown result = %+v", result)
	}
	hasSignal := false
	for _, event := range result.Timeline.Events {
		if event.Kind == "signal" && event.Detail == "interrupt sent" {
			hasSignal = true
		}
	}
	if !hasSignal {
		t.Fatalf("signal event missing: %+v", result.Timeline.Events)
	}
}

func TestCovObserveShutdownTimeoutCollectsDumpAndKills(t *testing.T) {
	running, err := Start(context.Background(), covStartupCommand("server"), Options{Health: "/healthz", Timeout: 10 * time.Second, Poll: 25 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	killed := make(chan struct{})
	result := ObserveShutdown(context.Background(), running, func() error {
		return fmt.Errorf("no such signal")
	}, 150*time.Millisecond, func() {
		if running.Command.Process != nil {
			_ = running.Command.Process.Kill()
		}
		close(killed)
	})
	select {
	case <-killed:
	default:
		t.Fatal("kill must be called after the grace period")
	}
	if !result.TimedOut || result.Exited {
		t.Fatalf("shutdown result = %+v", result)
	}
	if !strings.Contains(result.GoroutineDump, "goroutine profile") {
		t.Fatalf("goroutine dump missing: %q", result.GoroutineDump)
	}
	signalErr := false
	for _, event := range result.Timeline.Events {
		if event.Kind == "signal" && strings.Contains(event.Detail, "no such signal") {
			signalErr = true
		}
	}
	if !signalErr {
		t.Fatalf("signal error event missing: %+v", result.Timeline.Events)
	}
}

func TestCovRunningZeroValueSnapshot(t *testing.T) {
	started := time.Now().Add(-time.Millisecond)
	running := &Running{Started: started, mu: &sync.Mutex{}, timeline: &Timeline{Port: 4321}}
	running.Add("output", "line")
	if running.Port() != 4321 {
		t.Fatalf("port = %d", running.Port())
	}
	snap := running.Snapshot()
	if len(snap.Events) != 1 || snap.Port != 4321 {
		t.Fatalf("snapshot = %+v", snap)
	}
}
