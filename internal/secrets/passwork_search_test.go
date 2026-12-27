package secrets

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestPassworkSearchMetadata(t *testing.T) {
	const query = "Сборка / CI + QA & Dev"
	const body = `{"items":[
		{"id":"0123","name":"Jenkins","path":[{"name":"Team"},{"name":"Prod"}],"login":"private-response","url":"https://private-response","tags":["private-response"]},
		{"id":"456","name":"Jenkins","path":[{"name":"Team"},{"name":"Staging"}]},
		{"id":"456","name":"Jenkins","path":null},
		{"id":"789","name":"Root","path":null},
		{"id":"900","name":"deleted","isDeleted":true},
		{"id":"a/b","name":"bad ID"},
		{"id":"982","name":"unsafe\nname"},
		{"id":"923","name":""}
	]}`
	p := passworkSessionProvider(t, "token")
	var calls int
	p.client.Transport = passworkTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Path != passworkSearchPath || req.Header.Get("Authorization") != "Bearer "+passworkTestToken {
			t.Fatal("search reached the wrong target")
		}
		checkPassworkPOST(t, req, false, "query", query)
		if calls == 1 {
			return passworkHTTP(200, body), nil
		}
		return passworkHTTP(200, passworkEnvelope(body)), nil
	})
	for _, invalid := range []string{"", " ", "a\x00b", strings.Repeat("x", 1025)} {
		items, err := p.List(t.Context(), invalid)
		requirePassworkError(t, err, KindInvalidRef, "item name")
		if calls != 0 || items != nil {
			t.Fatal("invalid query was sent")
		}
	}
	expected := []Entry{
		{Name: "Jenkins", Path: "0123", Detail: "Team / Prod"},
		{Name: "Jenkins", Path: "456", Detail: "Team / Staging"},
		{Name: "Root", Path: "789"},
	}
	for range 2 {
		items, err := p.List(t.Context(), " "+query+" ")
		if err != nil || !slices.Equal(items, expected) {
			t.Fatalf("incorrect search metadata: %v", err)
		}
	}
	if calls != 2 {
		t.Fatal("search fetched individual items")
	}
}

func TestPassworkSearchRejectsPartialResults(t *testing.T) {
	p := passworkSessionProvider(t, "token")
	for _, body := range []string{`{}`, `{"items":null}`, `{"items":[{"id":"1","name":"one"},{"id":3}]}`, strings.Repeat("a", maxVaultResponseBytes+1)} {
		p.client.Transport = passworkTransport(func(*http.Request) (*http.Response, error) {
			return passworkHTTP(200, body), nil
		})
		items, err := p.List(t.Context(), "one")
		requirePassworkError(t, err, KindUnavailable, "")
		if items != nil {
			t.Fatal("partial list exposed")
		}
	}
}
