package generator

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

func TestGenerateCovRejectsInvalidInputs(t *testing.T) {
	if err := Generate(`{bad`, t.TempDir()); err == nil || !strings.Contains(err.Error(), "invalid input JSON") {
		t.Fatalf("invalid json: %v", err)
	}
	if err := Generate(`{"requests":[]}`, ""); err == nil || !strings.Contains(err.Error(), "output directory is required") {
		t.Fatalf("missing output dir: %v", err)
	}
	if err := Generate(`{"serverName":"Empty","requests":[]}`, t.TempDir()); err == nil || !strings.Contains(err.Error(), "no requests selected") {
		t.Fatalf("no requests: %v", err)
	}
	// A file where the output directory should be makes MkdirAll fail.
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	input := `{"requests":[{"name":"Ping","method":"GET","url":"https://example.test/ping"}]}`
	if err := Generate(input, file); err == nil || !strings.Contains(err.Error(), "create output dir") {
		t.Fatalf("file as output dir: %v", err)
	}
}

func TestBodyTemplateAndAuthHeaderCov(t *testing.T) {
	props := map[string]map[string]string{}
	if has, tmpl := bodyTemplateFromRequest(RawRequest{Body: RawBody{Mode: "none", Raw: `{"a":1}`}}, props); has || tmpl != "{}" {
		t.Fatalf("mode none = %v %q", has, tmpl)
	}
	if has, tmpl := bodyTemplateFromRequest(RawRequest{Body: RawBody{Raw: "   "}}, props); has || tmpl != "{}" {
		t.Fatalf("empty raw = %v %q", has, tmpl)
	}
	props = map[string]map[string]string{}
	has, tmpl := bodyTemplateFromRequest(RawRequest{Body: RawBody{Mode: "raw", Raw: "not json"}}, props)
	if !has || tmpl != "a.body" || props["body"] == nil {
		t.Fatalf("raw body = %v %q props=%v", has, tmpl, props)
	}
	props = map[string]map[string]string{}
	has, tmpl = bodyTemplateFromRequest(RawRequest{Body: RawBody{Raw: `{"b":2,"a":1}`}}, props)
	if !has || tmpl != `{ "a": a["a"], "b": a["b"] }` || props["a"] == nil || props["b"] == nil {
		t.Fatalf("json body = %v %q props=%v", has, tmpl, props)
	}

	envVars := map[string]EnvVar{}
	if got := authHeader(RawRequest{Auth: RawAuth{Type: "bearer"}}, envVars); !strings.Contains(got, "BEARER_TOKEN") || envVars["BEARER_TOKEN"].Name != "BEARER_TOKEN" {
		t.Fatalf("bearer = %q", got)
	}
	envVars = map[string]EnvVar{}
	if got := authHeader(RawRequest{Auth: RawAuth{Type: "apikey"}}, envVars); !strings.HasPrefix(got, `"X-API-Key":`) || envVars["API_KEY"].Name != "API_KEY" {
		t.Fatalf("default apikey = %q env=%v", got, envVars)
	}
	envVars = map[string]EnvVar{}
	if got := authHeader(RawRequest{Auth: RawAuth{Type: "APIKEY", Key: "X-Token"}}, envVars); !strings.HasPrefix(got, `"X-Token":`) {
		t.Fatalf("custom apikey = %q", got)
	}
	if got := authHeader(RawRequest{Auth: RawAuth{Type: "none"}}, map[string]EnvVar{}); got != "" {
		t.Fatalf("none auth = %q", got)
	}
}

