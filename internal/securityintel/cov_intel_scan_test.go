package securityintel

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

type covIntelScanAdapter struct {
	ecosystem     Ecosystem
	targets       []Target
	discoverErr   error
	resolutions   map[string]Resolution
	resolveErrors map[string]error
	resolveCalls  int
}

func (a *covIntelScanAdapter) Ecosystem() Ecosystem { return a.ecosystem }

func (a *covIntelScanAdapter) Discover(context.Context, string) ([]Target, error) {
	if a.discoverErr != nil {
		return nil, a.discoverErr
	}
	return a.targets, nil
}

func (a *covIntelScanAdapter) Resolve(_ context.Context, target Target, _ ResolveOptions) (Resolution, error) {
	a.resolveCalls++
	if err := a.resolveErrors[target.Manifest]; err != nil {
		return Resolution{}, err
	}
	if resolution, found := a.resolutions[target.Manifest]; found {
		return resolution, nil
	}
	return Resolution{}, nil
}

type covIntelRecordingSource struct {
	covIntelSource
	seen [][]Component
}

func (s *covIntelRecordingSource) Query(ctx context.Context, components []Component) (map[string][]Advisory, error) {
	s.seen = append(s.seen, append([]Component(nil), components...))
	return s.covIntelSource.Query(ctx, components)
}

type covIntelCapabilitiesScanAdapter struct {
	*covIntelScanAdapter
	evidence     []Evidence
	evidenceErr  error
	remediations []Remediation
	plannerErr   error
	analyzeCalls int
	planCalls    int
}

func (a *covIntelCapabilitiesScanAdapter) AnalyzeReachability(_ context.Context, _ Target, findings []Finding, _ ResolveOptions) ([]Evidence, error) {
	a.analyzeCalls++
	if a.evidenceErr != nil {
		return nil, a.evidenceErr
	}
	if a.evidence != nil {
		return a.evidence, nil
	}
	result := make([]Evidence, len(findings))
	for index := range result {
		result[index] = Evidence{Method: "fake-analysis", Packages: []string{"example.com/pkg"}}
	}
	return result, nil
}

func (a *covIntelCapabilitiesScanAdapter) PlanRemediation(_ context.Context, _ Target, findings []Finding, _ ResolveOptions) ([]Remediation, error) {
	a.planCalls++
	if a.plannerErr != nil {
		return nil, a.plannerErr
	}
	if a.remediations != nil {
		return a.remediations, nil
	}
	return make([]Remediation, len(findings)), nil
}

