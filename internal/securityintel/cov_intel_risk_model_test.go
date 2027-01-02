package securityintel

import (
	"strings"
	"testing"
)

func TestCovIntelPriorityAndBandHelpers(t *testing.T) {
	priorities := map[string]string{
		BandCritical: "P0", BandHigh: "P1", BandMedium: "P2", BandLow: "P3",
		BandInformational: "P3", "unexpected": "P3",
	}
	for band, want := range priorities {
		if got := PriorityOfBand(band); got != want {
			t.Errorf("PriorityOfBand(%q) = %q, want %q", band, got, want)
		}
	}
	floors := map[string]int{
		BandCritical: 200, BandHigh: 150, BandMedium: 100, BandLow: 50,
		BandInformational: 0, "unexpected": 0,
	}
	for band, want := range floors {
		if got := bandFloor(band); got != want {
			t.Errorf("bandFloor(%q) = %d, want %d", band, got, want)
		}
	}
	if got := bandBelowOf(BandCritical, 1); got != BandHigh {
		t.Errorf("bandBelowOf(critical, 1) = %q, want high", got)
	}
	if got := bandBelowOf(BandLow, 99); got != BandInformational {
		t.Errorf("bandBelowOf(low, 99) = %q, want informational", got)
	}
	if got := bandBelowOf("custom", 1); got != "custom" {
		t.Errorf("bandBelowOf(custom, 1) = %q, want unchanged band", got)
	}
	if got := bandClass("custom"); got != "NONE" {
		t.Errorf("bandClass(custom) = %q, want NONE", got)
	}
	if !bandBelow(BandLow, BandHigh) || bandBelow(BandHigh, BandLow) {
		t.Error("bandBelow must order low below high")
	}
}

func TestCovIntelRiskScoreSignalsAndCaps(t *testing.T) {
	tests := []struct {
		name    string
		signals RiskSignals
		band    string
		want    float64
	}{
		{name: "empty", signals: RiskSignals{}, band: BandInformational, want: 0},
		{
			name: "called runtime with capped exploitation signals",
			signals: RiskSignals{
				CVSSScore: 10, Reachability: ReachabilityCalled, KEV: true,
				EPSS: 2, Exposure: ExposureRuntime,
			},
			band: BandCritical,
			want: 300,
		},
		{
			name: "potentially reachable and unknown exposure",
			signals: RiskSignals{
				CVSSScore: 1, Reachability: ReachabilityPotentiallyReachable, Exposure: ExposureUnknown,
			},
			band: BandHigh,
			want: 171,
		},
		{
			name: "imported and build exposure",
			signals: RiskSignals{
				CVSSScore: 1, Reachability: ReachabilityImported, Exposure: ExposureBuild,
			},
			band: BandMedium,
			want: 115,
		},
		{
			name: "required and test exposure",
			signals: RiskSignals{
				CVSSScore: 1, Reachability: ReachabilityRequired, Exposure: ExposureTest,
			},
			band: BandLow,
			want: 59,
		},
		{
			name: "unknown reachability",
			signals: RiskSignals{
				CVSSScore: 1, Reachability: ReachabilityUnknown, Exposure: ExposureRuntime,
			},
			band: BandInformational,
			want: 15,
		},
		{
			name: "not reachable and small EPSS",
			signals: RiskSignals{
				CVSSScore: 1, Reachability: ReachabilityNotReachable, EPSS: 0.5, Exposure: ExposureUnknown,
			},
			band: BandInformational,
			want: 13,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			if got := riskScore(testCase.signals, testCase.band); got != testCase.want {
				t.Fatalf("riskScore() = %v, want %v", got, testCase.want)
			}
		})
	}
}

