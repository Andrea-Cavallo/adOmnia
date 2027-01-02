package securityintel

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type covIntelSource struct {
	name    string
	groups  map[string][]Advisory
	err     error
	status  SourceStatus
	queries int
}

func (s *covIntelSource) Name() string {
	if s.name != "" {
		return s.name
	}
	return "cov-intel-source"
}

func (s *covIntelSource) Query(_ context.Context, components []Component) (map[string][]Advisory, error) {
	s.queries++
	if s.err != nil {
		return nil, s.err
	}
	if s.groups == nil {
		return nil, nil
	}
	result := map[string][]Advisory{}
	for _, component := range components {
		if group, found := s.groups[component.Key()]; found {
			result[component.Key()] = group
		}
	}
	return result, nil
}

func (s *covIntelSource) Status() SourceStatus {
	status := s.status
	if status.Name == "" {
		status.Name = s.Name()
	}
	return status
}

type covIntelAdapter struct {
	ecosystem Ecosystem
}

func (a *covIntelAdapter) Ecosystem() Ecosystem { return a.ecosystem }
func (a *covIntelAdapter) Discover(context.Context, string) ([]Target, error) {
	return nil, nil
}
func (a *covIntelAdapter) Resolve(context.Context, Target, ResolveOptions) (Resolution, error) {
	return Resolution{}, nil
}

func TestCovIntelAffectsComponentRangesAndFixedVersions(t *testing.T) {
	tests := []struct {
		name     string
		advisory Advisory
		version  string
		want     bool
	}{
		{name: "no version information", advisory: Advisory{ID: "A"}, version: "1.5", want: true},
		{name: "first range matches", advisory: Advisory{Ranges: []VersionRange{{Introduced: "1", Fixed: "2"}, {Introduced: "3", Fixed: "4"}}}, version: "1.5", want: true},
		{name: "later range matches", advisory: Advisory{Ranges: []VersionRange{{Introduced: "1", Fixed: "2"}, {Introduced: "3", Fixed: "4"}}}, version: "3.5", want: true},
		{name: "outside all ranges", advisory: Advisory{Ranges: []VersionRange{{Introduced: "1", Fixed: "2"}, {Introduced: "3", Fixed: "4"}}}, version: "2.5", want: false},
		{name: "last affected inclusive", advisory: Advisory{Ranges: []VersionRange{{Introduced: "1", LastAffected: "2"}}}, version: "2", want: true},
		{name: "below every fixed version", advisory: Advisory{FixedVersions: []string{"2", "3"}}, version: "1.5", want: true},
		{name: "equal to a fixed version", advisory: Advisory{FixedVersions: []string{"2", "3"}}, version: "2", want: false},
		{name: "above a fixed version", advisory: Advisory{FixedVersions: []string{"2", "3"}}, version: "3.1", want: false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			component := Component{Version: testCase.version}
			if got := affectsComponent(testCase.advisory, component); got != testCase.want {
				t.Fatalf("affectsComponent() = %v, want %v", got, testCase.want)
			}
		})
	}
}

func TestCovIntelAdvisoriesAffectingFiltersWithdrawnAndOutside(t *testing.T) {
	component := Component{Version: "1.5"}
	advisories := []Advisory{
		{ID: "withdrawn", Withdrawn: "2025-01-01"},
		{ID: "outside", Ranges: []VersionRange{{Introduced: "2", Fixed: "3"}}},
		{ID: "inside", Ranges: []VersionRange{{Introduced: "1", Fixed: "2"}}},
		{ID: "unversioned"},
	}
	got := advisoriesAffecting(advisories, component)
	if len(got) != 2 || got[0].ID != "inside" || got[1].ID != "unversioned" {
		t.Fatalf("advisoriesAffecting() = %+v, want inside and unversioned", got)
	}
}

func TestCovIntelFirstFixedVersionAndRemediationStrategy(t *testing.T) {
	if got := firstFixedVersion(Advisory{}); got != "" {
		t.Fatalf("firstFixedVersion(empty) = %q, want empty", got)
	}
	advisory := Advisory{FixedVersions: []string{"2.0", "1.10", "1.5"}}
	if got := firstFixedVersion(advisory); got != "1.5" {
		t.Fatalf("firstFixedVersion() = %q, want lowest natural version 1.5", got)
	}
	if got := remediationStrategy(Advisory{}, Component{}); got != "mitigate" {
		t.Fatalf("remediationStrategy without fix = %q, want mitigate", got)
	}
	if got := remediationStrategy(advisory, Component{}); got != "upgrade" {
		t.Fatalf("remediationStrategy with fix = %q, want upgrade", got)
	}
}

