package main

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/devlog"
	"github.com/Andrea-Cavallo/adOmnia/internal/loadtest"
	"github.com/Andrea-Cavallo/adOmnia/internal/loadtest/k6"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// LoadTest is the Wails service of the load testing engine (internal/loadtest).
// Progress and results arrive as loadtest:progress / loadtest:finished events; every
// finished run lands in the history.
type LoadTest struct {
	manager *loadtest.Manager
	history *loadtest.History
	// finished keeps the end of recent runs, so an agent polling a run it started reads its result.
	finished agentRunResults

	lifecycleMu sync.Mutex
	emitterMu   sync.RWMutex
	emitter     func(event string, payload any)
	k6Runs      *loadtest.K6Coordinator
}

func NewLoadTest() *LoadTest {
	loadtest.BuildVersion, loadtest.BuildCommit = Version, GitCommit
	h := &loadtest.History{Put: storage.Put, Get: storage.Get, List: storage.List, Delete: storage.Delete}
	m := loadtest.NewManager()
	m.SetHistory(h)
	return &LoadTest{manager: m, history: h, k6Runs: loadtest.NewK6Coordinator(h)}
}

func (lt *LoadTest) coordinator() *loadtest.K6Coordinator {
	lt.lifecycleMu.Lock()
	defer lt.lifecycleMu.Unlock()
	if lt.k6Runs == nil {
		lt.k6Runs = loadtest.NewK6Coordinator(lt.history)
	}
	return lt.k6Runs
}

func (lt *LoadTest) attachDesktop(desktop *application.App) {
	lt.setEventEmitter(func(event string, payload any) { desktop.Event.Emit(event, payload) })
	lt.manager.SetEmitter(lt.handleEvent)
	lt.coordinator().SetEmitter(lt.handleEvent)
}

func (lt *LoadTest) setEventEmitter(emit func(event string, payload any)) {
	lt.emitterMu.Lock()
	lt.emitter = emit
	lt.emitterMu.Unlock()
}

func (lt *LoadTest) handleEvent(event string, payload any) {
	if finished, ok := payload.(loadtest.Finished); ok {
		lt.finished.put(finished)
	}
	lt.emitterMu.RLock()
	emit := lt.emitter
	lt.emitterMu.RUnlock()
	if emit != nil {
		emit(event, payload)
	}
}

// configureK6 is the composition-root injection point for the authorized
// process wrapper, configured executable and context-aware linked-secret resolver.
// It is intentionally not a Wails method: function dependencies stay in Go.
func (lt *LoadTest) configureK6(options loadtest.K6RunnerOptions) error { //nolint:unused // wired together with its UI, see docs/ISSUES.md
	coordinator := lt.coordinator()
	lt.lifecycleMu.Lock()
	defer lt.lifecycleMu.Unlock()
	return coordinator.Configure(options)
}

// ServiceStartup moves the results the drawer saved by name into the history, once, off
// the startup path. App opens bbolt first (it is registered before this service).
func (lt *LoadTest) ServiceStartup(context.Context, application.ServiceOptions) error {
	if storage.DB() != nil {
		go lt.history.MigrateLegacyResults()
	}
	return nil
}

// Start runs the scenario on the native engine in the background and returns its run id.
func (lt *LoadTest) Start(scenario loadtest.Scenario) (string, error) {
	return lt.startNative(scenario)
}

func (lt *LoadTest) startNative(scenario loadtest.Scenario) (string, error) {
	coordinator := lt.coordinator()
	lt.lifecycleMu.Lock()
	defer lt.lifecycleMu.Unlock()
	if coordinator.Running() != "" {
		return "", loadtest.ErrBusy
	}
	return lt.manager.Start(scenario)
}

// StartPlan runs a Flow Builder stress plan — the same file `adomnia stress` runs in CI —
// with the app's variables (vault resolved), dataset rows and transport settings.
func (lt *LoadTest) StartPlan(plan loadtest.Plan, input loadtest.FlowInput) (string, error) {
	scenario, err := plan.Scenario(input)
	if err != nil {
		return "", err
	}
	return lt.startNative(scenario)
}