func TestCovIntelAssessRiskExploitationAndReachabilityRules(t *testing.T) {
	tests := []struct {
		name         string
		severity     Severity
		reachability Reachability
		wantBand     string
		wantReason   string
	}{
		{
			name: "no signals remains informational", severity: Severity{},
			reachability: ReachabilityNotReachable, wantBand: BandInformational,
			wantReason: "No severity, exploitation or reachability signal",
		},
		{
			name: "documented low severity", severity: Severity{CVSS31Score: 2, BaseSeverity: "LOW"},
			reachability: ReachabilityNotReachable, wantBand: BandLow,
			wantReason: "Severity is documented",
		},
		{
			name: "medium potentially reachable", severity: Severity{CVSS31Score: 5, BaseSeverity: "MEDIUM"},
			reachability: ReachabilityPotentiallyReachable, wantBand: BandMedium,
			wantReason: "Medium severity on a code path",
		},
		{
			name: "high called", severity: Severity{CVSS31Score: 8, BaseSeverity: "HIGH"},
			reachability: ReachabilityCalled, wantBand: BandHigh,
			wantReason: "HIGH severity and the vulnerable code can be reached",
		},
		{
			name: "critical called", severity: Severity{CVSS31Score: 9.8, BaseSeverity: "CRITICAL"},
			reachability: ReachabilityCalled, wantBand: BandCritical,
			wantReason: "Critical severity and the vulnerable code is confirmed reachable",
		},
		{
			name: "critical potentially reachable is not confirmed", severity: Severity{CVSS31Score: 9.8, BaseSeverity: "CRITICAL"},
			reachability: ReachabilityPotentiallyReachable, wantBand: BandHigh,
			wantReason: "CRITICAL severity and the vulnerable code can be reached",
		},
		{
			name: "critical without a path", severity: Severity{CVSS31Score: 9.8, BaseSeverity: "CRITICAL"},
			reachability: ReachabilityUnknown, wantBand: BandHigh,
			wantReason: "Critical severity, but no code path",
		},
		{
			name: "high imported does not meet reachable threshold", severity: Severity{CVSS31Score: 8, BaseSeverity: "HIGH"},
			reachability: ReachabilityImported, wantBand: BandLow,
			wantReason: "Severity is documented",
		},
		{
			name: "active EPSS threshold", severity: Severity{CVSS31Score: 2, BaseSeverity: "LOW", EPSS: 0.10},
			reachability: ReachabilityNotReachable, wantBand: BandCritical,
			wantReason: "EPSS 10.0%: high estimated probability",
		},
		{
			name: "elevated EPSS with high severity", severity: Severity{CVSS31Score: 8, BaseSeverity: "HIGH", EPSS: 0.01},
			reachability: ReachabilityNotReachable, wantBand: BandHigh,
			wantReason: "elevated exploitation probability combined with a high severity",
		},
		{
			name: "elevated EPSS does not promote medium severity", severity: Severity{CVSS31Score: 5, BaseSeverity: "MEDIUM", EPSS: 0.01},
			reachability: ReachabilityNotReachable, wantBand: BandLow,
			wantReason: "Severity is documented",
		},
		{
			name: "KEV with ransomware campaign", severity: Severity{CVSS31Score: 2, BaseSeverity: "LOW", KEV: true, KEVRansomwareCampaign: true},
			reachability: ReachabilityRequired, wantBand: BandCritical,
			wantReason: "CISA associates it with ongoing ransomware campaigns",
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			risk := AssessRisk(testCase.severity, testCase.reachability, ExposureRuntime, true, true)
			if risk.Band != testCase.wantBand {
				t.Errorf("band = %q, want %q; reasons=%v", risk.Band, testCase.wantBand, risk.Reasons)
			}
			if !strings.Contains(strings.Join(risk.Reasons, "\n"), testCase.wantReason) {
				t.Errorf("reasons %v do not contain %q", risk.Reasons, testCase.wantReason)
			}
		})
	}
}

func TestCovIntelAssessRiskExposureAndActionReasons(t *testing.T) {
	high := Severity{CVSS31Score: 8, BaseSeverity: "HIGH"}
	testExposure := AssessRisk(high, ReachabilityCalled, ExposureTest, true, true)
	if testExposure.Band != BandMedium || !strings.Contains(strings.Join(testExposure.Reasons, "\n"), "Test-only dependency") {
		t.Fatalf("test exposure = %+v, want one-band demotion with a reason", testExposure)
	}
	buildExposure := AssessRisk(Severity{CVSS31Score: 9.8, BaseSeverity: "CRITICAL"}, ReachabilityCalled, ExposureBuild, true, true)
	if buildExposure.Band != BandHigh || !strings.Contains(strings.Join(buildExposure.Reasons, "\n"), "Build-time only component") {
		t.Fatalf("build exposure = %+v, want one-band demotion with a reason", buildExposure)
	}
	lowTest := AssessRisk(Severity{CVSS31Score: 2, BaseSeverity: "LOW"}, ReachabilityNotReachable, ExposureTest, true, true)
	if lowTest.Band != BandLow || strings.Contains(strings.Join(lowTest.Reasons, "\n"), "Test-only dependency") {
		t.Fatalf("low test exposure should not be demoted below low: %+v", lowTest)
	}
	kevTest := AssessRisk(Severity{CVSS31Score: 2, BaseSeverity: "LOW", KEV: true}, ReachabilityRequired, ExposureTest, false, false)
	if kevTest.Band != BandCritical || kevTest.Priority != "P0" {
		t.Fatalf("KEV must not be demoted by test exposure: %+v", kevTest)
	}
	joined := strings.Join(kevTest.Reasons, "\n")
	for _, want := range []string{"No fixed version is published yet", "Transitive dependency"} {
		if !strings.Contains(joined, want) {
			t.Errorf("KEV action reasons %q miss %q", joined, want)
		}
	}
	informational := AssessRisk(Severity{}, ReachabilityUnknown, ExposureTest, false, false)
	if informational.Band != BandInformational || strings.Contains(strings.Join(informational.Reasons, "\n"), "No fixed version") {
		t.Fatalf("informational finding should not gain action reasons: %+v", informational)
	}
}

