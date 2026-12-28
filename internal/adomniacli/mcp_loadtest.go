package adomniacli

import (
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/collectionresolve"
	"github.com/Andrea-Cavallo/adOmnia/internal/loadtest"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

// Load tests from an agent: prepare one scenario file per collection request, list them, run
// one (stress_run). The files are the same `.adomnia/loadtests/*.loadtest.json` the app's
// drawer lists and `adomnia stress` runs, with the request kept as written ({{variables}}).

var (
	defaultPreparedWorkload = loadtest.Workload{Executor: loadtest.ExecutorVUs, VUs: 10, DurationS: 30}
	defaultPreparedMaxError = 1.0
)

func mcpLoadTestTools() []mcpTool {
	str := func(description string) map[string]any {
		return map[string]any{"type": "string", "description": description}
	}
	collection := str("Collection folder (contains collection.json). Defaults to the server's folder or the working directory. Scenario files go to <collection>/.adomnia/loadtests.")
	write := map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}
	readOnly := map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}
	return []mcpTool{
		{"loadtest_prepare", "Prepare load tests for a collection", "Requires --write. Write one load test scenario file per HTTP request of the collection (or of one folder, or of the given request ids) to <collection>/.adomnia/loadtests/<request name>.loadtest.json. Requests keep their {{variables}} and auth settings, never resolved secrets; the files show up in the app's Load test drawer and run with stress_run or `adomnia stress`. Default workload: 10 virtual users for 30 s; default gates: p95 under 1000 ms and under 1% errors.", map[string]any{"type": "object", "properties": map[string]any{
			"collection": collection,
			"folder":     str("Only requests under this folder name or slash path."),
			"ids":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Only these request ids (from collection_list_requests)."},
			"preset":     str("Built-in preset (see loadtest_presets): smoke, load, stress, spike, soak or breakpoint. Sets workload and gates; an explicit workload or gates overrides that part."),
			"headers":    map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "Header Manager: headers added to (or replacing, by name) every prepared request, e.g. {\"X-Load-Test\": \"true\", \"Authorization\": \"Bearer {{token}}\"}. Use {{variables}}, never literal secrets."},
			"workload":   map[string]any{"type": "object", "description": "Workload for every file. executor \"vus\" (vus, durationS or iterations, stages, thinkTimeMs, warmupS, seed) or \"arrival-rate\" (rps, durationS, maxVUs)."},
			"gates":      map[string]any{"type": "object", "description": "Release gates: maxP95Ms, maxErrorPct, minRps, minApdex, apdexTMs, abortOnFail (stop the run as soon as p95 or errors break)."},
		}}, write},
		{"loadtest_presets", "List load test presets", "The built-in workload presets of the Performance Lab (smoke, average load, stress, spike, soak, breakpoint) with their stages and gates. Pass one as preset to loadtest_prepare.", map[string]any{"type": "object", "properties": map[string]any{}}, readOnly},
		{"loadtest_list", "List load test scenarios", "List the scenario files in <collection>/.adomnia/loadtests with their target kind and path.", map[string]any{"type": "object", "properties": map[string]any{"collection": collection}}, readOnly},
	}
}

type mcpLoadTestArgs struct {
	Collection string            `json:"collection"`
	Folder     string            `json:"folder"`
	IDs        []string          `json:"ids"`
	Preset     string            `json:"preset"`
	Headers    map[string]string `json:"headers"`
	Workload   jsonv1.RawMessage `json:"workload"`
	Gates      jsonv1.RawMessage `json:"gates"`
}

func loadTestTool(name string) bool {
	return name == "loadtest_prepare" || name == "loadtest_list" || name == "loadtest_presets"
}

