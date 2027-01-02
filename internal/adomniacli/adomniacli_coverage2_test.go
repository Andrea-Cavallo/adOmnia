package adomniacli

import (
	"bytes"
	"context"
	jsonv1 "encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/collectionfs"
	"github.com/Andrea-Cavallo/adOmnia/internal/oaslint"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func cov2CLIJSON(value any) jsonv1.RawMessage {
	data, _ := jsonv1.Marshal(value)
	return data
}

func cov2CLIKafkaServer(t *testing.T, workspace string, handler func(path string, body []byte) (int, string)) *mcpServer {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		status, response := handler(r.URL.Path, body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	})
	return &mcpServer{mux: mux, workspace: workspace}
}

//nolint:gocyclo // linear list of independent assertions
func TestCov2CLIKafkaToolDispatch(t *testing.T) {
	workspace := t.TempDir()
	var paths []string
	bodies := map[string]string{}
	server := cov2CLIKafkaServer(t, workspace, func(path string, body []byte) (int, string) {
		paths = append(paths, path)
		bodies[path] = string(body)
		switch path {
		case "/kafka/topic-create":
			switch {
			case strings.Contains(string(body), `"topic":"exists"`):
				return http.StatusConflict, "topic already exists"
			case strings.Contains(string(body), `"topic":"fail"`):
				return http.StatusInternalServerError, "broker error"
			default:
				return http.StatusOK, `{"ok":true}`
			}
		case "/kafka/topics":
			return http.StatusOK, `{"topics":["orders"]}`
		case "/kafka/produce":
			return http.StatusOK, `{"ok":true,"partition":1,"offset":7}`
		case "/kafka/loadtest":
			return http.StatusOK, `{"successes":10}`
		case "/kafka/browse":
			return http.StatusOK, `{"messages":[]}`
		}
		return http.StatusNotFound, "missing"
	})

	if _, err := server.callKafkaTool("kafka_topics", jsonv1.RawMessage(`{bad`)); err == nil || !strings.Contains(err.Error(), "invalid arguments") {
		t.Fatalf("invalid args = %v", err)
	}
	if _, err := server.callKafkaTool("kafka_topics", nil); err == nil || !strings.Contains(err.Error(), "brokers are required") {
		t.Fatalf("missing brokers = %v", err)
	}
	if _, err := server.callKafkaTool("kafka_nope", cov2CLIJSON(map[string]any{"brokers": []string{"b:9092"}})); err == nil || !strings.Contains(err.Error(), "unknown tool") {
		t.Fatalf("unknown tool = %v", err)
	}

	// kafka_topics forwards the normalized connection (TLS forced by CA file).
	text, err := server.callKafkaTool("kafka_topics", cov2CLIJSON(map[string]any{
		"brokers": []string{"b1:9092"}, "caFile": "certs/ca.pem", "clientId": "agent",
	}))
	if err != nil || !strings.Contains(text, "orders") {
		t.Fatalf("topics = %q %v", text, err)
	}
	topicsBody := bodies["/kafka/topics"]
	if !strings.Contains(topicsBody, `certs`) || !strings.Contains(topicsBody, `ca.pem`) || !strings.Contains(topicsBody, `"tls":true`) || !strings.Contains(topicsBody, `"clientId":"agent"`) {
		t.Fatalf("topics body = %s", topicsBody)
	}
	_ = workspace

	// kafka_produce validation and success.
	if _, err := server.callKafkaTool("kafka_produce", cov2CLIJSON(map[string]any{"brokers": []string{"b"}, "value": "x"})); err == nil || !strings.Contains(err.Error(), "topic is required") {
		t.Fatalf("produce without topic = %v", err)
	}
	if _, err := server.callKafkaTool("kafka_produce", cov2CLIJSON(map[string]any{"brokers": []string{"b"}, "topic": "t", "value": "x", "partition": "bad"})); err == nil || !strings.Contains(err.Error(), "invalid arguments") {
		t.Fatalf("produce bad partition = %v", err)
	}
	if _, err := server.callKafkaTool("kafka_produce", cov2CLIJSON(map[string]any{"brokers": []string{"b"}, "topic": "t"})); err == nil || !strings.Contains(err.Error(), "value is required") {
		t.Fatalf("produce without value = %v", err)
	}
	text, err = server.callKafkaTool("kafka_produce", cov2CLIJSON(map[string]any{
		"brokers": []string{"b"}, "topic": "orders", "key": "k1", "value": map[string]any{"id": 1}, "headers": map[string]string{"x-trace": "abc"}, "partition": 2,
	}))
	if err != nil || !strings.Contains(text, `"offset":7`) {
		t.Fatalf("produce = %q %v", text, err)
	}
	produceBody := bodies["/kafka/produce"]
	if !strings.Contains(produceBody, `"value":"{\"id\":1}"`) || !strings.Contains(produceBody, `"x-trace":"abc"`) || !strings.Contains(produceBody, `"partition":2`) {
		t.Fatalf("produce body = %s", produceBody)
	}

	// kafka_load_test defaults, clamping and duration mode.
	if _, err := server.callKafkaTool("kafka_load_test", cov2CLIJSON(map[string]any{"brokers": []string{"b"}, "topic": "t"})); err == nil || !strings.Contains(err.Error(), "value is required") {
		t.Fatalf("loadtest without value = %v", err)
	}
	if _, err := server.callKafkaTool("kafka_load_test", cov2CLIJSON(map[string]any{"brokers": []string{"b"}, "topic": "t", "value": "payload"})); err != nil {
		t.Fatalf("loadtest defaults = %v", err)
	}
	loadBody := bodies["/kafka/loadtest"]
	if !strings.Contains(loadBody, `"concurrency":10`) || !strings.Contains(loadBody, `"totalMsgs":1000`) {
		t.Fatalf("loadtest defaults body = %s", loadBody)
	}
	if _, err := server.callKafkaTool("kafka_load_test", cov2CLIJSON(map[string]any{
		"brokers": []string{"b"}, "topic": "t", "value": "payload", "concurrency": 900, "durationS": 3, "totalMsgs": 50, "rampUpMs": 10, "varyField": "id",
	})); err != nil {
		t.Fatalf("loadtest duration = %v", err)
	}
	loadBody = bodies["/kafka/loadtest"]
	if !strings.Contains(loadBody, `"concurrency":200`) || !strings.Contains(loadBody, `"durationS":3`) || !strings.Contains(loadBody, `"totalMsgs":50`) {
		t.Fatalf("loadtest duration body = %s", loadBody)
	}

	// kafka_browse validation and success.
	if _, err := server.callKafkaTool("kafka_browse", cov2CLIJSON(map[string]any{"brokers": []string{"b"}})); err == nil || !strings.Contains(err.Error(), "topic is required") {
		t.Fatalf("browse without topic = %v", err)
	}
	if _, err := server.callKafkaTool("kafka_browse", cov2CLIJSON(map[string]any{
		"brokers": []string{"b"}, "topic": "orders", "follow": true, "maxWait": 4, "maxMsgs": 5, "keyContains": "k", "valueContains": "v", "headerKey": "h", "headerValue": "hv",
	})); err != nil {
		t.Fatalf("browse = %v", err)
	}
	browseBody := bodies["/kafka/browse"]
	if !strings.Contains(browseBody, `"tail":true`) || !strings.Contains(browseBody, `"maxWait":4`) || !strings.Contains(browseBody, `"headerValue":"hv"`) {
		t.Fatalf("browse body = %s", browseBody)
	}

	// kafka_create_topics: created, exists, failed and invalid arguments.
	if _, err := server.callKafkaTool("kafka_create_topics", cov2CLIJSON(map[string]any{"brokers": []string{"b"}, "topics": "bad"})); err == nil || !strings.Contains(err.Error(), "invalid arguments") {
		t.Fatalf("create topics bad arguments = %v", err)
	}
	if _, err := server.callKafkaTool("kafka_create_topics", cov2CLIJSON(map[string]any{"brokers": []string{"b"}})); err == nil || !strings.Contains(err.Error(), "topics are required") {
		t.Fatalf("create topics empty = %v", err)
	}
	text, err = server.callKafkaTool("kafka_create_topics", cov2CLIJSON(map[string]any{
		"brokers": []string{"b"},
		"topics":  []map[string]any{{"name": "new-one", "partitions": 3}, {"name": "exists"}, {"name": "fail"}},
	}))
	if err != nil || !strings.Contains(text, `"status": "created"`) && !strings.Contains(text, `"status":"created"`) {
		t.Fatalf("create topics = %q %v", text, err)
	}
	if !strings.Contains(text, "exists") || !strings.Contains(text, "failed") || !strings.Contains(text, "broker error") {
		t.Fatalf("create topics results = %s", text)
	}
	if len(paths) == 0 {
		t.Fatal("no mock handler call recorded")
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestCov2CLIWriteHelpersAndBranches(t *testing.T) {
	// validateMCPFolder.
	for _, bad := range []string{`a\b`, ".", "..", "a//b", "/a"} {
		if err := validateMCPFolder(bad); err == nil {
			t.Errorf("validateMCPFolder(%q) accepted", bad)
		}
	}
	if err := validateMCPFolder(""); err != nil {
		t.Fatalf("empty folder = %v", err)
	}
	if err := validateMCPFolder("Admin/Users"); err != nil {
		t.Fatalf("valid folder = %v", err)
	}

	// validateMCPRequest.
	base := requestcontract.Request{ID: "r", Method: "GET", URL: "/ok"}
	if err := validateMCPRequest(base); err != nil {
		t.Fatalf("valid request = %v", err)
	}
	base.URL = ""
	if err := validateMCPRequest(base); err == nil || !strings.Contains(err.Error(), "url is required") {
		t.Fatalf("empty url = %v", err)
	}
	base.URL = "relative"
	if err := validateMCPRequest(base); err == nil {
		t.Fatalf("relative url accepted")
	}
	base.URL = "https://example.com/x"
	if err := validateMCPRequest(base); err != nil {
		t.Fatalf("https url = %v", err)
	}
	base.URL = "{{baseUrl}}/x"
	if err := validateMCPRequest(base); err != nil {
		t.Fatalf("variable url = %v", err)
	}
	base.URL = "/ok"
	base.ID = strings.Repeat("x", 257)
	if err := validateMCPRequest(base); err == nil {
		t.Fatal("overlong id accepted")
	}
	base.ID = ""
	if err := validateMCPRequest(base); err == nil {
		t.Fatal("empty id accepted")
	}

	// scriptPatch apply/empty.
	pre, post, tests := "a", "b", "c"
	scripts := scriptPatch{Pre: &pre, Post: &post, Tests: &tests}.apply(requestcontract.Scripts{})
	if scripts.Pre != "a" || scripts.Post != "b" || scripts.Tests != "c" {
		t.Fatalf("scriptPatch apply = %+v", scripts)
	}
	if !(scriptPatch{}).empty() || (scriptPatch{Pre: &pre}).empty() {
		t.Fatal("scriptPatch.empty wrong")
	}
	if scripts := (scriptPatch{Pre: &pre}).apply(requestcontract.Scripts{Post: "keep"}); scripts.Pre != "a" || scripts.Post != "keep" {
		t.Fatalf("scriptPatch partial = %+v", scripts)
	}

	// scanMCPProjectRoutes errors.
	if _, _, err := scanMCPProjectRoutes("  "); err == nil || !strings.Contains(err.Error(), "project is required") {
		t.Fatalf("blank project = %v", err)
	}
	file := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := scanMCPProjectRoutes(file); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("file project = %v", err)
	}
	if _, _, err := scanMCPProjectRoutes(filepath.Join(t.TempDir(), "missing")); err == nil || !strings.Contains(err.Error(), "open project") {
		t.Fatalf("missing project = %v", err)
	}
	// Project with no HTTP routes.
	emptyProject := t.TempDir()
	if err := os.WriteFile(filepath.Join(emptyProject, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// SECURITY(F-4f8f9b4434): the collection write handlers now require the --write
	// gate, so the direct calls below use a server that opted in.
	s := &mcpServer{allowWrite: true}
	if _, err := s.collectionCreateFromCode(emptyProject, filepath.Join(t.TempDir(), "out"), "", ""); err == nil || !strings.Contains(err.Error(), "no HTTP routes") {
		t.Fatalf("create from code no routes = %v", err)
	}

	// loadCollectionForWrite creates a new collection in an empty default folder.
	newFolder := t.TempDir()
	s = &mcpServer{defaultFolder: newFolder}
	folder, collection, created, err := s.loadCollectionForWrite("", "", filepath.Join(t.TempDir(), "myproject"))
	if err != nil || !created || collection.Name != "myproject API" || folder != newFolder {
		t.Fatalf("loadCollectionForWrite new = %q %+v %v %v", folder, collection, created, err)
	}
	// Existing but broken collection.json is refused.
	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, "collection.json"), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.loadCollectionForWrite(broken, "", emptyProject); err == nil || !strings.Contains(err.Error(), "no writable adOmnia collection") {
		t.Fatalf("broken collection.json = %v", err)
	}
	// Empty requested and no default folder falls back to the current directory.
	t.Chdir(t.TempDir())
	s = &mcpServer{allowWrite: true}
	folder, _, created, err = s.loadCollectionForWrite("", "", filepath.Join(t.TempDir(), "proj"))
	if err != nil || !created || filepath.Base(folder) != "." && folder == "" {
		t.Fatalf("loadCollectionForWrite dot = %q %v %v", folder, created, err)
	}

	// collectionUpsertRequest raw validation.
	if _, err := s.collectionUpsertRequest("", "", nil); err == nil || !strings.Contains(err.Error(), "request is required") {
		t.Fatalf("nil request = %v", err)
	}
	if _, err := s.collectionUpsertRequest("", "", jsonv1.RawMessage(`{bad`)); err == nil || !strings.Contains(err.Error(), "invalid request") {
		t.Fatalf("bad request json = %v", err)
	}

	// collectionSetRequestScripts / delete validation.
	if _, err := s.collectionSetRequestScripts("", "  ", scriptPatch{}); err == nil || !strings.Contains(err.Error(), "id is required") {
		t.Fatalf("set scripts empty id = %v", err)
	}
	pre = "x"
	if _, err := s.collectionSetRequestScripts("", "missing", scriptPatch{Pre: &pre}); err == nil {
		t.Fatal("set scripts missing collection must fail")
	}
	if _, err := s.collectionDeleteRequest("", ""); err == nil || !strings.Contains(err.Error(), "id is required") {
		t.Fatalf("delete empty id = %v", err)
	}
	if _, err := s.collectionDeleteRequest(filepath.Join(t.TempDir(), "missing"), "x"); err == nil {
		t.Fatal("delete missing collection must fail")
	}

	// readMCPEnvironments error branches.
	envRoot := t.TempDir()
	if _, err := readMCPEnvironments(envRoot); err != nil {
		t.Fatalf("missing environments dir = %v", err)
	}
	if err := os.WriteFile(filepath.Join(envRoot, "environments"), []byte("not a dir"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _ = readMCPEnvironments(envRoot)
	badRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(badRoot, "environments"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badRoot, "environments", "bad.json"), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readMCPEnvironments(badRoot); err == nil || !strings.Contains(err.Error(), "decode environment bad.json") {
		t.Fatalf("bad environment json = %v", err)
	}
	// Non-json entries and subdirectories are ignored; flat variables are loaded.
	flatRoot := t.TempDir()
	envDir := filepath.Join(flatRoot, "environments")
	if err := os.MkdirAll(filepath.Join(envDir, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(envDir, "readme.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(envDir, "flat.json"), []byte(`{"b":"2","a":"1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(envDir, "badflat.json"), []byte(`[1,2]`), 0o600); err != nil {
		t.Fatal(err)
	}
	// badflat fails when its variables are nil because loadEnvironmentVars cannot decode it as a flat map.
	if _, err := readMCPEnvironments(flatRoot); err == nil {
		t.Fatal("flat list environment must fail")
	}
	if err := os.Remove(filepath.Join(envDir, "badflat.json")); err != nil {
		t.Fatal(err)
	}
	envs, err := readMCPEnvironments(flatRoot)
	if err != nil || len(envs) != 1 || len(envs[0].Variables) != 2 || envs[0].Variables[0].Key != "a" || envs[0].ID == "" {
		t.Fatalf("flat environments = %+v %v", envs, err)
	}

	// Save error while deleting a request (unreadable environment file).
	root := exportTestCollection(t, "{{baseUrl}}", "200")
	if err := os.MkdirAll(filepath.Join(root, "environments"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "environments", "bad.json"), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := collectionfs.ImportCollection(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Children) == 0 {
		t.Fatal("fixture collection has no requests")
	}
	id := firstRequestID(list.Children)
	if id == "" {
		t.Fatal("fixture collection has no request id")
	}
	server := &mcpServer{defaultFolder: root, allowWrite: true}
	if _, err := server.collectionDeleteRequest(root, id); err == nil || !strings.Contains(err.Error(), "decode environment") {
		t.Fatalf("delete with broken environment = %v", err)
	}
	if _, err := server.collectionUpsertRequest(root, "", cov2CLIJSON(map[string]any{
		"id": "new-req", "method": "GET", "url": "/new-ok",
	})); err == nil || !strings.Contains(err.Error(), "decode environment") {
		t.Fatalf("upsert with broken environment = %v", err)
	}
}

func firstRequestID(nodes []collectionfs.Node) string {
	for _, n := range nodes {
		if n.Type == "request" && n.ID != "" {
			return n.ID
		}
		if id := firstRequestID(n.Children); id != "" {
			return id
		}
	}
	return ""
}

func TestCov2CLIRuntimeHelpersExtra(t *testing.T) {
	// Invalid args and workspace errors on status/snapshot/stop.
	server := &mcpServer{allowWrite: true, runtimes: map[string]*osgiRuntimeProcess{}}
	if _, err := server.callRuntimeTool("osgi_runtime", jsonv1.RawMessage(`{bad`)); err == nil {
		t.Fatal("bad runtime args must fail")
	}
	missing := filepath.Join(t.TempDir(), "missing")
	if _, err := server.osgiRuntimeStatus(mcpWorkspaceArgs{Workspace: missing}); err == nil {
		t.Fatal("status missing workspace must fail")
	}
	if _, err := server.osgiRuntimeSnapshot(mcpWorkspaceArgs{Workspace: missing}); err == nil {
		t.Fatal("snapshot missing workspace must fail")
	}
	if _, err := server.osgiRuntimeStop(mcpWorkspaceArgs{Workspace: missing}); err == nil {
		t.Fatal("stop missing workspace must fail")
	}
	if got := markdownCell(" a \\| b\r\nc "); got != "a \\\\\\| b  c" {
		t.Fatalf("markdownCell = %q", got)
	}

	// mcpRuntimeJDK with project home invalid falls through to discovery.
	other := t.TempDir()
	_ = os.MkdirAll(filepath.Join(other, ".adomnia"), 0o755)
	_ = os.WriteFile(filepath.Join(other, ".adomnia", "java.local.json"), []byte(`{"javaHome":"/does/not/exist"}`), 0o644)
	if _, err := mcpRuntimeJDK(other); err != nil && !strings.Contains(err.Error(), "no JDK found") {
		t.Fatalf("mcpRuntimeJDK fallback error = %v", err)
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestCov2CLIRunCommandErrorPaths(t *testing.T) {
	if code := Run(nil, io.Discard, io.Discard); code != 0 {
		t.Fatalf("Run nil = %d", code)
	}
	if code := Run([]string{"unknown"}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("Run unknown = %d", code)
	}
	var out, errOut bytes.Buffer
	if code := Run([]string{"run"}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "usage") {
		t.Fatalf("run without folder = %d %q", code, errOut.String())
	}
	if code := Run([]string{"run", filepath.Join(t.TempDir(), "missing")}, &out, &errOut); code != 2 {
		t.Fatalf("run missing collection = %d", code)
	}

	root := exportTestCollection(t, "{{baseUrl}}", "200")
	if code := Run([]string{"run", root, "--bogus-flag"}, &out, &errOut); code != 2 {
		t.Fatalf("run bad flag = %d", code)
	}
	// Unknown reporter fails when rendering the summary.
	out.Reset()
	errOut.Reset()
	if code := Run([]string{"run", root, "--reporter", "nope"}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "unknown reporter") {
		t.Fatalf("run unknown reporter = %d %q", code, errOut.String())
	}
	// Missing environment fails in loadRunVars.
	out.Reset()
	errOut.Reset()
	if code := Run([]string{"run", root, "--env", "missing"}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "read environment") {
		t.Fatalf("run missing env = %d %q", code, errOut.String())
	}
	// Unwritable report file fails.
	out.Reset()
	errOut.Reset()
	if code := Run([]string{"run", root, "--out", filepath.Join(t.TempDir(), "missing-dir", "out.txt")}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "write report") {
		t.Fatalf("run bad out = %d %q", code, errOut.String())
	}
	// --out writes the report to a file.
	report := filepath.Join(t.TempDir(), "report.json")
	out.Reset()
	errOut.Reset()
	code := Run([]string{"run", root, "--reporter=json", "--out=" + report}, &out, &errOut)
	if code != 0 {
		t.Fatalf("run json out = %d %q", code, errOut.String())
	}
	if data, err := os.ReadFile(report); err != nil || !strings.Contains(string(data), `"collection"`) {
		t.Fatalf("report file = %q %v", data, err)
	}

	// Folder filter that matches nothing yields an empty successful summary.
	out.Reset()
	errOut.Reset()
	if code := Run([]string{"run", root, "--folder", "NoSuchFolder"}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "0 total") {
		t.Fatalf("run empty folder filter = %d %q", code, out.String())
	}

	// Bad .env fails loadRunVars.
	badEnv := t.TempDir()
	if err := os.WriteFile(filepath.Join(badEnv, ".env"), []byte("NOT A PAIR\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadRunVars(badEnv, "", nil); err == nil || !strings.Contains(err.Error(), "decode .env line 1") {
		t.Fatalf("bad .env = %v", err)
	}

	// splitRunArgs handles = forms and stray args.
	flags, folder := splitRunArgs([]string{"--reporter=json", "myfolder", "--unknown", "--env=dev"})
	if folder != "myfolder" || len(flags) != 3 || flags[0] != "--reporter=json" || flags[1] != "--unknown" || flags[2] != "--env=dev" {
		t.Fatalf("splitRunArgs = %v %q", flags, folder)
	}
	// envVarFlags validation.
	flagsMap := envVarFlags{}
	if err := flagsMap.Set("bad"); err == nil {
		t.Fatal("env-var without = must fail")
	}
	if err := flagsMap.Set(" =x"); err == nil {
		t.Fatal("env-var with empty key must fail")
	}
	if err := flagsMap.Set("KEY=VALUE"); err != nil || flagsMap["KEY"] != "VALUE" {
		t.Fatalf("env-var set = %v %v", flagsMap, err)
	}
	if flagsMap.String() != "" {
		t.Fatal("envVarFlags String should be empty")
	}

	// loadEnvironmentVars error and flat/envelope variants.
	envRoot := t.TempDir()
	if envVars, err := loadEnvironmentVars(envRoot, ""); err != nil || len(envVars) != 0 {
		t.Fatalf("empty environment = %v %v", envVars, err)
	}
	if _, err := loadEnvironmentVars(envRoot, "missing"); err == nil {
		t.Fatal("missing environment file must fail")
	}
	_ = os.MkdirAll(filepath.Join(envRoot, "environments"), 0o755)
	_ = os.WriteFile(filepath.Join(envRoot, "environments", "bad.json"), []byte("{bad"), 0o600)
	if _, err := loadEnvironmentVars(envRoot, "bad"); err == nil {
		t.Fatal("invalid environment JSON must fail")
	}
	_ = os.WriteFile(filepath.Join(envRoot, "environments", "envelope.json"), []byte(`{"variables":[{"key":"a","value":"1","enabled":true},{"key":"b","value":"2","enabled":false}]}`), 0o600)
	vars, err := loadEnvironmentVars(envRoot, "envelope")
	if err != nil || vars["a"] != "1" || vars["b"] != "" {
		t.Fatalf("envelope environment = %v %v", vars, err)
	}

	// executeCollection reports an invalid OpenAPI contract as a failed summary.
	summary := executeCollection(collectionfs.Collection{Name: "bad", OpenAPISpec: "{bad"}, collectionRunOptions{})
	if summary.Failed != 1 || len(summary.Results) != 1 || summary.Results[0].Outcome != "failed" {
		t.Fatalf("bad contract summary = %+v", summary)
	}

	// renderSummary errors on unknown reporter.
	if _, err := renderSummary(RunSummary{}, "unknown"); err == nil {
		t.Fatal("renderSummary unknown reporter must fail")
	}
}

func TestCov2CLILintErrorPaths(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := Lint([]string{}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "usage") {
		t.Fatalf("lint no target = %d %q", code, errOut.String())
	}
	if code := Lint([]string{filepath.Join(t.TempDir(), "missing.yaml")}, &out, &errOut); code != 2 {
		t.Fatalf("lint missing target = %d", code)
	}
	// Directory collection without openapiSpec.
	root := exportTestCollection(t, "{{baseUrl}}", "200")
	if code := Lint([]string{root}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "no openapiSpec") {
		t.Fatalf("lint collection without spec = %d %q", code, errOut.String())
	}
	// Bad ruleset path.
	spec := filepath.Join(t.TempDir(), "openapi.yaml")
	if err := os.WriteFile(spec, []byte("openapi: 3.0.0\ninfo:\n  title: t\n  version: 1.0.0\npaths: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := Lint([]string{spec, "--ruleset", filepath.Join(t.TempDir(), "missing.json")}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "ruleset") {
		t.Fatalf("lint missing ruleset = %d %q", code, errOut.String())
	}
	// Unknown reporter.
	if code := Lint([]string{spec, "--reporter", "nope"}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "unknown reporter") {
		t.Fatalf("lint unknown reporter = %d %q", code, errOut.String())
	}
	// Unwritable report path.
	if code := Lint([]string{spec, "--out", filepath.Join(t.TempDir(), "missing-dir", "out.txt")}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "write report") {
		t.Fatalf("lint bad out = %d %q", code, errOut.String())
	}
	// splitLintArgs = forms.
	flags, target := splitLintArgs([]string{"--reporter=json", "file.yaml", "--extra", "--fail-on-warn"})
	if target != "file.yaml" || len(flags) != 3 || flags[0] != "--reporter=json" || flags[1] != "--extra" || flags[2] != "--fail-on-warn" {
		t.Fatalf("splitLintArgs = %v %q", flags, target)
	}
	// lintSpecBytes falls back by content, hasWarnings false/true.
	if _, err := lintSpecBytes([]byte(`{"openapi":"3.0.0","info":{"title":"t","version":"1"},"paths":{}}`), "spec.txt", oaslint.Options{}); err != nil {
		t.Fatalf("lintSpecBytes json content = %v", err)
	}
	if hasWarnings(nil) {
		t.Fatal("no findings should have no warnings")
	}
	_ = errors.New
	_ = context.Background()
	_ = jsonv1.RawMessage(nil)
	_ = requestcontract.Request{}
}
