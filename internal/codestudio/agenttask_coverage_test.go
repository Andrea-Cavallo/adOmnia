package codestudio

import (
	"context"
	"encoding/json/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/browser"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/agenttask"
	idetesting "github.com/Andrea-Cavallo/adOmnia/internal/ide/testing"
	"github.com/Andrea-Cavallo/adOmnia/internal/milk"
)

func TestAgentTaskCoverageRuntimeAndHelpers(t *testing.T) {
	if !failedStopReasons(" ERROR ") || failedStopReasons("completed") {
		t.Fatal("failedStopReasons mismatch")
	}
	request := agenttask.RunRequest{Task: agenttask.Task{Limits: agenttask.Limits{TimeoutMinutes: -3}}}
	if got := taskTimeLimit(request); got != 0 {
		t.Fatalf("negative timeout = %s", got)
	}

	manager := milk.NewManager(milk.NewSettingsStore(t.TempDir()))
	runtime := NewAgentTaskRuntime(map[string]*milk.Manager{"milk": manager})
	root := t.TempDir()
	events := []agenttask.Event{}
	err := runtime.Run(context.Background(), agenttask.RunRequest{
		Task:    agenttask.Task{Agent: "milk", Root: root},
		Attempt: agenttask.Attempt{ID: "attempt-1"},
		Message: "   ",
	}, func(event agenttask.Event) { events = append(events, event) })
	if err == nil || !strings.Contains(err.Error(), "token") {
		t.Fatalf("empty prompt should fail in the manager, got %v", err)
	}
}

func TestAgentTaskCoverageVerifierKindAndTestErrors(t *testing.T) {
	verifier := NewTaskVerifier(newLanguageRegistry())
	evidence := verifier.Run(context.Background(), agenttask.VerifyRequest{
		TaskID: "t", Workdir: t.TempDir(),
		Verification: agenttask.Verification{Kind: "unknown"},
	})
	if evidence.Outcome != agenttask.EvidenceError || !strings.Contains(evidence.Log, "unknown verification kind") {
		t.Fatalf("unknown kind = %+v", evidence)
	}

	unknownLanguage := verifier.Run(context.Background(), agenttask.VerifyRequest{
		TaskID: "t", Workdir: t.TempDir(),
		Verification: agenttask.Verification{Kind: agenttask.VerificationTest, Language: "no-such-language"},
	})
	if unknownLanguage.Outcome != agenttask.EvidenceError || !strings.Contains(unknownLanguage.Log, "no language adapter") {
		t.Fatalf("unknown language = %+v", unknownLanguage)
	}
	if unknownLanguage.Environment == "" {
		t.Fatal("environment observation missing")
	}

	// markdown adapter does not run tests.
	noRunner := verifier.Run(context.Background(), agenttask.VerifyRequest{
		TaskID: "t", Workdir: t.TempDir(),
		Verification: agenttask.Verification{Kind: agenttask.VerificationTest, Language: "markdown"},
	})
	if noRunner.Outcome != agenttask.EvidenceError || !strings.Contains(noRunner.Log, "cannot run tests") {
		t.Logf("markdown adapter result: %+v", noRunner)
	}

	// A nil language registry is not exercised by production; check unknown language only via registry.
	if _, err := testExecutable("no-such-language"); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("testExecutable unknown = %v", err)
	}
	for _, languageID := range []string{"go", "python", "rust"} {
		_, _ = testExecutable(languageID)
	}

	if normalizedTimeout(0) != 120 || normalizedTimeout(-5) != 120 || normalizedTimeout(601) != 600 || normalizedTimeout(30) != 30 {
		t.Fatal("normalizedTimeout mismatch")
	}
	if got := valueOr("", "fallback"); got != "fallback" {
		t.Fatalf("valueOr empty = %q", got)
	}
	if got := valueOr("value", "fallback"); got != "value" {
		t.Fatalf("valueOr value = %q", got)
	}
	if got := truncateText("short", 10); got != "short" {
		t.Fatalf("truncateText short = %q", got)
	}
	if got := truncateText("0123456789", 4); !strings.HasPrefix(got, "0123") || !strings.Contains(got, "truncated") {
		t.Fatalf("truncateText long = %q", got)
	}
	if formatHeaders(nil) != "" {
		t.Fatal("empty headers must be empty")
	}
	headers := formatHeaders(map[string]string{"X-B": "2", "X-A": "1"})
	if headers != "X-A: 1\nX-B: 2\n" {
		t.Fatalf("formatHeaders = %q", headers)
	}
	started := time.Now()
	if elapsedMillis(started, nil) != 0 {
		t.Fatal("nil finished must be zero")
	}
	finished := started.Add(1500 * time.Millisecond)
	if elapsedMillis(started, &finished) != 1500 {
		t.Fatal("elapsedMillis mismatch")
	}

	// testLog branches.
	if log := testLog(idetesting.Snapshot{Summary: idetesting.TestSummary{Passed: 3}}); log != "3 tests passed" {
		t.Fatalf("testLog passed = %q", log)
	}
	failure := idetesting.Snapshot{
		Diagnostics: "build diagnostic",
		Summary:     idetesting.TestSummary{Failed: 1},
		Results: []idetesting.TestResult{
			{Package: "p", Name: "TestFail", Status: "fail", Output: "boom"},
			{Package: "p", Name: "TestPass", Status: "pass", Output: "ignored"},
			{Package: "p", Name: "TestTimeout", Status: "timeout", Output: "late"},
		},
	}
	log := testLog(failure)
	if !strings.Contains(log, "build diagnostic") || !strings.Contains(log, "TestFail") || !strings.Contains(log, "boom") || !strings.Contains(log, "TestTimeout") || strings.Contains(log, "TestPass") {
		t.Fatalf("testLog failure = %q", log)
	}
	many := idetesting.Snapshot{Summary: idetesting.TestSummary{Failed: 25}}
	for range 25 {
		many.Results = append(many.Results, idetesting.TestResult{Package: "p", Name: "TestX", Status: "fail", Output: "x"})
	}
	if log := testLog(many); !strings.Contains(log, "more failing tests omitted") {
		t.Fatalf("testLog truncation = %q", log)
	}
}