// StartFile runs a scenario file with the app's variables, data rows and transport settings.
func (lt *LoadTest) StartFile(file loadtest.ScenarioFile, input loadtest.FlowInput) (string, error) {
	scenario, err := file.Scenario(input)
	if err != nil {
		return "", err
	}
	return lt.startNative(scenario)
}

// StartK6 runs a scenario through a new k6 runner. Its lifetime is owned by
// the service, as with Start, and ends through StopK6 or ServiceShutdown.
func (lt *LoadTest) StartK6(scenario loadtest.Scenario, input loadtest.FlowInput) (string, error) {
	ctx := context.Background()
	return lt.startK6(ctx, func(coordinator *loadtest.K6Coordinator) (string, error) {
		return coordinator.StartScenario(ctx, scenario, input)
	})
}

// StartK6Plan runs a Flow Stress plan through a new k6 runner.
func (lt *LoadTest) StartK6Plan(plan loadtest.Plan, input loadtest.FlowInput) (string, error) {
	ctx := context.Background()
	return lt.startK6(ctx, func(coordinator *loadtest.K6Coordinator) (string, error) {
		return coordinator.StartPlan(ctx, plan, input)
	})
}

// StartK6File runs a scenario file through a new k6 runner.
func (lt *LoadTest) StartK6File(file loadtest.ScenarioFile, input loadtest.FlowInput) (string, error) {
	scenario, err := file.Scenario(input)
	if err != nil {
		return "", err
	}
	ctx := context.Background()
	return lt.startK6(ctx, func(coordinator *loadtest.K6Coordinator) (string, error) {
		return coordinator.StartScenario(ctx, scenario, loadtest.FlowInput{})
	})
}

func (lt *LoadTest) startK6(ctx context.Context, start func(*loadtest.K6Coordinator) (string, error)) (string, error) {
	coordinator := lt.coordinator()
	lt.lifecycleMu.Lock()
	defer lt.lifecycleMu.Unlock()
	if lt.manager.Running() != "" {
		return "", loadtest.ErrBusy
	}
	return start(coordinator)
}

// Stop ends the run with that id on either engine; its partial result arrives as aborted.
func (lt *LoadTest) Stop(runID string) {
	lt.manager.Stop(runID)
	if err := lt.coordinator().Stop(runID); err != nil {
		devlog.Err("loadtest", "k6 run stop failed", err, map[string]any{"runId": runID})
	}
}

// StopK6 ends one k6 run and reports process-tree errors to Go callers.
func (lt *LoadTest) StopK6(runID string) error { return lt.coordinator().Stop(runID) }

// WaitK6 waits for one k6 run without cancelling it when the wait context expires.
func (lt *LoadTest) WaitK6(ctx context.Context, runID string) (loadtest.K6RunResult, error) {
	return lt.coordinator().Wait(ctx, runID)
}

// CloseK6 releases one k6 run and is safe alongside StopK6 and WaitK6.
func (lt *LoadTest) CloseK6(ctx context.Context, runID string) error {
	return lt.coordinator().Close(ctx, runID)
}

// Running returns the id of the run in progress on either engine, or "".
func (lt *LoadTest) Running() string {
	if runID := lt.manager.Running(); runID != "" {
		return runID
	}
	return lt.coordinator().Running()
}

// Runs lists the history, newest first.
func (lt *LoadTest) Runs() ([]loadtest.RunSummary, error) { return lt.history.Runs() }

// Run returns a saved run's full report.
func (lt *LoadTest) Run(id string) (loadtest.Result, error) { return lt.history.Run(id) }

// DeleteRun removes a run from the history.
func (lt *LoadTest) DeleteRun(id string) error { return lt.history.DeleteRun(id) }

// ImportRun adds a run made elsewhere (old Flow Stress history, a JSON report) to the history.
func (lt *LoadTest) ImportRun(result loadtest.Result) (loadtest.RunSummary, error) {
	return lt.history.Import(result)
}

