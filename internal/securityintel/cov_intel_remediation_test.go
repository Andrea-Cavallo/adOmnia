package securityintel

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type covIntelEditorAdapter struct {
	covIntelAdapter
	editErr error
	calls   int
}

func (a *covIntelEditorAdapter) UpgradeManifest(manifestText string, _ Component, _ string) (string, error) {
	a.calls++
	if a.editErr != nil {
		return "", a.editErr
	}
	return manifestText, nil
}

func (a *covIntelEditorAdapter) VerifySteps(Target, Component, string, ResolveOptions) []VerifyStep {
	return nil
}

func TestCovIntelUpgradeImpactSkipsNonAffectingTarget(t *testing.T) {
	to := Component{Version: "2.0"}
	current := Advisory{ID: "current", Ranges: []VersionRange{{Fixed: "1.0"}}}
	outside := Advisory{ID: "outside", Ranges: []VersionRange{{Fixed: "1.0"}}}
	introduced := Advisory{ID: "introduced", Ranges: []VersionRange{{Introduced: "2.0"}}}
	resolved, remaining, added := upgradeImpact([]Advisory{current}, []Advisory{outside, introduced}, to)
	if len(resolved) != 1 || resolved[0].ID != "current" || len(remaining) != 0 || len(added) != 1 || added[0].ID != "introduced" {
		t.Fatalf("upgradeImpact() resolved=%v remaining=%v introduced=%v", resolved, remaining, added)
	}

	unversioned := Advisory{ID: "unversioned"}
	resolved, remaining, added = upgradeImpact([]Advisory{unversioned}, nil, to)
	if len(resolved) != 0 || len(remaining) != 1 || len(added) != 0 {
		t.Fatalf("an advisory without version data must remain, got resolved=%v remaining=%v introduced=%v", resolved, remaining, added)
	}
}

func TestCovIntelImpactsOfSortsSeverityKEVAndID(t *testing.T) {
	advisories := []Advisory{
		{ID: "GHSA-low", Aliases: []string{"CVE-low"}, Severity: Severity{CVSS31Score: 2, BaseSeverity: "LOW"}},
		{ID: "GHSA-high-b", Aliases: []string{"CVE-b"}, Severity: Severity{CVSS31Score: 8, BaseSeverity: "HIGH", EPSS: 0.2}, FixedVersions: []string{"2", "1.5"}},
		{ID: "GHSA-high-c", Aliases: []string{"CVE-c"}, Severity: Severity{CVSS31Score: 7, BaseSeverity: "HIGH", KEV: true}},
		{ID: "GHSA-critical", Aliases: []string{"CVE-critical"}, Severity: Severity{CVSS31Score: 9, BaseSeverity: "CRITICAL"}},
		{ID: "GHSA-high-a", Aliases: []string{"CVE-a"}, Severity: Severity{CVSS31Score: 7, BaseSeverity: "HIGH", KEV: true}},
	}
	impacts := impactsOf(advisories)
	gotIDs := make([]string, len(impacts))
	for index, impact := range impacts {
		gotIDs[index] = impact.ID
	}
	wantIDs := []string{"CVE-critical", "CVE-a", "CVE-c", "CVE-b", "CVE-low"}
	if strings.Join(gotIDs, ",") != strings.Join(wantIDs, ",") {
		t.Fatalf("impact order = %v, want %v", gotIDs, wantIDs)
	}
	highB := impacts[3]
	if highB.CVSS != 8 || highB.EPSS != 0.2 || highB.FixedVersion != "1.5" || highB.KEV {
		t.Errorf("impact fields = %+v, want score/EPSS/lowest fix preserved", highB)
	}
}

func TestCovIntelImpactIDsExcludeIdentityAndCanonicalID(t *testing.T) {
	advisories := []Advisory{
		{ID: "GHSA-id", Aliases: []string{"GHSA-alias"}},
		{ID: "GHSA-2", Aliases: []string{"CVE-2"}},
		{ID: "GHSA-1", Aliases: []string{"CVE-1"}},
	}
	if got := impactIDs(advisories, "GHSA-id"); strings.Join(got, ",") != "CVE-1,CVE-2" {
		t.Fatalf("impactIDs canonical exclusion = %v, want CVE-1,CVE-2", got)
	}
	if got := impactIDs(advisories[:1], "GHSA-id"); got != nil {
		t.Fatalf("excluding the only impact must return nil, got %v", got)
	}
	if got := impactIDs(advisories[1:], "CVE-2"); strings.Join(got, ",") != "CVE-1" {
		t.Fatalf("impactIDs identity exclusion = %v, want CVE-1", got)
	}
}