func TestCovIntelSummarizeAllBandsAndReachability(t *testing.T) {
	ignored := &Suppression{Reason: "accepted"}
	findings := []Finding{
		{Risk: Risk{Band: BandCritical, Signals: RiskSignals{KEV: true, FixAvailable: true}}, Reachability: ReachabilityCalled},
		{Risk: Risk{Band: BandHigh, Signals: RiskSignals{FixAvailable: true}}, Reachability: ReachabilityPotentiallyReachable},
		{Risk: Risk{Band: BandMedium}, Reachability: ReachabilityImported},
		{Risk: Risk{Band: BandLow}, Reachability: ReachabilityRequired},
		{Risk: Risk{Band: BandInformational}, Reachability: ReachabilityUnknown},
		{Risk: Risk{Band: "custom"}, Reachability: ReachabilityNotReachable},
		{Risk: Risk{Band: BandCritical, Signals: RiskSignals{KEV: true, FixAvailable: true}}, Reachability: ReachabilityCalled, Ignored: ignored},
	}
	got := Summarize(findings)
	want := Summary{
		Findings: 6, Critical: 1, High: 1, Medium: 1, Low: 1, Other: 2,
		ActivelyExploited: 1, FixAvailable: 2, Reachable: 2, Ignored: 1,
	}
	if got != want {
		t.Fatalf("Summarize() = %+v, want %+v", got, want)
	}
}

func TestCovIntelSortFindingsTieBreakersAndStability(t *testing.T) {
	findings := []Finding{
		{ID: "low", Risk: Risk{Band: BandLow, Score: 1000}},
		{ID: "maven", Risk: Risk{Band: BandHigh, Score: 10}, Component: Component{Ecosystem: EcosystemMaven, Name: "a"}, Advisory: Advisory{ID: "a"}},
		{ID: "go-z", Risk: Risk{Band: BandHigh, Score: 10}, Component: Component{Ecosystem: EcosystemGo, Name: "z"}, Advisory: Advisory{ID: "a"}},
		{ID: "go-a-z", Risk: Risk{Band: BandHigh, Score: 10}, Component: Component{Ecosystem: EcosystemGo, Name: "a"}, Advisory: Advisory{ID: "z"}},
		{ID: "go-a-a", Risk: Risk{Band: BandHigh, Score: 10}, Component: Component{Ecosystem: EcosystemGo, Name: "a"}, Advisory: Advisory{ID: "a"}},
		{ID: "critical", Risk: Risk{Band: BandCritical, Score: 1}},
		{ID: "high-score", Risk: Risk{Band: BandHigh, Score: 20}, Component: Component{Ecosystem: EcosystemPyPI, Name: "z"}},
	}
	SortFindings(findings)
	got := make([]string, len(findings))
	for index, finding := range findings {
		got[index] = finding.ID
	}
	want := []string{"critical", "high-score", "go-a-a", "go-a-z", "go-z", "maven", "low"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("SortFindings() order = %v, want %v", got, want)
	}

	stable := []Finding{
		{ID: "first", Risk: Risk{Band: BandMedium, Score: 4}, Component: Component{Ecosystem: EcosystemGo, Name: "same"}, Advisory: Advisory{ID: "same"}},
		{ID: "second", Risk: Risk{Band: BandMedium, Score: 4}, Component: Component{Ecosystem: EcosystemGo, Name: "same"}, Advisory: Advisory{ID: "same"}},
	}
	SortFindings(stable)
	if stable[0].ID != "first" || stable[1].ID != "second" {
		t.Fatalf("equal findings must retain their input order: %v", stable)
	}
}

