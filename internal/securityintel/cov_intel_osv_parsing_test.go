package securityintel

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

func TestCovIntelNormalizeOSVEntryEventTransitions(t *testing.T) {
	const fixture = `{
		"id":"GHSA-range",
		"aliases":["CVE-2025-0001"],
		"severity":[{"type":"CVSS_V3","score":"5.0"}],
		"affected":[
			{
				"package":{"name":"g:a","ecosystem":"Maven"},
				"database_specific":{"severity":"HIGH"},
				"ranges":[{"type":"ECOSYSTEM","events":[
					{"introduced":"1.0"},
					{"introduced":"2.0"},
					{"fixed":"2.1"},
					{"last_affected":"2.5"},
					{"introduced":"3.0"},
					{"limit":"9.0"}
				]}]
			},
			{
				"package":{"name":"g:other","ecosystem":"Maven"},
				"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"99.0"}]}]
			}
		],
		"references":[
			{"type":"WEB","url":"https://example.test/advisory"},
			{"type":"WEB","url":"https://example.test/advisory"},
			{"type":"WEB","url":""}
		]
	}`
	var entry osvEntry
	if err := json.Unmarshal([]byte(fixture), &entry); err != nil {
		t.Fatalf("decode in-memory OSV fixture: %v", err)
	}
	component := Component{Ecosystem: EcosystemMaven, Name: "g:a", Version: "2.0"}
	advisory := normalizeOSVEntry(entry, component)
	if advisory.ID != "GHSA-range" || advisory.CVE() != "CVE-2025-0001" || strings.Join(advisory.Sources, ",") != "OSV" {
		t.Fatalf("normalized identity = %+v", advisory)
	}
	wantRanges := []VersionRange{
		{Introduced: "1.0"},
		{Introduced: "2.0", Fixed: "2.1"},
		{LastAffected: "2.5"},
		{Introduced: "3.0"},
	}
	if len(advisory.Ranges) != len(wantRanges) {
		t.Fatalf("ranges = %+v, want %+v", advisory.Ranges, wantRanges)
	}
	for index := range wantRanges {
		if advisory.Ranges[index] != wantRanges[index] {
			t.Errorf("range %d = %+v, want %+v", index, advisory.Ranges[index], wantRanges[index])
		}
	}
	if strings.Join(advisory.FixedVersions, ",") != "2.1" {
		t.Errorf("fixed versions = %v, want only the matching package fix", advisory.FixedVersions)
	}
	wantReadable := ">= 1.0|>= 2.0, < 2.1|<= 2.5|>= 3.0"
	if strings.Join(advisory.VulnerableRanges, "|") != wantReadable {
		t.Errorf("readable ranges = %q, want %q", strings.Join(advisory.VulnerableRanges, "|"), wantReadable)
	}
	if len(advisory.References) != 1 || advisory.References[0] != "https://example.test/advisory" {
		t.Errorf("references = %v, want distinct non-empty URLs", advisory.References)
	}
	if advisory.Severity.CVSS31Score != 5 || advisory.Severity.BaseSeverity != "HIGH" || advisory.Severity.ScoreSource != "osv" {
		t.Errorf("severity = %+v, want numeric OSV score and affected HIGH class", advisory.Severity)
	}
}

func TestCovIntelNormalizeOSVEntryTopLevelSeverityPrecedence(t *testing.T) {
	const fixture = `{
		"id":"GHSA-severity",
		"database_specific":{"severity":"moderate"},
		"affected":[{
			"package":{"name":"requests","ecosystem":"PyPI"},
			"database_specific":{"severity":"CRITICAL"}
		}]
	}`
	var entry osvEntry
	if err := json.Unmarshal([]byte(fixture), &entry); err != nil {
		t.Fatal(err)
	}
	advisory := normalizeOSVEntry(entry, Component{Ecosystem: EcosystemPyPI, Name: "requests", Version: "1"})
	if advisory.Severity.BaseSeverity != "MEDIUM" {
		t.Fatalf("top-level database severity must be authoritative, got %+v", advisory.Severity)
	}
}

func TestCovIntelAppendDistinctStringEmptyDuplicateAndNew(t *testing.T) {
	values := appendDistinctString(nil, "")
	if len(values) != 0 {
		t.Fatalf("empty value was appended: %v", values)
	}
	values = appendDistinctString(values, "A")
	values = appendDistinctString(values, "A")
	values = appendDistinctString(values, "B")
	if strings.Join(values, ",") != "A,B" {
		t.Fatalf("appendDistinctString() = %v, want A,B", values)
	}
}

func TestCovIntelAdvisoryCVECollectionAndFloatParsing(t *testing.T) {
	advisories := []Advisory{
		{ID: "GHSA-1", Aliases: []string{"CVE-2025-0001"}},
		{ID: "CVE-2025-0001"},
		{ID: "GO-2025-0001", Aliases: []string{"", "GHSA-2"}},
		{ID: "CVE-2025-0002"},
		{ID: "GHSA-3", Aliases: []string{"CVE-2025-0002"}},
	}
	if got := strings.Join(advisoryCVEs(advisories), ","); got != "CVE-2025-0001,CVE-2025-0002" {
		t.Fatalf("advisoryCVEs() = %q, want distinct CVEs in stable order", got)
	}
	for _, testCase := range []struct {
		value string
		want  float64
		ok    bool
	}{{" 0.75 ", 0.75, true}, {"1e-2", 0.01, true}, {"-0.5", -0.5, true}, {"", 0, false}, {"not-a-number", 0, false}} {
		got, ok := parseFloat(testCase.value)
		if got != testCase.want || ok != testCase.ok {
			t.Errorf("parseFloat(%q) = %v, %v, want %v, %v", testCase.value, got, ok, testCase.want, testCase.ok)
		}
	}
	entry := epssEntry{EPSS: "bad", Percentile: " 0.9 "}
	if entry.EPSSValue() != 0 || entry.PercentileValue() != 0.9 {
		t.Fatalf("EPSS entry values = %v, %v", entry.EPSSValue(), entry.PercentileValue())
	}
}

func TestCovIntelEnrichmentStatusEndpointsWithoutRequests(t *testing.T) {
	epss := &EPSSSource{}
	if epss.Name() != "EPSS" || epss.Status().Endpoint != epssEndpoint {
		t.Fatalf("default EPSS status = %+v", epss.Status())
	}
	epss.Endpoint = "https://mirror.example.test/epss"
	if epss.Status().Endpoint != epss.Endpoint {
		t.Fatalf("custom EPSS endpoint = %+v", epss.Status())
	}
	kev := &KEVSource{}
	if kev.Name() != "CISA KEV" || kev.Status().Endpoint != kevEndpoint {
		t.Fatalf("default KEV status = %+v", kev.Status())
	}
	kev.Endpoint = "https://mirror.example.test/kev"
	if kev.Status().Endpoint != kev.Endpoint {
		t.Fatalf("custom KEV endpoint = %+v", kev.Status())
	}
}