func TestCovIntelSourcesConsultedCountsFailures(t *testing.T) {
	ok := &covIntelSource{name: "ok"}
	failed := &covIntelSource{name: "failed", status: SourceStatus{Error: "down"}}
	consulted, failures := sourcesConsulted([]Source{ok, failed})
	if consulted != 1 || failures != 1 {
		t.Fatalf("sourcesConsulted() = %d, %d, want 1, 1", consulted, failures)
	}
	consulted, failures = sourcesConsulted(nil)
	if consulted != 0 || failures != 0 {
		t.Fatalf("sourcesConsulted(nil) = %d, %d, want 0, 0", consulted, failures)
	}
}

func TestCovIntelUpgradeAdviceAllBranches(t *testing.T) {
	tests := []struct {
		name              string
		preview           UpgradePreview
		consulted, failed int
		want              []string
		unwanted          []string
	}{
		{
			name:    "major with incomplete sources",
			preview: UpgradePreview{Compatibility: CompatibilityMajor, Remaining: make([]AdvisoryImpact, 1), Introduces: make([]AdvisoryImpact, 1)},
			failed:  1,
			want:    []string{"Major upgrade", "does not close any", "1 advisory remains", "brings in 1 new advisory", "could not be consulted"},
		},
		{
			name:      "minor with multiple impacts and a available source",
			preview:   UpgradePreview{Compatibility: CompatibilityMinor, Resolves: make([]AdvisoryImpact, 1), Remaining: make([]AdvisoryImpact, 2), Introduces: make([]AdvisoryImpact, 2)},
			consulted: 1, failed: 1,
			want:     []string{"Minor upgrade", "closes 1 advisory", "2 advisories remain", "brings in 2 new advisories"},
			unwanted: []string{"could not be consulted"},
		},
		{
			name:     "patch with multiple resolutions",
			preview:  UpgradePreview{Compatibility: CompatibilityPatch, Resolves: make([]AdvisoryImpact, 2)},
			want:     []string{"Patch upgrade", "closes 2 advisories"},
			unwanted: []string{"remains after", "brings in"},
		},
		{
			name:    "unknown compatibility",
			preview: UpgradePreview{Compatibility: CompatibilityUnknown},
			want:    []string{"version scheme is not interpretable", "does not close any"},
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			advice := upgradeAdvice(testCase.preview, testCase.consulted, testCase.failed)
			for _, want := range testCase.want {
				if !strings.Contains(advice, want) {
					t.Errorf("advice %q misses %q", advice, want)
				}
			}
			for _, unwanted := range testCase.unwanted {
				if strings.Contains(advice, unwanted) {
					t.Errorf("advice %q unexpectedly contains %q", advice, unwanted)
				}
			}
		})
	}
}