func (s *mcpServer) callLoadTestTool(name string, raw jsonv1.RawMessage) (string, error) {
	var args mcpLoadTestArgs
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &args); err != nil {
			return "", fmt.Errorf("invalid arguments: %w", err)
		}
	}
	if name == "loadtest_presets" {
		return jsonText(loadtest.Presets())
	}
	collection, folder, err := s.loadCollection(args.Collection)
	if err != nil {
		return "", err
	}
	if name == "loadtest_list" {
		files, err := loadtest.ListScenarioFiles(folder)
		if err != nil {
			return "", err
		}
		return jsonText(files)
	}
	workload, gates, err := preparedSettings(args.Preset, args.Workload, args.Gates)
	if err != nil {
		return "", err
	}
	resolved, err := collectionresolve.ResolveRequests(collection)
	if err != nil {
		return "", err
	}
	selected := selectLoadTestRequests(resolved, args.Folder, args.IDs)
	for i := range selected {
		selected[i].Request.Headers = withHeaders(selected[i].Request.Headers, args.Headers)
	}
	return jsonText(prepareLoadTests(folder, selected, workload, gates))
}

// preparedSettings: the preset (or the defaults), then an explicit workload or gates replace that part.
func preparedSettings(preset string, rawWorkload, rawGates jsonv1.RawMessage) (loadtest.Workload, *loadtest.Gates, error) {
	workload := defaultPreparedWorkload
	maxError := defaultPreparedMaxError
	gates := &loadtest.Gates{MaxP95Ms: 1000, MaxErrorPct: &maxError}
	if strings.TrimSpace(preset) != "" {
		chosen, err := loadtest.PresetByID(preset)
		if err != nil {
			return workload, nil, err
		}
		workload, gates = chosen.Workload, chosen.Gates
	}
	if len(rawWorkload) > 0 && string(rawWorkload) != "null" {
		workload = loadtest.Workload{}
		if err := json.Unmarshal(rawWorkload, &workload); err != nil {
			return workload, nil, fmt.Errorf("invalid workload: %w", err)
		}
	}
	if len(rawGates) > 0 && string(rawGates) != "null" {
		gates = &loadtest.Gates{}
		if err := json.Unmarshal(rawGates, gates); err != nil {
			return workload, nil, fmt.Errorf("invalid gates: %w", err)
		}
	}
	return workload, gates, nil
}

var nonHTTPMethods = map[string]bool{"WS": true, "GRPC": true, "SSE": true, "SOCKETIO": true, "MQTT": true, "KAFKA": true}

func selectLoadTestRequests(resolved []collectionresolve.ResolvedRequest, folder string, ids []string) []collectionresolve.ResolvedRequest {
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	folder = strings.Trim(strings.TrimSpace(folder), "/")
	var out []collectionresolve.ResolvedRequest
	for _, req := range resolved {
		if nonHTTPMethods[strings.ToUpper(req.Request.Method)] {
			continue
		}
		if len(wanted) > 0 && !wanted[req.Request.ID] {
			continue
		}
		if folder != "" && !folderMatches(folderOf(req.FolderPath), folder) {
			continue
		}
		out = append(out, req)
	}
	return out
}

// folderMatches accepts the folder's full slash path, a path prefix or its last name.
func folderMatches(path, wanted string) bool {
	if strings.EqualFold(path, wanted) || strings.HasPrefix(strings.ToLower(path)+"/", strings.ToLower(wanted)+"/") {
		return true
	}
	for part := range strings.SplitSeq(path, "/") {
		if strings.EqualFold(part, wanted) {
			return true
		}
	}
	return false
}

type preparedLoadTest struct {
	Name   string `json:"name"`
	Method string `json:"method"`
	URL    string `json:"url"`
	Path   string `json:"path,omitempty"`
	Error  string `json:"error,omitempty"`
}

type preparedLoadTests struct {
	Folder   string             `json:"folder"`
	Prepared int                `json:"prepared"`
	Files    []preparedLoadTest `json:"files"`
	Workload loadtest.Workload  `json:"workload"`
	Gates    *loadtest.Gates    `json:"gates,omitempty"`
	Next     string             `json:"next"`
}

