package storage

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// openTestStore opens a fresh bbolt file in a temp directory and closes it when the test ends.
func openTestStore(t *testing.T) {
	t.Helper()
	if DB() != nil {
		Close()
	}
	if err := Open(t.TempDir()); err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() {
		Close()
		db = nil
	})
}

// serve sends one request through the registered mux, as the app's local server does.
func serve(t *testing.T, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	RegisterHandlers(mux)
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(method, target, strings.NewReader(body)))
	return recorder
}

func decodeBody(t *testing.T, recorder *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &out); err != nil {
		t.Fatalf("response is not JSON (%d): %q: %v", recorder.Code, recorder.Body.String(), err)
	}
	return out
}

func TestDataDirFollowsOpenedDirectory(t *testing.T) {
	dir := t.TempDir()
	if DB() != nil {
		Close()
	}
	if err := Open(dir); err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() { Close(); db = nil })
	if got, want := DataDir(), filepath.Join(dir, "adomnia"); got != want {
		t.Fatalf("DataDir() = %q, want %q", got, want)
	}
	if DB() == nil {
		t.Fatal("DB() is nil after Open")
	}
}

func TestOpenFailsWhenDataDirectoryIsAFile(t *testing.T) {
	dir := t.TempDir()
	// A file where the "adomnia" directory should be makes MkdirAll fail.
	if err := writeFile(filepath.Join(dir, "adomnia"), "x"); err != nil {
		t.Fatal(err)
	}
	if DB() != nil {
		Close()
	}
	t.Cleanup(func() { baseDir = "" })
	if err := Open(dir); err == nil {
		Close()
		t.Fatal("Open() succeeded with a file in place of the data directory")
	}
}

func TestStoreDirFallsBackToUserConfigDir(t *testing.T) {
	previous := baseDir
	baseDir = ""
	t.Cleanup(func() { baseDir = previous })
	if got := storeDir(); filepath.Base(got) != "adomnia" {
		t.Fatalf("storeDir() = %q, want a path ending in adomnia", got)
	}
}

func TestGetManyReturnsValuesAndNilForMissingKeys(t *testing.T) {
	openTestStore(t)
	if err := Put("tabs", "a", []byte("1")); err != nil {
		t.Fatal(err)
	}
	present := Key{Bucket: "tabs", Item: "a"}
	missing := Key{Bucket: "history", Item: "none"}
	values, err := GetMany([]Key{present, missing})
	if err != nil {
		t.Fatalf("GetMany() error = %v", err)
	}
	if string(values[present]) != "1" {
		t.Fatalf("values[present] = %q", values[present])
	}
	if got, ok := values[missing]; !ok || got != nil {
		t.Fatalf("values[missing] = %v (present %v), want explicit nil", got, ok)
	}

	if _, err := GetMany([]Key{present, {Bucket: "nope", Item: "x"}}); err == nil {
		t.Fatal("GetMany() accepted an unknown bucket")
	}
}

func TestGetManyWithoutOpenStoreFails(t *testing.T) {
	if DB() != nil {
		Close()
	}
	db = nil
	if _, err := GetMany([]Key{{Bucket: "tabs", Item: "a"}}); err == nil {
		t.Fatal("GetMany() succeeded with no open store")
	}
}

