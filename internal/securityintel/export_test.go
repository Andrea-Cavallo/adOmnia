package securityintel

import (
	"context"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// exportReport è un report con un finding Maven raggiungibile e un componente Go.
func exportReport() ScanReport {
	maven := Component{Ecosystem: EcosystemMaven, Name: "org.example:lib", Version: "1.2.3", Scope: ScopeCompile}
	goMod := Component{Ecosystem: EcosystemGo, Name: "example.com/m", Version: "v1.0.0", Scope: ScopeTest}
	advisory := testAdvisory("GHSA-1", "<b>bad</b> parser", "1.2.4", 9.8)
	advisory.Aliases = []string{"CVE-2024-0001"}
	advisory.References = []string{"https://example.test/advisory"}
	advisory.Severity.CVSS31Vector = "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"
	low := testAdvisory("GO-2024-1", "", "v1.0.1", 2)
	return ScanReport{
		Workspace: "/work/<app>",
		ScannedAt: "2024-05-01T00:00:00Z",
		Tool:      "1.0",
		Sources:   []SourceStatus{{Name: "OSV", Endpoint: "https://osv", LastUpdated: "2024-05-01"}},
		Units: []UnitReport{
			{Ecosystem: EcosystemMaven, Components: []Component{maven, maven}},
			{Ecosystem: EcosystemGo, Components: []Component{goMod}},
		},
		Findings: []Finding{
			{
				Advisory: advisory, Component: maven, Reachability: ReachabilityCalled,
				Risk:        Risk{Band: BandCritical, Priority: "P0", Reasons: []string{"KEV & reachable"}},
				Remediation: Remediation{FixedVersion: "1.2.4", Note: "Upgrade"},
				Evidence: Evidence{CallPaths: [][]CallFrame{{
					{File: "/abs/Main.java", Relative: "src/Main.java", Line: 12},
				}}},
			},
			{Advisory: low, Component: goMod, Risk: Risk{Band: BandLow, Priority: "P3"}},
			{Advisory: testAdvisory("GO-2024-1", "dup rule", "", 5), Component: goMod, Risk: Risk{Band: BandMedium}},
		},
		Summary: Summary{Findings: 3, Critical: 1},
	}
}

func TestExportEveryFormat(t *testing.T) {
	report := exportReport()
	for _, format := range SupportedFormats {
		t.Run(format, func(t *testing.T) {
			data, err := Export(report, format)
			if err != nil || len(data) == 0 {
				t.Fatalf("Export(%s) = %d bytes, err %v", format, len(data), err)
			}
			if format == FormatHTML || format == FormatMarkdown {
				return
			}
			var decoded map[string]any
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("%s is not valid JSON: %v", format, err)
			}
		})
	}
	if _, err := Export(report, "pdf"); err == nil {
		t.Fatal("unknown format must fail")
	}
}

func TestFileExtension(t *testing.T) {
	want := map[string]string{
		FormatJSON: ".json", FormatSARIF: ".sarif", FormatHTML: ".html", FormatCyclone: ".cdx.json",
		FormatSPDX: ".spdx.json", FormatVEX: ".vex.json", FormatMarkdown: ".md", "other": ".json",
	}
	for format, extension := range want {
		if got := FileExtension(format); got != extension {
			t.Errorf("FileExtension(%s) = %q, want %q", format, got, extension)
		}
	}
}

func TestSARIFOfMapsLevelsRulesAndLocations(t *testing.T) {
	sarif := SARIFOf(exportReport())
	if sarif.Version != "2.1.0" || len(sarif.Runs) != 1 {
		t.Fatalf("sarif = %+v", sarif)
	}
	run := sarif.Runs[0]
	if len(run.Tool.Driver.Rules) != 2 {
		t.Fatalf("rules must be distinct per advisory: %+v", run.Tool.Driver.Rules)
	}
	first := run.Tool.Driver.Rules[0]
	if first.ID != "CVE-2024-0001" || first.HelpURI != "https://example.test/advisory" {
		t.Fatalf("first rule = %+v", first)
	}
	if run.Tool.Driver.Rules[1].ShortDescription.Text != "GO-2024-1" {
		t.Fatalf("a rule without summary uses the id: %+v", run.Tool.Driver.Rules[1])
	}
	levels := []string{run.Results[0].Level, run.Results[1].Level, run.Results[2].Level}
	if strings.Join(levels, ",") != "error,note,warning" {
		t.Fatalf("levels = %v", levels)
	}
	if len(run.Results[0].Locations) != 1 || run.Results[0].Locations[0].PhysicalLocation.ArtifactLocation.URI != "src/Main.java" ||
		run.Results[0].Locations[0].PhysicalLocation.Region.StartLine != 12 {
		t.Fatalf("location = %+v", run.Results[0].Locations)
	}
	empty := SARIFOf(ScanReport{})
	if empty.Runs[0].Results == nil || len(empty.Runs[0].Results) != 0 {
		t.Fatal("an empty report must still have an empty results array")
	}
}

