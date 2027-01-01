package securityintel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCovIntelMarkdownReportEscapesOptionalFindingFields(t *testing.T) {
	report := ScanReport{
		Workspace: "workspace-<one>",
		ScannedAt: "2025-01-01T00:00:00Z",
		Summary:   Summary{Findings: 1, High: 1, Ignored: 1},
		Findings: []Finding{{
			Advisory: Advisory{
				ID: "GHSA-<1>", Summary: "first line\n# [link](https://example.test) * _ ` \\ |",
				Aliases: []string{"CVE-<1>", "A|B"}, References: []string{"https://example.test/<advisory>"},
			},
			Component:    Component{Name: "g:a|bad", Version: "1.0", Direct: false},
			Risk:         Risk{Band: BandHigh},
			Reachability: ReachabilityPotentiallyReachable,
			Remediation:  Remediation{IndirectVia: "parent|lib"},
			Ignored:      &Suppression{Reason: "accepted risk"},
		}},
	}
	out := MarkdownReport(report)
	for _, want := range []string{
		"_(suppressed)_",
		"- **Brought in by:** parent\\|lib",
		"- **Aliases:** CVE-\\<1\\>, A\\|B",
		"- **Fix:** none published",
		"first line \\# \\[link\\](https://example.test)",
		"g:a\\|bad",
		"https://example.test/\\<advisory\\>",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("Markdown report misses %q:\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"# [link](https://example.test)", "parent|lib", "g:a|bad"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("Markdown report contains unescaped text %q:\n%s", unwanted, out)
		}
	}
	if got := firstNonEmpty("", "  second\nline  ", "third"); got != "second line" {
		t.Errorf("firstNonEmpty() = %q, want normalized first non-empty value", got)
	}
	if got := firstNonEmpty("", ""); got != "" {
		t.Errorf("firstNonEmpty(empty) = %q, want empty", got)
	}
	if got := cell("a|b"); got != `a\|b` {
		t.Errorf("cell() = %q, want escaped pipe", got)
	}
}

func TestCovIntelMarkdownReportEmptyAndDirectOrigin(t *testing.T) {
	empty := MarkdownReport(ScanReport{})
	if !strings.Contains(empty, "No known vulnerabilities.") || strings.Contains(empty, "## Summary") {
		t.Fatalf("empty Markdown report has unexpected sections:\n%s", empty)
	}
	direct := MarkdownReport(ScanReport{Findings: []Finding{{
		Advisory: Advisory{ID: "A"}, Component: Component{Name: "lib", Direct: true},
		Remediation: Remediation{FixedVersion: "2"},
	}}})
	if !strings.Contains(direct, "(direct)") || !strings.Contains(direct, "upgrade to 2") {
		t.Fatalf("direct finding report misses origin/fix:\n%s", direct)
	}
}

func TestCovIntelVEXAnalysisDetailsAndResponses(t *testing.T) {
	tests := []struct {
		name         string
		finding      Finding
		wantState    string
		wantDetail   string
		wantResponse string
	}{
		{
			name:      "suppressed without expiry",
			finding:   Finding{Ignored: &Suppression{Reason: "accepted"}},
			wantState: "not_affected", wantDetail: "Suppressed by the project: accepted", wantResponse: "can_not_fix",
		},
		{
			name:      "suppressed with expiry and fix",
			finding:   Finding{Ignored: &Suppression{Reason: "accepted", ExpiresAt: "2025-02-01"}, Remediation: Remediation{FixedVersion: "2"}},
			wantState: "not_affected", wantDetail: "Suppressed by the project: accepted (until 2025-02-01)", wantResponse: "update",
		},
		{
			name:      "confirmed call",
			finding:   Finding{Reachability: ReachabilityCalled, Remediation: Remediation{FixedVersion: "2"}},
			wantState: "exploitable", wantDetail: "The project's code calls the vulnerable symbol.", wantResponse: "update",
		},
		{
			name:      "analysis note remains in triage",
			finding:   Finding{Reachability: ReachabilityNotReachable, Evidence: Evidence{Note: "static analysis only"}},
			wantState: "in_triage", wantDetail: "Reachability: Not reachable. static analysis only", wantResponse: "can_not_fix",
		},
		{
			name:      "unknown without note",
			finding:   Finding{Reachability: ReachabilityUnknown, Remediation: Remediation{FixedVersion: "2"}},
			wantState: "in_triage", wantDetail: "Reachability: Not analyzed.", wantResponse: "update",
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			analysis := analysisOf(testCase.finding)
			if analysis.State != testCase.wantState || analysis.Detail != testCase.wantDetail {
				t.Errorf("analysisOf() = %+v, want state %q detail %q", analysis, testCase.wantState, testCase.wantDetail)
			}
			if len(analysis.Response) != 1 || analysis.Response[0] != testCase.wantResponse {
				t.Errorf("analysis response = %v, want %q", analysis.Response, testCase.wantResponse)
			}
		})
	}
}