func TestDeleteRemovesKeyAndRejectsUnknownBucket(t *testing.T) {
	openTestStore(t)
	if err := Put("history", "k", []byte("v")); err != nil {
		t.Fatal(err)
	}
	if err := Delete("history", "k"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if got, _ := Get("history", "k"); got != nil {
		t.Fatalf("value still present after Delete: %q", got)
	}
	if err := Delete("", "k"); err == nil {
		t.Fatal("Delete() accepted an empty bucket")
	}
	if _, err := List("nope", ""); err == nil {
		t.Fatal("List() accepted an unknown bucket")
	}
}

func TestStorageStatusReportsKeyCountsAndClosedStore(t *testing.T) {
	openTestStore(t)
	for _, key := range []string{"a", "b"} {
		if err := Put("mock", key, []byte("{}")); err != nil {
			t.Fatal(err)
		}
	}
	out := decodeBody(t, serve(t, http.MethodGet, "/storage/status", ""))
	if out["ok"] != true || out["mock_keys"] != float64(2) || out["proxy_keys"] != float64(0) {
		t.Fatalf("status = %v", out)
	}
	if size, ok := out["fileSize"].(float64); !ok || size <= 0 {
		t.Fatalf("fileSize = %v", out["fileSize"])
	}

	Close()
	db = nil
	closed := storeStats()
	if closed["ok"] != false || closed["error"] != "db not open" {
		t.Fatalf("stats with closed store = %v", closed)
	}
}

func TestStorageGetPutDeleteListHandlers(t *testing.T) {
	openTestStore(t)

	put := serve(t, http.MethodPost, "/storage/put?bucket=flows&key=f1", `{"name":"login"}`)
	if put.Code != http.StatusOK || put.Body.String() != `{"ok":true}` {
		t.Fatalf("put = %d %q", put.Code, put.Body.String())
	}
	got := serve(t, http.MethodGet, "/storage/get?bucket=flows&key=f1", "")
	if got.Code != http.StatusOK || got.Body.String() != `{"name":"login"}` {
		t.Fatalf("get = %d %q", got.Code, got.Body.String())
	}
	if ct := got.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("get content type = %q", ct)
	}

	list := decodeBody(t, serve(t, http.MethodGet, "/storage/list?bucket=flows&prefix=f", ""))
	if list["count"] != float64(1) || list["prefix"] != "f" {
		t.Fatalf("list = %v", list)
	}

	del := serve(t, http.MethodPost, "/storage/delete?bucket=flows&key=f1", "")
	if del.Code != http.StatusOK {
		t.Fatalf("delete = %d %q", del.Code, del.Body.String())
	}
	missing := serve(t, http.MethodGet, "/storage/get?bucket=flows&key=f1", "")
	if missing.Code != http.StatusNotFound || missing.Body.String() != "null" {
		t.Fatalf("get after delete = %d %q", missing.Code, missing.Body.String())
	}
	empty := decodeBody(t, serve(t, http.MethodGet, "/storage/list?bucket=flows", ""))
	if keys, ok := empty["keys"].([]any); !ok || len(keys) != 0 {
		t.Fatalf("empty list keys = %v, want []", empty["keys"])
	}
}

func TestStorageHandlersRejectBadRequests(t *testing.T) {
	openTestStore(t)
	cases := []struct {
		name   string
		method string
		target string
		body   string
		status int
	}{
		{"get without key", http.MethodGet, "/storage/get?bucket=flows", "", http.StatusBadRequest},
		{"get unknown bucket", http.MethodGet, "/storage/get?bucket=typo&key=a", "", http.StatusBadRequest},
		{"put without bucket", http.MethodPost, "/storage/put?key=a", "{}", http.StatusBadRequest},
		{"put unknown bucket", http.MethodPost, "/storage/put?bucket=typo&key=a", "{}", http.StatusBadRequest},
		{"delete without key", http.MethodPost, "/storage/delete?bucket=flows", "", http.StatusBadRequest},
		{"delete unknown bucket", http.MethodPost, "/storage/delete?bucket=typo&key=a", "", http.StatusBadRequest},
		{"list without bucket", http.MethodGet, "/storage/list", "", http.StatusBadRequest},
		{"list unknown bucket", http.MethodGet, "/storage/list?bucket=typo", "", http.StatusBadRequest},
		{"migrate GET", http.MethodGet, "/storage/migrate", "", http.StatusMethodNotAllowed},
		{"migrate bad JSON", http.MethodPost, "/storage/migrate", "{", http.StatusBadRequest},
		{"export unknown bucket", http.MethodGet, "/storage/export?bucket=typo", "", http.StatusBadRequest},
		{"import GET", http.MethodGet, "/storage/import?bucket=flows", "", http.StatusMethodNotAllowed},
		{"import unknown bucket", http.MethodPost, "/storage/import?bucket=typo", "{}", http.StatusBadRequest},
		{"import bad JSON", http.MethodPost, "/storage/import?bucket=flows", "[1]", http.StatusBadRequest},
		{"restore GET", http.MethodGet, "/storage/restore", "", http.StatusMethodNotAllowed},
		{"restore bad JSON", http.MethodPost, "/storage/restore", "nope", http.StatusBadRequest},
		{"search without q", http.MethodGet, "/storage/search", "", http.StatusBadRequest},
		{"search unknown bucket", http.MethodGet, "/storage/search?q=x&bucket=typo", "", http.StatusBadRequest},
		{"workspace save GET", http.MethodGet, "/workspace/save", "", http.StatusMethodNotAllowed},
		{"workspace save bad JSON", http.MethodPost, "/workspace/save", "{", http.StatusBadRequest},
		{"workspace save no name", http.MethodPost, "/workspace/save", `{"state":"{}"}`, http.StatusBadRequest},
		{"workspace delete no name", http.MethodPost, "/workspace/delete", "", http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := serve(t, tc.method, tc.target, tc.body); got.Code != tc.status {
				t.Fatalf("status = %d, want %d (%q)", got.Code, tc.status, got.Body.String())
			}
		})
	}
}