func TestCycloneDXAndSPDX(t *testing.T) {
	report := exportReport()
	bom := CycloneDXOf(report)
	if len(bom.Components) != 2 {
		t.Fatalf("components must be deduplicated: %+v", bom.Components)
	}
	if bom.Components[0].Group != "org.example" || bom.Components[0].Name != "lib" || bom.Components[0].PURL != "pkg:maven/org.example/lib@1.2.3" {
		t.Fatalf("maven component = %+v", bom.Components[0])
	}
	if bom.Components[1].Scope != "optional" {
		t.Fatalf("test scope must be optional: %+v", bom.Components[1])
	}
	vuln := bom.Vulnerabilities[0]
	if vuln.Ratings[0].Method != "CVSSv31" || vuln.Ratings[0].Severity != "critical" || vuln.Description != "<b>bad</b> parser" || len(vuln.References) != 1 {
		t.Fatalf("vulnerability = %+v", vuln)
	}

	spdx := SPDXOf(report)
	packages := spdx["packages"].([]map[string]any)
	if len(packages) != 3 || spdx["spdxVersion"] != "SPDX-2.3" {
		t.Fatalf("spdx = %+v", spdx)
	}
	if id := packages[0]["SPDXID"].(string); id != "SPDXRef-Maven-org.example-lib-1.2.3" {
		t.Fatalf("SPDXID = %q", id)
	}
}

func TestPackageURLAndScoringHelpers(t *testing.T) {
	tests := []struct {
		component Component
		want      string
	}{
		{Component{Ecosystem: EcosystemGo, Name: "example.com/m", Version: "v1"}, "pkg:golang/example.com%2Fm@v1"},
		{Component{Ecosystem: EcosystemPyPI, Name: "requests", Version: "2.0"}, "pkg:pypi/requests@2.0"},
		{Component{Ecosystem: EcosystemCargo, Name: "serde", Version: "1.0"}, "pkg:generic/serde@1.0"},
		{Component{Ecosystem: EcosystemMaven, Name: "plain", Version: "1"}, "pkg:maven//plain@1"},
	}
	for _, tt := range tests {
		if got := PackageURL(tt.component); got != tt.want {
			t.Errorf("PackageURL(%v) = %q, want %q", tt.component.Name, got, tt.want)
		}
	}
	if cycloneMethod(Severity{CVSS40Score: 5}) != "CVSSv40" || cycloneMethod(Severity{}) != "other" {
		t.Fatal("cycloneMethod")
	}
	if severityVector(Severity{CVSS40Vector: "CVSS:4.0/x", CVSS31Vector: "CVSS:3.1/y"}) != "CVSS:4.0/x" {
		t.Fatal("severityVector must prefer 4.0")
	}
	for _, scope := range []Scope{ScopeProvided, ScopeBuild, ScopeCompile} {
		if cycloneScope(scope) != "required" {
			t.Fatalf("scope %s", scope)
		}
	}
	if sanitizeID("a b/c:é") != "a-b-c--" {
		t.Fatalf("sanitizeID = %q", sanitizeID("a b/c:é"))
	}
}

func TestHTMLReportEscapesUserContent(t *testing.T) {
	page := HTMLReport(exportReport())
	if strings.Contains(page, "<b>bad</b>") || !strings.Contains(page, "&lt;b&gt;bad&lt;/b&gt;") {
		t.Fatal("advisory text must be escaped")
	}
	for _, want := range []string{"/work/&lt;app&gt;", "KEV &amp; reachable", "CVE-2024-0001", "https://osv", "Called"} {
		if !strings.Contains(page, want) {
			t.Errorf("HTML report misses %q", want)
		}
	}
}

