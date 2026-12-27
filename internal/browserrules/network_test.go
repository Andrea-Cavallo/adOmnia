package browserrules

import (
	"strings"
	"testing"
)

func TestCheckMixedContentMixedContent(t *testing.T) {
	t.Parallel()
	page := contextForOrigin(t, "https://app.example.com")
	page.CORSRequested = true
	cases := []struct {
		target  string
		blocked bool
	}{
		{"http://api.example.com/x", true},
		{"ws://api.example.com/socket", true},
		{"https://api.example.com/x", false},
		{"http://localhost:8080/x", false},
		{"http://api.localhost/x", false},
		{"http://127.0.0.1:3000/x", false},
		{"http://[::1]:3000/x", false},
		{"http://192.168.1.20/x", false},
		{"http://printer.local/x", false},
		{"http://0.0.0.0:8080/x", false},
		{"http://router.lan/x", true},
	}
	for _, tc := range cases {
		t.Run(tc.target, func(t *testing.T) {
			t.Parallel()
			msg := CheckMixedContent(mustParseURL(t, tc.target), page)
			if (msg != "") != tc.blocked {
				t.Fatalf("CheckMixedContent(%q) = %q, blocked %v", tc.target, msg, tc.blocked)
			}
		})
	}
}

func TestCheckMixedContentLocalAddressExemptions(t *testing.T) {
	t.Parallel()
	page := contextForOrigin(t, "https://app.example.com")
	page.CORSRequested = true
	for _, target := range []string{
		"http://100.64.0.1/x",
		"http://172.16.0.1/x",
		"http://198.18.0.1/x",
		"http://169.254.1.1/x",
		"http://[fc00::1]/x",
		"http://[fe80::1]/x",
	} {
		if msg := CheckMixedContent(mustParseURL(t, target), page); msg != "" {
			t.Fatalf("local target %s was blocked: %q", target, msg)
		}
	}
	if msg := CheckMixedContent(mustParseURL(t, "http://8.8.8.8/x"), page); msg == "" {
		t.Fatal("public HTTP target must be blocked as mixed content")
	}
}

func TestCheckMixedContentDependsOnEnforcement(t *testing.T) {
	t.Parallel()
	target := mustParseURL(t, "http://api.example.com/x")
	insecurePage := contextForOrigin(t, "http://app.example.com")
	insecurePage.CORSRequested = true
	if msg := CheckMixedContent(target, insecurePage); msg != "" {
		t.Fatalf("HTTP page returned mixed-content block %q", msg)
	}
	emulationOnly := contextForOrigin(t, "https://app.example.com")
	if msg := CheckMixedContent(target, emulationOnly); msg != "" {
		t.Fatalf("emulation without enforcement returned block %q", msg)
	}
	warnings := CollectNetworkWarnings(target, "", false, emulationOnly)
	if len(warnings) != 1 || !strings.Contains(warnings[0], "Mixed Content") {
		t.Fatalf("emulation warnings = %v", warnings)
	}
	cspEnforced := emulationOnly
	cspEnforced.EnforceCSP = true
	if msg := CheckMixedContent(target, cspEnforced); msg == "" {
		t.Fatal("CSP enforcement must also enforce mixed-content blocking")
	}
}

func TestCollectNetworkWarningsLocalNetworkAccess(t *testing.T) {
	t.Parallel()
	secure := contextForOrigin(t, "https://app.example.com")
	insecure := contextForOrigin(t, "http://app.example.com")
	loopbackPage := contextForOrigin(t, "http://localhost:5173")
	localPage := contextForOrigin(t, "https://192.168.1.5")
	handshake := secure
	handshake.Kind = KindHandshake
	cases := []struct {
		name    string
		ctx     Context
		target  string
		remote  string
		proxied bool
		want    string
	}{
		{"public page to loopback", secure, "http://localhost:8080/x", "", false, "asks the user for permission"},
		{"public page to private literal", secure, "http://10.0.0.7/x", "", false, "(local network)"},
		{"public page to name resolving local", secure, "https://nas.example.com/x", "192.168.1.9:443", false, "(local network)"},
		{"insecure page to loopback", insecure, "http://127.0.0.1:8080/x", "", false, "not a secure context"},
		{"loopback page to loopback", loopbackPage, "http://127.0.0.1:8080/x", "", false, ""},
		{"local page to local", localPage, "http://10.0.0.7/x", "", false, ""},
		{"local page to loopback", localPage, "http://localhost/x", "", false, "(loopback)"},
		{"public page to public", secure, "https://api.example.com/x", "93.184.216.34:443", false, ""},
		{"proxied connection is not classified", secure, "https://nas.example.com/x", "192.168.1.9:443", true, ""},
		{"handshake is not gated", handshake, "wss://localhost/x", "", false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			warnings := CollectNetworkWarnings(mustParseURL(t, tc.target), tc.remote, tc.proxied, tc.ctx)
			if tc.want == "" {
				if len(warnings) != 0 {
					t.Fatalf("expected no warning, got %v", warnings)
				}
				return
			}
			if len(warnings) != 1 || !strings.Contains(warnings[0], "Local Network Access") || !strings.Contains(warnings[0], tc.want) {
				t.Fatalf("expected Local Network Access warning containing %q, got %v", tc.want, warnings)
			}
		})
	}
}