func TestStorageMigrateHandlerWritesLegacyValues(t *testing.T) {
	openTestStore(t)
	body := `{"workspace":"{\"tabs\":[]}","settings":"{\"theme\":\"dark\"}","mock":"{\"port\":1}"}`
	if out := decodeBody(t, serve(t, http.MethodPost, "/storage/migrate", body)); out["ok"] != true {
		t.Fatalf("migrate = %v", out)
	}
	if got, _ := Get("mock", "config"); string(got) != `{"port":1}` {
		t.Fatalf("mock config = %q", got)
	}
}

func TestStorageImportThenExportRoundTrip(t *testing.T) {
	openTestStore(t)
	imported := decodeBody(t, serve(t, http.MethodPost, "/storage/import?bucket=environments",
		`{"dev":{"url":"http://localhost"},"prod":{"token":"plain"}}`))
	if imported["imported"] != float64(2) {
		t.Fatalf("import = %v", imported)
	}
	if got, _ := Get("environments", "dev"); string(got) != `{"url":"http://localhost"}` {
		t.Fatalf("imported dev = %q", got)
	}
	exported := decodeBody(t, serve(t, http.MethodGet, "/storage/export?bucket=environments", ""))
	if !strings.Contains(exported["prod"].(string), redactedSecret) {
		t.Fatalf("export did not redact the token: %v", exported)
	}
}

func TestStorageRestoreSkipsUnknownBucketsAndMalformedKeys(t *testing.T) {
	openTestStore(t)
	snapshot := `{"collections/tree":"[1]","typo/x":"lost","noslash":"lost","hosts/dev":"{}"}`
	out := decodeBody(t, serve(t, http.MethodPost, "/storage/restore", snapshot))
	if out["restored"] != float64(2) {
		t.Fatalf("restore = %v, want 2 restored", out)
	}
	if got, _ := Get("collections", "tree"); string(got) != "[1]" {
		t.Fatalf("restored tree = %q", got)
	}
}

func TestStorageHandlersReportUnavailableStore(t *testing.T) {
	if DB() != nil {
		Close()
	}
	db = nil
	for _, tc := range []struct{ method, target, body string }{
		{http.MethodGet, "/storage/snapshot", ""},
		{http.MethodPost, "/storage/restore", "{}"},
		{http.MethodGet, "/storage/search?q=x", ""},
	} {
		if got := serve(t, tc.method, tc.target, tc.body); got.Code != http.StatusInternalServerError {
			t.Fatalf("%s %s status = %d, want 500", tc.method, tc.target, got.Code)
		}
	}
}

