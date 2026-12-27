package k6

import (
	"strings"
	"testing"
)

func TestGenerateInlinesSecretsWhenAsked(t *testing.T) {
	result := Generate(checkoutPlan(), Options{InlineSecrets: true})
	if !strings.Contains(result.Script, `"password": "hunter2"`) {
		t.Fatalf("the secret should be written when explicitly allowed:\n%s", result.Script)
	}
	if strings.Contains(warningMessages(result), "is secret") {
		t.Error("no secret warning when ordinary secrets are written")
	}
}

func TestGenerateLinkedSecretsStayExternal(t *testing.T) {
	plan := checkoutPlan()
	plan.Variables[2].Value = "linked-canary"
	plan.Variables[2].Linked = true
	result := Generate(plan, Options{InlineSecrets: true, SeparateData: true})
	for _, file := range result.Files {
		if strings.Contains(file.Content, "linked-canary") {
			t.Fatalf("linked secret leaked into %s", file.Path)
		}
	}
	if !strings.Contains(warningMessages(result), "password comes from a secret manager and is not written into the script") {
		t.Fatalf("expected linked-secret runner instructions:\n%s", warningMessages(result))
	}
}

func TestRequestSecretInlinePolicy(t *testing.T) {
	for _, tc := range []struct {
		name       string
		linked     bool
		inline     bool
		wantInline bool
		wantEnv    bool
	}{
		{name: "ordinary secret is external by default", wantEnv: true},
		{name: "ordinary secret is inlined only by opt in", inline: true, wantInline: true},
		{name: "linked secret stays external even with opt in", linked: true, inline: true, wantEnv: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := checkoutPlan()
			request := plan.Requests["req-login"]
			request.Variables = []Variable{{Name: "localPassword", Value: "request-canary", Secret: true, Linked: tc.linked}}
			request.Body = `{"password":"{{localPassword}}"}`
			plan.Requests["req-login"] = request

			result := Generate(plan, Options{InlineSecrets: tc.inline})
			if got := strings.Contains(result.Script, "request-canary"); got != tc.wantInline {
				t.Fatalf("script contains secret = %v, want %v:\n%s", got, tc.wantInline, result.Script)
			}
			if got := strings.Contains(result.Script, `__ENV["ADOMNIA_REQUEST_`); got != tc.wantEnv {
				t.Fatalf("script uses request environment secret = %v, want %v:\n%s", got, tc.wantEnv, result.Script)
			}
			if strings.Contains(warningMessages(result), "request-canary") {
				t.Fatal("secret value leaked into warnings")
			}

			var runtime *Variable
			variables := plan.RuntimeVariables()
			for index := range variables {
				variable := variables[index]
				if variable.Value == "request-canary" {
					copy := variable
					runtime = &copy
				}
			}
			if runtime == nil {
				t.Fatal("runner did not receive the request secret")
			}
			if !strings.HasPrefix(runtime.Name, "ADOMNIA_REQUEST_") || !runtime.Secret || runtime.Linked != tc.linked {
				t.Fatalf("runtime variable name = %q, secret = %v, linked = %v", runtime.Name, runtime.Secret, runtime.Linked)
			}
			if tc.wantEnv && !strings.Contains(result.Script, `__ENV["`+runtime.Name+`"]`) {
				t.Fatalf("script and runner environment names differ: %s", runtime.Name)
			}
		})
	}
}

func literalAuthPlan(auth AuthConfig) Plan {
	return Plan{
		Test: LoadTest{Name: "Literal auth", Scenarios: []LoadScenario{{
			Executor: LoadExecutor{Type: "constant-vus", VUs: 1, DurationMs: 1000},
			Steps:    []LoadStep{{ID: "step", RequestID: "request"}},
		}}},
		Requests: map[string]Request{"request": {
			ID: "request", Name: "Request", Type: "http", Method: "GET", URL: "https://api.test",
			Auth: auth, VerifyTLS: true,
		}},
	}
}