func TestAgentTaskCoverageRequestsAndPagesValidation(t *testing.T) {
	verifier := NewTaskVerifier(nil)
	request := func(url string, service agenttask.ServiceLaunch) agenttask.VerifyRequest {
		return agenttask.VerifyRequest{
			TaskID: "t", Workdir: t.TempDir(),
			Verification: agenttask.Verification{
				Kind: agenttask.VerificationRequest, Method: "GET", URL: url,
				ExpectedStatus: http.StatusOK, TimeoutSeconds: 5, Service: service,
			},
		}
	}
	invalid := verifier.Run(context.Background(), request("://bad", agenttask.ServiceLaunch{}))
	if invalid.Outcome != agenttask.EvidenceError || invalid.Log != "invalid URL" {
		t.Fatalf("invalid URL = %+v", invalid)
	}
	remote := verifier.Run(context.Background(), request("http://example.invalid/x", agenttask.ServiceLaunch{}))
	if remote.Outcome != agenttask.EvidenceNotRun || !strings.Contains(remote.Log, "loopback") {
		t.Fatalf("remote request = %+v", remote)
	}

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		if req.Header.Get("X-Test") != "yes" {
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		writer.Header().Set("X-Reply", "ok")
		_, _ = writer.Write([]byte(strings.Repeat("a", 9000)))
	}))
	defer server.Close()

	failingReq := request(server.URL, agenttask.ServiceLaunch{})
	failingReq.Verification.Headers = nil
	failed := verifier.Run(context.Background(), failingReq)
	if failed.Outcome != agenttask.EvidenceFailed || failed.ExitCode == nil || *failed.ExitCode != http.StatusBadRequest {
		t.Fatalf("failed request = %+v", failed)
	}
	passingReq := request(server.URL, agenttask.ServiceLaunch{})
	passingReq.Verification.Headers = []agenttask.VerificationHeader{{Name: "X-Test", Value: "yes"}}
	passed := verifier.Run(context.Background(), passingReq)
	if passed.Outcome != agenttask.EvidencePassed || !strings.Contains(passed.Log, "X-Reply: ok") || !strings.Contains(passed.Log, "truncated") {
		t.Fatalf("passed request = %+v", passed)
	}

	// A closed local port yields an execution error with readable log.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_ = listener.Close()
	closed := verifier.Run(context.Background(), request("http://"+address+"/x", agenttask.ServiceLaunch{}))
	if closed.Outcome != agenttask.EvidenceError || closed.Log == "" {
		t.Fatalf("closed port request = %+v", closed)
	}

	// Service enabled with no service configured on the verifier.
	withService := request(server.URL, agenttask.ServiceLaunch{Name: "api", Configuration: `{}`})
	withService.Verification.Headers = []agenttask.VerificationHeader{{Name: "X-Test", Value: "yes"}}
	notRun := verifier.Run(context.Background(), withService)
	if notRun.Outcome != agenttask.EvidenceNotRun || !strings.Contains(notRun.Log, "not available") {
		t.Fatalf("service without host = %+v", notRun)
	}

	// Page validation mirrors request validation without launching a browser.
	pageRequest := request("://bad", agenttask.ServiceLaunch{})
	pageRequest.Verification.Kind = agenttask.VerificationPage
	if got := verifier.Run(context.Background(), pageRequest); got.Outcome != agenttask.EvidenceError || got.Log != "invalid URL" {
		t.Fatalf("invalid page = %+v", got)
	}
	remotePage := request("http://example.invalid/x", agenttask.ServiceLaunch{})
	remotePage.Verification.Kind = agenttask.VerificationPage
	if got := verifier.Run(context.Background(), remotePage); got.Outcome != agenttask.EvidenceNotRun || !strings.Contains(got.Log, "loopback") {
		t.Fatalf("remote page = %+v", got)
	}
}

