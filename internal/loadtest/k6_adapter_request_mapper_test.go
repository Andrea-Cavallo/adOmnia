package loadtest

import (
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	k6 "github.com/Andrea-Cavallo/adOmnia/internal/loadtest/k6"
	"github.com/Andrea-Cavallo/adOmnia/internal/psd2"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func newMapperTestAdapter(t *testing.T, input FlowInput) *k6Adapter {
	t.Helper()
	builder, err := newK6Adapter(input, "")
	if err != nil {
		t.Fatal(err)
	}
	return builder
}

func TestK6RequestMapperAuthModes(t *testing.T) {
	t.Run("none and empty keep only the type", func(t *testing.T) {
		for _, authType := range []string{"", "none", " None "} {
			builder := newMapperTestAdapter(t, FlowInput{})
			out, err := builder.mapK6Auth(requestcontract.Auth{Type: authType, Token: "ignored"})
			if err != nil {
				t.Fatal(err)
			}
			if out.Type != strings.ToLower(strings.TrimSpace(authType)) || out.Token != "" || out.Username != "" {
				t.Fatalf("auth %q = %+v", authType, out)
			}
		}
	})
	t.Run("bearer token is externalized", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		out, err := builder.mapK6Auth(requestcontract.Auth{Type: "Bearer", Token: "literal-token"})
		if err != nil {
			t.Fatal(err)
		}
		if out.Type != "bearer" || out.Token != "{{ADOMNIA_LITERAL_1}}" {
			t.Fatalf("bearer auth = %+v", out)
		}
		if len(builder.plan.Variables) != 1 || builder.plan.Variables[0].Value != "literal-token" || !builder.plan.Variables[0].Secret {
			t.Fatalf("variables = %+v", builder.plan.Variables)
		}
	})
	t.Run("basic and digest map username plainly and protect the password", func(t *testing.T) {
		for _, authType := range []string{"basic", "digest"} {
			builder := newMapperTestAdapter(t, FlowInput{})
			out, err := builder.mapK6Auth(requestcontract.Auth{Type: authType, Username: "bob", Password: "hunter2"})
			if err != nil {
				t.Fatal(err)
			}
			if out.Type != authType || out.Username != "bob" || out.Password != "{{ADOMNIA_LITERAL_1}}" {
				t.Fatalf("%s auth = %+v", authType, out)
			}
		}
	})
	t.Run("apikey defaults the header name", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		out, err := builder.mapK6Auth(requestcontract.Auth{Type: "apikey", Token: "key-value"})
		if err != nil {
			t.Fatal(err)
		}
		if out.KeyName != "X-API-Key" || out.KeyValue != "{{ADOMNIA_LITERAL_1}}" || out.KeyIn != "header" {
			t.Fatalf("apikey auth = %+v", out)
		}
		builder = newMapperTestAdapter(t, FlowInput{})
		out, err = builder.mapK6Auth(requestcontract.Auth{Type: "apikey", Username: "X-Custom-Key", Token: "key-value"})
		if err != nil {
			t.Fatal(err)
		}
		if out.KeyName != "X-Custom-Key" || out.KeyIn != "header" {
			t.Fatalf("apikey auth = %+v", out)
		}
	})
	t.Run("aws4 and jwt keep the type without copying signing material", func(t *testing.T) {
		for _, authType := range []string{"aws4", "jwt"} {
			builder := newMapperTestAdapter(t, FlowInput{})
			out, err := builder.mapK6Auth(requestcontract.Auth{Type: authType, Token: "do-not-copy", Username: "do-not-copy", Password: "do-not-copy"})
			if err != nil {
				t.Fatal(err)
			}
			if out.Type != authType || out.Token != "" || out.Username != "" || out.Password != "" {
				t.Fatalf("%s auth = %+v", authType, out)
			}
			if len(builder.plan.Variables) != 0 {
				t.Fatalf("%s auth registered variables: %+v", authType, builder.plan.Variables)
			}
		}
	})
	t.Run("unknown types are preserved for the generator warning", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		out, err := builder.mapK6Auth(requestcontract.Auth{Type: "Custom-Sign"})
		if err != nil {
			t.Fatal(err)
		}
		if out.Type != "custom-sign" {
			t.Fatalf("auth = %+v", out)
		}
	})
}

