package nettools

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/miekg/dns"
)

// startFakeDNS serves a tiny zone on a local UDP port:
//   - *.example.test answers every common record type,
//   - missing.example.test is NXDOMAIN with an SOA in the authority section,
//   - delegated.example.test returns an NS delegation and no answer,
//   - refused.example.test is REFUSED.
func startFakeDNS(t *testing.T) string {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &dns.Server{PacketConn: conn, Handler: dns.HandlerFunc(fakeDNSHandler)}
	started := make(chan struct{})
	server.NotifyStartedFunc = func() { close(started) }
	go func() { _ = server.ActivateAndServe() }()
	<-started
	t.Cleanup(func() { _ = server.Shutdown() })
	return conn.LocalAddr().String()
}

func fakeDNSHandler(w dns.ResponseWriter, req *dns.Msg) {
	m := new(dns.Msg)
	m.SetReply(req)
	q := req.Question[0]
	switch q.Name {
	case "missing.example.test.":
		m.Rcode = dns.RcodeNameError
		soa, _ := dns.NewRR("example.test. 120 IN SOA ns1.example.test. admin.example.test. 7 3600 600 86400 60")
		m.Ns = append(m.Ns, soa)
	case "delegated.example.test.":
		ns, _ := dns.NewRR("delegated.example.test. 300 IN NS ns.other.test.")
		m.Ns = append(m.Ns, ns)
	case "refused.example.test.":
		m.Rcode = dns.RcodeRefused
	default:
		records := map[uint16]string{
			dns.TypeA:     q.Name + " 60 IN A 10.0.0.1",
			dns.TypeAAAA:  q.Name + " 60 IN AAAA ::1",
			dns.TypeCNAME: q.Name + " 60 IN CNAME target.example.test.",
			dns.TypeMX:    q.Name + " 60 IN MX 10 mail.example.test.",
			dns.TypeTXT:   q.Name + ` 60 IN TXT "v=spf1" "-all"`,
			dns.TypeNS:    q.Name + " 60 IN NS ns1.example.test.",
			dns.TypeSOA:   q.Name + " 60 IN SOA ns1.example.test. admin.example.test. 1 2 3 4 5",
			dns.TypeSRV:   q.Name + " 60 IN SRV 5 0 8080 svc.example.test.",
			dns.TypeCAA:   q.Name + ` 60 IN CAA 0 issue "letsencrypt.org"`,
			dns.TypePTR:   q.Name + " 60 IN PTR host.example.test.",
			dns.TypeHINFO: q.Name + ` 60 IN HINFO "x86" "linux"`,
			dns.TypeLOC:   q.Name + " 60 IN LOC 52 22 23.000 N 4 53 32.000 E -2.00m 0.00m 10000m 10m",
		}
		if text, ok := records[q.Qtype]; ok {
			rr, err := dns.NewRR(text)
			if err == nil {
				m.Answer = append(m.Answer, rr)
			}
		}
	}
	_ = w.WriteMsg(m)
}

func postJSON(t *testing.T, handler http.HandlerFunc, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if s, ok := body.(string); ok {
		buf.WriteString(s)
	} else if err := json.NewEncoder(&buf).Encode(body); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	handler(rec, httptest.NewRequest(http.MethodPost, "/", &buf))
	return rec
}

func decodeBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return out
}