func TestWorkspaceSettingsRoundTrip(t *testing.T) {
	root := t.TempDir()
	settings, err := LoadWorkspaceSettings(root)
	if err != nil || settings.Version != workspaceSettingsVersion || len(settings.Suppressions) != 0 {
		t.Fatalf("missing file = %+v, %v", settings, err)
	}
	if err := settings.UpsertSuppression(Suppression{AdvisoryIDs: []string{"CVE-1"}}); err == nil {
		t.Fatal("suppression without reason must be refused")
	}
	if err := settings.UpsertSuppression(Suppression{Reason: "why"}); err == nil {
		t.Fatal("suppression without target must be refused")
	}
	if err := settings.UpsertSuppression(Suppression{Reason: "why", Component: "lib"}); err == nil {
		t.Fatal("component-only suppression must be refused")
	}
	for _, suppression := range []Suppression{
		{Reason: "z", Component: "b", AdvisoryIDs: []string{"CVE-1", "CVE-2"}},
		{Reason: "a", Component: "a", AdvisoryIDs: []string{"CVE-3"}},
		{Reason: "replaced", Component: "b", AdvisoryIDs: []string{"CVE-2", "CVE-1"}},
		{Reason: "other set", Component: "b", AdvisoryIDs: []string{"CVE-1"}},
	} {
		if err := settings.UpsertSuppression(suppression); err != nil {
			t.Fatal(err)
		}
	}
	if len(settings.Suppressions) != 3 || settings.Suppressions[0].Reason != "replaced" {
		t.Fatalf("upsert must replace the same advisory set: %+v", settings.Suppressions)
	}
	settings.Version = ""
	if err := SaveWorkspaceSettings(root, settings); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadWorkspaceSettings(root)
	if err != nil || loaded.Version != workspaceSettingsVersion {
		t.Fatalf("load = %+v %v", loaded, err)
	}
	if loaded.Suppressions[0].Component != "a" || loaded.Suppressions[1].Reason != "other set" {
		t.Fatalf("saved order must be stable by component then reason: %+v", loaded.Suppressions)
	}
	if !loaded.RemoveSuppression("CVE-1") || len(loaded.Suppressions) != 1 {
		t.Fatalf("remove = %+v", loaded.Suppressions)
	}
	if loaded.RemoveSuppression("CVE-404") {
		t.Fatal("removing an unknown advisory must report false")
	}
}

