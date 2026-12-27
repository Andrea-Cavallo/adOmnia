package browserrules

import (
	json "encoding/json/v2"
	"reflect"
	"testing"
)

func TestRequestPreservesBrowserJSONContract(t *testing.T) {
	want := Request{
		BrowserEmulation:       true,
		BrowserOrigin:          "https://app.example.com",
		BrowserWithCredentials: true,
		BrowserEnforceCORS:     true,
		BrowserEnforceCSP:      true,
		BrowserCSP:             "connect-src 'self'",
	}
	encoded, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	expected := `{"browserEmulation":true,"browserOrigin":"https://app.example.com","browserWithCredentials":true,"browserEnforceCORS":true,"browserEnforceCSP":true,"browserCSP":"connect-src 'self'"}`
	if string(encoded) != expected {
		t.Fatalf("request JSON changed:\n got %s\nwant %s", encoded, expected)
	}
	var decoded Request
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal request: %v", err)
	}
	if !reflect.DeepEqual(decoded, want) {
		t.Fatalf("request round trip = %#v, want %#v", decoded, want)
	}
}

func TestCookiePreservesJSONContract(t *testing.T) {
	want := Cookie{
		Name: "sid", Value: "value", Domain: "example.com", Path: "/",
		ExpiresAt: 1700000000000, Session: false, Secure: true, HTTPOnly: true,
		SameSite: "strict", HostOnly: true, CreatedAt: 1, UpdatedAt: 2,
	}
	encoded, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("marshal cookie: %v", err)
	}
	expected := `{"name":"sid","value":"value","domain":"example.com","path":"/","expiresAt":1700000000000,"session":false,"secure":true,"httpOnly":true,"sameSite":"strict","hostOnly":true,"createdAt":1,"updatedAt":2}`
	if string(encoded) != expected {
		t.Fatalf("cookie JSON changed:\n got %s\nwant %s", encoded, expected)
	}
	var decoded Cookie
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal cookie: %v", err)
	}
	if !reflect.DeepEqual(decoded, want) {
		t.Fatalf("cookie round trip = %#v, want %#v", decoded, want)
	}
}
