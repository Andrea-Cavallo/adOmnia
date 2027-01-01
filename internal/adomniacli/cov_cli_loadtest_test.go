package adomniacli

import (
	jsonv1 "encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/collectionresolve"
	"github.com/Andrea-Cavallo/adOmnia/internal/loadtest"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func TestCovCLILoadTestPreparedSettingsDefaultsPresetsAndOverrides(t *testing.T) {
	workload, gates, err := preparedSettings("", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if workload.VUs != 10 || workload.DurationS != 30 || gates == nil || gates.MaxP95Ms != 1000 || gates.MaxErrorPct == nil || *gates.MaxErrorPct != 1 {
		t.Fatalf("defaults = %+v, %+v", workload, gates)
	}

	workload, gates, err = preparedSettings("smoke", jsonv1.RawMessage("null"), jsonv1.RawMessage("null"))
	if err != nil {
		t.Fatal(err)
	}
	preset, err := loadtest.PresetByID("smoke")
	if err != nil {
		t.Fatal(err)
	}
	if workload.VUs != preset.Workload.VUs || workload.Iterations != preset.Workload.Iterations || !reflect.DeepEqual(gates, preset.Gates) {
		t.Fatalf("preset settings = %+v, %+v; want %+v, %+v", workload, gates, preset.Workload, preset.Gates)
	}

	workload, gates, err = preparedSettings("smoke",
		jsonv1.RawMessage(`{"executor":"arrival-rate","rps":5,"durationS":2,"maxVUs":7}`),
		jsonv1.RawMessage(`{"minRps":3,"abortOnFail":true}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	if workload.Executor != loadtest.ExecutorArrivalRate || workload.RPS != 5 || workload.DurationS != 2 || workload.MaxVUs != 7 || workload.VUs != 0 || workload.Iterations != 0 {
		t.Fatalf("workload override was merged instead of replaced: %+v", workload)
	}
	if gates == nil || gates.MinRPS != 3 || !gates.AbortOnFail || gates.MaxP95Ms != 0 || gates.MaxErrorPct != nil {
		t.Fatalf("gates override was merged instead of replaced: %+v", gates)
	}
}

func TestCovCLILoadTestPreparedSettingsRejectsInvalidJSON(t *testing.T) {
	for _, test := range []struct {
		name     string
		preset   string
		workload jsonv1.RawMessage
		gates    jsonv1.RawMessage
		want     string
	}{
		{name: "unknown preset", preset: "marathon", want: "unknown preset"},
		{name: "malformed workload", workload: jsonv1.RawMessage(`{"vus":`), want: "invalid workload"},
		{name: "wrong workload type", workload: jsonv1.RawMessage(`{"vus":"many"}`), want: "invalid workload"},
		{name: "malformed gates", gates: jsonv1.RawMessage(`{"maxP95Ms":`), want: "invalid gates"},
		{name: "wrong gates type", gates: jsonv1.RawMessage(`{"minRps":"fast"}`), want: "invalid gates"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, _, err := preparedSettings(test.preset, test.workload, test.gates); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want it to contain %q", err, test.want)
			}
		})
	}
}

func TestCovCLILoadTestSelectsOnlyMatchingHTTPRequests(t *testing.T) {
	resolved := []collectionresolve.ResolvedRequest{
		{Request: requestcontract.Request{ID: "get", Method: "get"}, FolderPath: []string{"Shop", "shop-id", "Admin", "admin-id"}},
		{Request: requestcontract.Request{ID: "post", Method: "POST"}, FolderPath: []string{"Shop", "shop-id", "Public", "public-id"}},
		{Request: requestcontract.Request{ID: "ws", Method: "ws"}, FolderPath: []string{"Shop", "shop-id", "Admin", "admin-id"}},
		{Request: requestcontract.Request{ID: "grpc", Method: "GRPC"}},
		{Request: requestcontract.Request{ID: "other", Method: "GET"}, FolderPath: []string{"Other", "other-id"}},
	}
	for _, test := range []struct {
		name   string
		folder string
		ids    []string
		want   []string
	}{
		{name: "all HTTP requests", want: []string{"get", "post", "other"}},
		{name: "IDs still exclude non HTTP", ids: []string{"post", "ws", "missing"}, want: []string{"post"}},
		{name: "only a non HTTP ID", ids: []string{"ws"}, want: []string{}},
		{name: "folder name ignores case and slashes", folder: "/shop/", want: []string{"get", "post"}},
		{name: "nested folder last name", folder: "admin", want: []string{"get"}},
		{name: "folder and ID combine", folder: "Shop", ids: []string{"post"}, want: []string{"post"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			selected := selectLoadTestRequests(resolved, test.folder, test.ids)
			got := make([]string, 0, len(selected))
			for _, request := range selected {
				got = append(got, request.Request.ID)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("selected IDs = %v, want %v", got, test.want)
			}
		})
	}
}

func TestCovCLILoadTestFolderMatchesPathPrefixAndSegment(t *testing.T) {
	for _, test := range []struct {
		path  string
		want  string
		match bool
	}{
		{path: "Shop/Admin", want: "shop/admin", match: true},
		{path: "Shop/Admin", want: "shop", match: true},
		{path: "Shop/Admin", want: "ADMIN", match: true},
		{path: "Shop/Admin", want: "Shopper", match: false},
		{path: "Shop/Admin", want: "Missing", match: false},
		{path: "Shop", want: "", match: false},
	} {
		if got := folderMatches(test.path, test.want); got != test.match {
			t.Errorf("folderMatches(%q, %q) = %v, want %v", test.path, test.want, got, test.match)
		}
	}
}

func TestCovCLILoadTestScenarioNamesAreStableAndBounded(t *testing.T) {
	seen := map[string]int{}
	for _, test := range []struct {
		request requestcontract.Request
		want    string
	}{
		{request: requestcontract.Request{Name: "  Hello  "}, want: "Hello"},
		{request: requestcontract.Request{Name: "hello"}, want: "hello (2)"},
		{request: requestcontract.Request{Name: "HELLO"}, want: "HELLO (3)"},
		{request: requestcontract.Request{Method: "get", URL: "/health"}, want: "GET /health"},
		{request: requestcontract.Request{Name: strings.Repeat("x", 81)}, want: strings.Repeat("x", 70)},
		{request: requestcontract.Request{Name: strings.Repeat("x", 81)}, want: strings.Repeat("x", 70) + " (2)"},
	} {
		if got := uniqueScenarioName(test.request, seen); got != test.want {
			t.Errorf("uniqueScenarioName(%+v) = %q, want %q", test.request, got, test.want)
		}
	}
}

func TestCovCLILoadTestPrepareKeepsVariablesAndReportsFileErrors(t *testing.T) {
	folder := t.TempDir()
	requests := []collectionresolve.ResolvedRequest{
		{Request: requestcontract.Request{ID: "ok", Name: "Health", Method: "get", URL: "{{base}}/health"}},
		{Request: requestcontract.Request{ID: "bad", Name: "..", Method: "GET", URL: "/bad"}},
	}
	prepared := prepareLoadTests(folder, requests, defaultPreparedWorkload, nil)
	if prepared.Prepared != 1 || len(prepared.Files) != 2 || prepared.Folder != filepath.Join(folder, filepath.FromSlash(loadtest.ScenarioDir)) || prepared.Next == "" {
		t.Fatalf("prepared = %+v", prepared)
	}
	if prepared.Files[0].Method != "GET" || prepared.Files[0].Path == "" || prepared.Files[0].Error != "" {
		t.Fatalf("valid file = %+v", prepared.Files[0])
	}
	if prepared.Files[1].Path != "" || prepared.Files[1].Error == "" {
		t.Fatalf("invalid file = %+v", prepared.Files[1])
	}
	data, err := os.ReadFile(prepared.Files[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	var scenario loadtest.ScenarioFile
	if err := jsonv1.Unmarshal(data, &scenario); err != nil {
		t.Fatal(err)
	}
	if scenario.Target.Request == nil || scenario.Target.Request.URL != "{{base}}/health" || scenario.Workload.VUs != 10 {
		t.Fatalf("saved scenario = %+v", scenario)
	}
}

func TestCovCLILoadTestHeadersReplaceCaseInsensitivelyWithoutMutatingInput(t *testing.T) {
	rows := []requestcontract.KVRow{
		{Key: "Authorization", Value: "old", Enabled: true},
		{Key: "X-Keep", Value: "yes", Enabled: true},
	}
	got := withHeaders(rows, map[string]string{"authorization": "new", "A-New": "added", " ": "blank"})
	want := []requestcontract.KVRow{
		{Key: "X-Keep", Value: "yes", Enabled: true},
		{Key: "A-New", Value: "added", Enabled: true},
		{Key: "authorization", Value: "new", Enabled: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("headers = %#v, want %#v", got, want)
	}
	if rows[0].Value != "old" || len(rows) != 2 {
		t.Fatalf("input rows were mutated: %#v", rows)
	}
	if unchanged := withHeaders(rows, nil); !reflect.DeepEqual(unchanged, rows) {
		t.Fatalf("empty overrides changed rows: %#v", unchanged)
	}
	if value, ok := headerNamed(map[string]string{" X-Token ": " value "}, "x-token"); !ok || value != " value " {
		t.Fatalf("headerNamed match = %q, %v", value, ok)
	}
	if _, ok := headerNamed(map[string]string{"X-Token": "value"}, "missing"); ok {
		t.Fatal("headerNamed returned a match for a missing header")
	}
}

func TestCovCLILoadTestToolValidatesArgumentsAndCollectionErrors(t *testing.T) {
	server := &mcpServer{}
	if _, err := server.callLoadTestTool("loadtest_list", jsonv1.RawMessage(`{`)); err == nil || !strings.Contains(err.Error(), "invalid arguments") {
		t.Fatalf("invalid arguments error = %v", err)
	}
	if text, err := server.callLoadTestTool("loadtest_presets", jsonv1.RawMessage("null")); err != nil || !strings.Contains(text, "smoke") {
		t.Fatalf("presets = %q, %v", text, err)
	}
	if _, err := server.callLoadTestTool("loadtest_list", jsonv1.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "no adOmnia collection") {
		t.Fatalf("missing collection error = %v", err)
	}

	root := exportTestCollection(t, "http://127.0.0.1", "200")
	server.defaultFolder = root
	text, err := server.callLoadTestTool("loadtest_list", jsonv1.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("empty scenario list: %v", err)
	}
	var files []loadtest.ScenarioFileEntry
	if err := jsonv1.Unmarshal([]byte(text), &files); err != nil || len(files) != 0 {
		t.Fatalf("empty scenario list = %q, %v", text, err)
	}

	brokenRoot := exportTestCollection(t, "http://127.0.0.1", "200")
	requestPath := filepath.Join(brokenRoot, "folders", "001-cli-probe.request.json")
	broken := `{"id":"req-cli","name":"CLI Probe","type":"request","method":123,"url":"http://127.0.0.1"}`
	if err := os.WriteFile(requestPath, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	server.defaultFolder = brokenRoot
	if _, err := server.callLoadTestTool("loadtest_prepare", jsonv1.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "decode request") {
		t.Fatalf("request resolution error = %v", err)
	}
}