// Compare compares two saved runs (base → head); tolerance in percent, 0 = default 10%.
func (lt *LoadTest) Compare(baseID, headID string, tolerancePct float64) (loadtest.Comparison, error) {
	base, err := lt.history.Run(baseID)
	if err != nil {
		return loadtest.Comparison{}, err
	}
	head, err := lt.history.Run(headID)
	if err != nil {
		return loadtest.Comparison{}, err
	}
	return loadtest.Compare(base, head, tolerancePct), nil
}

// CompareResults compares two reports the caller already has.
func (lt *LoadTest) CompareResults(base, head loadtest.Result, tolerancePct float64) loadtest.Comparison {
	return loadtest.Compare(base, head, tolerancePct)
}

// Report renders a report: json, md, html, junit, csv (per step) or samples (per request).
func (lt *LoadTest) Report(result loadtest.Result, format string) (string, error) {
	data, err := loadtest.Render(result, format)
	return string(data), err
}

// SaveScenarioFile writes a scenario to <folder>/.adomnia/loadtests and returns its path.
func (lt *LoadTest) SaveScenarioFile(folder string, file loadtest.ScenarioFile) (string, error) {
	return loadtest.SaveScenarioFile(folder, file)
}

// ScenarioFiles lists the scenario files of a workspace folder.
func (lt *LoadTest) ScenarioFiles(folder string) ([]loadtest.ScenarioFileEntry, error) {
	return loadtest.ListScenarioFiles(folder)
}

// ReadScenarioFile reads one scenario file.
func (lt *LoadTest) ReadScenarioFile(path string) (loadtest.ScenarioFile, error) {
	return loadtest.ReadScenarioFile(path)
}

// PlanScenarioFile turns a Flow Stress CI plan into a scenario file (not yet saved).
func (lt *LoadTest) PlanScenarioFile(plan loadtest.Plan) (loadtest.ScenarioFile, error) {
	return loadtest.ScenarioFileOf(plan)
}

// SavedSettings lists the drawer's saved settings (scenarios saved by name).
func (lt *LoadTest) SavedSettings() ([]string, error) { return lt.history.SavedScenarios() }

// SaveSettings stores the drawer's settings under name.
func (lt *LoadTest) SaveSettings(name string, config jsontext.Value) error {
	return lt.history.SaveSettings(name, config)
}

// LoadSettings returns the drawer's settings saved under name.
func (lt *LoadTest) LoadSettings(name string) (jsontext.Value, error) {
	if name == "" {
		return nil, errors.New("name required")
	}
	return lt.history.LoadSettings(name)
}

// ExportScenario generates a k6 script in memory from a native scenario.
// Linked secrets stay external even when inlineSecrets is true.
func (lt *LoadTest) ExportScenario(scenario loadtest.Scenario, input loadtest.FlowInput, inlineSecrets bool) k6.ExportResult {
	return loadtest.ExportScenario(scenario, input, k6.Options{InlineSecrets: inlineSecrets})
}

// ExportFlow generates a k6 script in memory from a Flow Stress plan.
func (lt *LoadTest) ExportFlow(plan loadtest.Plan, input loadtest.FlowInput, inlineSecrets bool) k6.ExportResult {
	return loadtest.ExportFlow(plan, input, k6.Options{InlineSecrets: inlineSecrets})
}

// ValidateScenario returns the user-correctable problems of a native scenario.
func (lt *LoadTest) ValidateScenario(scenario loadtest.Scenario, input loadtest.FlowInput) []string {
	return loadtest.ValidateScenario(scenario, input)
}

// ValidateFlow returns the user-correctable problems of a Flow Stress plan.
func (lt *LoadTest) ValidateFlow(plan loadtest.Plan, input loadtest.FlowInput) []string {
	return loadtest.ValidateFlow(plan, input)
}

// ServiceShutdown stops both engines and joins every k6 completion watcher.
func (lt *LoadTest) ServiceShutdown() error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err := lt.coordinator().Shutdown(ctx)
	lt.manager.Shutdown()
	return err
}