func TestK6RequestMapperOAuth2Fields(t *testing.T) {
	t.Run("refresh token grants are rejected", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		_, err := builder.mapK6Auth(requestcontract.Auth{Type: "oauth2", OAuth2RefreshToken: "refresh"})
		if err == nil || !strings.Contains(err.Error(), "refresh-token") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("grant type defaults and fields map to their destinations", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		out, err := builder.mapK6Auth(requestcontract.Auth{
			Type: "oauth2", Token: "access-token", OAuth2TokenURL: "https://auth.test/token",
			OAuth2ClientID: "client-id", OAuth2ClientSecret: "client-secret", OAuth2Scope: "read write",
			Username: "user", Password: "pass",
		})
		if err != nil {
			t.Fatal(err)
		}
		if out.OAuth2GrantType != "client_credentials" {
			t.Fatalf("grant type = %q", out.OAuth2GrantType)
		}
		if out.Token != "{{ADOMNIA_LITERAL_1}}" || out.OAuth2Secret != "{{ADOMNIA_LITERAL_2}}" || out.OAuth2Password != "{{ADOMNIA_LITERAL_3}}" {
			t.Fatalf("sensitive fields were not externalized: %+v", out)
		}
		if out.OAuth2TokenURL != "https://auth.test/token" || out.OAuth2ClientID != "client-id" || out.OAuth2Scope != "read write" || out.OAuth2Username != "user" {
			t.Fatalf("plain fields changed: %+v", out)
		}
	})
	t.Run("an explicit grant type is kept", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		out, err := builder.mapK6Auth(requestcontract.Auth{Type: "oauth2", OAuth2GrantType: "authorization_code"})
		if err != nil {
			t.Fatal(err)
		}
		if out.OAuth2GrantType != "authorization_code" {
			t.Fatalf("grant type = %q", out.OAuth2GrantType)
		}
	})
}

