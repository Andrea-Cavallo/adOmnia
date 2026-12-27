package client

import (
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"strings"
	"testing"
)

type errorReader struct {
	err error
}

func (r errorReader) Read([]byte) (int, error) {
	return 0, r.err
}

func TestReadResponseBodyStopsAtLimit(t *testing.T) {
	body, truncated, err := ReadResponseBody(strings.NewReader("0123456789abcdef"), 10)
	if err != nil {
		t.Fatalf("ReadResponseBody: %v", err)
	}
	if !truncated || string(body) != "0123456789" || len(body) != 10 {
		t.Fatalf("body = %q, truncated = %v", body, truncated)
	}

	body, truncated, err = ReadResponseBody(strings.NewReader("exact"), 5)
	if err != nil || truncated || string(body) != "exact" {
		t.Fatalf("exact body = %q, truncated = %v, err = %v", body, truncated, err)
	}

	body, truncated, err = ReadResponseBody(strings.NewReader("x"), 0)
	if err != nil || !truncated || len(body) != 0 {
		t.Fatalf("zero-limit body = %q, truncated = %v, err = %v", body, truncated, err)
	}
}

func TestReadResponseBodyValidatesArgumentsAndErrors(t *testing.T) {
	if _, _, err := ReadResponseBody(nil, 1); err == nil {
		t.Error("nil reader was accepted")
	}
	if _, _, err := ReadResponseBody(strings.NewReader("x"), -1); err == nil {
		t.Error("negative limit was accepted")
	}
	if _, _, err := ReadResponseBody(strings.NewReader("x"), math.MaxInt64); err == nil {
		t.Error("overflowing limit was accepted")
	}
	readErr := errors.New("read failed")
	if _, _, err := ReadResponseBody(errorReader{err: readErr}, 10); !errors.Is(err, readErr) {
		t.Errorf("read error = %v", err)
	}
}

func TestRedactSecretsLongestFirst(t *testing.T) {
	got := RedactSecrets("authorization: token-12345 (tok)", []string{"tok", "token-12345", ""})
	want := "authorization: [secret] ([secret])"
	if got != want {
		t.Fatalf("RedactSecrets = %q, want %q", got, want)
	}
	if got := RedactSecrets("nothing to hide", nil); got != "nothing to hide" {
		t.Fatalf("passthrough = %q", got)
	}
}

func TestRedactSecretsFindsJSONEscapedValues(t *testing.T) {
	secret := `Tr1"ck\y&<pw>`
	for _, text := range []string{
		`{"body": "{\"pw\": \"Tr1\"ck\\y&<pw>\"}"}`,
		`{"pw":"Tr1\"ck\\y&<pw>"}`,
	} {
		got := RedactSecrets(text, []string{secret})
		if strings.Contains(got, "Tr1") {
			t.Fatalf("RedactSecrets(%q) = %q", text, got)
		}
	}
}

func TestRedactResponseMasksNestedFieldsAndURLVariants(t *testing.T) {
	secret := "synthetic value/+?"
	queryEscaped := url.QueryEscape(secret)
	pathEscaped := url.PathEscape(secret)
	resp := NormalizeMCPResponse(MCPResponse{
		HTTP: HTTPResponse{
			Status:  secret,
			Body:    secret + " " + queryEscaped + " " + pathEscaped,
			Error:   secret,
			Headers: []KeyValue{{Key: "Authorization", Value: "Bearer " + secret, Enabled: true}},
		},
		ServerName:        secret,
		SupportedVersions: []string{secret},
		Capabilities:      []string{secret},
		Result:            secret,
		Content:           []MCPContent{{Text: secret, Data: queryEscaped, URI: pathEscaped}},
		Tools:             []MCPTool{{Name: secret, InputSchema: secret}},
		Resources:         []MCPResource{{URI: secret, Description: secret}},
		Prompts:           []MCPPrompt{{Name: secret, Arguments: secret}},
		Notifications:     []MCPNotification{{Method: secret, Params: secret}},
		RPCErrorMessage:   secret,
		RPCErrorData:      secret,
		Warnings:          []string{secret},
		Error:             secret,
		Stderr:            secret,
	})

	RedactResponse(&resp, []string{secret})
	encoded, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, leaked := range []string{secret, queryEscaped, pathEscaped} {
		if strings.Contains(string(encoded), leaked) {
			t.Errorf("secret variant %q leaked in %s", leaked, encoded)
		}
	}
	if !strings.Contains(string(encoded), "[secret]") {
		t.Errorf("redaction marker is missing: %s", encoded)
	}
	if got := resp.HTTP.Headers[0].Value; got != "Bearer [secret]" {
		t.Errorf("Authorization = %q", got)
	}
}

func TestRedactResponseHandlesNilAndEmptySecrets(t *testing.T) {
	RedactResponse(nil, []string{"secret"})
	resp := NormalizeMCPResponse(MCPResponse{Result: "unchanged"})
	RedactResponse(&resp, []string{""})
	if resp.Result != "unchanged" {
		t.Fatalf("result = %q", resp.Result)
	}
}
