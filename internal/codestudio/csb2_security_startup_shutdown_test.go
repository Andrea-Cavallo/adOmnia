package codestudio

import (
	"strings"
	"testing"
)

const csb2ServerMain = `package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"time"
)

func init() {
	fmt.Println("init custom 2 ms clock")
}

func main() {
	fmt.Println("booting")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(1)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "ok")
	})
	mux.HandleFunc("/debug/pprof/goroutine", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "goroutine profile: total 1")
	})
	go http.Serve(listener, mux)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt)
	<-signals
	time.Sleep(5 * time.Millisecond)
}
`

func csb2WriteServerProject(t *testing.T, root string) {
	t.Helper()
	writeFixtureFile(t, root, "go.mod", "module example.test/csb2server\n\ngo 1.22\n")
	writeFixtureFile(t, root, "main.go", csb2ServerMain)
	writeFixtureFile(t, root, "quiet/main.go", "package main\n\nfunc main() {}\n")
	writeFixtureFile(t, root, "stubborn/main.go", `package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
)

func main() {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(1)
	}
	go http.Serve(listener, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "ok")
	}))
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt)
	<-signals
	select {}
}
`)
}

func TestCSB2SecurityScanSuppressBaseline(t *testing.T) {
	root := t.TempDir()
	writeFixtureFile(t, root, "main.go", "package main\n\nconst apiKey = \"AKIAIOSFODNN7EXAMPLE\"\n\nfunc main() { _ = apiKey }\n")
	service, id := openSweepSession(t, root, true)

	if len(securityAnalyzers()) < 2 {
		t.Fatalf("expected secret and language analyzers, got %d", len(securityAnalyzers()))
	}
	report, err := service.SecurityScan(id)
	if err != nil {
		t.Fatalf("SecurityScan: %v", err)
	}
	if report.Root != root || report.FilesScanned == 0 || len(report.Findings) == 0 {
		t.Fatalf("report = %+v", report)
	}
	finding := report.Findings[0]
	if finding.Fingerprint == "" || finding.Rule == "" || finding.File != "main.go" {
		t.Fatalf("finding = %+v", finding)
	}

	if err := service.SuppressSecurityFinding(id, finding, "   "); err == nil {
		t.Fatal("empty suppression reason must be rejected")
	}
	if err := service.SuppressSecurityFinding(id, SecurityFinding{}, "reason"); err == nil {
		t.Fatal("invalid finding must be rejected")
	}
	if err := service.SuppressSecurityFinding(id, finding, "reviewed, test fixture"); err != nil {
		t.Fatalf("Suppress: %v", err)
	}
	report, err = service.SecurityScan(id)
	if err != nil || !report.Findings[0].Suppressed || report.Findings[0].SuppressionReason != "reviewed, test fixture" {
		t.Fatalf("after suppress: %+v %v", report.Findings, err)
	}
	if err := service.UnsuppressSecurityFinding(id, finding.Fingerprint); err != nil {
		t.Fatalf("Unsuppress: %v", err)
	}
	report, err = service.SecurityScan(id)
	if err != nil || report.Findings[0].Suppressed {
		t.Fatalf("after unsuppress: %+v %v", report.Findings, err)
	}

	count, err := service.SaveSecurityBaseline(id)
	if err != nil || count == 0 {
		t.Fatalf("SaveBaseline: %d %v", count, err)
	}
	report, err = service.SecurityScan(id)
	if err != nil || !report.Findings[0].Baselined {
		t.Fatalf("after baseline: %+v %v", report.Findings, err)
	}
	if err := service.ClearSecurityBaseline(id); err != nil {
		t.Fatalf("ClearBaseline: %v", err)
	}
	report, err = service.SecurityScan(id)
	if err != nil || report.Findings[0].Baselined {
		t.Fatalf("after clear baseline: %+v %v", report.Findings, err)
	}

	for name, call := range map[string]func() error{
		"scan": func() error { _, err := service.SecurityScan("missing"); return err },
		"suppress": func() error {
			return service.SuppressSecurityFinding("missing", finding, "reason")
		},
		"unsuppress": func() error { return service.UnsuppressSecurityFinding("missing", finding.Fingerprint) },
		"baseline":   func() error { _, err := service.SaveSecurityBaseline("missing"); return err },
		"clear":      func() error { return service.ClearSecurityBaseline("missing") },
	} {
		if err := call(); err == nil {
			t.Errorf("%s: unknown session should fail", name)
		}
	}
}

