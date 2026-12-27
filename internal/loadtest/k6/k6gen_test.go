package k6

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

func golden(t *testing.T, name, got string) {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	want := text
	if got != want {
		t.Fatalf("%s changed\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

func warningMessages(result ExportResult) string {
	lines := make([]string, 0, len(result.Warnings))
	for _, warning := range result.Warnings {
		lines = append(lines, warning.Level+" "+strconv.Itoa(warning.Step)+" "+warning.Message)
	}
	return strings.Join(lines, "\n")
}

func TestGenerateCheckoutScript(t *testing.T) {
	result := Generate(checkoutPlan(), Options{})
	golden(t, "checkout.k6.js", result.Script)
	if result.FileName != "checkout-flow.k6.js" {
		t.Errorf("file name = %q", result.FileName)
	}
	messages := warningMessages(result)
	for _, want := range []string{
		"The pre-request and test scripts of Create order are not exported",
		"password is secret and is not written into the script",
	} {
		if !strings.Contains(messages, want) {
			t.Errorf("expected warning %q in:\n%s", want, messages)
		}
	}
	if !strings.Contains(result.Script, "{{email}}") {
		t.Error("a data column should remain a runtime variable")
	}
	if strings.Contains(result.Script, "hunter2") {
		t.Error("a secret value must not be written into the script")
	}
	if strings.Contains(result.Script, "never written") {
		t.Error("a variable no request uses must not be written into the script")
	}
	if strings.Contains(messages, "{{email}} is not set") {
		t.Errorf("a data column is not an unknown variable:\n%s", messages)
	}
}

func TestGenerateAuthAndUnsupportedParts(t *testing.T) {
	result := Generate(authPlan(), Options{})
	golden(t, "partner.k6.js", result.Script)
	messages := warningMessages(result)
	for _, want := range []string{
		"Aws auth of Bucket is not exported",
		"The multipart form of Upload is sent URL-encoded",
		"File fields of Upload are not exported",
		"The request of this step is not in the collection",
		"Live is a ws request",
	} {
		if !strings.Contains(messages, want) {
			t.Errorf("expected warning %q in:\n%s", want, messages)
		}
	}
	if strings.Contains(messages, "skips TLS certificate checks") {
		t.Error("no TLS warning when the test already skips TLS checks")
	}
	for _, secret := range []string{"s3cret", "ops-pass", "key-123"} {
		if strings.Contains(result.Script, secret) {
			t.Errorf("secret %q leaked into the script", secret)
		}
	}
}

func TestGenerateIsDeterministic(t *testing.T) {
	first := Generate(checkoutPlan(), Options{}).Script
	for range 20 {
		if next := Generate(checkoutPlan(), Options{}).Script; next != first {
			t.Fatal("the script must be the same on every export")
		}
	}
}

func TestGenerateWarnsAboutUnknownVariablesAndMissingData(t *testing.T) {
	plan := checkoutPlan()
	plan.Data = nil
	plan.DataError = "open data/users.csv: no such file"
	plan.Variables = nil
	messages := warningMessages(Generate(plan, Options{}))
	for _, want := range []string{
		"{{baseUrl}} is not set in the environment",
		"{{email}} is not set",
		"Test data data/users.csv is not exported: open data/users.csv: no such file",
	} {
		if !strings.Contains(messages, want) {
			t.Errorf("expected warning %q in:\n%s", want, messages)
		}
	}
}

func TestGenerateWarnsThatJWTBearerIsNotExported(t *testing.T) {
	plan := Plan{
		Test: LoadTest{ID: "lt", Name: "JWT", Scenarios: []LoadScenario{{
			ID: "sc", Name: "Flow",
			Executor: LoadExecutor{Type: "constant-vus", VUs: 1, DurationMs: 1000},
			Steps:    []LoadStep{{ID: "s1", RequestID: "signed"}},
		}}},
		Requests: map[string]Request{"signed": {
			ID: "signed", Name: "Signed", Type: "http", Method: "GET", URL: "https://api.test",
			Auth: AuthConfig{Type: "jwt"},
		}},
	}
	result := Generate(plan, Options{})
	if !strings.Contains(warningMessages(result), "JWT Bearer auth of Signed is signed per request in adOmnia and is not exported") {
		t.Fatalf("expected a JWT Bearer warning in:\n%s", warningMessages(result))
	}
	if strings.Contains(result.Script, "Authorization") {
		t.Fatalf("no Authorization header should be written:\n%s", result.Script)
	}
}

func TestGenerateReadsVaultTemplatesAsVariables(t *testing.T) {
	plan := checkoutPlan()
	login := plan.Requests["req-login"]
	login.Body = `{"email":"{{email}}","password":"{{vault:password}}"}`
	plan.Requests["req-login"] = login
	result := Generate(plan, Options{})
	if !strings.Contains(result.Script, `key.trim().replace(/^vault:\s*/, '')`) {
		t.Fatalf("t() does not strip vault:\n%s", result.Script)
	}
	if strings.Contains(warningMessages(result), "vault:password") {
		t.Fatalf("vault:password is reported as unknown: %s", warningMessages(result))
	}
}

func TestGenerateDataRowsWithoutSourceUsesPerVUMode(t *testing.T) {
	plan := checkoutPlan()
	plan.Test.Data = nil
	result := Generate(plan, Options{})
	if !strings.Contains(result.Script, "row = DATA[(__VU - 1) % DATA.length];") {
		t.Fatalf("data rows without a source should default to per-VU mode:\n%s", result.Script)
	}
}