func TestDNSLookupParsesEveryRecordType(t *testing.T) {
	server := startFakeDNS(t)
	cases := []struct {
		qtype, wantType, wantValue string
		check                      func(t *testing.T, rec map[string]any)
	}{
		{"", "A", "10.0.0.1", nil},
		{"aaaa", "AAAA", "::1", nil},
		{"CNAME", "CNAME", "target.example.test.", nil},
		{"MX", "MX", "mail.example.test.", func(t *testing.T, rec map[string]any) {
			if rec["priority"] != float64(10) {
				t.Errorf("MX priority = %v", rec["priority"])
			}
		}},
		{"TXT", "TXT", "v=spf1 -all", nil},
		{"NS", "NS", "ns1.example.test.", nil},
		{"SOA", "SOA", "ns1.example.test.", func(t *testing.T, rec map[string]any) {
			if rec["rname"] != "admin.example.test." || rec["serial"] != float64(1) || rec["minttl"] != float64(5) {
				t.Errorf("SOA fields = %v", rec)
			}
		}},
		{"SRV", "SRV", "svc.example.test.:8080", func(t *testing.T, rec map[string]any) {
			if rec["priority"] != float64(5) {
				t.Errorf("SRV priority = %v", rec["priority"])
			}
		}},
		{"CAA", "CAA", "0 issue letsencrypt.org", nil},
		{"PTR", "PTR", "host.example.test.", nil},
		{"HINFO", "HINFO", "x86 linux", nil},
		{"LOC", "LOC", "", nil},
	}
	for _, tc := range cases {
		t.Run("type "+tc.wantType, func(t *testing.T) {
			rec := postJSON(t, dnsLookupHandler, map[string]string{"host": "www.example.test", "type": tc.qtype, "server": server})
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
			body := decodeBody[struct {
				Records []map[string]any `json:"records"`
			}](t, rec)
			if len(body.Records) != 1 {
				t.Fatalf("records = %v", body.Records)
			}
			got := body.Records[0]
			if got["type"] != tc.wantType || got["ttl"] != float64(60) {
				t.Fatalf("record = %v", got)
			}
			if tc.wantValue != "" && got["value"] != tc.wantValue {
				t.Fatalf("value = %v, want %v", got["value"], tc.wantValue)
			}
			if tc.check != nil {
				tc.check(t, got)
			}
		})
	}
}

func TestDNSLookupNXDomainReturnsAuthoritySOA(t *testing.T) {
	server := startFakeDNS(t)
	rec := postJSON(t, dnsLookupHandler, map[string]string{"host": "missing.example.test", "server": server})
	body := decodeBody[struct {
		Records []map[string]any `json:"records"`
	}](t, rec)
	if len(body.Records) != 1 || body.Records[0]["type"] != "SOA" || body.Records[0]["serial"] != float64(7) || body.Records[0]["ttl"] != float64(120) {
		t.Fatalf("records = %v", body.Records)
	}
}

func TestDNSLookupCachesSuccessfulAnswers(t *testing.T) {
	server := startFakeDNS(t)
	clear := httptest.NewRecorder()
	dnsCacheClearHandler(clear, httptest.NewRequest(http.MethodPost, "/dns/cache/clear", nil))
	if !strings.Contains(clear.Body.String(), `"ok":true`) {
		t.Fatalf("clear = %s", clear.Body)
	}

	get := func(host string) map[string]any {
		rec := httptest.NewRecorder()
		dnsCacheGetHandler(rec, httptest.NewRequest(http.MethodGet, "/dns/cache?host="+host, nil))
		return decodeBody[map[string]any](t, rec)
	}
	if got := get("Cached.Example.Test"); got["cached"] != false {
		t.Fatalf("cache must start empty: %v", got)
	}
	postJSON(t, dnsLookupHandler, map[string]string{"host": "cached.example.test", "type": "A", "server": server})
	got := get("CACHED.example.test")
	if got["cached"] != true || len(got["records"].([]any)) != 1 {
		t.Fatalf("cached entry = %v", got)
	}

	// An expired entry is reported as not cached.
	cacheDNSResult("old.example.test", []dnsRecord{{Type: "A", Value: "1.2.3.4"}}, -1)
	if got := get("old.example.test"); got["cached"] != false {
		t.Fatalf("expired entry = %v", got)
	}

	rec := httptest.NewRecorder()
	dnsCacheGetHandler(rec, httptest.NewRequest(http.MethodGet, "/dns/cache", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing host status = %d", rec.Code)
	}
}

func TestDNSHandlersRejectBadInput(t *testing.T) {
	handlers := map[string]http.HandlerFunc{
		"lookup":  dnsLookupHandler,
		"trace":   dnsTraceHandler,
		"compare": dnsCompareHandler,
	}
	for name, handler := range handlers {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler(rec, httptest.NewRequest(http.MethodGet, "/", nil))
			if rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("GET status = %d", rec.Code)
			}
			if rec := postJSON(t, handler, "{"); rec.Code != http.StatusBadRequest {
				t.Errorf("bad json status = %d", rec.Code)
			}
			if rec := postJSON(t, handler, map[string]string{"type": "A"}); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "host required") {
				t.Errorf("missing host = %d %s", rec.Code, rec.Body)
			}
		})
	}
	rec := postJSON(t, dnsLookupHandler, map[string]string{"host": "a.test", "type": "NOPE"})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "unsupported DNS type") {
		t.Fatalf("bad type = %d %s", rec.Code, rec.Body)
	}
}