func TestCovIntelScanDegradesDiscoveryResolutionAndTruncation(t *testing.T) {
	root := t.TempDir()
	goodManifest := filepath.Join(root, "good.manifest")
	badManifest := filepath.Join(root, "bad.manifest")
	goodTarget := Target{Ecosystem: EcosystemGo, Root: root, Manifest: goodManifest, Name: "good"}
	badTarget := Target{Ecosystem: EcosystemGo, Root: root, Manifest: badManifest, Name: "bad"}
	emptyTarget := Target{Ecosystem: EcosystemGo, Root: root, Name: "empty"}
	first := Component{Ecosystem: EcosystemGo, Name: "first", Version: "1", Manifest: goodManifest, Direct: true, Exposure: ExposureRuntime}
	second := Component{Ecosystem: EcosystemGo, Name: "second", Version: "1", Manifest: goodManifest, Direct: true, Exposure: ExposureRuntime}
	third := Component{Ecosystem: EcosystemGo, Name: "third", Version: "1", Manifest: goodManifest, Direct: true, Exposure: ExposureRuntime}
	adapter := &covIntelScanAdapter{
		ecosystem: EcosystemGo,
		targets:   []Target{goodTarget, badTarget, emptyTarget},
		resolutions: map[string]Resolution{
			goodManifest: {Components: []Component{first, second, third}, Warnings: []string{"resolve warning"}},
		},
		resolveErrors: map[string]error{badManifest: errors.New("resolve failed")},
	}
	discoveryFailure := &covIntelScanAdapter{ecosystem: EcosystemMaven, discoverErr: errors.New("discover failed")}
	source := &covIntelRecordingSource{covIntelSource: covIntelSource{groups: map[string][]Advisory{
		first.Key(): {{ID: "GO-first"}},
		third.Key(): {{ID: "GO-third"}},
	}}}
	engine := New([]EcosystemAdapter{adapter, discoveryFailure}, []Source{source}, nil, nil)
	phases := []string{}
	report, err := engine.Scan(context.Background(), ScanRequest{
		Root: root, Options: ResolveOptions{MaxComponents: 2},
		Progress: func(progress Progress) { phases = append(phases, progress.Phase) },
	})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(report.Findings) != 1 || report.Findings[0].Component.Name != "first" || report.Summary.Findings != 1 {
		t.Fatalf("truncated scan findings = %+v, summary=%+v", report.Findings, report.Summary)
	}
	if len(source.seen) != 1 || len(source.seen[0]) != 2 || source.seen[0][0].Name != "first" || source.seen[0][1].Name != "second" {
		t.Fatalf("source queries include truncated components: %+v", source.seen)
	}
	if len(report.Units) < 3 {
		t.Fatalf("units = %+v, want discovery failure, resolve failure and good unit", report.Units)
	}
	var goodUnit, badUnit, discoveryUnit *UnitReport
	for index := range report.Units {
		unit := &report.Units[index]
		switch {
		case unit.Manifest == goodManifest && unit.Analyzed:
			goodUnit = unit
		case unit.Manifest == badManifest && strings.Contains(strings.Join(unit.Errors, "\n"), "resolve failed"):
			badUnit = unit
		case unit.Ecosystem == EcosystemMaven:
			discoveryUnit = unit
		}
		if unit.Name == "empty" {
			t.Errorf("target with an empty manifest must not produce a unit: %+v", unit)
		}
	}
	if goodUnit == nil || !goodUnit.Analyzed || len(goodUnit.Components) != 2 {
		t.Fatalf("good unit = %+v, want analyzed with two components", goodUnit)
	}
	joinedGoodErrors := strings.Join(goodUnit.Errors, "\n")
	for _, want := range []string{"resolve warning", "dependency graph truncated at 2 components"} {
		if !strings.Contains(joinedGoodErrors, want) {
			t.Errorf("good unit errors %q miss %q", joinedGoodErrors, want)
		}
	}
	if badUnit == nil || badUnit.Analyzed || !strings.Contains(strings.Join(badUnit.Errors, "\n"), "resolve failed") {
		t.Errorf("bad unit = %+v, want resolve error", badUnit)
	}
	if discoveryUnit == nil || !strings.Contains(strings.Join(discoveryUnit.Errors, "\n"), "discover failed") {
		t.Errorf("discovery unit = %+v, want discovery error", discoveryUnit)
	}
	for _, phase := range []string{"discover", "resolve", "advisories", "reachability"} {
		if !strings.Contains(strings.Join(phases, ","), phase) {
			t.Errorf("progress phases %v miss %q", phases, phase)
		}
	}
}

func TestCovIntelScanAppliesReachabilityAndPlannerSuccess(t *testing.T) {
	root := t.TempDir()
	manifest := filepath.Join(root, "unit.manifest")
	target := Target{Ecosystem: EcosystemGo, Root: root, Manifest: manifest, Name: "unit"}
	component := Component{Ecosystem: EcosystemGo, Name: "example.com/lib", Version: "1", Manifest: manifest, Direct: true, Exposure: ExposureRuntime}
	advisory := Advisory{ID: "GO-1", FixedVersions: []string{"2"}, Ranges: []VersionRange{{Introduced: "0", Fixed: "2"}}}
	base := &covIntelScanAdapter{
		ecosystem: EcosystemGo, targets: []Target{target},
		resolutions: map[string]Resolution{manifest: {Components: []Component{component}}},
	}
	adapter := &covIntelCapabilitiesScanAdapter{
		covIntelScanAdapter: base,
		evidence:            []Evidence{{Confirmed: true, CallPaths: [][]CallFrame{{{Function: "main"}}}}},
		remediations:        []Remediation{{Strategy: "upgrade", FixedVersion: "2", Note: "planned"}},
	}
	source := &covIntelSource{groups: map[string][]Advisory{component.Key(): {advisory}}}
	engine := New([]EcosystemAdapter{adapter}, []Source{source}, nil, nil)
	report, err := engine.Scan(context.Background(), ScanRequest{Root: root})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if adapter.analyzeCalls != 1 || adapter.planCalls != 1 {
		t.Fatalf("capability calls = analyze %d plan %d, want one each", adapter.analyzeCalls, adapter.planCalls)
	}
	if len(report.Findings) != 1 {
		t.Fatalf("findings = %+v, want one", report.Findings)
	}
	finding := report.Findings[0]
	if finding.Reachability != ReachabilityCalled || !finding.Evidence.Confirmed {
		t.Errorf("reachability evidence was not applied: %+v", finding)
	}
	if finding.Remediation.Note != "planned" || finding.Remediation.FixedVersion != "2" || !finding.Remediation.Blocked {
		t.Errorf("planner result was not retained before local blocking: %+v", finding.Remediation)
	}
	if source.queries != 2 {
		t.Errorf("source queries = %d, want current and target version queries", source.queries)
	}
}