func TestLiteralAuthSecretsRequireInlineOptIn(t *testing.T) {
	for _, tc := range []struct {
		name   string
		auth   AuthConfig
		canary string
	}{
		{name: "bearer", auth: AuthConfig{Type: "bearer", Token: "bearer-canary"}, canary: "bearer-canary"},
		{name: "basic", auth: AuthConfig{Type: "basic", Username: "user", Password: "basic-canary"}, canary: "basic-canary"},
		{name: "api key", auth: AuthConfig{Type: "apikey", KeyName: "X-Key", KeyValue: "api-key-canary", KeyIn: "header"}, canary: "api-key-canary"},
		{name: "digest", auth: AuthConfig{Type: "digest", Username: "user", Password: "digest-canary"}, canary: "digest-canary"},
		{name: "oauth client secret", auth: AuthConfig{Type: "oauth2", OAuth2GrantType: "client_credentials", OAuth2TokenURL: "https://id.test/token", OAuth2ClientID: "client", OAuth2Secret: "oauth-secret-canary"}, canary: "oauth-secret-canary"},
		{name: "oauth password", auth: AuthConfig{Type: "oauth2", OAuth2GrantType: "password", OAuth2TokenURL: "https://id.test/token", OAuth2Username: "user", OAuth2Password: "oauth-password-canary"}, canary: "oauth-password-canary"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := literalAuthPlan(tc.auth)
			result := Generate(plan, Options{})
			if strings.Contains(result.Script, tc.canary) || strings.Contains(warningMessages(result), tc.canary) {
				t.Fatal("literal auth secret leaked into the default export")
			}
			if got := plan.Requests["request"].Auth; got != tc.auth {
				t.Fatal("generation mutated the caller's auth config")
			}

			var runtime *Variable
			for _, variable := range plan.RuntimeVariables() {
				if variable.Value == tc.canary {
					copy := variable
					runtime = &copy
				}
			}
			if runtime == nil || !runtime.Secret || !strings.HasPrefix(runtime.Name, "ADOMNIA_AUTH_") {
				t.Fatal("literal auth secret is missing from the secret runtime variables")
			}
			if !strings.Contains(result.Script, runtime.Name) {
				t.Fatalf("script does not reference runtime variable %s", runtime.Name)
			}
			if inlined := Generate(plan, Options{InlineSecrets: true}); !strings.Contains(inlined.Script, tc.canary) {
				t.Fatal("explicit inline option did not include the literal auth secret")
			}
		})
	}
}

func TestMixedLiteralAuthSecretStaysExternal(t *testing.T) {
	const password = "literal-prefix-{{segment}}-literal-suffix"
	plan := literalAuthPlan(AuthConfig{Type: "basic", Username: "user", Password: password})
	plan.Variables = []Variable{{Name: "segment", Value: "segment-canary", Secret: true}}
	result := Generate(plan, Options{})
	for _, secret := range []string{"literal-prefix", "literal-suffix", "segment-canary"} {
		if strings.Contains(result.Script, secret) || strings.Contains(warningMessages(result), secret) {
			t.Fatal("mixed literal and templated auth secret leaked into the default export")
		}
	}
	var runtime *Variable
	for _, variable := range plan.RuntimeVariables() {
		if variable.Value == password {
			copy := variable
			runtime = &copy
		}
	}
	if runtime == nil || !strings.HasPrefix(runtime.Name, "ADOMNIA_AUTH_") || !strings.Contains(result.Script, runtime.Name) {
		t.Fatal("mixed auth value does not have a matching secret runtime variable")
	}
	inlined := Generate(plan, Options{InlineSecrets: true})
	for _, want := range []string{"literal-prefix", "literal-suffix", "segment-canary"} {
		if !strings.Contains(inlined.Script, want) {
			t.Fatal("explicit inline option did not include the mixed auth value")
		}
	}
}

func TestGenerateFolderSeparatesDataAndPreservesSecrets(t *testing.T) {
	plan := checkoutPlan()
	result := Generate(plan, Options{SeparateData: true})
	if result.FileName != "script.k6.js" || len(result.Files) != 2 || result.Files[0].Content != result.Script || result.Files[1].Path != "data.json" {
		t.Fatalf("unexpected bundle: %+v", result)
	}
	if !strings.Contains(result.Script, "JSON.parse(open('./data.json'))") || strings.Contains(result.Script, "ada@shop.test") || !strings.Contains(result.Files[1].Content, "ada@shop.test") {
		t.Fatal("data should be read from the companion file")
	}
	for _, file := range result.Files {
		if strings.Contains(file.Content, "hunter2") {
			t.Fatal("secret leaked into export")
		}
	}
	inlined := Generate(plan, Options{SeparateData: true, InlineSecrets: true})
	if !strings.Contains(inlined.Script, "hunter2") {
		t.Fatal("explicit inline option should include ordinary secrets")
	}
	plan.Data = nil
	plan.Test.Data = nil
	if result := Generate(plan, Options{SeparateData: true}); len(result.Files) != 1 || strings.Contains(result.Script, "data.json") {
		t.Fatal("a test without data should export only the script")
	}
}