func TestDNSLookupReportsExchangeFailure(t *testing.T) {
	// A server that cannot be parsed fails immediately, without touching the network.
	rec := postJSON(t, dnsLookupHandler, map[string]string{"host": "a.test", "server": "not a host:xx"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "dns lookup failed") {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
}

func TestDNSTraceDescribesEachOutcome(t *testing.T) {
	server := startFakeDNS(t)
	cases := []struct {
		host, qtype, server, want string
		wantNS                    string
	}{
		{"www.example.test", "A", server, "10.0.0.1", ""},
		{"www.example.test", "BOGUS", server, "10.0.0.1", ""}, // unknown types fall back to A
		{"delegated.example.test", "A", server, "DELEGATION", "ns.other.test."},
		{"refused.example.test", "A", server, "REFUSED", ""},
		{"www.example.test", "A", "not a host:xx", "ERROR: ", ""},
	}
	for _, tc := range cases {
		t.Run(tc.host+"/"+tc.want, func(t *testing.T) {
			rec := postJSON(t, dnsTraceHandler, map[string]string{"host": tc.host, "type": tc.qtype, "server": tc.server})
			body := decodeBody[struct {
				Host  string `json:"host"`
				Trace []struct {
					Result string `json:"result"`
					NS     string `json:"ns"`
				} `json:"trace"`
				TotalMs float64 `json:"totalMs"`
			}](t, rec)
			if body.Host != tc.host || len(body.Trace) != 1 {
				t.Fatalf("body = %+v", body)
			}
			if !strings.Contains(body.Trace[0].Result, tc.want) || body.Trace[0].NS != tc.wantNS {
				t.Fatalf("trace = %+v", body.Trace[0])
			}
			if body.TotalMs < 0 {
				t.Fatalf("totalMs = %v", body.TotalMs)
			}
		})
	}
}

func TestDNSCompareQueriesEveryResolver(t *testing.T) {
	server := startFakeDNS(t)
	rec := postJSON(t, dnsCompareHandler, map[string]any{
		"host":    "www.example.test",
		"type":    "MX",
		"servers": []string{server, "not a host:xx"},
	})
	body := decodeBody[struct {
		Results []struct {
			Server  string           `json:"server"`
			Records []map[string]any `json:"records"`
			Error   string           `json:"error"`
		} `json:"results"`
	}](t, rec)
	if len(body.Results) != 2 {
		t.Fatalf("results = %+v", body.Results)
	}
	if len(body.Results[0].Records) != 1 || body.Results[0].Records[0]["type"] != "MX" || body.Results[0].Error != "" {
		t.Errorf("resolver 0 = %+v", body.Results[0])
	}
	if body.Results[1].Error == "" {
		t.Errorf("resolver 1 must fail: %+v", body.Results[1])
	}

	// Unknown types fall back to A.
	rec = postJSON(t, dnsCompareHandler, map[string]any{"host": "www.example.test", "type": "??", "servers": []string{server}})
	if !strings.Contains(rec.Body.String(), "10.0.0.1") {
		t.Errorf("fallback type = %s", rec.Body)
	}
}

func TestMathRound(t *testing.T) {
	cases := []struct {
		in   float64
		dec  int
		want float64
	}{
		{1.234, 2, 1.23},
		{1.235, 2, 1.24},
		{9.6, 0, 10},
		{0, 3, 0},
	}
	for _, tc := range cases {
		if got := mathRound(tc.in, tc.dec); got != tc.want {
			t.Errorf("mathRound(%v, %d) = %v, want %v", tc.in, tc.dec, got, tc.want)
		}
	}
}