func TestK6RequestMapperBodyVariants(t *testing.T) {
	jsonHeaders := []requestcontract.KVRow{{Key: "Content-Type", Value: "application/json", Enabled: true}}
	for _, test := range []struct {
		name        string
		request     requestcontract.Request
		wantType    string
		wantBody    string
		wantForm    []k6.FormField
		wantErr     string
		wantSecrets int
	}{
		{name: "negative index", request: requestcontract.Request{ActiveBodyIdx: -1}, wantType: "none"},
		{name: "index past the end", request: requestcontract.Request{ActiveBodyIdx: 2, Bodies: []requestcontract.Body{{Type: "raw", Raw: "x"}}}, wantType: "none"},
		{name: "empty type", request: requestcontract.Request{Bodies: []requestcontract.Body{{Type: ""}}}, wantType: "none"},
		{name: "none type", request: requestcontract.Request{Bodies: []requestcontract.Body{{Type: " None "}}}, wantType: "none"},
		{name: "raw json", request: requestcontract.Request{Headers: jsonHeaders, Bodies: []requestcontract.Body{{Type: "raw", Raw: `{"a":1}`}}}, wantType: "json", wantBody: `{"a":1}`},
		{name: "raw without content type", request: requestcontract.Request{Bodies: []requestcontract.Body{{Type: "raw", Raw: "hello"}}}, wantType: "text", wantBody: "hello"},
		{name: "raw empty body", request: requestcontract.Request{Bodies: []requestcontract.Body{{Type: "raw"}}}, wantType: "none"},
		{name: "raw sensitive body", request: requestcontract.Request{Bodies: []requestcontract.Body{{Type: "raw", Raw: `{"password":"x"}`}}}, wantType: "text", wantBody: "{{ADOMNIA_LITERAL_1}}", wantSecrets: 1},
		{name: "urlencoded skips disabled and empty keys", request: requestcontract.Request{Bodies: []requestcontract.Body{{Type: "urlencoded", Form: []requestcontract.KVRow{
			{Key: "a", Value: "1", Enabled: true}, {Key: "b", Value: "2", Enabled: false}, {Key: "", Value: "3", Enabled: true},
		}}}}, wantType: "urlencoded", wantForm: []k6.FormField{{Key: "a", Value: "1"}}},
		{name: "formdata marks file fields", request: requestcontract.Request{Bodies: []requestcontract.Body{{Type: "formdata", Form: []requestcontract.KVRow{
			{Key: "f", Value: "@file:/tmp/x", Enabled: true}, {Key: "g", Value: "plain", Enabled: true},
		}}}}, wantType: "form", wantForm: []k6.FormField{{Key: "f", Value: "@file:/tmp/x", IsFile: true}, {Key: "g", Value: "plain"}}},
		{name: "graphql with variables", request: requestcontract.Request{Bodies: []requestcontract.Body{{Type: "graphql", Raw: "query { a }", GraphqlVariables: `{"x":1}`}}}, wantType: "graphql", wantBody: `{"query":"query { a }","variables":{"x":1}}`},
		{name: "graphql without variables", request: requestcontract.Request{Bodies: []requestcontract.Body{{Type: "graphql", Raw: "query { a }", GraphqlVariables: "  "}}}, wantType: "graphql", wantBody: `{"query":"query { a }"}`},
		{name: "unsupported type", request: requestcontract.Request{Bodies: []requestcontract.Body{{Type: "binary"}}}, wantErr: `body type "binary" is not supported`},
	} {
		t.Run(test.name, func(t *testing.T) {
			builder := newMapperTestAdapter(t, FlowInput{})
			bodyType, body, form, err := builder.mapK6ContractBody(test.request)
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) {
					t.Fatalf("error = %v, want %q", err, test.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if bodyType != test.wantType || body != test.wantBody {
				t.Fatalf("got (%q, %q), want (%q, %q)", bodyType, body, test.wantType, test.wantBody)
			}
			if len(form) != len(test.wantForm) {
				t.Fatalf("form = %+v, want %+v", form, test.wantForm)
			}
			for i := range form {
				if form[i] != test.wantForm[i] {
					t.Fatalf("form[%d] = %+v, want %+v", i, form[i], test.wantForm[i])
				}
			}
			if len(builder.plan.Variables) != test.wantSecrets {
				t.Fatalf("variables = %+v, want %d secrets", builder.plan.Variables, test.wantSecrets)
			}
		})
	}
}

func TestK6RequestMapperURLGuards(t *testing.T) {
	t.Run("empty URL", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		for _, raw := range []string{"", "   "} {
			if _, err := builder.mapK6URL(raw); err == nil || !strings.Contains(err.Error(), "URL is empty") {
				t.Fatalf("mapK6URL(%q) error = %v", raw, err)
			}
		}
	})
	t.Run("embedded credentials", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		if _, err := builder.mapK6URL("https://user:pass@api.test/x"); err == nil || !strings.Contains(err.Error(), "credentials") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("sensitive query keys externalize the whole URL", func(t *testing.T) {
		for _, raw := range []string{"https://api.test/x?token=abc", "https://api.test/x?api_key=abc"} {
			builder := newMapperTestAdapter(t, FlowInput{})
			mapped, err := builder.mapK6URL(raw)
			if err != nil {
				t.Fatal(err)
			}
			if mapped != "{{ADOMNIA_LITERAL_1}}" {
				t.Fatalf("mapK6URL(%q) = %q", raw, mapped)
			}
			if len(builder.plan.Variables) != 1 || builder.plan.Variables[0].Value != raw {
				t.Fatalf("variables = %+v", builder.plan.Variables)
			}
		}
	})
	t.Run("ordinary URLs and templates pass through", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		for _, raw := range []string{"https://api.test/x?verbose=true", "https://api.test/{{path}}/x", "https://api.test/x"} {
			mapped, err := builder.mapK6URL(raw)
			if err != nil {
				t.Fatal(err)
			}
			if mapped != raw {
				t.Fatalf("mapK6URL(%q) = %q", raw, mapped)
			}
		}
		if len(builder.plan.Variables) != 0 {
			t.Fatalf("variables = %+v", builder.plan.Variables)
		}
	})
}