func prepareLoadTests(folder string, requests []collectionresolve.ResolvedRequest, workload loadtest.Workload, gates *loadtest.Gates) preparedLoadTests {
	out := preparedLoadTests{Folder: filepath.Join(folder, filepath.FromSlash(loadtest.ScenarioDir)), Files: []preparedLoadTest{}, Workload: workload, Gates: gates,
		Next: "Run one with stress_run {\"plan\": \"<path>\", \"collection\": \"<collection>\", \"env\": \"<environment>\"}, or open the request in adOmnia → Load test, where the files are listed."}
	seen := map[string]int{}
	for _, req := range requests {
		name := uniqueScenarioName(req.Request, seen)
		request := req.Request
		entry := preparedLoadTest{Name: name, Method: strings.ToUpper(request.Method), URL: request.URL}
		path, err := loadtest.SaveScenarioFile(folder, loadtest.ScenarioFile{Name: name, Target: loadtest.ScenarioTarget{Kind: "request", Request: &request}, Workload: workload, Gates: gates})
		if err != nil {
			entry.Error = err.Error()
		} else {
			entry.Path = path
			out.Prepared++
		}
		out.Files = append(out.Files, entry)
	}
	return out
}

func uniqueScenarioName(req requestcontract.Request, seen map[string]int) string {
	base := strings.TrimSpace(req.Name)
	if base == "" {
		base = strings.ToUpper(req.Method) + " " + req.URL
	}
	if len(base) > 70 {
		base = base[:70]
	}
	key := strings.ToLower(base)
	seen[key]++
	if seen[key] > 1 {
		return fmt.Sprintf("%s (%d)", base, seen[key])
	}
	return base
}

// ─── stress_run ────────────────────────────────────────────────────────────

type stressRunArgs struct {
	Plan       string            `json:"plan"`
	Collection string            `json:"collection"`
	Env        string            `json:"env"`
	Vars       map[string]string `json:"vars"`
	Seed       uint64            `json:"seed"`
	Reporter   string            `json:"reporter"`
	Out        string            `json:"out"`
	// InApp runs the test in the open adOmnia app (live in its Performance Lab); nil means "when the app is open".
	InApp *bool `json:"inApp"`
}

type stressRunReply struct {
	Result   stressCLIResult    `json:"result"`
	Passed   bool               `json:"passed"`
	Failures []string           `json:"failures,omitempty"`
	Manifest *loadtest.Manifest `json:"manifest,omitempty"`
	Report   string             `json:"report,omitempty"`
	Written  string             `json:"written,omitempty"`
	// InApp is true when the run went to the open adOmnia app and its Performance Lab showed it live.
	InApp bool `json:"inApp,omitempty"`
}

// stressRunTool is the stress_run tool: the result with pass/fail, gate failures, the run
// manifest and, with a reporter, the rendered report.
func (s *mcpServer) stressRunTool(raw jsonv1.RawMessage) (string, error) {
	var args stressRunArgs
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &args); err != nil {
			return "", fmt.Errorf("invalid arguments: %w", err)
		}
	}
	reply, err := s.runStress(args)
	if err != nil {
		return "", err
	}
	return jsonText(reply)
}

// stressRun runs a plan and returns only the CLI result (the performance report reads it).
func (s *mcpServer) stressRun(planPath string) (string, error) {
	// performance_report reaches the load engine without passing by the stress_run gate.
	if err := s.requireWrite(); err != nil {
		return "", err
	}
	reply, err := s.runStress(stressRunArgs{Plan: planPath})
	if err != nil {
		return "", err
	}
	return jsonText(reply.Result)
}

