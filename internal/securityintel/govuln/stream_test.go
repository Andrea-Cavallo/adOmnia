package govuln

import (
	"strings"
	"testing"
)

// sampleStream è uno stream govulncheck (protocollo v1) con tre advisory: uno chiamato
// (due tracce, una duplicata), uno solo importato, uno solo richiesto.
const sampleStream = `{"config":{"scanner_version":"v1.1.0","db_last_modified":"2024-05-01T00:00:00Z","go_version":"go1.22.0"}}
{"osv":{"id":"GO-2024-0001","aliases":["CVE-2024-0001"],"summary":"called bug","details":"d","published":"2024-01-01","modified":"2024-02-01",
 "severity":[{"type":"CVSS_V3","score":"CVSS:3.1/AV:N"},{"type":"x","score":""}],
 "references":[{"type":"WEB","url":"https://ref/1"},{"type":"WEB","url":"https://ref/1"},{"type":"WEB","url":""}],
 "database_specific":{"url":"https://custom/GO-2024-0001"}}}
{"osv":{"id":"GO-2024-0002","summary":"imported bug"}}
{"finding":{"osv":"GO-2024-0001","fixed_version":"v1.2.4","trace":[{"module":"example.com/lib","version":"v1.2.3"}]}}
{"finding":{"osv":"GO-2024-0001","trace":[
  {"module":"example.com/lib","version":"v1.2.3","package":"example.com/lib/p","function":"Parse","receiver":"*Parser","position":{"filename":"p/parse.go","line":10,"column":2}},
  {"module":"example.com/app","package":"example.com/app","function":"main","position":{"filename":"main.go","line":5,"column":1}}]}}
{"finding":{"osv":"GO-2024-0001","trace":[
  {"module":"example.com/lib","version":"v1.2.3","package":"example.com/lib/p","function":"Parse","receiver":"*Parser","position":{"filename":"p/parse.go","line":10,"column":2}},
  {"module":"example.com/app","package":"example.com/app","function":"main","position":{"filename":"main.go","line":5,"column":1}}]}}
{"finding":{"osv":"GO-2024-0002","trace":[{"module":"example.com/other","version":"v0.1.0","package":"example.com/other/q"}]}}
{"finding":{"osv":"GO-2024-0003","trace":[]}}
`

func TestParseStreamAggregatesFindings(t *testing.T) {
	report, err := ParseStream([]byte(sampleStream))
	if err != nil {
		t.Fatalf("ParseStream: %v", err)
	}
	if report.ScannerVersion != "v1.1.0" || report.GoVersion != "go1.22.0" || report.DatabaseUpdated != "2024-05-01T00:00:00Z" {
		t.Fatalf("config = %+v", report)
	}
	if len(report.Findings) != 3 {
		t.Fatalf("findings = %+v", report.Findings)
	}
	called, imported, required := report.Findings[0], report.Findings[1], report.Findings[2]
	if called.ID != "GO-2024-0001" || called.Level != LevelCalled || imported.Level != LevelImported || required.Level != LevelRequired {
		t.Fatalf("order/levels = %s %s, %s %s, %s %s", called.ID, called.Level, imported.ID, imported.Level, required.ID, required.Level)
	}
	if called.FixedVersion != "v1.2.4" || called.Module != "example.com/lib" || called.FoundVersion != "v1.2.3" {
		t.Fatalf("called = %+v", called)
	}
	if strings.Join(called.Symbols, ",") != "Parser.Parse" || strings.Join(called.Packages, ",") != "example.com/lib/p" {
		t.Fatalf("symbols=%v packages=%v", called.Symbols, called.Packages)
	}
	if len(called.CallPaths) != 1 {
		t.Fatalf("duplicate call paths must be merged: %d", len(called.CallPaths))
	}
	path := called.CallPaths[0]
	if path[0].Function != "main" || path[1].Function != "Parse" || path[1].Line != 10 || path[0].File != "main.go" {
		t.Fatalf("call path must go from project code to the symbol: %+v", path)
	}
	if called.URL != "https://custom/GO-2024-0001" || len(called.CVSS) != 1 || len(called.References) != 1 || called.Aliases[0] != "CVE-2024-0001" {
		t.Fatalf("advisory data = %+v", called)
	}
	if imported.URL != AdvisoryURL+"GO-2024-0002" || imported.Summary != "imported bug" {
		t.Fatalf("imported = %+v", imported)
	}
}

func TestParseStreamRejectsGarbageButKeepsTruncatedOutput(t *testing.T) {
	if _, err := ParseStream([]byte("not json")); err == nil {
		t.Fatal("non-JSON output must be an error")
	}
	truncated := `{"finding":{"osv":"GO-1","trace":[{"module":"m","package":"p"}]}}` + "\n{\"finding\":"
	report, err := ParseStream([]byte(truncated))
	if err != nil || len(report.Findings) != 1 {
		t.Fatalf("truncated output must keep what was read: %+v %v", report, err)
	}
	empty, err := ParseStream(nil)
	if err != nil || empty.Findings == nil || len(empty.Findings) != 0 {
		t.Fatalf("empty output = %+v %v", empty, err)
	}
}

func TestLevelHelpers(t *testing.T) {
	tests := []struct{ function, pkg, want string }{
		{"F", "p", LevelCalled},
		{"", "p", LevelImported},
		{"", "", LevelRequired},
	}
	for _, tt := range tests {
		if got := LevelOf(tt.function, tt.pkg); got != tt.want {
			t.Errorf("LevelOf(%q,%q) = %s", tt.function, tt.pkg, got)
		}
	}
	if !(LevelRank(LevelCalled) > LevelRank(LevelImported) && LevelRank(LevelImported) > LevelRank(LevelRequired)) {
		t.Fatal("LevelRank order")
	}
	if qualifiedSymbol(frameEntry{Function: "F"}) != "F" {
		t.Fatal("qualifiedSymbol without receiver")
	}
	findings := []Finding{{ID: "b", Module: "m", Level: LevelRequired}, {ID: "a", Module: "m", Level: LevelRequired}, {ID: "z", Module: "a", Level: LevelRequired}}
	SortFindings(findings)
	if findings[0].ID != "z" || findings[1].ID != "a" {
		t.Fatalf("sort = %+v", findings)
	}
	paths := [][]Frame{{{Function: "a"}}}
	if containsCallPath(paths, []Frame{{Function: "a"}, {Function: "b"}}) || containsCallPath(paths, []Frame{{Function: "x"}}) {
		t.Fatal("different paths must not match")
	}
}