func TestK6RequestMapperExecRejections(t *testing.T) {
	falseValue := false
	trueValue := true
	base := func() httpexec.HTTPExecRequest {
		return httpexec.HTTPExecRequest{Method: "GET", URL: "https://api.test/x"}
	}
	for _, test := range []struct {
		name    string
		mutate  func(*httpexec.HTTPExecRequest)
		wantErr string
	}{
		{name: "binary body", mutate: func(r *httpexec.HTTPExecRequest) { r.BodyBase64 = "AAE=" }, wantErr: "binary HTTP bodies"},
		{name: "client certificate", mutate: func(r *httpexec.HTTPExecRequest) { r.ClientCertPEM = "pem" }, wantErr: "client certificates"},
		{name: "client certificate passphrase", mutate: func(r *httpexec.HTTPExecRequest) { r.ClientCertPassphrase = "secret" }, wantErr: "client certificates"},
		{name: "hosts map", mutate: func(r *httpexec.HTTPExecRequest) {
			r.HostsMap = []httpexec.HostMapEntry{{Host: "api.test", IP: "127.0.0.1", Enabled: true}}
		}, wantErr: "hosts-map"},
		{name: "PSD2 signing", mutate: func(r *httpexec.HTTPExecRequest) { r.PSD2 = &psd2.RequestConfig{Enabled: true} }, wantErr: "PSD2 signing"},
		{name: "PSD2 disabled is fine", mutate: func(r *httpexec.HTTPExecRequest) { r.PSD2 = &psd2.RequestConfig{Enabled: false} }},
		{name: "redirect stripping disabled", mutate: func(r *httpexec.HTTPExecRequest) { r.StripAuthOnRedirect = &falseValue }, wantErr: "disabling redirect credential stripping"},
		{name: "redirect stripping enabled", mutate: func(r *httpexec.HTTPExecRequest) { r.StripAuthOnRedirect = &trueValue }},
		{name: "negative max redirects", mutate: func(r *httpexec.HTTPExecRequest) { r.MaxRedirects = -1 }, wantErr: "max redirects cannot be negative"},
		{name: "negative timeout", mutate: func(r *httpexec.HTTPExecRequest) { r.TimeoutMs = -5 }, wantErr: "request timeout cannot be negative"},
	} {
		t.Run(test.name, func(t *testing.T) {
			builder := newMapperTestAdapter(t, FlowInput{})
			request := base()
			test.mutate(&request)
			_, err := builder.mapExecRequest(request, "req")
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("error = %v, want %q", err, test.wantErr)
			}
		})
	}
}

func TestK6RequestMapperExecFields(t *testing.T) {
	t.Run("method defaults and name assembly", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		mapped, err := builder.mapExecRequest(httpexec.HTTPExecRequest{URL: "https://api.test/x"}, "req")
		if err != nil {
			t.Fatal(err)
		}
		if mapped.Method != "GET" || mapped.Name != "GET https://api.test/x" || mapped.Type != "http" || mapped.ID != "req" {
			t.Fatalf("mapped = %+v", mapped)
		}
		if mapped.TimeoutMs != k6DefaultTimeoutMs || !mapped.VerifyTLS || mapped.BodyType != "none" {
			t.Fatalf("mapped = %+v", mapped)
		}
		if mapped.Redirects == nil || *mapped.Redirects != 0 {
			t.Fatalf("zero-value FollowRedirects must map to an explicit 0, got %v", mapped.Redirects)
		}
	})
	t.Run("lowercase method is uppercased and TLS skip marks the adapter insecure", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		mapped, err := builder.mapExecRequest(httpexec.HTTPExecRequest{Method: "post", URL: "https://api.test/x", SkipTLSVerify: true, Body: "x", Headers: map[string]string{"Content-Type": "text/html"}}, "req")
		if err != nil {
			t.Fatal(err)
		}
		if mapped.Method != "POST" || mapped.VerifyTLS || !builder.insecure || mapped.BodyType != "html" {
			t.Fatalf("mapped = %+v, insecure = %t", mapped, builder.insecure)
		}
	})
	t.Run("redirect mapping", func(t *testing.T) {
		for _, test := range []struct {
			name         string
			request      httpexec.HTTPExecRequest
			wantRedirect *int
		}{
			{name: "not following", request: httpexec.HTTPExecRequest{URL: "https://api.test/x"}, wantRedirect: intPtr(0)},
			{name: "following with a limit", request: httpexec.HTTPExecRequest{URL: "https://api.test/x", FollowRedirects: true, MaxRedirects: 3}, wantRedirect: intPtr(3)},
			{name: "following without a limit", request: httpexec.HTTPExecRequest{URL: "https://api.test/x", FollowRedirects: true}, wantRedirect: nil},
		} {
			t.Run(test.name, func(t *testing.T) {
				builder := newMapperTestAdapter(t, FlowInput{})
				mapped, err := builder.mapExecRequest(test.request, "req")
				if err != nil {
					t.Fatal(err)
				}
				if test.wantRedirect == nil {
					if mapped.Redirects != nil {
						t.Fatalf("redirects = %v, want nil", *mapped.Redirects)
					}
					return
				}
				if mapped.Redirects == nil || *mapped.Redirects != *test.wantRedirect {
					t.Fatalf("redirects = %v, want %d", mapped.Redirects, *test.wantRedirect)
				}
			})
		}
	})
}