func TestCSB2StartupAnalysis(t *testing.T) {
	requireGo(t)
	root := t.TempDir()
	csb2WriteServerProject(t, root)
	untrusted, untrustedID := openSweepSession(t, root, false)
	if _, err := untrusted.StartupAnalysis(untrustedID, ".", "", 5); err == nil || !strings.Contains(err.Error(), "trust") {
		t.Fatalf("untrusted startup = %v", err)
	}
	service, id := openSweepSession(t, root, true)
	if _, err := service.StartupAnalysis("missing", ".", "", 5); err == nil {
		t.Fatal("unknown session should fail")
	}
	if _, err := service.StartupAnalysis(id, "../outside", "", 5); err == nil {
		t.Fatal("escaping target should fail")
	}
	if _, err := service.StartupAnalysis(id, "missing", "", 5); err == nil {
		t.Fatal("missing package should fail")
	}

	report, err := service.StartupAnalysis(id, "  ", "health", 5)
	if err != nil {
		t.Fatalf("StartupAnalysis: %v", err)
	}
	if report.Target != "." || !report.Ready || report.ReadyMs < 0 {
		t.Fatalf("startup report = %+v", report)
	}
	if len(report.Events) == 0 {
		t.Fatalf("expected startup events: %+v", report)
	}
	for _, event := range report.Events {
		if event.Kind == "output" && strings.HasPrefix(event.Detail, "init ") && strings.Contains(event.Detail, " ms clock") {
			t.Fatalf("init trace output should be filtered from events: %+v", event)
		}
	}
	if len(report.Inits) > 25 {
		t.Fatalf("inits not capped: %d", len(report.Inits))
	}

	quiet, err := service.StartupAnalysis(id, "./quiet", " health ", 0)
	if err != nil {
		t.Fatalf("quiet StartupAnalysis: %v", err)
	}
	if quiet.Target != "./quiet" || quiet.Ready || quiet.InitMs < 0 {
		t.Fatalf("quiet report = %+v", quiet)
	}
}

func TestCSB2ShutdownAnalysisHappyPath(t *testing.T) {
	requireGo(t)
	root := t.TempDir()
	csb2WriteServerProject(t, root)
	service, id := openSweepSession(t, root, true)
	// A pre-existing cached helper would skip the source path; the normal cache builds it once.
	report, err := service.ShutdownAnalysis(id, " ", "health", 2)
	if err != nil {
		t.Fatalf("ShutdownAnalysis: %v", err)
	}
	if report.Target != "." || !report.Ready {
		t.Fatalf("shutdown report = %+v", report)
	}
	if !report.Shutdown.Exited && !report.Shutdown.TimedOut {
		t.Fatalf("shutdown outcome missing: %+v", report.Shutdown)
	}
	if len(report.Events) == 0 {
		t.Fatalf("expected events after the shutdown signal: %+v", report.Shutdown)
	}
	if report.Shutdown.Timeline.Events != nil {
		t.Fatalf("shutdown timeline must be cleared from the report: %+v", report.Shutdown.Timeline)
	}

	// A service that ignores the interrupt times out and is killed.
	stubborn, err := service.ShutdownAnalysis(id, "./stubborn", "", 1)
	if err != nil {
		t.Fatalf("stubborn ShutdownAnalysis: %v", err)
	}
	if stubborn.Target != "./stubborn" || !stubborn.Shutdown.TimedOut {
		t.Fatalf("stubborn shutdown report = %+v", stubborn)
	}
}

func TestCSB2ShutdownAnalysisInvalidTarget(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	root := t.TempDir()
	writeFixtureFile(t, root, "main.go", "package main\n\nfunc main() {}\n")
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetToolAuthorization(string(session.ID), true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ShutdownAnalysis(string(session.ID), "../outside", "", 1); err == nil {
		t.Fatal("escaping target should fail")
	}
}