func TestCovIntelScanReachabilityAndPlannerErrorsDegrade(t *testing.T) {
	root := t.TempDir()
	manifest := filepath.Join(root, "unit.manifest")
	target := Target{Ecosystem: EcosystemGo, Root: root, Manifest: manifest, Name: "unit"}
	component := Component{Ecosystem: EcosystemGo, Name: "example.com/lib", Version: "1", Manifest: manifest, Direct: true}
	base := &covIntelScanAdapter{
		ecosystem: EcosystemGo, targets: []Target{target},
		resolutions: map[string]Resolution{manifest: {Components: []Component{component}}},
	}
	adapter := &covIntelCapabilitiesScanAdapter{
		covIntelScanAdapter: base,
		evidenceErr:         errors.New("analysis down"), plannerErr: errors.New("plan down"),
	}
	source := &covIntelSource{groups: map[string][]Advisory{component.Key(): {{ID: "GO-1"}}}}
	engine := New([]EcosystemAdapter{adapter}, []Source{source}, nil, nil)
	report, err := engine.Scan(context.Background(), ScanRequest{Root: root})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(report.Units) != 1 || !strings.Contains(strings.Join(report.Units[0].Errors, "\n"), "Reachability analysis failed: analysis down") {
		t.Fatalf("unit errors = %+v, want reachability failure", report.Units)
	}
	if len(report.Findings) != 1 || report.Findings[0].Reachability != ReachabilityUnknown {
		t.Fatalf("findings = %+v, want unknown reachability", report.Findings)
	}
	if got := report.Findings[0].Evidence.Why; got != "The analysis failed: see the warning above" {
		t.Errorf("evidence why = %q, want analysis failure explanation", got)
	}
	if adapter.planCalls != 1 {
		t.Errorf("planner calls = %d, want one", adapter.planCalls)
	}
}

func TestCovIntelScanCapabilityLengthMismatchesKeepUnknown(t *testing.T) {
	root := t.TempDir()
	manifest := filepath.Join(root, "unit.manifest")
	target := Target{Ecosystem: EcosystemGo, Root: root, Manifest: manifest, Name: "unit"}
	component := Component{Ecosystem: EcosystemGo, Name: "example.com/lib", Version: "1", Manifest: manifest, Direct: true}
	base := &covIntelScanAdapter{
		ecosystem: EcosystemGo, targets: []Target{target},
		resolutions: map[string]Resolution{manifest: {Components: []Component{component}}},
	}
	adapter := &covIntelCapabilitiesScanAdapter{
		covIntelScanAdapter: base,
		evidence:            make([]Evidence, 0), remediations: make([]Remediation, 0),
	}
	source := &covIntelSource{groups: map[string][]Advisory{component.Key(): {{ID: "GO-1"}}}}
	engine := New([]EcosystemAdapter{adapter}, []Source{source}, nil, nil)
	report, err := engine.Scan(context.Background(), ScanRequest{Root: root, Options: ResolveOptions{AllowProcesses: true}})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(report.Findings) != 1 || report.Findings[0].Reachability != ReachabilityUnknown {
		t.Fatalf("findings = %+v, want unknown after mismatched evidence", report.Findings)
	}
	if got := report.Findings[0].Evidence.Why; got != "The analysis did not reach a conclusion" {
		t.Errorf("evidence why = %q, want inconclusive analysis explanation", got)
	}
	if strings.Contains(strings.Join(report.Units[0].Errors, "\n"), "Reachability analysis failed") {
		t.Errorf("length mismatch must not be reported as an analysis error: %+v", report.Units[0].Errors)
	}
	if adapter.analyzeCalls != 1 || adapter.planCalls != 1 {
		t.Errorf("capability calls = %d, %d, want one each", adapter.analyzeCalls, adapter.planCalls)
	}
}