func intPtr(v int) *int { return &v }

func TestK6RequestMapperContractRejections(t *testing.T) {
	t.Run("transport certificates and hosts map", func(t *testing.T) {
		for _, transport := range []Transport{
			{ClientCertPEM: "pem"},
			{ClientCertPassphrase: "secret"},
			{HostsMap: []httpexec.HostMapEntry{{Host: "api.test", IP: "127.0.0.1", Enabled: true}}},
		} {
			builder := newMapperTestAdapter(t, FlowInput{Transport: &transport})
			_, err := builder.mapContractRequest(requestcontract.Request{Method: "GET", URL: "https://api.test/x"}, "req")
			if err == nil || !strings.Contains(err.Error(), "client certificates and hosts-map") {
				t.Fatalf("transport %+v error = %v", transport, err)
			}
		}
	})
	t.Run("request type", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		if _, err := builder.mapContractRequest(requestcontract.Request{Type: "grpc", Method: "GET", URL: "https://api.test/x"}, "req"); err == nil || !strings.Contains(err.Error(), `request type "grpc"`) {
			t.Fatalf("error = %v", err)
		}
		for _, test := range []struct{ given, want string }{{"", "http"}, {" http ", "http"}, {"GRAPHQL", "graphql"}} {
			mapped, err := builder.mapContractRequest(requestcontract.Request{Type: test.given, Method: "GET", URL: "https://api.test/x"}, "req")
			if err != nil {
				t.Fatal(err)
			}
			if mapped.Type != test.want {
				t.Fatalf("type %q mapped to %q, want %q", test.given, mapped.Type, test.want)
			}
		}
	})
	t.Run("inherited auth", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		for _, authType := range []string{"inherit", "Inherit", " inherit "} {
			_, err := builder.mapContractRequest(requestcontract.Request{Method: "GET", URL: "https://api.test/x", Auth: requestcontract.Auth{Type: authType}}, "req")
			if err == nil || !strings.Contains(err.Error(), "resolve inherited request auth") {
				t.Fatalf("auth %q error = %v", authType, err)
			}
		}
	})
	t.Run("negative timeout", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		_, err := builder.mapContractRequest(requestcontract.Request{Method: "GET", URL: "https://api.test/x", Timeout: -1}, "req")
		if err == nil || !strings.Contains(err.Error(), "timeout cannot be negative") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestK6RequestMapperContractFields(t *testing.T) {
	falseValue := false
	trueValue := true
	t.Run("path params normalize and defaults apply", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		mapped, err := builder.mapContractRequest(requestcontract.Request{
			Method: "get", URL: "https://api.test/users/{id}",
			PathParams: []requestcontract.KVRow{{Key: "id", Value: "42", Enabled: true}},
			Params:     []requestcontract.KVRow{{Key: "verbose", Value: "true", Enabled: true}, {Key: "off", Value: "1"}},
			Headers:    []requestcontract.KVRow{{Key: "Accept", Value: "application/json", Enabled: true}},
		}, "req")
		if err != nil {
			t.Fatal(err)
		}
		if mapped.Method != "GET" || mapped.URL != "https://api.test/users/:id" {
			t.Fatalf("mapped = %+v", mapped)
		}
		if mapped.Name != "GET https://api.test/users/:id" {
			t.Fatalf("default name = %q", mapped.Name)
		}
		if mapped.TimeoutMs != k6DefaultTimeoutMs || !mapped.VerifyTLS || mapped.Redirects != nil || mapped.HasScripts {
			t.Fatalf("mapped = %+v", mapped)
		}
		if len(mapped.Query) != 1 || mapped.Query[0] != (k6.Pair{Key: "verbose", Value: "true"}) {
			t.Fatalf("query = %+v", mapped.Query)
		}
		if len(mapped.PathParams) != 1 || mapped.PathParams[0] != (k6.Pair{Key: "id", Value: "42"}) {
			t.Fatalf("path params = %+v", mapped.PathParams)
		}
		if len(mapped.Headers) != 1 || mapped.Headers[0] != (k6.Pair{Key: "Accept", Value: "application/json"}) {
			t.Fatalf("headers = %+v", mapped.Headers)
		}
	})
	t.Run("explicit name, scripts and redirects", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		mapped, err := builder.mapContractRequest(requestcontract.Request{
			Name: "My request", Method: "GET", URL: "https://api.test/x",
			Scripts: requestcontract.Scripts{Pre: "log('x')"}, Follow: &falseValue,
		}, "req")
		if err != nil {
			t.Fatal(err)
		}
		if mapped.Name != "My request" || !mapped.HasScripts || mapped.Redirects == nil || *mapped.Redirects != 0 {
			t.Fatalf("mapped = %+v", mapped)
		}
		mapped, err = builder.mapContractRequest(requestcontract.Request{Method: "GET", URL: "https://api.test/x", Follow: &trueValue}, "req2")
		if err != nil {
			t.Fatal(err)
		}
		if mapped.Redirects != nil || mapped.HasScripts {
			t.Fatalf("mapped = %+v", mapped)
		}
	})
	t.Run("transport TLS skip marks the plan insecure", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{Transport: &Transport{SkipTLSVerify: true}})
		mapped, err := builder.mapContractRequest(requestcontract.Request{Method: "GET", URL: "https://api.test/x"}, "req")
		if err != nil {
			t.Fatal(err)
		}
		if mapped.VerifyTLS {
			t.Fatal("VerifyTLS = true with a skipping transport")
		}
	})
}