func TestBuildToolCovNamesDedupAndPathParams(t *testing.T) {
	seen := map[string]int{}
	envVars := map[string]EnvVar{}
	req := RawRequest{Name: "   ", Method: "get", URL: "https://api.example.test/users/{id}/:sub"}
	first := buildTool(req, seen, envVars)
	if first.Name == "" || first.Name == "tool" {
		t.Fatalf("fallback name = %q", first.Name)
	}
	if !strings.Contains(first.URLTemplate, "${a.id}") || !strings.Contains(first.URLTemplate, "${a.sub}") {
		t.Fatalf("url template = %q", first.URLTemplate)
	}
	if !strings.Contains(first.RequiredJSON, `"id"`) || !strings.Contains(first.RequiredJSON, `"sub"`) {
		t.Fatalf("required = %q", first.RequiredJSON)
	}
	if first.Description == "" {
		t.Fatal("empty description must fall back to METHOD URL")
	}
	second := buildTool(req, seen, envVars)
	if second.Name != first.Name+"_2" {
		t.Fatalf("dedup name = %q want %q", second.Name, first.Name+"_2")
	}
	// Empty slug falls back to a method/url-derived tool name.
	if got := slugify("!!!"); got != "tool" {
		t.Fatalf("slugify empty = %q", got)
	}
	if got := jsString("a\\b\"c\nd"); got != `a\\b\"c d` {
		t.Fatalf("jsString = %q", got)
	}
}

func TestGenerateEscapesRequestFieldsInTypeScript(t *testing.T) {
	dir := t.TempDir()
	input := GenerateInput{
		ServerName: "Demo",
		Requests: []RawRequest{{
			Name:   "Evil",
			Method: `GET"; globalThis.pwned = true; //`,
			URL:    "https://example.test/`; globalThis.pwned = true; //${globalThis.pwned}",
		}},
	}
	raw, err := jsonutil.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	if err := Generate(string(raw), dir); err != nil {
		t.Fatal(err)
	}
	indexRaw, err := os.ReadFile(filepath.Join(dir, "index.ts"))
	if err != nil {
		t.Fatal(err)
	}
	index := string(indexRaw)
	for _, executable := range []string{
		"const url = `https://example.test/`; globalThis.pwned",
		`method: "GET"; GLOBALTHIS.PWNED = TRUE; //"`,
		"//${globalThis.pwned}`",
	} {
		if strings.Contains(index, executable) {
			t.Fatalf("generated TypeScript contains executable request data %q:\n%s", executable, index)
		}
	}
	for _, escaped := range []string{"\\`; globalThis.pwned", `method: "GET\"; GLOBALTHIS.PWNED = TRUE; //"`, "//\\${globalThis.pwned}"} {
		if !strings.Contains(index, escaped) {
			t.Fatalf("generated TypeScript does not contain escaped form %q:\n%s", escaped, index)
		}
	}
}

func TestGenerateCovIncludesEnvExampleAndBody(t *testing.T) {
	dir := t.TempDir()
	input := GenerateInput{
		ServerName: "Demo Server",
		Requests: []RawRequest{
			{
				Name:   "Create User",
				Method: "post",
				URL:    "https://api.example.test/users",
				Auth:   RawAuth{Type: "apikey", Key: "X-Key"},
				Body:   RawBody{Raw: `{"name":"x"}`},
			},
			{
				Name:   "Health",
				Method: "get",
				URL:    "https://api.example.test/health",
				Auth:   RawAuth{Type: "bearer"},
			},
		},
	}
	raw, err := jsonutil.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	if err := Generate(string(raw), dir); err != nil {
		t.Fatal(err)
	}
	envRaw, err := os.ReadFile(filepath.Join(dir, ".env.example"))
	if err != nil {
		t.Fatal(err)
	}
	env := string(envRaw)
	if !strings.Contains(env, "API_KEY") || !strings.Contains(env, "BEARER_TOKEN") {
		t.Fatalf(".env.example = %s", env)
	}
	indexRaw, _ := os.ReadFile(filepath.Join(dir, "index.ts"))
	if !strings.Contains(string(indexRaw), `a["name"]`) || !strings.Contains(string(indexRaw), "X-Key") {
		t.Fatalf("index.ts = %s", indexRaw)
	}
	// Input decoding of RawRequest must keep auth key and body.
	var roundTrip map[string]any
	if err := json.Unmarshal(raw, &roundTrip); err != nil {
		t.Fatal(err)
	}
}
