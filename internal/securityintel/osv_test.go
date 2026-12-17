package securityintel

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// osvFixture è una risposta OSV realistica: una voce con alias CVE, vettore CVSS 3.1,
// due pacchetti nella stessa voce (solo uno è il nostro) e un riferimento duplicato.
const osvFixture = `{"results":[{"vulns":[{
  "id":"GHSA-aaaa-bbbb-cccc",
  "aliases":["CVE-2024-1234"],
  "summary":"Remote code execution",
  "details":"long details",
  "published":"2024-01-01T00:00:00Z",
  "modified":"2024-02-01T00:00:00Z",
  "severity":[{"type":"CVSS_V3","score":"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"}],
  "affected":[
    {"package":{"name":"org.example:lib","ecosystem":"Maven"},
     "ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"1.2.4"},{"introduced":"2.0.0"},{"last_affected":"2.0.5"}]}]},
    {"package":{"name":"org.other:lib","ecosystem":"Maven"},
     "ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"9.9.9"}]}]}
  ],
  "references":[{"type":"WEB","url":"https://example.test/a"},{"type":"WEB","url":"https://example.test/a"},{"type":"WEB","url":""}]
},{"id":""}]},{"vulns":[]}]}`

func TestOSVSourceQueriesBatchAndNormalizes(t *testing.T) {
	var received osvBatchRequest
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("unexpected request %s %q", r.Method, r.Header.Get("Content-Type"))
		}
		if err := json.UnmarshalRead(r.Body, &received); err != nil {
			t.Errorf("decode request: %v", err)
		}
		_, _ = io.WriteString(w, osvFixture)
	}))
	defer server.Close()

	cache := NewAdvisoryCache(t.TempDir())
	source := &OSVSource{Endpoint: server.URL, HTTPClient: server.Client(), Cache: cache}
	vulnerable := Component{Ecosystem: EcosystemMaven, Name: "org.example:lib", Version: "1.2.3"}
	clean := Component{Ecosystem: EcosystemMaven, Name: "org.example:clean", Version: "1.0.0"}
	components := []Component{vulnerable, clean, {Ecosystem: EcosystemMaven, Name: "no-version"}}

	results, err := source.Query(context.Background(), components)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(received.Queries) != 2 {
		t.Fatalf("components without a version must not be queried, got %d queries", len(received.Queries))
	}
	if received.Queries[0].Package.Ecosystem != "Maven" || received.Queries[0].Version != "1.2.3" {
		t.Fatalf("query = %+v", received.Queries[0])
	}
	if _, found := results[clean.Key()]; found {
		t.Fatalf("a clean component must not get advisories")
	}
	advisories := results[vulnerable.Key()]
	if len(advisories) != 1 {
		t.Fatalf("advisories = %+v (empty IDs must be dropped)", advisories)
	}
	advisory := advisories[0]
	if advisory.CVE() != "CVE-2024-1234" || advisory.Sources[0] != "OSV" {
		t.Fatalf("advisory identity = %+v", advisory)
	}
	wantRanges := []VersionRange{{Introduced: "0", Fixed: "1.2.4"}, {Introduced: "2.0.0", LastAffected: "2.0.5"}}
	if len(advisory.Ranges) != 2 || advisory.Ranges[0] != wantRanges[0] || advisory.Ranges[1] != wantRanges[1] {
		t.Fatalf("ranges must come only from the matching package: %+v", advisory.Ranges)
	}
	if strings.Join(advisory.FixedVersions, ",") != "1.2.4" {
		t.Fatalf("fixed versions = %v", advisory.FixedVersions)
	}
	if strings.Join(advisory.VulnerableRanges, "|") != ">= 0, < 1.2.4|>= 2.0.0, <= 2.0.5" {
		t.Fatalf("vulnerable ranges = %v", advisory.VulnerableRanges)
	}
	if len(advisory.References) != 1 {
		t.Fatalf("references must be distinct and non empty: %v", advisory.References)
	}
	if advisory.Severity.CVSS31Score != 9.8 || advisory.Severity.Class() != "CRITICAL" {
		t.Fatalf("severity = %+v", advisory.Severity)
	}
	status := source.Status()
	if status.Name != "OSV" || status.Endpoint != server.URL || status.Offline || status.Error != "" {
		t.Fatalf("status = %+v", status)
	}

	// La seconda scansione legge dalla cache: nessuna nuova richiesta di rete.
	again, err := source.Query(context.Background(), []Component{vulnerable})
	if err != nil {
		t.Fatalf("cached Query: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("cached component must not hit the network, calls=%d", calls.Load())
	}
	if len(again[vulnerable.Key()]) != 1 || !source.Status().Offline {
		t.Fatalf("cached result = %+v status=%+v", again, source.Status())
	}
}