func TestK6RequestMapperContentTypes(t *testing.T) {
	for _, test := range []struct{ contentType, want string }{
		{"application/json", "json"},
		{"application/json; charset=utf-8", "json"},
		{"text/json", "json"},
		{"APPLICATION/JSON", "json"},
		{"application/graphql", "graphql"},
		{"application/javascript", "javascript"},
		{"text/javascript", "javascript"},
		{"application/xml", "xml"},
		{"text/xml", "xml"},
		{"text/html", "html"},
		{"text/plain", "text"},
		{"", "text"},
		{"application/octet-stream", "text"},
	} {
		if got := k6ContentTypeBodyType(test.contentType); got != test.want {
			t.Errorf("k6ContentTypeBodyType(%q) = %q, want %q", test.contentType, got, test.want)
		}
	}

	t.Run("raw body type reads the first enabled content type", func(t *testing.T) {
		if got := k6RawBodyType(nil, ""); got != "none" {
			t.Fatalf("empty body = %q", got)
		}
		if got := k6RawBodyType(nil, "x"); got != "text" {
			t.Fatalf("no headers = %q", got)
		}
		headers := []requestcontract.KVRow{
			{Key: "Content-Type", Value: "application/xml", Enabled: false},
			{Key: "content-type", Value: "text/html", Enabled: true},
			{Key: "Content-Type", Value: "application/json", Enabled: true},
		}
		if got := k6RawBodyType(headers, "x"); got != "html" {
			t.Fatalf("headers = %q, want html", got)
		}
	})
	t.Run("exec body type reads the header map case-insensitively", func(t *testing.T) {
		if got := k6ExecBodyType(nil, ""); got != "none" {
			t.Fatalf("empty body = %q", got)
		}
		if got := k6ExecBodyType(map[string]string{"Accept": "application/json"}, "x"); got != "text" {
			t.Fatalf("no content type = %q", got)
		}
		if got := k6ExecBodyType(map[string]string{"content-type": "application/json; charset=utf-8"}, "x"); got != "json" {
			t.Fatalf("content type = %q", got)
		}
	})
}