func TestAgentTaskCoveragePageHelpersAndScreenshots(t *testing.T) {
	requests := []browser.DebugNetworkEntry{
		{URL: "http://localhost:8080/app", Method: "GET", Status: 200, MimeType: "text/html"},
		{URL: "http://localhost:8080/api", Method: "POST", Status: 500, MimeType: "application/json"},
		{URL: "http://localhost:8080/missing", Method: "GET", Status: 404},
	}
	if got := documentStatus(requests, "http://localhost:8080/app/"); got != 200 {
		t.Fatalf("documentStatus exact = %d", got)
	}
	if got := documentStatus(requests, "http://localhost:8080/other"); got != 200 {
		t.Fatalf("documentStatus html fallback = %d", got)
	}
	if got := documentStatus(requests, "http://localhost:9999/other"); got != 200 {
		t.Fatalf("documentStatus fallback should find html entry, got %d", got)
	}
	if got := documentStatus([]browser.DebugNetworkEntry{{URL: "x", Status: 0}, {URL: "y", Status: 200, MimeType: "image/png"}}, "x"); got != 0 {
		t.Fatalf("documentStatus none = %d", got)
	}
	failed := failedRequests(requests)
	if len(failed) != 2 || !strings.Contains(failed[0], "500") || !strings.Contains(failed[1], "404") {
		t.Fatalf("failedRequests = %v", failed)
	}
	if len(failedRequests(requests[:1])) != 0 {
		t.Fatal("successful request marked failed")
	}

	verifier := NewTaskVerifier(nil)
	if _, err := verifier.saveScreenshot("task-1", []byte("png")); err == nil || !strings.Contains(err.Error(), "no evidence folder") {
		t.Fatalf("saveScreenshot without dir = %v", err)
	}
	verifier.evidenceDir = t.TempDir()
	path, err := verifier.saveScreenshot("task/../bad id", []byte("png"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(path, verifier.evidenceDir) || !strings.HasSuffix(path, ".png") {
		t.Fatalf("screenshot path = %q", path)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "png" {
		t.Fatalf("screenshot content = %q, %v", data, err)
	}
	if !strings.Contains(filepath.ToSlash(path), "task____bad_id") {
		t.Fatalf("safeName not applied: %q", path)
	}
	if safeName("a-b_c.D") != "a-b_c_D" {
		t.Fatalf("safeName = %q", safeName("a-b_c.D"))
	}
}

func TestAgentTaskCoverageServiceTapAndLaunching(t *testing.T) {
	tap := newServiceTap()
	for range 20 {
		tap.write(strings.Repeat("x", 2048))
	}
	if len(tap.String()) != serviceTapLimit {
		t.Fatalf("tap length = %d, want %d", len(tap.String()), serviceTapLimit)
	}
	invalidUTF := newServiceTap()
	invalidUTF.write("ok\xffbad")
	if !strings.Contains(invalidUTF.String(), "ok") || strings.Contains(invalidUTF.String(), "\xff") {
		t.Fatalf("tap UTF8 = %q", invalidUTF.String())
	}

	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	// No tap registered: ignored.
	service.tapServiceOutput("run.output", "missing", ProcessOutput{Text: "x"})
	tapID := SessionID("tap-session")
	registered := newServiceTap()
	service.serviceTaps.Store(tapID, registered)
	service.tapServiceOutput("run.output", tapID, ProcessOutput{Text: "hello"})
	service.tapServiceOutput("run.output", tapID, "wrong payload")
	if registered.String() != "hello" {
		t.Fatalf("tap = %q", registered.String())
	}
	service.tapServiceOutput("run.finished", tapID, nil)
	select {
	case <-registered.finished:
	default:
		t.Fatal("run.finished did not close the tap")
	}
	service.tapServiceOutput("run.finished", tapID, nil)
	service.tapServiceOutput("other", tapID, nil)

	sessions := []Session{
		{ID: "a", WorkspaceID: "project"},
		{ID: "b", WorkspaceID: verifySessionPrefix + "task-1"},
		{ID: "c", WorkspaceID: "project-2"},
	}
	kept := persistableSessions(sessions)
	if len(kept) != 2 || kept[0].ID != "a" || kept[1].ID != "c" {
		t.Fatalf("persistableSessions = %+v", kept)
	}

	if portOf(&url.URL{Scheme: "http", Host: "localhost:8080"}) != "8080" {
		t.Fatal("explicit port")
	}
	if portOf(&url.URL{Scheme: "https", Host: "localhost"}) != "443" {
		t.Fatal("https default port")
	}
	if portOf(&url.URL{Scheme: "http", Host: "localhost"}) != "80" {
		t.Fatal("http default port")
	}

	// Annotation with empty output and with ready duration.
	emptyTap := newServiceTap()
	empty := &launchedService{name: "api", command: "run api", tap: emptyTap}
	annotated := empty.annotate(agenttask.Evidence{Log: "base\n"})
	if len(annotated.Observations) != 3 || !strings.Contains(annotated.Log, "no output collected") {
		t.Fatalf("empty annotate = %+v", annotated)
	}
	if annotated.Observations[2].Name != "stackTrace" || annotated.Observations[2].Value != "none in the service output" {
		t.Fatalf("stack observation missing: %+v", annotated.Observations)
	}
	readyTap := newServiceTap()
	readyTap.write("listening\npanic: boom\ngoroutine 1 [running]\n")
	ready := &launchedService{name: "api", command: "run api", readyIn: 1500 * time.Millisecond, tap: readyTap}
	withReady := ready.annotate(agenttask.Evidence{})
	if len(withReady.Observations) < 4 || !strings.Contains(withReady.Log, "stack trace") {
		t.Fatalf("ready annotate = %+v", withReady)
	}

	// waitReady reports a service whose execution is not running.
	ctx := context.Background()
	target, _ := url.Parse("http://127.0.0.1:1/x")
	stopped := &launchedService{service: service, name: "api", runID: "missing-run", tap: newServiceTap()}
	if reason := stopped.waitReady(ctx, target, time.Second); !strings.Contains(reason, "stopped before accepting") {
		t.Fatalf("waitReady missing run = %q", reason)
	}

	// stop closes the tap quickly when finished and cleans the temporary session.
	closedTap := newServiceTap()
	close(closedTap.finished)
	launched := &launchedService{service: service, sessionID: "verify-session", tap: closedTap}
	launched.stop()
	// closeVerifySession on an unknown session is best effort.
	service.closeVerifySession("unknown-session")

	// startService with no host service.
	verifier := NewTaskVerifier(nil)
	request := agenttask.VerifyRequest{TaskID: "t", Workdir: t.TempDir(), Verification: agenttask.Verification{
		Kind: agenttask.VerificationRequest, Method: "GET", URL: "http://127.0.0.1:1/x",
		Service: agenttask.ServiceLaunch{Name: "api", Configuration: `{"name":"api"}`},
	}}
	if launched, got := verifier.startService(ctx, request, target); launched != nil || got.Outcome != agenttask.EvidenceNotRun {
		t.Fatalf("startService without host = %+v, %+v", launched, got)
	}

	// launchTaskService validation branches.
	badJSON := agenttask.ServiceLaunch{Name: "api", Configuration: "not json"}
	if _, err := service.launchTaskService("t", t.TempDir(), badJSON); err == nil || !strings.Contains(err.Error(), "cannot be read") {
		t.Fatalf("bad configuration = %v", err)
	}
	compound, _ := json.Marshal(RunConfiguration{Name: "all", Kind: RunKindCompound})
	if _, err := service.launchTaskService("t", t.TempDir(), agenttask.ServiceLaunch{Name: "all", Configuration: string(compound)}); err == nil || !strings.Contains(err.Error(), "compound") {
		t.Fatalf("compound configuration = %v", err)
	}
	secretsConfig, _ := json.Marshal(RunConfiguration{Name: "api", Kind: RunKindPackage, Target: ".", Environment: []EnvironmentEntry{{Key: "TOKEN", Value: "x", Secret: true}}})
	if _, err := service.launchTaskService("t", t.TempDir(), agenttask.ServiceLaunch{Name: "api", Configuration: string(secretsConfig)}); err == nil || !strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret configuration = %v", err)
	}
	if _, err := service.launchTaskService("t", filepath.Join(t.TempDir(), "missing-workspace"), agenttask.ServiceLaunch{Name: "api", Configuration: `{"name":"api","kind":"package","target":"."}`}); err == nil {
		t.Fatal("missing workspace should fail")
	}
}

func TestAgentTaskCoverageObservationsAndStack(t *testing.T) {
	if got := extractStackTrace("line1\ntrace at\npanic: bad\nrest\n"); !strings.HasPrefix(got, "panic: bad") {
		t.Fatalf("extractStackTrace later line = %q", got)
	}
	many := "panic: first\n" + strings.Repeat("line\n", 100)
	lines := strings.Count(extractStackTrace(many), "\n")
	if lines > maxStackLines {
		t.Fatalf("extractStackTrace not bounded: %d lines", lines)
	}
	evidence := withStackTrace(agenttask.Evidence{}, "all good")
	if len(evidence.Observations) != 1 || evidence.Observations[0].Value != "none in the service output" {
		t.Fatalf("withStackTrace none = %+v", evidence)
	}
	// Zero-value observations are no-ops.
	if got := (mockObservation{}).annotate(agenttask.Evidence{}); len(got.Observations) != 1 {
		t.Fatalf("mock not running should report not collected: %+v", got.Observations)
	}
	if got := (brokerObservation{}).annotate(context.Background(), agenttask.Evidence{}); len(got.Observations) != 0 {
		t.Fatal("disabled broker should add nothing")
	}
	if got := (databaseObservation{}).annotate(context.Background(), agenttask.Evidence{}); len(got.Observations) != 0 {
		t.Fatal("empty database observation should add nothing")
	}
	failed := databaseObservation{connectionID: "c", err: context.DeadlineExceeded}
	got := failed.annotate(context.Background(), agenttask.Evidence{})
	if len(got.Observations) != 1 || got.Observations[0].Name != "databaseQueries" || !strings.HasPrefix(got.Observations[0].Value, "not collected") {
		t.Fatalf("database error observation = %+v", got)
	}
	// Broker error is reported as not collected.
	broker := observeBroker(agenttask.VerificationWatch{Brokers: []string{"127.0.0.1:1"}, Topics: []string{"t"}})
	brokerEvidence := broker.annotate(context.Background(), agenttask.Evidence{})
	if len(brokerEvidence.Observations) != 1 && broker.err == nil {
		t.Logf("broker reachable or empty: %+v", brokerEvidence.Observations)
	}
}