func TestStorageSearchMatchesKeysAndValuesCaseInsensitively(t *testing.T) {
	openTestStore(t)
	long := `"` + strings.Repeat("a", 250) + ` Needle"`
	if err := Put("history", "needle-key", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := Put("proxy", "other", []byte(long)); err != nil {
		t.Fatal(err)
	}
	if err := Put("proxy", "unrelated", []byte("nothing")); err != nil {
		t.Fatal(err)
	}

	all := decodeBody(t, serve(t, http.MethodGet, "/storage/search?q=NEEDLE", ""))
	if all["count"] != float64(2) || all["q"] != "needle" {
		t.Fatalf("search all = %v", all)
	}
	for _, raw := range all["results"].([]any) {
		hit := raw.(map[string]any)
		if hit["bucket"] == "proxy" && !strings.HasSuffix(hit["value"].(string), "...") {
			t.Fatalf("long value not truncated: %v", hit["value"])
		}
	}

	scoped := decodeBody(t, serve(t, http.MethodGet, "/storage/search?q=needle&bucket=history", ""))
	if scoped["count"] != float64(1) {
		t.Fatalf("search scoped = %v", scoped)
	}
}

func TestStorageSearchStopsAtFiftyResults(t *testing.T) {
	openTestStore(t)
	for i := range 60 {
		if err := Put("history", "hit-"+strings.Repeat("x", i), []byte("v")); err != nil {
			t.Fatal(err)
		}
	}
	out := decodeBody(t, serve(t, http.MethodGet, "/storage/search?q=hit", ""))
	if out["count"] != float64(50) {
		t.Fatalf("count = %v, want 50", out["count"])
	}
}

func TestWorkspaceSaveListLoadDelete(t *testing.T) {
	openTestStore(t)

	// Empty store: list is empty and load falls back to "{}".
	if out := decodeBody(t, serve(t, http.MethodGet, "/workspace/list", "")); out["count"] != float64(0) {
		t.Fatalf("initial list = %v", out)
	}
	if got := serve(t, http.MethodGet, "/workspace/load", ""); got.Body.String() != "{}" {
		t.Fatalf("initial load = %q", got.Body.String())
	}

	state := `{"openTabs":[{"id":"1"},{"id":"2"}]}`
	reqBody, _ := json.Marshal(map[string]string{"name": "alpha", "state": state})
	saved := decodeBody(t, serve(t, http.MethodPost, "/workspace/save", string(reqBody)))
	if saved["ok"] != true || saved["tabs"] != float64(2) {
		t.Fatalf("save = %v", saved)
	}
	first, _ := Get("workspace", "ws/alpha")
	var firstMeta WorkspaceMeta
	if err := json.Unmarshal(first, &firstMeta); err != nil {
		t.Fatal(err)
	}

	// Saving again keeps the original creation time.
	reqBody, _ = json.Marshal(map[string]string{"name": "alpha", "state": `not json`})
	if out := decodeBody(t, serve(t, http.MethodPost, "/workspace/save", string(reqBody))); out["tabs"] != float64(0) {
		t.Fatalf("second save = %v", out)
	}
	second, _ := Get("workspace", "ws/alpha")
	var secondMeta WorkspaceMeta
	if err := json.Unmarshal(second, &secondMeta); err != nil {
		t.Fatal(err)
	}
	if secondMeta.CreatedAt != firstMeta.CreatedAt {
		t.Fatalf("createdAt changed: %q -> %q", firstMeta.CreatedAt, secondMeta.CreatedAt)
	}

	listed := decodeBody(t, serve(t, http.MethodGet, "/workspace/list", ""))
	workspaces := listed["workspaces"].([]any)
	if len(workspaces) != 1 || workspaces[0].(map[string]any)["id"] != "alpha" {
		t.Fatalf("list = %v", listed)
	}

	if got := serve(t, http.MethodGet, "/workspace/load?name=alpha", ""); got.Body.String() != "not json" {
		t.Fatalf("load named = %q", got.Body.String())
	}
	// Unknown name falls back to the current v2 state.
	if got := serve(t, http.MethodGet, "/workspace/load?name=missing", ""); got.Body.String() != "not json" {
		t.Fatalf("load fallback = %q", got.Body.String())
	}

	if out := decodeBody(t, serve(t, http.MethodPost, "/workspace/delete?name=alpha", "")); out["ok"] != true {
		t.Fatalf("delete = %v", out)
	}
	if got, _ := Get("workspace", "ws/alpha"); got != nil {
		t.Fatalf("meta still present: %q", got)
	}
	if got, _ := Get("workspace", "ws-state/alpha"); got != nil {
		t.Fatalf("state still present: %q", got)
	}
}

func TestWorkspaceListSkipsCorruptMetadata(t *testing.T) {
	openTestStore(t)
	if err := Put("workspace", "ws/bad", []byte("not json")); err != nil {
		t.Fatal(err)
	}
	if err := Put("workspace", "ws/good", []byte(`{"name":"good"}`)); err != nil {
		t.Fatal(err)
	}
	listed := decodeBody(t, serve(t, http.MethodGet, "/workspace/list", ""))
	if listed["count"] != float64(1) {
		t.Fatalf("list = %v, want only the valid workspace", listed)
	}
}

func TestStoreJSONPutRejectsUnmarshalableValue(t *testing.T) {
	openTestStore(t)
	if err := storeJSONPut("workspace", "bad", make(chan int)); err == nil {
		t.Fatal("storeJSONPut accepted a channel")
	}
	if err := storeJSONPut("workspace", "good", map[string]int{"a": 1}); err != nil {
		t.Fatalf("storeJSONPut() error = %v", err)
	}
	if got, _ := Get("workspace", "good"); string(got) != `{"a":1}` {
		t.Fatalf("stored = %q", got)
	}
}

func writeFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o600)
}

func TestRedactionHandlesDSNsAndNonJSONValues(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		leak string
	}{
		{"url with user", `{"url":"postgres://admin:pw@db:5432/x"}`, "admin:pw"},
		{"mysql dsn", `{"dsn":"root:secret@tcp(localhost:3306)/app"}`, "secret"},
		{"plain non-JSON secret", "user:pass@host", ""},
		{"header secret", `[{"key":"Authorization","value":"Bearer abc"}]`, "Bearer abc"},
		{"typed secret", `{"type":"secret","value":"hunter2"}`, "hunter2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := RedactValueForExport([]byte(tc.raw))
			if tc.leak != "" && strings.Contains(got, tc.leak) {
				t.Fatalf("redacted %q still contains %q: %s", tc.raw, tc.leak, got)
			}
		})
	}
	if got := RedactValueForExport([]byte(`{"url":"https://example.com/x"}`)); !strings.Contains(got, "example.com") {
		t.Fatalf("plain URL redacted: %s", got)
	}
	if !hasEmbeddedCredentials("https://user@example.com") {
		t.Fatal("username-only URL not detected")
	}
	if hasEmbeddedCredentials("https://example.com") {
		t.Fatal("URL without user flagged")
	}
}
