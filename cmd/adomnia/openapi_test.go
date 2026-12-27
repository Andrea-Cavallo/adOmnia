package main

import (
	"bytes"
	jsonv1 "encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/collectionfs"
	"github.com/Andrea-Cavallo/adOmnia/internal/oassync"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

type openAPICLIFixture struct {
	root    string
	dir     string
	current string
}

func openAPICLISpec(description string, includeOwners bool) string {
	paths := map[string]any{
		"/pets": map[string]any{"get": map[string]any{"operationId": "listPets", "description": description}},
	}
	if includeOwners {
		paths["/owners"] = map[string]any{"get": map[string]any{"operationId": "listOwners"}}
	}
	data, err := jsonv1.Marshal(map[string]any{"openapi": "3.0.3", "info": map[string]any{"title": "Pets", "version": "1.0.0"}, "paths": paths})
	if err != nil {
		panic(err)
	}
	return string(data)
}

func openAPICLIRequestNode(t *testing.T, id, name, method, path string) collectionfs.Node {
	t.Helper()
	raw, err := jsonv1.Marshal(requestcontract.Request{ID: id, Name: name, Type: "request", Method: method, URL: "{{baseUrl}}/pets", OpenAPIPath: path})
	if err != nil {
		t.Fatal(err)
	}
	return collectionfs.Node{ID: id, Name: name, Type: "request", Raw: raw}
}

func newOpenAPICLIFixture(t *testing.T, base, current string, nodes ...collectionfs.Node) openAPICLIFixture {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "collections", "Pets")
	if len(nodes) == 0 {
		nodes = []collectionfs.Node{openAPICLIRequestNode(t, "linked", "List pets", "GET", "/pets")}
	}
	collection := collectionfs.Collection{ID: "pets", Name: "Pets", OpenAPISpec: base, Children: nodes}
	if err := collectionfs.ExportCollection(dir, collection, collectionfs.ExportOptions{Now: time.Unix(0, 0).UTC(), PreserveSecretValues: true}); err != nil {
		t.Fatalf("ExportCollection: %v", err)
	}
	if err := oassync.WriteLastAppliedSpec(dir, base); err != nil {
		t.Fatalf("WriteLastAppliedSpec: %v", err)
	}
	currentPath := filepath.Join(root, "current.json")
	if err := os.WriteFile(currentPath, []byte(current), 0o600); err != nil {
		t.Fatal(err)
	}
	return openAPICLIFixture{root: root, dir: dir, current: currentPath}
}

func runOpenAPICLIForTest(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run(append([]string{"openapi"}, args...), strings.NewReader(""), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestOpenAPIDispatchDocumentsExitCodes(t *testing.T) {
	code, stdout, _ := runOpenAPICLIForTest("--help")
	if code != 0 || !strings.Contains(stdout, "Exit codes:") || !strings.Contains(stdout, "0") || !strings.Contains(stdout, "1") || !strings.Contains(stdout, "2") {
		t.Fatalf("help code = %d, stdout = %q", code, stdout)
	}
	if code, _, stderr := runOpenAPICLIForTest("check"); code != 2 || !strings.Contains(stderr, "--source") {
		t.Fatalf("missing check arguments code = %d, stderr = %q", code, stderr)
	}
	if code, _, stderr := runOpenAPICLIForTest("unknown"); code != 2 || !strings.Contains(stderr, "unknown command") {
		t.Fatalf("unknown subcommand code = %d, stderr = %q", code, stderr)
	}
}

func TestOpenAPICheckReturnsZeroOneAndTwo(t *testing.T) {
	base := openAPICLISpec("old", false)
	inSync := newOpenAPICLIFixture(t, base, base)
	code, stdout, stderr := runOpenAPICLIForTest("check", inSync.dir, "--workspace", inSync.root, "--spec", inSync.current)
	if code != 0 || !strings.Contains(stdout, "in sync") {
		t.Fatalf("in-sync code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}

	drifted := newOpenAPICLIFixture(t, base, openAPICLISpec("new", true))
	code, stdout, stderr = runOpenAPICLIForTest("check", drifted.dir, "--workspace", drifted.root, "--spec", drifted.current, "--reporter", "json")
	if code != 1 {
		t.Fatalf("drift code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	var report oassync.SpecDiff
	if err := jsonv1.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("JSON report = %q, %v", stdout, err)
	}
	if report.InSync || report.Collection != "Pets" || len(report.Added) != 1 || len(report.Changed) != 1 {
		t.Fatalf("report = %+v", report)
	}

	if err := os.Remove(oassync.LastAppliedSpecPath(inSync.dir)); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runOpenAPICLIForTest("check", inSync.dir, "--workspace", inSync.root, "--spec", inSync.current); code != 2 || !strings.Contains(stderr, "has not been synced yet") {
		t.Fatalf("missing snapshot code = %d, stderr = %q", code, stderr)
	}
	if code, _, stderr := runOpenAPICLIForTest("check", inSync.dir, "--workspace", inSync.root); code != 2 || !strings.Contains(stderr, "--source") {
		t.Fatalf("missing source code = %d, stderr = %q", code, stderr)
	}
}

func TestOpenAPICheckReportsUnlinkedRequestsWithoutChangingSpecExit(t *testing.T) {
	base := openAPICLISpec("same", false)
	fixture := newOpenAPICLIFixture(t, base, base,
		openAPICLIRequestNode(t, "linked", "List pets", "GET", "/pets"),
		openAPICLIRequestNode(t, "orphan", "Orphan", "GET", ""),
	)
	code, stdout, stderr := runOpenAPICLIForTest("check", fixture.dir, "--workspace", fixture.root, "--spec", fixture.current, "--reporter", "json")
	if code != 0 {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	var report oassync.SpecDiff
	if err := jsonv1.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Unlinked) != 1 || report.Unlinked[0] != "Orphan" {
		t.Fatalf("unlinked = %v", report.Unlinked)
	}
}

func TestOpenAPICheckExpandsVariablesAndHeaders(t *testing.T) {
	base := openAPICLISpec("same", false)
	fixture := newOpenAPICLIFixture(t, base, base)
	seen := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		seen <- fmt.Sprintf("%s|%s", request.URL.Path, request.Header.Get("Authorization"))
		_, _ = w.Write([]byte(base))
	}))
	defer server.Close()
	code, stdout, stderr := runOpenAPICLIForTest(
		"check", fixture.dir,
		"--workspace", fixture.root,
		"--source", "{{specURL}}",
		"--var", "specURL="+server.URL+"/spec.json",
		"--header", "Authorization=Bearer {{token}}",
		"--var", "token=cli-secret",
	)
	if code != 0 {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	if got := <-seen; got != "/spec.json|Bearer cli-secret" {
		t.Fatalf("request = %q", got)
	}
}

func TestOpenAPICheckPinFailureIsAnExecutionError(t *testing.T) {
	base := openAPICLISpec("same", false)
	fixture := newOpenAPICLIFixture(t, base, base)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(oassync.SourceVersionHeader, "v2")
		_, _ = w.Write([]byte(base))
	}))
	defer server.Close()
	code, _, stderr := runOpenAPICLIForTest("check", fixture.dir, "--workspace", fixture.root, "--source", server.URL, "--pinned-version", "v1")
	if code != 2 || !strings.Contains(stderr, "does not match") {
		t.Fatalf("pin failure code = %d, stderr = %q", code, stderr)
	}
}
