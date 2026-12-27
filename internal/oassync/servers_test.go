package oassync

import (
	jsonv1 "encoding/json"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// serverRow is the comparable slice of a ServerVariable, like the test
// rows: the fixture does not assert descriptions.
type serverRow struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Enabled bool   `json:"enabled"`
}

// serverCase is one case of testdata/openapi-servers.json, the fixture ported
// byte-identical from internal/api/testdata.
type serverCase struct {
	Name        string                 `json:"name"`
	Spec        map[string]any         `json:"spec"`
	SourceURL   string                 `json:"sourceUrl"`
	Variables   []serverRow            `json:"variables"`
	URLs        map[string]string      `json:"urls"`
	RequestVars map[string][]serverRow `json:"requestVars"`
	URLsByPath  bool                   `json:"urlsByPath"`
}

func serverRows(variables []ServerVariable) []serverRow {
	rows := []serverRow{}
	for _, variable := range variables {
		rows = append(rows, serverRow{variable.Key, variable.Value, variable.Enabled})
	}
	return rows
}

var (
	pathParameter   = regexp.MustCompile(`\{([A-Za-z0-9_.-]+)\}`)
	leadingTemplate = regexp.MustCompile(`^\{\{[^}]+\}\}`)
)

// operationTargets rebuilds the request URL and variable rows of every operation
// the way the collection importer derives them from a ServerMapping, so the
// ported fixture expectations stay comparable. Labels follow the importer: the
// operation summary, then operationId, then "METHOD target"; with urlsByPath the
// "METHOD /path" form without the leading template.
func operationTargets(spec map[string]any, mapping ServerMapping, sourceURL string, urlsByPath bool) (map[string]string, map[string][]serverRow) {
	urls := map[string]string{}
	requestVars := map[string][]serverRow{}
	paths := nestedMap(spec, "paths")
	for _, path := range sortedKeys(paths) {
		item := resolveRefObject(spec, paths[path])
		for _, method := range operationMethods {
			operation := resolveRefObject(spec, item[method])
			if operation == nil {
				continue
			}
			servers := mapping.Operations[OperationKey(method, path)]
			target := servers.Base + pathParameter.ReplaceAllString(path, ":${1}")
			if sourceURL != "" && servers.Base == "" {
				if base, err := url.Parse(sourceURL); err == nil {
					target = resolveServerURL(base, target)
				}
			}
			label := defaultString(stringValue(operation, "summary"), stringValue(operation, "operationId"))
			if label == "" {
				label = strings.ToUpper(method) + " " + target
			}
			if urlsByPath {
				label = strings.ToUpper(method) + " " + leadingTemplate.ReplaceAllString(target, "")
			}
			urls[label] = target
			if rows := serverRows(servers.Alternatives); len(rows) > 0 {
				requestVars[label] = rows
			}
		}
	}
	return urls, requestVars
}

// Port of the upstream TestOpenAPIImportServers, driven at the server mapping
// instead of the whole collection importer.
func TestMapServersFixture(t *testing.T) {
	data, err := os.ReadFile("testdata/openapi-servers.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []serverCase
	if err := jsonv1.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, entry := range cases {
		t.Run(entry.Name, func(t *testing.T) {
			mapping := MapServers(entry.Spec, entry.SourceURL)
			if got := serverRows(mapping.Variables); !reflect.DeepEqual(got, entry.Variables) {
				t.Fatalf("collection variables = %v, want %v", got, entry.Variables)
			}
			urls, requestVars := operationTargets(entry.Spec, mapping, entry.SourceURL, entry.URLsByPath)
			if !reflect.DeepEqual(urls, entry.URLs) {
				t.Fatalf("URLs = %v, want %v", urls, entry.URLs)
			}
			want := entry.RequestVars
			if want == nil {
				want = map[string][]serverRow{}
			}
			if !reflect.DeepEqual(requestVars, want) {
				t.Fatalf("request vars = %v, want %v", requestVars, want)
			}
		})
	}
}

// Port of the upstream TestOpenAPIImportServerAlternatives, asserted on the mapping
// rows instead of the imported request.
func TestMapServersKeepsOperationAlternatives(t *testing.T) {
	spec, err := ParseSpec(`{"openapi":"3.0.3","paths":{"/a":{"get":{"servers":[{"url":"https://api.test/","description":"Production"},{"url":"https://api.test","description":"Primary"},{"url":"https://one.test","description":"Sandbox"}]}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	servers := MapServers(spec, "").Operations[OperationKey("get", "/a")]
	if servers.Base != "{{baseUrl}}" {
		t.Fatalf("base = %q", servers.Base)
	}
	rows := servers.Alternatives
	if len(rows) != 2 {
		t.Fatalf("alternatives = %v", rows)
	}
	if rows[0].Description != "Production, Primary server from the spec" || rows[1].Description != "Sandbox server from the spec" {
		t.Fatalf("descriptions = %q, %q", rows[0].Description, rows[1].Description)
	}
	if !rows[0].Enabled || rows[1].Enabled {
		t.Fatalf("enabled flags = %v, %v", rows[0].Enabled, rows[1].Enabled)
	}
	if rows[0].Value != "https://api.test" || rows[1].Value != "https://one.test" {
		t.Fatalf("values = %q, %q", rows[0].Value, rows[1].Value)
	}
}

// Port of the upstream TestOpenAPIImportServerCredentialsAreScrubbed: server URLs
// must not carry credentials into the mapped variables.
func TestMapServersRedactsCredentials(t *testing.T) {
	spec, err := ParseSpec(`{"openapi":"3.0.3","servers":[{"url":"https://user:primary-password@api.test"},{"url":"https://user:sandbox-password@sandbox.test?token=private-token"}],"paths":{"/ping":{"get":{}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	redacted := MapServers(spec, "").Redacted()
	data, err := jsonv1.Marshal(redacted.Variables)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"primary-password", "sandbox-password", "private-token", "user:"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("server variables kept %s: %s", secret, data)
		}
	}
	if got := redacted.Variables[1].Value; got != "https://sandbox.test?token={{token}}" {
		t.Fatalf("alternative server = %q", got)
	}
	if got := redacted.Variables[0].Value; got != "https://api.test" {
		t.Fatalf("primary server = %q", got)
	}
}

func TestRedactURL(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"https://api.test/v1", "https://api.test/v1"},
		{"https://user:pass@api.test/v1", "https://api.test/v1"},
		{"https://api.test/v1?token=secret", "https://api.test/v1?token={{token}}"},
		{"https://api.test/v1?apikey=secret&x=1", "https://api.test/v1?apikey={{apikey}}&x=1"},
		// api_key with an underscore is not a sensitive name in the ported rules.
		{"https://api.test/v1?api_key=secret", "https://api.test/v1?api_key=secret"},
		{"https://api.test/v1?token={{token}}", "https://api.test/v1?token={{token}}"},
		{"not a url", "not a url"},
		{"/relative/path", "/relative/path"},
	}
	for _, tc := range cases {
		if got := RedactURL(tc.raw); got != tc.want {
			t.Errorf("RedactURL(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}
