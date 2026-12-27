package cookiesync

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestNormalizeDomainsAcceptsPastedLocations(t *testing.T) {
	got := NormalizeDomains([]string{
		"https://API.Example.com/v1/orders?page=2",
		".example.com",
		"example.com:8443",
		"*.staging.example.com",
		"localhost:5173",
		"   ",
		"not a domain",
		"example.com",
	})
	want := []string{"api.example.com", "example.com", "localhost", "staging.example.com"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("normalized = %v, want %v", got, want)
	}
}

func TestSyncableDomainsRejectPublicSuffixes(t *testing.T) {
	for _, domain := range []string{"com", "co.uk", "github.io"} {
		if IsSyncableDomain(domain) {
			t.Errorf("%q is a public suffix and must not be syncable", domain)
		}
	}
	for _, domain := range []string{"example.com", "api.example.co.uk", "localhost", "127.0.0.1", "::1"} {
		if !IsSyncableDomain(domain) {
			t.Errorf("%q should be syncable", domain)
		}
	}
}

func TestDomainAllowedRequiresDotBoundary(t *testing.T) {
	allowed := []string{"example.com"}
	for _, domain := range []string{"example.com", "app.example.com", ".example.com"} {
		if !DomainAllowed(domain, allowed) {
			t.Errorf("%q should be allowed", domain)
		}
	}
	for _, domain := range []string{"badexample.com", "example.com.evil.test", "", "evil.test"} {
		if DomainAllowed(domain, allowed) {
			t.Errorf("%q must not be allowed", domain)
		}
	}
}

func TestNormalizeDomainsCapsAllowlist(t *testing.T) {
	input := make([]string, 0, MaxDomains+1)
	for index := 0; index <= MaxDomains; index++ {
		input = append(input, fmt.Sprintf("d%d.example.com", index))
	}
	if got := len(NormalizeDomains(input)); got != MaxDomains {
		t.Fatalf("normalized domain count = %d, want %d", got, MaxDomains)
	}
}

func TestSetDomainsReportsRejectedPublicSuffix(t *testing.T) {
	service := NewService(Dependencies{Store: &fakeStore{token: testPairingToken}})
	status := service.SetDomains(t.Context(), []string{"b.example.com", "a.example.com", "b.example.com", "co.uk"})
	if strings.Join(status.Domains, ",") != "a.example.com,b.example.com" {
		t.Fatalf("domains = %v", status.Domains)
	}
	if !strings.Contains(status.Error, "co.uk") {
		t.Fatalf("public suffix error = %q", status.Error)
	}
	_ = service.Close(context.Background())
}

func TestCookieFromWirePreservesProtocolFields(t *testing.T) {
	expires := time.Now().Add(time.Hour).Unix()
	cookie := cookieFromWire(wireCookie{
		Name: " sid ", Value: "secret", Domain: ".EXAMPLE.COM", Path: "account",
		SameSite: "no_restriction", ExpirationDate: float64(expires), HostOnly: true,
	})
	if cookie.Name != "sid" || cookie.Domain != "example.com" || cookie.Path != "/account" || cookie.SameSite != "none" {
		t.Fatalf("converted cookie = %+v", cookie)
	}
	if cookie.ExpiresAt != expires*1000 || cookie.Session || !cookie.HostOnly {
		t.Fatalf("converted expiry = %+v", cookie)
	}
	session := cookieFromWire(wireCookie{Name: "session", Domain: "example.com"})
	if !session.Session || session.ExpiresAt != 0 || session.Path != "/" {
		t.Fatalf("session cookie = %+v", session)
	}
}