func TestOSVSourceErrorsAndDegradedCache(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		want    string
	}{
		{"http status", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{}`)
		}, "HTTP 503"},
		{"invalid body", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `not json`)
		}, "OSV response"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(tt.handler)
			defer server.Close()
			source := &OSVSource{Endpoint: server.URL, HTTPClient: server.Client()}
			component := Component{Ecosystem: EcosystemGo, Name: "example.com/m", Version: "v1.0.0"}
			_, err := source.Query(context.Background(), []Component{component})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
			if !strings.Contains(source.Status().Error, tt.want) {
				t.Fatalf("status error = %q", source.Status().Error)
			}

			// Con una cache calda per un altro componente la scansione degrada, non fallisce.
			cache := NewAdvisoryCache(t.TempDir())
			cached := Component{Ecosystem: EcosystemGo, Name: "example.com/cached", Version: "v1.0.0"}
			cache.Put("Go", cached.Name, cached.Version, []Advisory{{ID: "GO-1"}})
			source.Cache = cache
			results, err := source.Query(context.Background(), []Component{cached, component})
			if err != nil || len(results[cached.Key()]) != 1 {
				t.Fatalf("degraded results = %+v err=%v", results, err)
			}
		})
	}
}

func TestOSVSourceDefaultEndpointAndUnreachable(t *testing.T) {
	source := &OSVSource{}
	if source.Status().Endpoint != osvBatchEndpoint {
		t.Fatalf("default endpoint = %q", source.Status().Endpoint)
	}
	server := httptest.NewServer(http.NotFoundHandler())
	url := server.URL
	server.Close()
	source = &OSVSource{Endpoint: url, HTTPClient: &http.Client{}}
	_, err := source.Query(context.Background(), []Component{{Ecosystem: EcosystemGo, Name: "m", Version: "1"}})
	if err == nil || !strings.Contains(err.Error(), "OSV query") {
		t.Fatalf("closed server err = %v", err)
	}
	source = &OSVSource{Endpoint: "://bad", HTTPClient: &http.Client{}}
	if _, err := source.Query(context.Background(), []Component{{Name: "m", Version: "1"}}); err == nil {
		t.Fatalf("invalid endpoint must fail")
	}
}

func TestApplyOSVSeverityAndParseScore(t *testing.T) {
	tests := []struct {
		name  string
		score string
		check func(Severity) bool
	}{
		{"empty", "  ", func(s Severity) bool { return s == Severity{} }},
		{"numeric", "7.5", func(s Severity) bool { return s.CVSS31Score == 7.5 && s.ScoreSource == "osv" }},
		{"out of range", "12", func(s Severity) bool { return s == Severity{} }},
		{"garbage", "high", func(s Severity) bool { return s == Severity{} }},
		{"cvss4", "CVSS:4.0/AV:N", func(s Severity) bool { return s.CVSS40Vector == "CVSS:4.0/AV:N" }},
		{"cvss3", "CVSS:3.0/AV:N", func(s Severity) bool { return s.CVSS31Vector == "CVSS:3.0/AV:N" }},
		{"cvss2", "CVSS:2.0/AV:N", func(s Severity) bool { return s == Severity{} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var severity Severity
			applyOSVSeverity(&severity, osvSeverity{Score: tt.score})
			if !tt.check(severity) {
				t.Fatalf("severity = %+v", severity)
			}
		})
	}
	if _, ok := parseScore("-1"); ok {
		t.Fatal("negative score must be rejected")
	}
}

func TestNormalizeOSVEntrySeverityFromDatabaseSpecific(t *testing.T) {
	entry := osvEntry{ID: "PYSEC-1"}
	entry.DatabaseSpecific.Severity = "moderate"
	affected := osvAffected{}
	affected.Package.Name = "requests"
	affected.Package.Ecosystem = "PyPI"
	affected.DatabaseSpecific.Severity = "HIGH"
	affected.Ranges = append(affected.Ranges, struct {
		Type   string `json:"type"`
		Events []struct {
			Introduced   string `json:"introduced"`
			Fixed        string `json:"fixed"`
			LastAffected string `json:"last_affected"`
			Limit        string `json:"limit"`
		} `json:"events"`
	}{Type: "ECOSYSTEM", Events: []struct {
		Introduced   string `json:"introduced"`
		Fixed        string `json:"fixed"`
		LastAffected string `json:"last_affected"`
		Limit        string `json:"limit"`
	}{{Introduced: "2.0"}}})
	entry.Affected = []osvAffected{affected}

	advisory := normalizeOSVEntry(entry, Component{Ecosystem: EcosystemPyPI, Name: "requests", Version: "2.1"})
	// La severità della voce prevale su quella del pacchetto.
	if advisory.Severity.BaseSeverity != "MEDIUM" {
		t.Fatalf("base severity = %q", advisory.Severity.BaseSeverity)
	}
	if len(advisory.Ranges) != 1 || advisory.Ranges[0] != (VersionRange{Introduced: "2.0"}) {
		t.Fatalf("open range = %+v", advisory.Ranges)
	}
	// Lo stesso nome in un altro ecosistema non conta.
	other := normalizeOSVEntry(entry, Component{Ecosystem: EcosystemCargo, Name: "requests", Version: "2.1"})
	if len(other.Ranges) != 0 {
		t.Fatalf("other ecosystem ranges = %+v", other.Ranges)
	}
}

func TestAffectedMatches(t *testing.T) {
	named := func(name, ecosystem string) osvAffected {
		var affected osvAffected
		affected.Package.Name = name
		affected.Package.Ecosystem = ecosystem
		return affected
	}
	component := Component{Ecosystem: EcosystemGo, Name: "example.com/m"}
	tests := []struct {
		name     string
		affected osvAffected
		want     bool
	}{
		{"same", named("example.com/m", "Go"), true},
		{"other ecosystem", named("example.com/m", "PyPI"), false},
		{"no package name", named("", "Go"), true},
		{"other package", named("example.com/x", "Go"), false},
		{"no ecosystem", named("example.com/m", ""), true},
	}
	for _, tt := range tests {
		if got := affectedMatches(tt.affected, component); got != tt.want {
			t.Errorf("%s: got %v", tt.name, got)
		}
	}
	if componentByKey("missing", []Component{component}).Name != "" {
		t.Fatal("unknown key must yield an empty component")
	}
}

func TestEPSSSourceEnrichesCVEs(t *testing.T) {
	var query string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query().Get("cve")
		_, _ = io.WriteString(w, `{"data":[{"cve":"cve-2024-1","epss":"0.72","percentile":"0.98"},{"cve":"CVE-2024-2","epss":"x","percentile":""}]}`)
	}))
	defer server.Close()

	advisories := []Advisory{
		{ID: "GHSA-1", Aliases: []string{"CVE-2024-1"}},
		{ID: "CVE-2024-1"},
		{ID: "CVE-2024-2"},
		{ID: "GO-2024-1"},
		{ID: "CVE-2024-3"},
	}
	source := &EPSSSource{Endpoint: server.URL, HTTPClient: server.Client()}
	if err := source.Enrich(context.Background(), advisories); err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if query != "CVE-2024-1,CVE-2024-2,CVE-2024-3" {
		t.Fatalf("distinct CVEs in order expected, got %q", query)
	}
	if advisories[0].Severity.EPSS != 0.72 || advisories[0].Severity.EPSSPercentile != 0.98 || advisories[1].Severity.EPSS != 0.72 {
		t.Fatalf("EPSS not applied: %+v", advisories[:2])
	}
	if advisories[2].Severity.EPSS != 0 || advisories[3].Severity.EPSS != 0 || advisories[4].Severity.EPSS != 0 {
		t.Fatalf("unparseable / missing values must stay zero: %+v", advisories[2:])
	}
	status := source.Status()
	if status.Name != "EPSS" || status.Endpoint != server.URL || status.Error != "" {
		t.Fatalf("status = %+v", status)
	}
}

func TestEPSSSourceNoCVEsAndErrors(t *testing.T) {
	source := &EPSSSource{}
	if err := source.Enrich(context.Background(), []Advisory{{ID: "GO-1"}}); err != nil {
		t.Fatalf("no CVE must not fail: %v", err)
	}
	if !source.Status().Offline || source.Status().Endpoint != epssEndpoint {
		t.Fatalf("status = %+v", source.Status())
	}
	tests := []struct {
		name    string
		handler http.HandlerFunc
		want    string
	}{
		{"status", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }, "HTTP 429"},
		{"body", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "{") }, "EPSS response"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(tt.handler)
			defer server.Close()
			source := &EPSSSource{Endpoint: server.URL, HTTPClient: server.Client()}
			err := source.Enrich(context.Background(), []Advisory{{ID: "CVE-2024-9"}})
			if err == nil || !strings.Contains(err.Error(), tt.want) || source.Status().Error == "" {
				t.Fatalf("err = %v status=%+v", err, source.Status())
			}
		})
	}
	bad := &EPSSSource{Endpoint: "://bad", HTTPClient: &http.Client{}}
	if err := bad.Enrich(context.Background(), []Advisory{{ID: "CVE-1-1"}}); err == nil {
		t.Fatal("invalid endpoint must fail")
	}
}

func TestEPSSSourceSplitsLargeBatches(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if n := len(strings.Split(r.URL.Query().Get("cve"), ",")); n > epssBatchLimit {
			t.Errorf("batch of %d CVEs", n)
		}
		_, _ = io.WriteString(w, `{"data":[]}`)
	}))
	defer server.Close()
	advisories := make([]Advisory, epssBatchLimit+5)
	for index := range advisories {
		advisories[index].ID = "CVE-2024-" + strings.Repeat("1", index+1)
	}
	source := &EPSSSource{Endpoint: server.URL, HTTPClient: server.Client()}
	if err := source.Enrich(context.Background(), advisories); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("calls = %d, want 2", calls.Load())
	}
}

func TestKEVSourceMarksExploitedAdvisories(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"dateReleased":"2024-05-01","vulnerabilities":[
		  {"cveID":"cve-2024-1","dueDate":"2024-06-01","knownRansomwareCampaignUse":"Known"},
		  {"cveID":"CVE-2024-2","dueDate":"2024-07-01","knownRansomwareCampaignUse":"Unknown"}]}`)
	}))
	defer server.Close()
	advisories := []Advisory{{ID: "CVE-2024-1"}, {ID: "GHSA-x", Aliases: []string{"CVE-2024-2"}}, {ID: "CVE-2024-3"}, {ID: "GO-1"}}
	source := &KEVSource{Endpoint: server.URL, HTTPClient: server.Client()}
	if err := source.Enrich(context.Background(), advisories); err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	first, second := advisories[0].Severity, advisories[1].Severity
	if !first.KEV || first.KEVDueDate != "2024-06-01" || !first.KEVRansomwareCampaign {
		t.Fatalf("first = %+v", first)
	}
	if !second.KEV || second.KEVRansomwareCampaign {
		t.Fatalf("second = %+v", second)
	}
	if advisories[2].Severity.KEV || advisories[3].Severity.KEV {
		t.Fatal("advisories outside the catalog must not be marked")
	}
	status := source.Status()
	if status.Name != "CISA KEV" || status.LastUpdated != "2024-05-01" || status.Endpoint != server.URL {
		t.Fatalf("status = %+v", status)
	}
}

