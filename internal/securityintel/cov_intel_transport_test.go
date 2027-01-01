package securityintel

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

// nilContext is the nil context the guards under test must reject; a literal nil trips SA1012.
var nilContext context.Context

type covIntelRoundTripFunc func(*http.Request) (*http.Response, error)

func (f covIntelRoundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func covIntelHTTPResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestCovIntelEPSSDefaultEndpointUsesInMemoryTransport(t *testing.T) {
	var requested *http.Request
	client := &http.Client{Transport: covIntelRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		requested = request
		return covIntelHTTPResponse(http.StatusOK, `{"data":[]}`), nil
	})}
	source := &EPSSSource{HTTPClient: client}
	if err := source.Enrich(context.Background(), []Advisory{{ID: "CVE-2025-0001"}}); err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if requested == nil || requested.URL.Host != "api.first.org" || requested.URL.Path != "/data/v1/epss" || requested.URL.Query().Get("cve") != "CVE-2025-0001" {
		t.Fatalf("EPSS request = %+v, want default FIRST endpoint and CVE query", requested)
	}
	if status := source.Status(); status.Endpoint != epssEndpoint || status.Offline || status.Error != "" {
		t.Fatalf("EPSS status = %+v", status)
	}
}

func TestCovIntelKEVDefaultEndpointUsesInMemoryTransport(t *testing.T) {
	var requested *http.Request
	client := &http.Client{Transport: covIntelRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		requested = request
		return covIntelHTTPResponse(http.StatusOK, `{"dateReleased":"2025-01-01","vulnerabilities":[]}`), nil
	})}
	source := &KEVSource{HTTPClient: client}
	if err := source.Enrich(context.Background(), []Advisory{{ID: "CVE-2025-0001"}}); err != nil {
		t.Fatalf("Enrich: %v", err)
	}
	if requested == nil || requested.URL.Host != "www.cisa.gov" {
		t.Fatalf("KEV request = %+v, want default CISA endpoint", requested)
	}
	if status := source.Status(); status.Endpoint != kevEndpoint || status.LastUpdated != "2025-01-01" || status.Offline {
		t.Fatalf("KEV status = %+v", status)
	}
}

func TestCovIntelEnrichmentNilClientRejectsInvalidEndpointBeforeTransport(t *testing.T) {
	epss := &EPSSSource{Endpoint: "://bad"}
	if err := epss.Enrich(context.Background(), []Advisory{{ID: "CVE-2025-0001"}}); err == nil || !strings.Contains(err.Error(), "EPSS endpoint") {
		t.Fatalf("EPSS invalid endpoint error = %v", err)
	}
	if epss.Status().Error == "" {
		t.Fatal("EPSS failure must be reflected in status")
	}
	kev := &KEVSource{Endpoint: "://bad"}
	if err := kev.Enrich(context.Background(), []Advisory{{ID: "CVE-2025-0001"}}); err == nil || !strings.Contains(err.Error(), "KEV request") {
		t.Fatalf("KEV invalid endpoint error = %v", err)
	}
	if kev.Status().Error == "" {
		t.Fatal("KEV failure must be reflected in status")
	}
}

func TestCovIntelFetchEPSSRequestAndTransportErrors(t *testing.T) {
	client := &http.Client{Transport: covIntelRoundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("transport must not be called for an invalid context")
		return nil, nil
	})}
	if _, err := fetchEPSS(nilContext, client, "https://example.test/epss", []string{"CVE-2025-0001"}); err == nil || !strings.Contains(err.Error(), "EPSS request") {
		t.Fatalf("nil context error = %v, want EPSS request error", err)
	}

	offline := errors.New("offline")
	client = &http.Client{Transport: covIntelRoundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, offline
	})}
	if _, err := fetchEPSS(context.Background(), client, "https://example.test/epss", []string{"CVE-2025-0001"}); err == nil || !strings.Contains(err.Error(), "EPSS query") || !errors.Is(err, offline) {
		t.Fatalf("transport error = %v, want wrapped EPSS query failure", err)
	}
}

func TestCovIntelOSVDefaultEndpointUsesInMemoryTransport(t *testing.T) {
	var requested *http.Request
	client := &http.Client{Transport: covIntelRoundTripFunc(func(request *http.Request) (*http.Response, error) {
		requested = request
		return covIntelHTTPResponse(http.StatusOK, `{"results":[]}`), nil
	})}
	source := &OSVSource{HTTPClient: client}
	component := Component{Ecosystem: EcosystemGo, Name: "example.com/m", Version: "1"}
	if _, err := source.queryBatch(context.Background(), []Component{component}); err != nil {
		t.Fatalf("queryBatch: %v", err)
	}
	if requested == nil || requested.URL.String() != osvBatchEndpoint || requested.Method != http.MethodPost || requested.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("OSV request = %+v, want default batch endpoint and JSON POST", requested)
	}
}

func TestCovIntelOSVNilClientRejectsInvalidEndpointBeforeTransport(t *testing.T) {
	source := &OSVSource{Endpoint: "://bad"}
	component := Component{Ecosystem: EcosystemGo, Name: "example.com/m", Version: "1"}
	if _, err := source.queryBatch(context.Background(), []Component{component}); err == nil || !strings.Contains(err.Error(), "OSV request") {
		t.Fatalf("OSV invalid endpoint error = %v", err)
	}
}

func TestCovIntelOSVIgnoresResultsBeyondBatch(t *testing.T) {
	client := &http.Client{Transport: covIntelRoundTripFunc(func(*http.Request) (*http.Response, error) {
		return covIntelHTTPResponse(http.StatusOK, `{"results":[{},{}]}`), nil
	})}
	source := &OSVSource{Endpoint: "https://example.test/osv", HTTPClient: client}
	component := Component{Ecosystem: EcosystemGo, Name: "example.com/m", Version: "1"}
	results, err := source.queryBatch(context.Background(), []Component{component})
	if err != nil {
		t.Fatalf("queryBatch: %v", err)
	}
	if len(results) != 0 {
		t.Fatalf("extra batch results must be ignored, got %+v", results)
	}
}

func TestCovIntelOSVCapsAdvisoriesPerComponent(t *testing.T) {
	body := `{"results":[{"vulns":[` + strings.Repeat(`{"id":"GO-1"},`, osvMaxAdvisories) + `{"id":"GO-last"}]}]}`
	client := &http.Client{Transport: covIntelRoundTripFunc(func(*http.Request) (*http.Response, error) {
		return covIntelHTTPResponse(http.StatusOK, body), nil
	})}
	source := &OSVSource{Endpoint: "https://example.test/osv", HTTPClient: client}
	component := Component{Ecosystem: EcosystemGo, Name: "example.com/m", Version: "1"}
	results, err := source.queryBatch(context.Background(), []Component{component})
	if err != nil {
		t.Fatalf("queryBatch: %v", err)
	}
	advisories := results[component.Key()]
	if len(advisories) != osvMaxAdvisories {
		t.Fatalf("advisory count = %d, want cap %d", len(advisories), osvMaxAdvisories)
	}
	if advisories[len(advisories)-1].ID != "GO-1" {
		t.Fatalf("cap must retain the first %d advisories, last ID = %q", osvMaxAdvisories, advisories[len(advisories)-1].ID)
	}
}