func TestCovIntelVEXOfKeepsFindingAnalysisAligned(t *testing.T) {
	report := ScanReport{Findings: []Finding{
		{Advisory: Advisory{ID: "CVE-1"}, Reachability: ReachabilityCalled},
		{Advisory: Advisory{ID: "CVE-2"}, Reachability: ReachabilityUnknown, Evidence: Evidence{Note: "not concluded"}},
	}}
	bom := VEXOf(report)
	if len(bom.Vulnerabilities) != 2 || bom.Vulnerabilities[0].Analysis.State != "exploitable" || bom.Vulnerabilities[1].Analysis.State != "in_triage" {
		t.Fatalf("VEX analyses are not aligned with findings: %+v", bom.Vulnerabilities)
	}
	if !strings.Contains(bom.Vulnerabilities[1].Analysis.Detail, "not concluded") {
		t.Fatalf("VEX detail lost evidence note: %+v", bom.Vulnerabilities[1].Analysis)
	}
}

func TestCovIntelWorkspaceSuppressionSetComparison(t *testing.T) {
	tests := []struct {
		name        string
		left, right []string
		want        bool
	}{
		{name: "same order", left: []string{"A", "B"}, right: []string{"A", "B"}, want: true},
		{name: "reordered", left: []string{"A", "B"}, right: []string{"B", "A"}, want: true},
		{name: "different length", left: []string{"A"}, right: []string{"A", "B"}, want: false},
		{name: "different member", left: []string{"A", "B"}, right: []string{"A", "C"}, want: false},
		{name: "both empty", left: nil, right: []string{}, want: true},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			if got := sameAdvisorySet(testCase.left, testCase.right); got != testCase.want {
				t.Fatalf("sameAdvisorySet(%v, %v) = %v, want %v", testCase.left, testCase.right, got, testCase.want)
			}
		})
	}
}

func TestCovIntelWorkspaceSettingsPathAndWriteError(t *testing.T) {
	root := t.TempDir()
	wantPath := filepath.Join(root, ".adomnia", "dependency-security.json")
	if got := WorkspaceSettingsPath(root); got != wantPath {
		t.Fatalf("WorkspaceSettingsPath() = %q, want %q", got, wantPath)
	}
	if err := os.MkdirAll(WorkspaceSettingsPath(root), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := SaveWorkspaceSettings(root, WorkspaceSettings{}); err == nil {
		t.Fatal("saving over a directory must return the write error")
	}
}

func TestCovIntelWorkspaceSettingsRemoveAndValidationEdges(t *testing.T) {
	settings := WorkspaceSettings{Suppressions: []Suppression{
		{Reason: "one", AdvisoryIDs: []string{"CVE-1", "CVE-2"}},
		{Reason: "two", AdvisoryIDs: []string{"CVE-3"}},
	}}
	if !settings.RemoveSuppression("CVE-2") || len(settings.Suppressions) != 1 || settings.Suppressions[0].Reason != "two" {
		t.Fatalf("RemoveSuppression() did not remove the matching entry: %+v", settings.Suppressions)
	}
	if settings.RemoveSuppression("CVE-2") {
		t.Fatal("removing an already absent advisory must return false")
	}
	if err := settings.UpsertSuppression(Suppression{Reason: "", AdvisoryIDs: []string{"CVE-4"}}); err == nil {
		t.Fatal("empty suppression reason must be rejected")
	}
	if err := settings.UpsertSuppression(Suppression{Reason: "reason"}); err == nil {
		t.Fatal("suppression without advisory IDs must be rejected")
	}
}

func TestCovIntelWorkspaceSettingsExplicitEmptyVersionDefaults(t *testing.T) {
	root := t.TempDir()
	path := WorkspaceSettingsPath(root)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"version":""}`), 0o644); err != nil {
		t.Fatal(err)
	}
	settings, err := LoadWorkspaceSettings(root)
	if err != nil {
		t.Fatalf("LoadWorkspaceSettings: %v", err)
	}
	if settings.Version != workspaceSettingsVersion {
		t.Fatalf("explicit empty version = %q, want schema default %q", settings.Version, workspaceSettingsVersion)
	}
}
