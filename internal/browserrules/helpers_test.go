package browserrules

import (
	"net/url"
	"testing"
)

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse URL %q: %v", raw, err)
	}
	return u
}

func contextForOrigin(t *testing.T, raw string) Context {
	t.Helper()
	origin, originURL, err := ParseOrigin(raw)
	if err != nil {
		t.Fatalf("normalize origin %q: %v", raw, err)
	}
	return Context{Active: true, Origin: origin, OriginURL: originURL, Kind: KindFetch}
}