func TestKEVSourceEmptyAndErrors(t *testing.T) {
	source := &KEVSource{}
	if err := source.Enrich(context.Background(), nil); err != nil || !source.Status().Offline || source.Status().Endpoint != kevEndpoint {
		t.Fatalf("empty enrich err=%v status=%+v", err, source.Status())
	}
	tests := []struct {
		name    string
		handler http.HandlerFunc
		want    string
	}{
		{"status", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }, "HTTP 403"},
		{"body", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "[") }, "KEV catalog"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(tt.handler)
			defer server.Close()
			source := &KEVSource{Endpoint: server.URL, HTTPClient: server.Client()}
			err := source.Enrich(context.Background(), []Advisory{{ID: "CVE-1-1"}})
			if err == nil || !strings.Contains(err.Error(), tt.want) || source.Status().Error == "" {
				t.Fatalf("err = %v", err)
			}
		})
	}
	bad := &KEVSource{Endpoint: "://bad", HTTPClient: &http.Client{}}
	if err := bad.Enrich(context.Background(), []Advisory{{ID: "CVE-1-1"}}); err == nil {
		t.Fatal("invalid endpoint must fail")
	}
	server := httptest.NewServer(http.NotFoundHandler())
	closedURL := server.URL
	server.Close()
	closed := &KEVSource{Endpoint: closedURL, HTTPClient: &http.Client{}}
	if err := closed.Enrich(context.Background(), []Advisory{{ID: "CVE-1-1"}}); err == nil || !strings.Contains(err.Error(), "KEV download") {
		t.Fatalf("closed server err = %v", err)
	}
}