func TestCovIntelFindingIdentityAndSuppressionExpiration(t *testing.T) {
	if got := FindingID(EcosystemGo, "example.com/m", "v1.2.3", "CVE-1"); got != "Go|example.com/m@v1.2.3|CVE-1" {
		t.Fatalf("FindingID() = %q", got)
	}
	component := Component{Ecosystem: EcosystemMaven, Name: "g:a", Version: "1.2"}
	if got := component.Key(); got != "Maven:g:a@1.2" {
		t.Fatalf("Component.Key() = %q", got)
	}
	for _, testCase := range []struct {
		advisory Advisory
		wantCVE  string
		wantID   string
	}{
		{Advisory{ID: "cve-2024-0001"}, "cve-2024-0001", "cve-2024-0001"},
		{Advisory{ID: "GHSA-1", Aliases: []string{"", "CVE-2024-0002"}}, "CVE-2024-0002", "CVE-2024-0002"},
		{Advisory{ID: "GO-1", Aliases: []string{"GHSA-2"}}, "", "GO-1"},
	} {
		if got := testCase.advisory.CVE(); got != testCase.wantCVE {
			t.Errorf("CVE() = %q, want %q", got, testCase.wantCVE)
		}
		if got := CanonicalAdvisoryID(testCase.advisory); got != testCase.wantID {
			t.Errorf("CanonicalAdvisoryID() = %q, want %q", got, testCase.wantID)
		}
	}

	now := "2025-01-02T00:00:00Z"
	for _, testCase := range []struct {
		expires string
		want    bool
	}{{"", false}, {"2025-01-01T00:00:00Z", true}, {now, true}, {"2025-01-03T00:00:00Z", false}} {
		if got := (Suppression{ExpiresAt: testCase.expires}).Expired(now); got != testCase.want {
			t.Errorf("Expired(%q) = %v, want %v", testCase.expires, got, testCase.want)
		}
	}
}

func TestCovIntelEvidenceNormalizeReachability(t *testing.T) {
	tests := []struct {
		name     string
		evidence Evidence
		want     Reachability
	}{
		{name: "empty", evidence: Evidence{}, want: ReachabilityUnknown},
		{name: "empty path", evidence: Evidence{CallPaths: [][]CallFrame{{}}}, want: ReachabilityUnknown},
		{name: "symbols", evidence: Evidence{Symbols: []string{"vulnerable"}}, want: ReachabilityPotentiallyReachable},
		{name: "path after empty path", evidence: Evidence{CallPaths: [][]CallFrame{{}, {{Function: "main"}}}, Symbols: []string{"vulnerable"}}, want: ReachabilityCalled},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			if got := testCase.evidence.NormalizeReachability(); got != testCase.want {
				t.Fatalf("NormalizeReachability() = %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestCovIntelEnrichAdvisoryPreservesComponentRanges(t *testing.T) {
	target := Advisory{
		ID: "GHSA-target", Aliases: []string{"CVE-1", "shared"}, Summary: "short", Details: "a much longer detail",
		Published: "target-published", Modified: "2024-02", Severity: Severity{CVSS31Score: 5, BaseSeverity: "MEDIUM"},
		References: []string{"ref-a", "shared"}, Sources: []string{"one"},
		Ranges: []VersionRange{{Introduced: "1", Fixed: "2"}}, FixedVersions: []string{"2"}, VulnerableRanges: []string{"< 2"},
	}
	enriched := Advisory{
		ID: "CVE-1", Aliases: []string{"GHSA-target", "CVE-1", "new-alias", "shared", ""},
		Summary: "a substantially longer summary", Details: "short", Published: "enriched-published", Modified: "2024-01",
		Severity:   Severity{CVSS31Score: 9, BaseSeverity: "CRITICAL", EPSS: 0.5},
		References: []string{"ref-a", "ref-b", ""}, Sources: []string{"two", "one"},
		Ranges: []VersionRange{{Fixed: "99"}}, FixedVersions: []string{"99"}, VulnerableRanges: []string{"< 99"},
	}
	got := enrichAdvisory(target, enriched)
	if got.Summary != enriched.Summary || got.Details != target.Details || got.Published != target.Published || got.Modified != target.Modified {
		t.Errorf("text metadata merged incorrectly: %+v", got)
	}
	if got.Severity.Score() != 9 || got.Severity.Class() != "CRITICAL" || got.Severity.EPSS != 0.5 {
		t.Errorf("severity signals merged incorrectly: %+v", got.Severity)
	}
	if strings.Join(got.Aliases, ",") != "CVE-1,shared,new-alias" || strings.Join(got.References, ",") != "ref-a,shared,ref-b" || strings.Join(got.Sources, ",") != "one,two" {
		t.Errorf("lists merged incorrectly: %+v", got)
	}
	if len(got.Ranges) != 1 || got.Ranges[0] != target.Ranges[0] || strings.Join(got.FixedVersions, ",") != "2" || strings.Join(got.VulnerableRanges, ",") != "< 2" {
		t.Errorf("component-specific version data must not be enriched from another component: %+v", got)
	}

	reverse := enrichAdvisory(
		Advisory{Summary: "long summary", Details: "short", Modified: "2024-01"},
		Advisory{Summary: "tiny", Details: "longer details", Published: "new-published", Modified: "2024-03"},
	)
	if reverse.Summary != "long summary" || reverse.Details != "longer details" || reverse.Published != "new-published" || reverse.Modified != "2024-03" {
		t.Errorf("reverse metadata branches merged incorrectly: %+v", reverse)
	}
}
