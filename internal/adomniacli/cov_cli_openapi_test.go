package adomniacli

import (
	"bytes"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/collectionfs"
	"github.com/Andrea-Cavallo/adOmnia/internal/oassync"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func TestCovCLIOpenAPIValidatesCheckOptions(t *testing.T) {
	tests := []struct {
		name    string
		options openAPICheckOptions
		want    string
	}{
		{name: "multiple positional collections", options: openAPICheckOptions{positional: []string{"one", "two"}}, want: "only one collection folder"},
		{name: "collection passed twice", options: openAPICheckOptions{collection: "one", positional: []string{"two"}}, want: "either positionally or with --collection"},
		{name: "missing collection", options: openAPICheckOptions{source: "spec.json", reporter: "cli"}, want: "a collection folder is required"},
		{name: "missing source", options: openAPICheckOptions{collection: "collection", reporter: "cli"}, want: "an OpenAPI source is required"},
		{name: "source and spec", options: openAPICheckOptions{collection: "collection", source: "one", spec: "two", reporter: "cli"}, want: "mutually exclusive"},
		{name: "unknown reporter", options: openAPICheckOptions{collection: "collection", source: "spec.json", reporter: "xml"}, want: `unknown reporter "xml"`},
		{name: "unknown source kind", options: openAPICheckOptions{collection: "collection", source: "spec.json", reporter: "cli", sourceKind: "uri"}, want: `unknown source kind "uri"`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateOpenAPICheckOptions(test.options)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want it to contain %q", err, test.want)
			}
		})
	}
	for _, kind := range []string{"", "file", " URL "} {
		t.Run("accepts source kind "+kind, func(t *testing.T) {
			options := openAPICheckOptions{collection: "collection", source: "spec.json", reporter: "cli", sourceKind: kind}
			if err := validateOpenAPICheckOptions(options); err != nil {
				t.Fatalf("validateOpenAPICheckOptions: %v", err)
			}
		})
	}
}

func TestCovCLIOpenAPIParsesInterspersedPositionalsAndFlags(t *testing.T) {
	var stderr bytes.Buffer
	options, err := parseOpenAPICheckOptions([]string{
		"first", "--source", "spec.json", "second", "--workspace", "root",
		"--var", "A=B", "--header", "X-Test: value",
	}, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(options.positional, []string{"first", "second"}) || options.source != "spec.json" || options.workspace != "root" {
		t.Fatalf("options = %+v", options)
	}
	if !reflect.DeepEqual(options.variables, openAPIRepeatFlag{"A=B"}) || !reflect.DeepEqual(options.headers, openAPIRepeatFlag{"X-Test: value"}) {
		t.Fatalf("repeatable flags = %+v", options)
	}
	stderr.Reset()
	if _, err := parseOpenAPICheckOptions([]string{"--unknown"}, &stderr); err == nil || stderr.Len() == 0 {
		t.Fatalf("unknown flag error = %v, stderr = %q", err, stderr.String())
	}
}

func TestCovCLIOpenAPIDispatchHandlesHelpAndFlagErrors(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{name: "missing subcommand", wantCode: 2, wantStderr: openAPIUsage},
		{name: "check help", args: []string{"check", "--help"}, wantStdout: openAPICheckUsage},
		{name: "malformed flag", args: []string{"check", "--unknown"}, wantCode: 2, wantStderr: "flag provided but not defined"},
		{name: "too many collections", args: []string{"check", "one", "two", "--source", "spec.json"}, wantCode: 2, wantStderr: "only one collection folder"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := OpenAPI(test.args, &stdout, &stderr); code != test.wantCode {
				t.Fatalf("exit = %d, want %d; stdout=%q stderr=%q", code, test.wantCode, stdout.String(), stderr.String())
			}
			if test.wantStdout != "" && !strings.Contains(stdout.String(), test.wantStdout) {
				t.Fatalf("stdout = %q", stdout.String())
			}
			if test.wantStderr != "" && !strings.Contains(stderr.String(), test.wantStderr) {
				t.Fatalf("stderr = %q, want it to contain %q", stderr.String(), test.wantStderr)
			}
		})
	}
}

func TestCovCLIOpenAPIMergesCollectionVariablesAndOverrides(t *testing.T) {
	collection := collectionfs.Collection{Variables: []requestcontract.Variable{
		{Key: "enabled", Value: "collection", Enabled: true},
		{Key: "disabled", Value: "hidden", Enabled: false},
		{Key: " ", Value: "blank", Enabled: true},
		{Key: "override", Value: "old", Enabled: true},
	}}
	values, err := openAPICLIValues(collection, openAPIRepeatFlag{"override=new", "empty="})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"enabled": "collection", "override": "new", "empty": ""}
	if !reflect.DeepEqual(values, want) {
		t.Fatalf("values = %#v, want %#v", values, want)
	}
	for _, override := range []string{"missing", "", "=value", "  =value"} {
		if _, err := openAPICLIValues(collection, openAPIRepeatFlag{override}); err == nil || !strings.Contains(err.Error(), "--var expects KEY=VALUE") {
			t.Errorf("override %q error = %v", override, err)
		}
	}
}

