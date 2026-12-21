package codestudio

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
)

type csb2FailStore struct{}

func (csb2FailStore) Load() ([]byte, error) { return nil, nil }
func (csb2FailStore) Save([]byte) error     { return errors.New("save failed") }

func TestCSB2SonarRegistryAndDetection(t *testing.T) {
	reg := &sonarRegistry{custom: map[SessionID]string{}, configs: map[SessionID]SonarConfig{}, tokens: map[SessionID]string{}}
	if reg.configSnapshot() != nil {
		t.Fatal("empty registry snapshot should be nil")
	}
	reg.setToken("s", "tok")
	if reg.token("s") != "tok" {
		t.Fatal("token not stored")
	}
	reg.setToken("s", "")
	if reg.token("s") != "" {
		t.Fatal("empty token should clear")
	}
	reg.setCustomBinary("s", "/bin/custom")
	if reg.customBinary("s") != "/bin/custom" {
		t.Fatal("custom binary not stored")
	}
	reg.setCustomBinary("s", "")
	if reg.customBinary("s") != "" {
		t.Fatal("empty custom binary should clear")
	}
	reg.setConfig("s", SonarConfig{Enabled: true, ServerURL: "https://x", HasToken: true})
	snapshot := reg.configSnapshot()
	if len(snapshot) != 1 || !snapshot["s"].Enabled {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	reg.replaceConfigs(map[SessionID]SonarConfig{"a": {Enabled: true, ProjectKey: "p", HasToken: true}})
	if reg.config("a").HasToken || reg.config("a").ProjectKey != "p" || reg.config("s").Enabled {
		t.Fatalf("replaceConfigs = %+v", reg.configSnapshot())
	}

	service, id := openSweepSession(t, t.TempDir(), true)
	if err := service.ConfigureSonarScanner(id, ""); err != nil {
		t.Fatalf("reset custom scanner: %v", err)
	}
	if err := service.ConfigureSonarScanner(id, filepath.Join(t.TempDir(), "missing-scanner")); err == nil {
		t.Fatal("missing scanner path should fail")
	}
	if err := service.ConfigureSonarScanner("missing", ""); err == nil {
		t.Fatal("unknown session accepted")
	}
	if _, err := service.DetectSonarScanner("missing"); err == nil {
		t.Fatal("DetectSonarScanner accepted unknown session")
	}

	t.Setenv("PATH", t.TempDir())
	service.toolsRoot = t.TempDir()
	info, err := service.DetectSonarScanner(id)
	if err != nil || info.Available || info.Error == "" {
		t.Fatalf("scanner unexpectedly found: %+v %v", info, err)
	}

	dir := t.TempDir()
	failing := writeFakeScript(t, dir, "sonar-fail",
		"echo boom\nexit /b 1\n",
		"echo boom\nexit 1\n")
	if _, err := sonarScannerVersion(failing); err == nil || !strings.Contains(err.Error(), "not executable") {
		t.Fatalf("failing scanner version = %v", err)
	}
	plain := writeFakeScript(t, dir, "sonar-plain",
		"echo SonarScanner CLI\n",
		"echo SonarScanner CLI\n")
	if version, err := sonarScannerVersion(plain); err != nil || version != "SonarScanner CLI" {
		t.Fatalf("plain scanner version = %q %v", version, err)
	}
}

func TestCSB2SaveSonarConfigBranches(t *testing.T) {
	service, id := openSweepSession(t, t.TempDir(), true)
	if _, err := service.SaveSonarConfig("missing", SonarConfig{}); err == nil {
		t.Fatal("unknown session accepted")
	}
	saved, err := service.SaveSonarConfig(id, SonarConfig{Enabled: false, ServerURL: " https://sonar.example.com/// "})
	if err != nil {
		t.Fatal(err)
	}
	if saved.ServerURL != "https://sonar.example.com" || saved.Sources != "." || saved.Enabled {
		t.Fatalf("disabled config normalized = %+v", saved)
	}
	service.persistence.store = csb2FailStore{}
	if _, err := service.SaveSonarConfig(id, SonarConfig{Enabled: false, ServerURL: "https://sonar.example.com"}); err == nil {
		t.Fatal("persistence failure should be reported")
	}
}

func TestCSB2RunSonarScanBranches(t *testing.T) {
	root := t.TempDir()
	service, id := openSweepSession(t, root, true)
	session, err := service.session(id)
	if err != nil {
		t.Fatal(err)
	}

	service.sonar.setConfig(session.ID, SonarConfig{Enabled: true, ServerURL: "not a url", ProjectKey: "p"})
	if _, err := service.RunSonarScan(context.Background(), id, "tok"); err == nil || !strings.Contains(err.Error(), "invalid SonarQube server URL") {
		t.Fatalf("invalid stored url = %v", err)
	}
	service.sonar.setConfig(session.ID, SonarConfig{Enabled: true, ServerURL: "https://sonar.example.com", ProjectKey: ""})
	if _, err := service.RunSonarScan(context.Background(), id, "tok"); err == nil || !strings.Contains(err.Error(), "project key") {
		t.Fatalf("missing stored key = %v", err)
	}

	if _, err := service.SaveSonarConfig(id, SonarConfig{Enabled: true, ServerURL: "https://sonar.example.com", ProjectKey: "p"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	service.toolsRoot = t.TempDir()
	if _, err := service.RunSonarScan(context.Background(), id, "tok"); err == nil || !strings.Contains(err.Error(), "sonar-scanner") {
		t.Fatalf("missing scanner = %v", err)
	}

	bin := t.TempDir()
	scanner := writeFakeScript(t, bin, "sonar-scanner",
		"if \"%1\"==\"--version\" (echo SonarScanner 5.0.1\n exit /b 0)\necho scan done\n",
		"if [ \"$1\" = \"--version\" ]; then echo SonarScanner 5.0.1; exit 0; fi\necho scan done\n")
	if err := service.ConfigureSonarScanner(id, scanner); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := service.RunSonarScan(ctx, id, "tok"); err == nil || !strings.Contains(err.Error(), "interrupted by timeout") {
		t.Fatalf("cancelled scan = %v", err)
	}

	// Scanner succeeds but the Compute Engine task fails: a warning is reported.
	failingTask := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/ce/task" {
			_, _ = w.Write([]byte(`{"task":{"status":"FAILED","errorMessage":"bad report"}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer failingTask.Close()
	if _, err := service.SaveSonarConfig(id, SonarConfig{Enabled: true, ServerURL: failingTask.URL, ProjectKey: "p", Exclusions: "vendor/**"}); err != nil {
		t.Fatal(err)
	}
	reportScanner := writeFakeScript(t, bin, "sonar-report",
		"if \"%1\"==\"--version\" (echo SonarScanner 5.0.1\n exit /b 0)\nmkdir .scannerwork 2>nul\necho ceTaskId=T1> .scannerwork\\report-task.txt\necho ANALYSIS SUCCESSFUL\n",
		"if [ \"$1\" = \"--version\" ]; then echo SonarScanner 5.0.1; exit 0; fi\n/bin/mkdir -p .scannerwork\necho ceTaskId=T1 > .scannerwork/report-task.txt\necho ANALYSIS SUCCESSFUL\n")
	if err := service.ConfigureSonarScanner(id, reportScanner); err != nil {
		t.Fatal(err)
	}
	result, err := service.RunSonarScan(context.Background(), id, "tok")
	if err != nil {
		t.Fatalf("scan with failing task: %v", err)
	}
	if result.IssueCount != 0 || result.Warning == "" || !strings.Contains(result.Warning, "bad report") || !strings.Contains(result.Output, "ANALYSIS SUCCESSFUL") {
		t.Fatalf("warning result = %+v", result)
	}
}

func TestCSB2SonarFetchAndBaselineErrors(t *testing.T) {
	root := t.TempDir()
	service, id := openSweepSession(t, root, true)
	session, err := service.session(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.SaveSonarConfig(id, SonarConfig{Enabled: true, ServerURL: "https://sonar.example.com", ProjectKey: "p"}); err != nil {
		t.Fatal(err)
	}
	service.sonar.setToken(session.ID, "tok")

	// FetchSonarIssues validation branches with inconsistent stored config.
	service.sonar.setConfig(session.ID, SonarConfig{Enabled: true, ServerURL: "bad", ProjectKey: "p"})
	if _, err := service.FetchSonarIssues(context.Background(), id, ""); err == nil {
		t.Fatal("invalid stored url should fail fetch")
	}
	service.sonar.setConfig(session.ID, SonarConfig{Enabled: true, ServerURL: "https://sonar.example.com", ProjectKey: ""})
	if _, err := service.FetchSonarIssues(context.Background(), id, ""); err == nil {
		t.Fatal("missing key should fail fetch")
	}
	service.sonar.setConfig(session.ID, SonarConfig{Enabled: true, ServerURL: "https://sonar.example.com", ProjectKey: "p"})

	// Fetch error when server returns HTTP 500.
	server500 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("boom line\nsecond line"))
	}))
	defer server500.Close()
	service.sonar.setConfig(session.ID, SonarConfig{Enabled: true, ServerURL: server500.URL, ProjectKey: "p"})
	if _, err := service.FetchSonarIssues(context.Background(), id, ""); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("500 fetch = %v", err)
	}
	if _, err := service.SaveSonarBaseline(context.Background(), id, ""); err == nil {
		t.Fatal("baseline fetch error should surface")
	}

	// Invalid JSON body.
	serverBadJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{not json"))
	}))
	defer serverBadJSON.Close()
	service.sonar.setConfig(session.ID, SonarConfig{Enabled: true, ServerURL: serverBadJSON.URL, ProjectKey: "p"})
	if _, err := service.FetchSonarIssues(context.Background(), id, ""); err == nil || !strings.Contains(err.Error(), "invalid Web API response") {
		t.Fatalf("bad JSON fetch = %v", err)
	}

	// SaveSonarBaseline validation branches.
	service.sonar.setConfig(session.ID, SonarConfig{Enabled: true, ServerURL: "bad", ProjectKey: "p"})
	if _, err := service.SaveSonarBaseline(context.Background(), id, ""); err == nil {
		t.Fatal("baseline invalid url should fail")
	}
	service.sonar.setConfig(session.ID, SonarConfig{Enabled: true, ServerURL: "https://sonar.example.com", ProjectKey: ""})
	if _, err := service.SaveSonarBaseline(context.Background(), id, ""); err == nil {
		t.Fatal("baseline missing key should fail")
	}

	if _, err := service.fetchSonarIssues(context.Background(), session, SonarConfig{ServerURL: "bad"}, "tok"); err == nil {
		t.Fatal("fetch invalid url should fail")
	}
	previous := netpolicy.Current()
	if _, err := netpolicy.Save(netpolicy.Settings{Offline: true}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = netpolicy.Save(previous) })
	if _, err := service.fetchSonarIssues(context.Background(), session, SonarConfig{ServerURL: "https://sonar.example.com", ProjectKey: "p"}, "tok"); err == nil {
		t.Fatal("offline fetch should fail")
	}
	if err := service.waitSonarTask(context.Background(), root, "https://sonar.example.com", "tok"); err != nil {
		t.Fatalf("missing report task should be ignored: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".scannerwork"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".scannerwork", "report-task.txt"), []byte("ceTaskId=T1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := service.waitSonarTask(context.Background(), root, "https://sonar.example.com", "tok"); err == nil {
		t.Fatal("offline task wait should fail")
	}
	if _, err := netpolicy.Save(previous); err != nil {
		t.Fatal(err)
	}

	// Connection refused is reported by both fetch and task polling.
	closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := closed.URL
	closed.Close()
	service.sonar.setConfig(session.ID, SonarConfig{Enabled: true, ServerURL: closedURL, ProjectKey: "p"})
	if _, err := service.fetchSonarIssues(context.Background(), session, SonarConfig{ServerURL: closedURL, ProjectKey: "p"}, "tok"); err == nil || !strings.Contains(err.Error(), "Web API") {
		t.Fatalf("closed fetch = %v", err)
	}
	if err := service.waitSonarTask(context.Background(), root, closedURL, "tok"); err == nil || !strings.Contains(err.Error(), "unreadable") {
		t.Fatalf("closed task = %v", err)
	}
}

func TestCSB2SonarFetchPagingSortAndTruncate(t *testing.T) {
	root := t.TempDir()
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session := testSession(root)

	paged := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/issues/search" {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Query().Get("p") {
		case "1":
			_, _ = w.Write([]byte(`{"paging":{"pageSize":1,"total":2},"issues":[{"key":"k1","rule":"r1","severity":"MAJOR","type":"BUG","component":"p:a.go","line":5,"message":"late"}]}`))
		case "2":
			_, _ = w.Write([]byte(`{"paging":{"pageSize":1,"total":2},"issues":[{"key":"k2","rule":"r2","severity":"MINOR","type":"CODE_SMELL","component":"p:a.go","line":2,"message":"early"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer paged.Close()
	issues, err := service.fetchSonarIssues(context.Background(), session, SonarConfig{ServerURL: paged.URL, ProjectKey: "p"}, "tok")
	if err != nil {
		t.Fatalf("paged fetch: %v", err)
	}
	if len(issues) != 2 || issues[0].Line != 2 || issues[1].Line != 5 || issues[0].Key != "k2" {
		t.Fatalf("sorted paged issues = %+v", issues)
	}

	var builder strings.Builder
	builder.WriteString(`{"total":1,"ps":500,"issues":[`)
	for i := range sonarMaxIssues + 1 {
		if i > 0 {
			builder.WriteString(",")
		}
		fmt.Fprintf(&builder, `{"key":"k%d","rule":"r","component":"p:a.go","line":1,"message":"m"}`, i)
	}
	builder.WriteString(`]}`)
	payload := builder.String()
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(payload))
	}))
	defer big.Close()
	issues, err = service.fetchSonarIssues(context.Background(), session, SonarConfig{ServerURL: big.URL, ProjectKey: "p"}, "tok")
	if err != nil || len(issues) != sonarMaxIssues {
		t.Fatalf("truncated issues = %d, %v", len(issues), err)
	}
}

func TestCSB2WaitSonarTaskBranches(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".scannerwork"), 0o755); err != nil {
		t.Fatal(err)
	}
	taskFile := filepath.Join(root, ".scannerwork", "report-task.txt")
	if err := os.WriteFile(taskFile, []byte("projectKey=p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := service.waitSonarTask(context.Background(), root, "http://example.invalid", "tok"); err != nil {
		t.Fatalf("missing task id should return nil: %v", err)
	}
	if err := os.WriteFile(taskFile, []byte("ceTaskId=T1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := service.waitSonarTask(context.Background(), root, "http://[::1", "tok"); err == nil {
		t.Fatal("invalid server URL should error")
	}

	server500 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server500.Close()
	if err := service.waitSonarTask(context.Background(), root, server500.URL, "tok"); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("task 500 = %v", err)
	}

	badJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{broken"))
	}))
	defer badJSON.Close()
	if err := service.waitSonarTask(context.Background(), root, badJSON.URL, "tok"); err == nil || !strings.Contains(err.Error(), "HTTP 200") {
		t.Fatalf("task bad json = %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	inProgress := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"task":{"status":"IN_PROGRESS"}}`))
		time.AfterFunc(150*time.Millisecond, cancel)
	}))
	defer inProgress.Close()
	if err := service.waitSonarTask(ctx, root, inProgress.URL, "tok"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled task wait = %v", err)
	}
}

func TestCSB2SonarIssueFromBranches(t *testing.T) {
	root := t.TempDir()
	item := sonarIssueItem{
		Key: "k", Rule: "r", Severity: "MAJOR", Type: "BUG",
		Component: "internal/a.go", Line: 3, Message: "msg",
		Impacts: []sonarImpact{{SoftwareQuality: "SECURITY", Severity: "HIGH"}},
	}
	issue := sonarIssueFrom(root, item)
	if issue.File != "internal/a.go" || issue.Severity != "MAJOR" || issue.Type != "BUG" {
		t.Fatalf("issue = %+v", issue)
	}
	item.Component = "p:dir/b.go"
	item.Severity, item.Type = "", ""
	item.Impacts = []sonarImpact{{SoftwareQuality: "MAINTAINABILITY", Severity: "LOW"}}
	issue = sonarIssueFrom(root, item)
	if issue.File != "dir/b.go" || issue.Severity != "LOW" || issue.Type != "MAINTAINABILITY" {
		t.Fatalf("mapped issue = %+v", issue)
	}
}