// runStress runs a .stress.json flow plan or a .loadtest.json scenario file in-process, with the
// collection's .env, environment and overrides as variables.
func (s *mcpServer) runStress(args stressRunArgs) (stressRunReply, error) {
	if strings.TrimSpace(args.Plan) == "" {
		return stressRunReply{}, errors.New("plan path is required: a .stress.json plan or a .loadtest.json scenario file")
	}
	data, err := os.ReadFile(args.Plan) // #nosec G304 G703 -- the agent names a local plan to run, like `adomnia stress <file>`
	if err != nil {
		return stressRunReply{}, fmt.Errorf("read plan: %w", err)
	}
	file, err := readStressInput(data)
	if err != nil {
		return stressRunReply{}, err
	}
	if args.Seed != 0 {
		file.Workload.Seed = args.Seed
	}
	vars, err := s.stressRunVars(args)
	if err != nil {
		return stressRunReply{}, err
	}
	var rows []map[string]string
	if file.Data != nil && file.Data.File != "" {
		// SECURITY(F-fa24fa5b88): il path del dataset deve restare dentro la directory
		// del plan file. Prima il join non aveva containment e "../../" evadeva.
		datasetPath := filepath.Join(filepath.Dir(args.Plan), filepath.FromSlash(file.Data.File))
		planDir, err := filepath.Abs(filepath.Dir(args.Plan))
		if err != nil {
			return stressRunReply{}, fmt.Errorf("resolve plan dir: %w", err)
		}
		absDataset, err := filepath.Abs(datasetPath)
		if err != nil {
			return stressRunReply{}, fmt.Errorf("resolve dataset path: %w", err)
		}
		rel, err := filepath.Rel(planDir, absDataset)
		if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			return stressRunReply{}, fmt.Errorf("dataset file %q escapes the plan directory", file.Data.File)
		}
		if rows, err = readStressDataset(absDataset); err != nil {
			return stressRunReply{}, err
		}
	}
	inApp := args.InApp != nil && *args.InApp
	if args.InApp == nil {
		inApp = appOpen()
	}
	var runner stressRunner
	if inApp {
		runner = appStressRunner
	}
	result, res, err := executeStressFile(file, vars, rows, runner)
	if err != nil {
		return stressRunReply{}, err
	}
	reply := stressRunReply{Result: result, Failures: loadtest.Failures(res), Manifest: res.Manifest, InApp: inApp}
	reply.Passed = result.Stats.Errors == 0 && len(reply.Failures) == 0
	if args.Reporter != "" && args.Reporter != "json" {
		rendered, err := renderStressResult(result, res, args.Reporter)
		if err != nil {
			return stressRunReply{}, err
		}
		if args.Out == "" {
			reply.Report = string(rendered)
		} else {
			// SECURITY(F-0c2e948577): scrivere il report su un path arbitrario scelto
			// dall'agente richiede il gate --write esplicito.
			if err := s.requireWrite(); err != nil {
				return stressRunReply{}, err
			}
			if err := os.WriteFile(args.Out, rendered, 0o644); err != nil { // #nosec G703 -- gate --write richiesto sopra
				return stressRunReply{}, fmt.Errorf("write report: %w", err)
			}
			reply.Written = args.Out
		}
	}
	return reply, nil
}

// stressRunVars are the collection's .env and environment (when a collection or env is given)
// plus the overrides; a plan without them runs on its own variables.
func (s *mcpServer) stressRunVars(args stressRunArgs) (map[string]string, error) {
	if args.Collection == "" && args.Env == "" {
		return args.Vars, nil
	}
	_, folder, err := s.loadCollection(args.Collection)
	if err != nil {
		return nil, err
	}
	vars, _, err := loadRunVars(folder, args.Env, args.Vars)
	return vars, err
}

// withHeaders is the Header Manager: each header replaces an enabled one with the same name
// (case-insensitive) or is appended. The rows are copied, the collection is never changed.
func withHeaders(rows []requestcontract.KVRow, headers map[string]string) []requestcontract.KVRow {
	if len(headers) == 0 {
		return rows
	}
	out := make([]requestcontract.KVRow, 0, len(rows)+len(headers))
	for _, row := range rows {
		if _, replaced := headerNamed(headers, row.Key); !replaced {
			out = append(out, row)
		}
	}
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if strings.TrimSpace(name) != "" {
			out = append(out, requestcontract.KVRow{Key: name, Value: headers[name], Enabled: true})
		}
	}
	return out
}

func headerNamed(headers map[string]string, key string) (string, bool) {
	for name, value := range headers {
		if strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(key)) {
			return value, true
		}
	}
	return "", false
}