func TestCovCLIOpenAPIExpandsVariablesAndRejectsUnresolvedTemplates(t *testing.T) {
	values := map[string]string{"host": "example.test", "path": "spec.json", "key": "{{other}}"}
	if got, err := expandOpenAPIVariables("{{ host }}/{{path}}", values); err != nil || got != "example.test/spec.json" {
		t.Fatalf("expanded = %q, %v", got, err)
	}
	if got, err := expandOpenAPIVariables("plain.txt", values); err != nil || got != "plain.txt" {
		t.Fatalf("plain value = %q, %v", got, err)
	}
	for _, test := range []struct {
		name  string
		value string
		want  string
	}{
		{name: "missing variables are sorted", value: "{{z}}/{{a}}", want: `unset variable "a"`},
		{name: "malformed template", value: "{{broken", want: "unresolved variable template"},
		{name: "replacement introduces a template", value: "{{key}}", want: "unresolved variable template"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := expandOpenAPIVariables(test.value, values); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want it to contain %q", err, test.want)
			}
		})
	}
}

func TestCovCLIOpenAPIBuildsHeadersAndReportsTemplateErrors(t *testing.T) {
	values := map[string]string{"token": "secret", "name": "Header", "value": "some=value"}
	headers, err := openAPICLIHeaders(openAPIRepeatFlag{
		"Authorization: Bearer {{token}}", "X-Equal=a=b", "X-{{name}}={{value}}",
	}, values)
	if err != nil {
		t.Fatal(err)
	}
	want := []oassync.SourceHeader{
		{Key: "Authorization", Value: " Bearer secret", Enabled: true},
		{Key: "X-Equal", Value: "a=b", Enabled: true},
		{Key: "X-Header", Value: "some=value", Enabled: true},
	}
	if !reflect.DeepEqual(headers, want) {
		t.Fatalf("headers = %#v, want %#v", headers, want)
	}
	for _, test := range []struct {
		row  string
		want string
	}{
		{row: "malformed", want: "--header expects"},
		{row: "=value", want: "--header expects"},
		{row: "{{missing}}=value", want: "resolving header name"},
		{row: "X-Test={{missing}}", want: "resolving header X-Test"},
	} {
		if _, err := openAPICLIHeaders(openAPIRepeatFlag{test.row}, values); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("header %q error = %v, want it to contain %q", test.row, err, test.want)
		}
	}
}

func TestCovCLIOpenAPIBuildsSourcesWithoutFetching(t *testing.T) {
	options := openAPICheckOptions{
		source: "{{scheme}}://{{host}}/spec.json", pinnedVersion: "{{revision}}",
		headers: openAPIRepeatFlag{"Authorization=Bearer {{token}}"}, insecure: true,
	}
	values := map[string]string{"scheme": "https", "host": "example.test", "revision": "v2", "token": "secret"}
	source, fetch, err := openAPICLISource(options, values)
	if err != nil {
		t.Fatal(err)
	}
	if source.Kind != oassync.SourceKindURL || source.Location != "https://example.test/spec.json" || source.PinnedVersion != "v2" {
		t.Fatalf("source = %+v", source)
	}
	if !fetch.SkipTLSVerification || len(fetch.Headers) != 1 || fetch.Headers[0].Value != "Bearer secret" {
		t.Fatalf("fetch options = %+v", fetch)
	}
	local, _, err := openAPICLISource(openAPICheckOptions{spec: "{{file}}", sourceKind: "url"}, map[string]string{"file": "spec.json"})
	if err != nil || local.Kind != oassync.SourceKindFile || local.Location != "spec.json" {
		t.Fatalf("local source = %+v, %v", local, err)
	}

	for _, test := range []struct {
		name    string
		options openAPICheckOptions
		values  map[string]string
		want    string
	}{
		{name: "missing location variable", options: openAPICheckOptions{source: "{{missing}}"}, want: "resolving spec source"},
		{name: "URL passed as a local spec", options: openAPICheckOptions{spec: "https://example.test/spec.json"}, want: "--spec expects a local file"},
		{name: "missing pin variable", options: openAPICheckOptions{source: "spec.json", pinnedVersion: "{{missing}}"}, want: "resolving pinned version"},
		{name: "empty location", options: openAPICheckOptions{}, want: "source location is empty"},
		{name: "invalid URL", options: openAPICheckOptions{source: "ftp://example.test/spec.json", sourceKind: "url"}, want: "not an http(s) address"},
		{name: "unsupported explicit kind", options: openAPICheckOptions{source: "spec.json", sourceKind: "bogus"}, want: "unsupported spec source kind"},
		{name: "invalid header", options: openAPICheckOptions{source: "spec.json", headers: openAPIRepeatFlag{"bad"}}, want: "--header expects"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, _, err := openAPICLISource(test.options, test.values); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want it to contain %q", err, test.want)
			}
		})
	}
}