func TestCovIntelPreviewUpgradeEngineMethodAndValidation(t *testing.T) {
	component := Component{Ecosystem: EcosystemGo, Name: "example.com/m", Version: "1.0"}
	current := Advisory{ID: "GO-1", Ranges: []VersionRange{{Introduced: "0", Fixed: "1.1"}}, FixedVersions: []string{"1.1"}}
	report := ScanReport{Findings: []Finding{{Component: component, Advisory: current}}}
	failed := &covIntelSource{name: "failed", err: errors.New("down"), status: SourceStatus{Error: "down"}}
	engine := New(nil, []Source{failed}, nil, nil)
	preview, err := engine.PreviewUpgrade(context.Background(), report, component, " 1.1 ")
	if err != nil {
		t.Fatalf("Engine.PreviewUpgrade: %v", err)
	}
	if preview.TargetVersion != "1.1" || len(preview.Resolves) != 1 || len(preview.Sources) != 1 {
		t.Fatalf("preview = %+v, want trimmed target, one resolution and source status", preview)
	}
	if !strings.Contains(preview.Advice, "could not be consulted") {
		t.Fatalf("failed source must make the preview advice cautious: %q", preview.Advice)
	}

	if _, err := PreviewUpgrade(context.Background(), nil, ScanReport{}, Component{}, "1"); err == nil || !strings.Contains(err.Error(), "no component") {
		t.Fatalf("empty component error = %v", err)
	}
	if _, err := PreviewUpgrade(context.Background(), nil, ScanReport{}, component, " \t "); err == nil || !strings.Contains(err.Error(), "no target version") {
		t.Fatalf("blank target error = %v", err)
	}
	if _, err := PreviewUpgrade(context.Background(), nil, ScanReport{}, component, " 1.0 "); err == nil || !strings.Contains(err.Error(), "already at version") {
		t.Fatalf("same version error = %v", err)
	}
	if _, err := PreviewUpgrade(context.Background(), nil, ScanReport{}, component, "1.1"); err == nil || !strings.Contains(err.Error(), "not in the scan report") {
		t.Fatalf("missing report error = %v", err)
	}
}

func TestCovIntelManifestEditBlockReason(t *testing.T) {
	component := Component{Name: "lib", Version: "1"}
	if got := manifestEditBlockReason(&covIntelAdapter{}, component, "2"); got != "automatic remediation is not available for this ecosystem" {
		t.Fatalf("adapter without editor reason = %q", got)
	}
	editor := &covIntelEditorAdapter{}
	if got := manifestEditBlockReason(editor, component, "2"); got != "the component is not declared by any manifest in this workspace" || editor.calls != 0 {
		t.Fatalf("missing manifest reason = %q, calls=%d", got, editor.calls)
	}
	missing := component
	missing.Manifest = filepath.Join(t.TempDir(), "missing", "manifest.txt")
	if got := manifestEditBlockReason(editor, missing, "2"); !strings.Contains(got, "the manifest could not be read") {
		t.Fatalf("unreadable manifest reason = %q", got)
	}

	manifest := filepath.Join(t.TempDir(), "manifest.txt")
	original := []byte("version 1\n")
	if err := os.WriteFile(manifest, original, 0o644); err != nil {
		t.Fatal(err)
	}
	component.Manifest = manifest
	blockedEditor := &covIntelEditorAdapter{editErr: errors.New("managed by BOM")}
	if got := manifestEditBlockReason(blockedEditor, component, "2"); got != "managed by BOM" || blockedEditor.calls != 1 {
		t.Fatalf("editor error reason = %q, calls=%d", got, blockedEditor.calls)
	}
	successfulEditor := &covIntelEditorAdapter{}
	if got := manifestEditBlockReason(successfulEditor, component, "2"); got != "" || successfulEditor.calls != 1 {
		t.Fatalf("successful edit reason = %q, calls=%d", got, successfulEditor.calls)
	}
	after, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(original) {
		t.Fatalf("manifest edit probe modified the file: %q", after)
	}
}

func TestCovIntelFillRemediationImpactEmptyAndPreservesNote(t *testing.T) {
	source := &covIntelSource{groups: map[string][]Advisory{}}
	engine := New(nil, []Source{source}, nil, nil)
	engine.fillRemediationImpact(context.Background(), &covIntelAdapter{}, nil, nil)
	if source.queries != 0 {
		t.Fatalf("empty findings must not query sources, calls=%d", source.queries)
	}
	findings := []Finding{{Remediation: Remediation{Note: "keep this note"}}}
	engine.fillRemediationImpact(context.Background(), &covIntelAdapter{}, findings, nil)
	remediation := findings[0].Remediation
	if !remediation.Blocked || remediation.Strategy != "mitigate" || remediation.Note != "keep this note" || !strings.Contains(remediation.BlockedReason, "no fixed version") {
		t.Fatalf("no-fix remediation = %+v, want blocked mitigation with existing note", remediation)
	}
	if source.queries != 0 {
		t.Fatalf("blocked findings must not query target versions, calls=%d", source.queries)
	}
}