func TestK6RequestMapperPathParams(t *testing.T) {
	rows := func(pairs ...[2]string) []requestcontract.KVRow {
		out := make([]requestcontract.KVRow, 0, len(pairs))
		for _, p := range pairs {
			out = append(out, requestcontract.KVRow{Key: p[0], Value: p[1], Enabled: true})
		}
		return out
	}
	for _, test := range []struct {
		name string
		raw  string
		rows []requestcontract.KVRow
		want string
	}{
		{name: "no placeholders", raw: "https://api.test/x", rows: rows([2]string{"id", "1"}), want: "https://api.test/x"},
		{name: "known placeholder", raw: "https://api.test/users/{id}", rows: rows([2]string{"id", "42"}), want: "https://api.test/users/:id"},
		{name: "unknown placeholder stays", raw: "https://api.test/users/{id}", rows: rows([2]string{"other", "42"}), want: "https://api.test/users/{id}"},
		{name: "disabled row stays", raw: "https://api.test/users/{id}", rows: []requestcontract.KVRow{{Key: "id", Value: "42", Enabled: false}}, want: "https://api.test/users/{id}"},
		{name: "double braces are templates", raw: "https://api.test/users/{{id}}", rows: rows([2]string{"id", "42"}), want: "https://api.test/users/{{id}}"},
		{name: "several placeholders", raw: "https://api.test/{a}/posts/{b}", rows: rows([2]string{"a", "1"}, [2]string{"b", "2"}), want: "https://api.test/:a/posts/:b"},
		{name: "placeholder without rows", raw: "https://api.test/users/{id}", want: "https://api.test/users/{id}"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := normalizeK6PathParams(test.raw, test.rows); got != test.want {
				t.Fatalf("normalizeK6PathParams(%q) = %q, want %q", test.raw, got, test.want)
			}
		})
	}
}

func TestK6RequestMapperTimeoutRedirectsAndRows(t *testing.T) {
	t.Run("effective timeout", func(t *testing.T) {
		if _, err := k6EffectiveTimeout(-1); err == nil {
			t.Fatal("negative timeout accepted")
		}
		if got, _ := k6EffectiveTimeout(0); got != k6DefaultTimeoutMs {
			t.Fatalf("zero timeout = %d", got)
		}
		if got, _ := k6EffectiveTimeout(1500); got != 1500 {
			t.Fatalf("timeout = %d", got)
		}
	})
	t.Run("contract redirects", func(t *testing.T) {
		falseValue, trueValue := false, true
		if got := k6ContractRedirects(&falseValue); got == nil || *got != 0 {
			t.Fatalf("follow=false = %v", got)
		}
		if got := k6ContractRedirects(&trueValue); got != nil {
			t.Fatalf("follow=true = %v", *got)
		}
		if got := k6ContractRedirects(nil); got != nil {
			t.Fatalf("follow=nil = %v", *got)
		}
	})
	t.Run("header map sorts keys and rejects empty names", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		if _, err := builder.mapK6HeaderMap(map[string]string{"": "v"}); err == nil || !strings.Contains(err.Error(), "header name is empty") {
			t.Fatalf("error = %v", err)
		}
		pairs, err := builder.mapK6HeaderMap(map[string]string{"B": "2", "A": "1"})
		if err != nil {
			t.Fatal(err)
		}
		if len(pairs) != 2 || pairs[0] != (k6.Pair{Key: "A", Value: "1"}) || pairs[1] != (k6.Pair{Key: "B", Value: "2"}) {
			t.Fatalf("pairs = %+v", pairs)
		}
	})
	t.Run("sensitive header values are externalized but templates stay", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		pairs, err := builder.mapK6HeaderMap(map[string]string{"Authorization": "Bearer literal", "X-Token": "{{token}}"})
		if err != nil {
			t.Fatal(err)
		}
		if pairs[0].Key != "Authorization" || pairs[0].Value != "{{ADOMNIA_LITERAL_1}}" {
			t.Fatalf("pairs = %+v", pairs)
		}
		if pairs[1].Key != "X-Token" || pairs[1].Value != "{{token}}" {
			t.Fatalf("template value changed: %+v", pairs[1])
		}
	})
	t.Run("rows skip disabled and empty keys", func(t *testing.T) {
		builder := newMapperTestAdapter(t, FlowInput{})
		pairs, err := builder.mapK6Rows([]requestcontract.KVRow{
			{Key: "a", Value: "1", Enabled: true},
			{Key: "b", Value: "2", Enabled: false},
			{Key: "", Value: "3", Enabled: true},
			{Key: "X-Secret", Value: "literal", Enabled: true},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(pairs) != 2 || pairs[0] != (k6.Pair{Key: "a", Value: "1"}) || pairs[1].Key != "X-Secret" || pairs[1].Value != "{{ADOMNIA_LITERAL_1}}" {
			t.Fatalf("pairs = %+v", pairs)
		}
	})
}