func TestCovCLIOpenAPIRecognizesOnlyHTTPURLs(t *testing.T) {
	for _, test := range []struct {
		value string
		want  bool
	}{
		{value: " HTTPS://example.test/spec.json ", want: true},
		{value: "http://example.test/spec.json", want: true},
		{value: "file:///tmp/spec.json", want: false},
		{value: "example.test/spec.json", want: false},
		{value: "%", want: false},
	} {
		if got := isOpenAPIHTTPURL(test.value); got != test.want {
			t.Errorf("isOpenAPIHTTPURL(%q) = %v, want %v", test.value, got, test.want)
		}
	}
}

func TestCovCLIOpenAPIResolvesFoldersNamesAndAmbiguity(t *testing.T) {
	base := openAPICLISpec("same", false)
	fixture := newOpenAPICLIFixture(t, base, base)
	for _, test := range []struct {
		name    string
		options openAPICheckOptions
	}{
		{name: "absolute folder", options: openAPICheckOptions{collection: fixture.dir}},
		{name: "relative folder", options: openAPICheckOptions{collection: "collections/Pets"}},
		{name: "positional folder", options: openAPICheckOptions{positional: []string{"collections/Pets"}}},
		{name: "collection name", options: openAPICheckOptions{collection: "Pets"}},
		{name: "collection ID", options: openAPICheckOptions{collection: "pets"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := resolveOpenAPICollectionDir(fixture.root, test.options)
			if err != nil || got != fixture.dir {
				t.Fatalf("directory = %q, %v; want %q", got, err, fixture.dir)
			}
		})
	}
	for _, test := range []struct {
		name    string
		options openAPICheckOptions
		want    string
	}{
		{name: "blank target", options: openAPICheckOptions{}, want: "a collection folder is required"},
		{name: "file target", options: openAPICheckOptions{collection: fixture.current}, want: "is not a folder"},
		{name: "missing absolute target", options: openAPICheckOptions{collection: filepath.Join(fixture.root, "missing")}, want: "reading collection folder"},
		{name: "unknown relative name", options: openAPICheckOptions{collection: "missing"}, want: "reading collection folder"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := resolveOpenAPICollectionDir(fixture.root, test.options); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want it to contain %q", err, test.want)
			}
		})
	}
	if _, err := findOpenAPICollectionByName(filepath.Join(fixture.root, "missing-root"), "Pets"); err == nil || !strings.Contains(err.Error(), "resolving collection name") {
		t.Fatalf("missing snapshot root error = %v", err)
	}

	brokenDir := filepath.Join(fixture.root, "collections", "Broken")
	if err := oassync.WriteLastAppliedSpec(brokenDir, base); err != nil {
		t.Fatal(err)
	}
	if got, err := findOpenAPICollectionByName(fixture.root, "Pets"); err != nil || got != fixture.dir {
		t.Fatalf("broken snapshot was not skipped: %q, %v", got, err)
	}
	duplicateDir := filepath.Join(fixture.root, "collections", "Duplicate")
	duplicate := collectionfs.Collection{ID: "duplicate", Name: "Pets", OpenAPISpec: base}
	if err := collectionfs.ExportCollection(duplicateDir, duplicate, collectionfs.ExportOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := oassync.WriteLastAppliedSpec(duplicateDir, base); err != nil {
		t.Fatal(err)
	}
	if _, err := findOpenAPICollectionByName(fixture.root, "Pets"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("ambiguous name error = %v", err)
	}
	if _, err := resolveOpenAPICollectionDir(fixture.root, openAPICheckOptions{collection: "Pets"}); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("ambiguous resolution error = %v", err)
	}
}

func TestCovCLIOpenAPIIOErrorsPropagateThroughCheck(t *testing.T) {
	base := openAPICLISpec("same", false)
	fixture := newOpenAPICLIFixture(t, base, base)
	if code, _, stderr := runOpenAPICLIForTest("check", t.TempDir(), "--spec", fixture.current); code != 2 || !strings.Contains(stderr, "reading collection folder") {
		t.Fatalf("invalid collection exit = %d, stderr = %q", code, stderr)
	}
	missing := filepath.Join(fixture.root, "missing")
	if code, _, stderr := runOpenAPICLIForTest("check", missing, "--spec", fixture.current); code != 2 || !strings.Contains(stderr, "reading collection folder") {
		t.Fatalf("missing collection exit = %d, stderr = %q", code, stderr)
	}
	if code, _, stderr := runOpenAPICLIForTest("check", fixture.dir, "--workspace", fixture.root, "--spec", fixture.current, "--out", fixture.root); code != 2 || !strings.Contains(stderr, "writing report") {
		t.Fatalf("report write exit = %d, stderr = %q", code, stderr)
	}
}