func TestWorkspaceSettingsErrors(t *testing.T) {
	root := t.TempDir()
	path := WorkspaceSettingsPath(root)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"suppressions":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if settings, err := LoadWorkspaceSettings(root); err != nil || settings.Version != workspaceSettingsVersion {
		t.Fatalf("missing version must default: %+v %v", settings, err)
	}
	if err := os.WriteFile(path, []byte(`{`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadWorkspaceSettings(root); err == nil || !strings.Contains(err.Error(), "not valid JSON") {
		t.Fatalf("invalid JSON err = %v", err)
	}
	// .adomnia è un file: niente cartella, niente salvataggio.
	blocked := t.TempDir()
	if err := os.WriteFile(filepath.Join(blocked, ".adomnia"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SaveWorkspaceSettings(blocked, WorkspaceSettings{}); err == nil {
		t.Fatal("unwritable folder must fail")
	}
	// Il file di configurazione è una cartella: errore di lettura, non "assente".
	dirRoot := t.TempDir()
	if err := os.MkdirAll(WorkspaceSettingsPath(dirRoot), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadWorkspaceSettings(dirRoot); err == nil {
		t.Fatal("an unreadable settings file must be an error")
	}
}

func TestSuppressionMatching(t *testing.T) {
	finding := Finding{
		Component: Component{Name: "lib"},
		Advisory:  Advisory{ID: "GHSA-1", Aliases: []string{"CVE-2024-1", "GO-1"}},
	}
	now := "2024-06-01T00:00:00Z"
	tests := []struct {
		name        string
		suppression Suppression
		want        bool
	}{
		{"by id", Suppression{Reason: "r", AdvisoryIDs: []string{"GHSA-1"}}, true},
		{"by canonical", Suppression{Reason: "r", AdvisoryIDs: []string{"CVE-2024-1"}}, true},
		{"by alias", Suppression{Reason: "r", AdvisoryIDs: []string{"GO-1"}}, true},
		{"component only", Suppression{Reason: "r", Component: "lib"}, false},
		{"component and advisory", Suppression{Reason: "r", Component: "lib", AdvisoryIDs: []string{"GHSA-1"}}, true},
		{"other component", Suppression{Reason: "r", Component: "x", AdvisoryIDs: []string{"GHSA-1"}}, false},
		{"other advisory", Suppression{Reason: "r", AdvisoryIDs: []string{"CVE-9"}}, false},
		{"no reason", Suppression{AdvisoryIDs: []string{"GHSA-1"}}, false},
		{"expired", Suppression{Reason: "r", AdvisoryIDs: []string{"GHSA-1"}, ExpiresAt: "2024-01-01T00:00:00Z"}, false},
		{"not yet expired", Suppression{Reason: "r", AdvisoryIDs: []string{"GHSA-1"}, ExpiresAt: "2025-01-01T00:00:00Z"}, true},
		{"empty", Suppression{Reason: "r"}, false},
	}
	for _, tt := range tests {
		got := suppressionFor([]Suppression{tt.suppression}, finding, now) != nil
		if got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

// failingEnricher conta le chiamate e fallisce: non deve fermare gli altri.
type failingEnricher struct{ calls int }

func (f *failingEnricher) Name() string { return "broken" }
func (f *failingEnricher) Enrich(context.Context, []Advisory) error {
	f.calls++
	return errors.New("down")
}
func (f *failingEnricher) Status() SourceStatus { return SourceStatus{Name: "broken", Error: "down"} }

func TestScanAppliesSuppressionsEnrichersAndReportsSources(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "lib.manifest"), []byte("version 1.2.3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	adapter := &fakeAdapter{ecosystem: EcosystemGo, name: "example.com/lib", editable: true}
	accepted := testAdvisory("GO-2024-0001", "accepted", "1.2.4", 9)
	active := testAdvisory("GO-2024-0002", "active", "1.2.5", 5)
	source := &fakeSource{byKey: map[string][]Advisory{"Go:example.com/lib@1.2.3": {accepted, active}}}
	enricher := &failingEnricher{}
	cache := NewAdvisoryCache(t.TempDir())
	cache.Put("Go", "warm", "1", nil)
	engine := New([]EcosystemAdapter{adapter}, []Source{source}, []Enricher{enricher}, cache)
	if got := engine.Ecosystems(); len(got) != 1 || got[0] != EcosystemGo {
		t.Fatalf("Ecosystems = %v", got)
	}

	phases := []string{}
	report, err := engine.Scan(context.Background(), ScanRequest{
		Root:         root,
		Suppressions: []Suppression{{Reason: "accepted risk", AdvisoryIDs: []string{"GO-2024-0001"}}},
		Progress:     func(p Progress) { phases = append(phases, p.Phase) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if enricher.calls == 0 {
		t.Fatal("enricher must be called")
	}
	if report.Summary.Ignored != 1 || report.Summary.Findings != 1 {
		t.Fatalf("summary = %+v", report.Summary)
	}
	names := []string{}
	for _, status := range report.Sources {
		names = append(names, status.Name)
	}
	if strings.Join(names, ",") != "Local advisory database,broken,fake" {
		t.Fatalf("sources = %v", names)
	}
	if len(phases) == 0 || phases[0] != "discover" {
		t.Fatalf("progress phases = %v", phases)
	}

	skipped, err := engine.Scan(context.Background(), ScanRequest{Root: root, Ecosystems: []Ecosystem{EcosystemMaven}})
	if err != nil || len(skipped.Findings) != 0 {
		t.Fatalf("unselected ecosystem must be skipped: %+v %v", skipped.Findings, err)
	}
	if _, err := engine.Scan(context.Background(), ScanRequest{}); err == nil {
		t.Fatal("empty root must fail")
	}
}

func TestModelHelpers(t *testing.T) {
	exposures := []struct {
		scope  Scope
		origin Origin
		want   Exposure
	}{
		{ScopeCompile, OriginPlugin, ExposureBuild},
		{ScopeRuntime, OriginDeclared, ExposureRuntime},
		{ScopeSystem, OriginDeclared, ExposureRuntime},
		{ScopeProvided, OriginDeclared, ExposureBuild},
		{ScopeTest, OriginDeclared, ExposureTest},
		{ScopeToolchain, OriginToolchain, ExposureBuild},
		{ScopeImport, OriginDeclared, ExposureUnknown},
	}
	for _, tt := range exposures {
		if got := ExposureOf(tt.scope, tt.origin); got != tt.want {
			t.Errorf("ExposureOf(%s,%s) = %s", tt.scope, tt.origin, got)
		}
	}
	ranges := map[VersionRange]string{
		{Introduced: "1", Fixed: "2"}:        ">= 1, < 2",
		{Fixed: "2"}:                         "< 2",
		{Introduced: "1", LastAffected: "3"}: ">= 1, <= 3",
		{LastAffected: "3"}:                  "<= 3",
		{Introduced: "1"}:                    ">= 1",
		{}:                                   "all versions",
	}
	for rng, want := range ranges {
		if got := rng.String(); got != want {
			t.Errorf("%+v.String() = %q, want %q", rng, got, want)
		}
	}
}

func TestSeverityAndReachabilityHelpers(t *testing.T) {
	v4 := SeverityFromScore(8.1, "CVSS:4.0/AV:N", "ghsa")
	if v4.CVSS40Score != 8.1 || v4.BaseSeverity != "HIGH" || v4.ScoreSource != "ghsa" {
		t.Fatalf("v4 = %+v", v4)
	}
	v3 := SeverityFromScore(5, "CVSS:3.1/AV:N", "nvd")
	if v3.CVSS31Vector == "" || v3.BaseSeverity != "MEDIUM" {
		t.Fatalf("v3 = %+v", v3)
	}
	plain := SeverityFromScore(2, "", "osv")
	if plain.CVSS31Score != 2 || plain.BaseSeverity != "LOW" {
		t.Fatalf("plain = %+v", plain)
	}
	if FormatScore(9.75) != "9.8" && FormatScore(9.75) != "9.7" {
		t.Fatalf("FormatScore = %q", FormatScore(9.75))
	}
	if FormatScore(7) != "7.0" {
		t.Fatalf("FormatScore(7) = %q", FormatScore(7))
	}
	levels := []Reachability{ReachabilityCalled, ReachabilityImported, ReachabilityRequired, ReachabilityPotentiallyReachable, ReachabilityNotReachable, ReachabilityUnknown}
	labels := map[string]bool{}
	notes := map[string]bool{}
	for _, level := range levels {
		labels[level.Label()] = true
		notes[ReachabilityNote(level)] = true
	}
	if len(labels) != len(levels) || len(notes) != len(levels) {
		t.Fatalf("every level needs its own label and note: %v", labels)
	}
}

func TestMergeAdvisoriesFusesAliasesAndSkipsWithdrawn(t *testing.T) {
	left := Advisory{ID: "GHSA-1", Aliases: []string{"CVE-1"}, Summary: "short", Modified: "2024-01", References: []string{"a"},
		Ranges: []VersionRange{{Fixed: "2"}}, Severity: Severity{CVSS31Score: 5}}
	right := Advisory{ID: "CVE-1", Summary: "a longer summary", Details: "details", Published: "2023", Modified: "2024-02",
		References: []string{"a", "b"}, Ranges: []VersionRange{{Fixed: "2"}, {Fixed: "3"}}, Severity: Severity{CVSS31Score: 9}, Sources: []string{"NVD"}}
	withdrawn := Advisory{ID: "GHSA-2", Withdrawn: "2024"}
	merged := mergeAdvisories([]Advisory{left, withdrawn}, []Advisory{right})
	if len(merged) != 1 {
		t.Fatalf("merged = %+v", merged)
	}
	got := merged[0]
	if got.Summary != "a longer summary" || got.Details != "details" || got.Published != "2023" || got.Modified != "2024-02" {
		t.Fatalf("text fields = %+v", got)
	}
	if len(got.References) != 2 || len(got.Ranges) != 2 || got.Severity.CVSS31Score != 9 || got.Sources[0] != "NVD" {
		t.Fatalf("merged lists = %+v", got)
	}
	for _, alias := range got.Aliases {
		if alias == got.ID {
			t.Fatal("the id must not repeat among the aliases")
		}
	}
	if advisoryIdentity(Advisory{ID: "GO-1", Aliases: []string{"", "GHSA-9"}}) != "GHSA-9" || advisoryIdentity(Advisory{ID: "GO-1"}) != "GO-1" {
		t.Fatal("advisoryIdentity fallback")
	}
}

func TestPlanStoreGetAndHelpers(t *testing.T) {
	store, _, plan, _ := setupPlan(t, nil)
	got, found := store.Get(plan.ID)
	if !found || got.ID != plan.ID {
		t.Fatalf("Get = %+v %v", got, found)
	}
	if _, found := store.Get("missing"); found {
		t.Fatal("unknown plan must not be found")
	}
	long := strings.Repeat("a", 3000) + strings.Repeat("b", 3000)
	trimmed := trimOutput(long)
	if !strings.HasPrefix(trimmed, "aaa") || !strings.HasSuffix(trimmed, "bbb") || !strings.Contains(trimmed, "truncated") || len(trimmed) > 4100 {
		t.Fatalf("trimOutput length %d", len(trimmed))
	}
	if trimOutput("short") != "short" {
		t.Fatal("short output must be unchanged")
	}
	if firstMessage("one\r\ntwo") != "one" || firstMessage("single") != "single" {
		t.Fatal("firstMessage")
	}
	summary := verificationSummary([]UpgradeStep{{Status: StepOK}, {Status: StepSkipped}, {Status: StepFailed}})
	if summary != "1 of 3 verification steps ran. 1 skipped. 1 failed." {
		t.Fatalf("summary = %q", summary)
	}
}