func TestCovIntelEvidenceNormalizeLevelPrecedence(t *testing.T) {
	tests := []struct {
		name     string
		evidence Evidence
		want     Reachability
	}{
		{name: "call path wins", evidence: Evidence{CallPaths: [][]CallFrame{{{Function: "main"}}}, Symbols: []string{"s"}, Packages: []string{"p"}}, want: ReachabilityCalled},
		{name: "symbols beat packages", evidence: Evidence{Symbols: []string{"s"}, Packages: []string{"p"}}, want: ReachabilityPotentiallyReachable},
		{name: "packages", evidence: Evidence{Packages: []string{"p"}}, want: ReachabilityImported},
		{name: "custom analysis method", evidence: Evidence{Method: "custom-analysis"}, want: ReachabilityRequired},
		{name: "none method", evidence: Evidence{Method: EvidenceMethodNone}, want: ReachabilityUnknown},
		{name: "bytecode without result", evidence: Evidence{Method: EvidenceMethodBytecodeReference}, want: ReachabilityUnknown},
		{name: "empty", evidence: Evidence{}, want: ReachabilityUnknown},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			if got := evidenceNormalizeLevel(testCase.evidence); got != testCase.want {
				t.Fatalf("evidenceNormalizeLevel() = %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestCovIntelQuerySourcesMergesAndDegrades(t *testing.T) {
	component := Component{Ecosystem: EcosystemGo, Name: "example.com/m", Version: "1.0"}
	left := Advisory{ID: "GHSA-left", Aliases: []string{"CVE-shared"}, Summary: "short", Sources: []string{"left"}}
	right := Advisory{ID: "CVE-shared", Summary: "a longer summary", Details: "details", Sources: []string{"right"}}
	goodLeft := &covIntelSource{name: "left", groups: map[string][]Advisory{component.Key(): {left}}}
	goodRight := &covIntelSource{name: "right", groups: map[string][]Advisory{component.Key(): {right}}}
	failed := &covIntelSource{name: "failed", err: errors.New("down")}
	nilGroup := &covIntelSource{name: "nil"}
	got := querySources(context.Background(), []Source{goodLeft, failed, nilGroup, goodRight}, []Component{component})
	group := got[component.Key()]
	if len(group) != 1 || group[0].Summary != right.Summary || group[0].Details != right.Details {
		t.Fatalf("querySources() did not merge the available sources: %+v", group)
	}
	if strings.Join(group[0].Sources, ",") != "left,right" {
		t.Errorf("merged sources = %v, want left,right", group[0].Sources)
	}
	if goodLeft.queries != 1 || goodRight.queries != 1 || failed.queries != 1 || nilGroup.queries != 1 {
		t.Errorf("each source must be queried once: %d %d %d %d", goodLeft.queries, goodRight.queries, failed.queries, nilGroup.queries)
	}
	empty := querySources(context.Background(), []Source{failed, nilGroup}, []Component{component})
	if len(empty) != 0 {
		t.Fatalf("failed and nil sources must produce an empty result: %+v", empty)
	}
}

func TestCovIntelBuildFindingsEnrichesWithoutMovingRanges(t *testing.T) {
	component := Component{
		Ecosystem: EcosystemGo, Name: "example.com/lib", Version: "1.0", Direct: false,
		DependencyPath: []string{"app", "parent", "example.com/lib"},
	}
	original := Advisory{
		ID: "GHSA-local", Aliases: []string{"CVE-shared"}, Summary: "short",
		Severity: Severity{CVSS31Score: 5, BaseSeverity: "MEDIUM"},
		Ranges:   []VersionRange{{Introduced: "0", Fixed: "1.1"}}, FixedVersions: []string{"1.1"},
	}
	enriched := Advisory{
		ID: "CVE-shared", Aliases: []string{"GHSA-local"}, Summary: "a longer enriched summary", Details: "details",
		Severity: Severity{CVSS31Score: 9, BaseSeverity: "CRITICAL", EPSS: 0.4}, Sources: []string{"enriched"},
		Ranges: []VersionRange{{Fixed: "9.9"}}, FixedVersions: []string{"9.9"},
	}
	outside := Advisory{ID: "GO-outside", Ranges: []VersionRange{{Fixed: "0.5"}}}
	engine := New(nil, nil, nil, nil)
	findings := engine.buildFindings(
		Target{}, &covIntelAdapter{ecosystem: EcosystemGo}, []Component{component},
		map[string][]Advisory{component.Key(): {original, outside}},
		map[string]Advisory{advisoryIdentity(original): enriched}, ResolveOptions{},
	)
	if len(findings) != 1 {
		t.Fatalf("buildFindings() produced %d findings, want only the affecting advisory: %+v", len(findings), findings)
	}
	finding := findings[0]
	if finding.ID != FindingID(component.Ecosystem, component.Name, component.Version, "CVE-shared") {
		t.Errorf("finding ID = %q", finding.ID)
	}
	if finding.Advisory.Summary != enriched.Summary || finding.Advisory.Severity.Score() != 9 || finding.Advisory.Severity.EPSS != 0.4 {
		t.Errorf("enriched signals were not applied: %+v", finding.Advisory)
	}
	if len(finding.Advisory.Ranges) != 1 || finding.Advisory.Ranges[0] != original.Ranges[0] || strings.Join(finding.Advisory.FixedVersions, ",") != "1.1" {
		t.Errorf("component ranges were replaced by enriched ranges: %+v", finding.Advisory)
	}
	if finding.Remediation.Strategy != "upgrade" || finding.Remediation.FixedVersion != "1.1" || finding.Remediation.IndirectVia != "parent" || finding.Remediation.Direct {
		t.Errorf("remediation = %+v, want upgrade via parent", finding.Remediation)
	}
	if finding.Reachability != ReachabilityUnknown || finding.Evidence.Note != ReachabilityNote(ReachabilityUnknown) {
		t.Errorf("initial reachability = %+v", finding)
	}
}

func TestCovIntelBuildFindingsDirectAndShortDependencyPaths(t *testing.T) {
	direct := Component{Ecosystem: EcosystemGo, Name: "direct", Version: "1", Direct: true, DependencyPath: []string{"app", "direct"}}
	shortIndirect := Component{Ecosystem: EcosystemGo, Name: "indirect", Version: "1", Direct: false, DependencyPath: []string{"indirect"}}
	advisory := Advisory{ID: "GO-1"}
	engine := New(nil, nil, nil, nil)
	findings := engine.buildFindings(
		Target{}, &covIntelAdapter{}, []Component{direct, shortIndirect},
		map[string][]Advisory{direct.Key(): {advisory}, shortIndirect.Key(): {advisory}}, nil, ResolveOptions{},
	)
	if len(findings) != 2 {
		t.Fatalf("findings = %+v, want two", findings)
	}
	for _, finding := range findings {
		if finding.Remediation.IndirectVia != "" || finding.Remediation.Strategy != "mitigate" || finding.Remediation.FixedVersion != "" {
			t.Errorf("unexpected remediation for %s: %+v", finding.Component.Name, finding.Remediation)
		}
	}
}

func TestCovIntelReportAdvisoriesForExactComponent(t *testing.T) {
	component := Component{Ecosystem: EcosystemGo, Name: "example.com/m", Version: "1.0"}
	matching := Advisory{ID: "GHSA-match", Aliases: []string{"CVE-match"}, Ranges: []VersionRange{{Fixed: "2"}}}
	report := ScanReport{Findings: []Finding{
		{Component: Component{Ecosystem: EcosystemMaven, Name: component.Name, Version: component.Version}, Advisory: Advisory{ID: "wrong-ecosystem"}},
		{Component: Component{Ecosystem: component.Ecosystem, Name: component.Name, Version: "2.0"}, Advisory: Advisory{ID: "wrong-version"}},
		{Component: component, Advisory: matching},
		{Component: component, Advisory: Advisory{ID: "CVE-match", Summary: "longer summary", Ranges: []VersionRange{{Fixed: "2"}}}},
	}}
	got := reportAdvisoriesFor(report, component)
	if len(got) != 1 || got[0].ID != "GHSA-match" || got[0].Summary != "longer summary" {
		t.Fatalf("reportAdvisoriesFor() = %+v, want one merged matching advisory", got)
	}
	if got := reportAdvisoriesFor(report, Component{Ecosystem: component.Ecosystem, Name: "missing", Version: component.Version}); got != nil {
		t.Fatalf("missing component must return nil, got %+v", got)
	}
	matchedButNotAffecting := ScanReport{Findings: []Finding{{Component: component, Advisory: Advisory{ID: "outside", Ranges: []VersionRange{{Fixed: "0.5"}}}}}}
	if got := reportAdvisoriesFor(matchedButNotAffecting, component); got == nil || len(got) != 0 {
		t.Fatalf("a matched component with no affecting advisory must return an empty non-nil slice, got %+v", got)
	}
}
