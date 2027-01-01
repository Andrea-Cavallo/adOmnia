package oassync

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestCovCoreOutlineAsyncAPIHandlesEmptyMetadataAndMalformedInput(t *testing.T) {
	outline, err := OutlineAsyncAPI("asyncapi: 3.0.0\nchannels: {}\n")
	if err != nil {
		t.Fatalf("OutlineAsyncAPI: %v", err)
	}
	if outline.Kind != "asyncapi" || outline.FormatVersion != "3.0.0" || outline.Title != "" || outline.Version != "" || outline.Operations != 0 {
		t.Fatalf("outline = %+v", outline)
	}
	if outline.Protocols == nil || len(outline.Protocols) != 0 {
		t.Fatalf("protocols = %#v, want a non-nil empty slice", outline.Protocols)
	}
	if _, err := OutlineAsyncAPI("asyncapi: ["); err == nil {
		t.Fatal("OutlineAsyncAPI accepted malformed YAML")
	}
}

func TestCovCoreValidateAsyncAPIReportsStructuralMatrix(t *testing.T) {
	tests := []struct {
		name     string
		doc      string
		want     []string
		unwanted []string
	}{
		{
			name: "missing version and invalid containers",
			doc: `asyncapi: ""
info: []
servers: []
channels: []
operations: []
`,
			want:     []string{"asyncapi", "info", "servers", "channels", "operations"},
			unwanted: []string{"info.title", "info.version"},
		},
		{
			name: "unsupported version and required info fields",
			doc: `asyncapi: 1.0.0
info:
  title: ""
  version: ""
`,
			want: []string{"asyncapi", "info.title", "info.version"},
		},
		{
			name: "version 2 servers channels and ignored operations",
			doc: `asyncapi: 2.6.0
info:
  title: Events
  version: 1.0.0
servers:
  scalar: nope
  missing:
    protocol: kafka
  hosted:
    protocol: kafka
    host: example.test
channels:
  scalar: nope
  valid:
    publish: {}
operations: []
`,
			want:     []string{"servers.scalar", "servers.missing.url", "channels.scalar"},
			unwanted: []string{"servers.missing.protocol", "servers.hosted.url", "channels.valid.address", "operations"},
		},
		{
			name: "version 3 servers channels and operations",
			doc: `asyncapi: 3.0.0
info:
  title: Events
  version: 1.0.0
servers:
  scalar: nope
  modern:
    protocol: kafka
channels:
  scalar: nope
  missingAddress: {}
operations:
  scalar: nope
  invalid:
    action: publish
  missingChannel:
    action: send
  badChannel:
    action: receive
    channel:
      $ref: '#/channels/absent'
  scalarChannel:
    action: send
    channel: nope
`,
			want: []string{
				"servers.scalar", "servers.modern.host", "channels.scalar", "channels.missingAddress.address",
				"operations.scalar", "operations.invalid.action", "operations.invalid.channel",
				"operations.missingChannel.channel", "operations.badChannel.channel", "operations.scalarChannel.channel",
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report, err := ValidateAsyncAPI(tc.doc)
			if err != nil {
				t.Fatalf("ValidateAsyncAPI: %v", err)
			}
			if report.Valid {
				t.Fatal("invalid document reported as valid")
			}
			for _, path := range tc.want {
				if !hasAsyncAPIIssue(report.Errors, path) {
					t.Errorf("issues = %+v, missing %s", report.Errors, path)
				}
			}
			for _, path := range tc.unwanted {
				if hasAsyncAPIIssue(report.Errors, path) {
					t.Errorf("issues = %+v, unexpected %s", report.Errors, path)
				}
			}
		})
	}
}

func TestCovCoreValidateAsyncAPISortsDuplicateIssuePaths(t *testing.T) {
	report, err := ValidateAsyncAPI(`asyncapi: 3.0.0
info:
  title: Events
  version: 1.0.0
operations:
  broken:
    action: send
  broken:
    action: send
    channel:
      $ref: '#/channels/missing'
`)
	if err != nil {
		t.Fatalf("ValidateAsyncAPI: %v", err)
	}
	if len(report.Errors) != 2 || report.Errors[0].Path != "operations.broken.channel" || report.Errors[1].Path != report.Errors[0].Path {
		t.Fatalf("issues = %+v", report.Errors)
	}
	if report.Errors[0].Message != "channel is required" || report.Errors[1].Message != "the local channel reference cannot be resolved" {
		t.Fatalf("issue order = %+v", report.Errors)
	}
}

func TestCovCoreResolveAsyncAPIReferenceHandlesAliasesEscapesAndFailures(t *testing.T) {
	root := mustParseNode(t, `refs:
  a/b:
    ~key: &target
      value: resolved
  alias: *target
  chain:
    $ref: '#/refs/a~1b/~0key'
  aliasChain:
    $ref: '#/refs/alias'
  external:
    $ref: 'https://example.test/schema.json'
  missing:
    $ref: '#/refs/absent'
  cycleA:
    $ref: '#/refs/cycleB'
  cycleB:
    $ref: '#/refs/cycleA'
  scalar: value
`)
	refs := nodeMapGet(root, "refs")
	target := nodeMapGet(nodeMapGet(refs, "a/b"), "~key")
	for _, name := range []string{"chain", "aliasChain"} {
		t.Run(name, func(t *testing.T) {
			got, ok := resolveAsyncAPIReference(root, nodeMapGet(refs, name))
			if !ok || got != target {
				t.Fatalf("resolveAsyncAPIReference = %p, %v, want %p, true", got, ok, target)
			}
		})
	}
	external := nodeMapGet(refs, "external")
	if got, ok := resolveAsyncAPIReference(root, external); !ok || got != external {
		t.Fatalf("external reference = %p, %v", got, ok)
	}
	scalar := nodeMapGet(refs, "scalar")
	if got, ok := resolveAsyncAPIReference(root, scalar); !ok || got != scalar {
		t.Fatalf("scalar reference = %p, %v", got, ok)
	}
	for _, name := range []string{"missing", "cycleA"} {
		t.Run(name, func(t *testing.T) {
			if got, ok := resolveAsyncAPIReference(root, nodeMapGet(refs, name)); ok || got != nil {
				t.Fatalf("resolveAsyncAPIReference = %p, %v, want nil, false", got, ok)
			}
		})
	}
	if got, ok := resolveAsyncAPIReference(root, nil); ok || got != nil {
		t.Fatalf("nil reference = %p, %v", got, ok)
	}
}

func TestCovCoreResolveAsyncAPIReferenceEnforcesHopCap(t *testing.T) {
	for _, tc := range []struct {
		hops   int
		wantOK bool
	}{
		{hops: maxRefHops, wantOK: true},
		{hops: maxRefHops + 1, wantOK: false},
	} {
		t.Run(strconv.Itoa(tc.hops)+" hops", func(t *testing.T) {
			root := mustParseNode(t, covCoreAsyncAPIRefChain(tc.hops))
			refs := nodeMapGet(root, "refs")
			got, ok := resolveAsyncAPIReference(root, nodeMapGet(refs, "r0"))
			if ok != tc.wantOK {
				t.Fatalf("resolveAsyncAPIReference ok = %v, want %v", ok, tc.wantOK)
			}
			if tc.wantOK && nodeScalar(got, "value") != "done" {
				t.Fatalf("reference target = %+v", got)
			}
		})
	}
}

func covCoreAsyncAPIRefChain(hops int) string {
	var doc strings.Builder
	doc.WriteString("refs:\n")
	for i := 0; i < hops; i++ {
		doc.WriteString("  r")
		doc.WriteString(strconv.Itoa(i))
		doc.WriteString(":\n    $ref: '#/refs/r")
		doc.WriteString(strconv.Itoa(i + 1))
		doc.WriteString("'\n")
	}
	doc.WriteString("  r")
	doc.WriteString(strconv.Itoa(hops))
	doc.WriteString(":\n    value: done\n")
	return doc.String()
}

func TestCovCoreFingerprintsOfResolvesRefsAndMergesParameters(t *testing.T) {
	makeSpec := func(pathType, operationType, extension string) map[string]any {
		spec := diffSpec(map[string]any{"/pets": map[string]any{"$ref": "#/components/pathItems/Pets"}})
		spec["components"] = map[string]any{
			"pathItems": map[string]any{"Pets": map[string]any{
				"parameters": []any{map[string]any{"$ref": "#/components/parameters/Filter"}, map[string]any{"$ref": "#/missing"}, "bad"},
				"get":        map[string]any{"$ref": "#/components/operations/ListPets"},
			}},
			"parameters": map[string]any{"Filter": map[string]any{
				"name": "filter", "in": "query", "schema": map[string]any{"type": pathType}, "x-meta": extension,
			}},
			"operations": map[string]any{"ListPets": map[string]any{
				"operationId": "listPets",
				"parameters": []any{map[string]any{
					"name": "filter", "in": "query", "schema": map[string]any{"type": operationType}, "x-meta": extension,
				}},
			}},
		}
		return spec
	}
	before, err := fingerprintsOf(makeSpec("string", "integer", "one"))
	if err != nil {
		t.Fatalf("fingerprintsOf: %v", err)
	}
	fingerprint, ok := before["GET /pets"]
	if !ok || fingerprint.operationID != "listPets" {
		t.Fatalf("fingerprints = %+v", before)
	}
	same, err := fingerprintsOf(makeSpec("boolean", "integer", "two"))
	if err != nil {
		t.Fatalf("fingerprintsOf: %v", err)
	}
	if same["GET /pets"].sum != fingerprint.sum {
		t.Fatal("an overridden path parameter or extension changed the fingerprint")
	}
	different, err := fingerprintsOf(makeSpec("string", "string", "one"))
	if err != nil {
		t.Fatalf("fingerprintsOf: %v", err)
	}
	if different["GET /pets"].sum == fingerprint.sum {
		t.Fatal("an operation parameter change did not change the fingerprint")
	}

	broken := diffSpec(map[string]any{
		"/missing-path":      map[string]any{"$ref": "#/missing"},
		"/missing-operation": map[string]any{"get": map[string]any{"$ref": "#/missing"}},
		"/scalar-operation":  map[string]any{"get": "bad"},
	})
	if got, err := fingerprintsOf(broken); err != nil || len(got) != 0 {
		t.Fatalf("broken fingerprints = %+v, %v", got, err)
	}
}

func TestCovCoreFingerprintsOfIndexesEveryOperationMethod(t *testing.T) {
	item := map[string]any{}
	for _, method := range operationMethods {
		item[method] = map[string]any{"operationId": method}
	}
	fingerprints, err := fingerprintsOf(diffSpec(map[string]any{"/all": item}))
	if err != nil {
		t.Fatalf("fingerprintsOf: %v", err)
	}
	if len(fingerprints) != len(operationMethods) {
		t.Fatalf("fingerprints = %+v", fingerprints)
	}
	for _, method := range operationMethods {
		key := OperationKey(method, "/all")
		if got := fingerprints[key].operationID; got != method {
			t.Errorf("fingerprint %q operationId = %q, want %q", key, got, method)
		}
	}
}

func TestCovCoreFingerprintsOfLinksExistingCollectionFixture(t *testing.T) {
	current := diffSpec(map[string]any{"/pets": map[string]any{"$ref": "#/components/pathItems/Pets"}})
	current["components"] = map[string]any{
		"pathItems": map[string]any{"Pets": map[string]any{
			"get": map[string]any{"$ref": "#/components/operations/ListPets"},
		}},
		"operations": map[string]any{"ListPets": map[string]any{"operationId": "listPets"}},
	}
	unlinked, err := UnlinkedCollectionRequests(collectionSourceFixture(t), current)
	if err != nil {
		t.Fatalf("UnlinkedCollectionRequests: %v", err)
	}
	if want := []string{"Missing operation", "Orphan"}; !reflect.DeepEqual(unlinked, want) {
		t.Fatalf("unlinked = %v, want %v", unlinked, want)
	}
}

func TestCovCoreCompareSpecDocumentsHandlesMoveCollisions(t *testing.T) {
	t.Run("claimed move target", func(t *testing.T) {
		base := diffSpec(map[string]any{
			"/a": map[string]any{"get": map[string]any{"operationId": "shared"}},
			"/b": map[string]any{"get": map[string]any{"operationId": "shared"}},
		})
		next := diffSpec(map[string]any{"/c": map[string]any{"get": map[string]any{"operationId": "shared"}}})
		diff, err := CompareSpecDocuments(base, next)
		if err != nil {
			t.Fatalf("CompareSpecDocuments: %v", err)
		}
		if want := []Change{{Operation: "GET /c", From: "GET /a"}}; !reflect.DeepEqual(diff.Moved, want) {
			t.Fatalf("moved = %+v, want %+v", diff.Moved, want)
		}
		if want := []Change{{Operation: "GET /b"}}; !reflect.DeepEqual(diff.Removed, want) || len(diff.Added) != 0 {
			t.Fatalf("diff = %+v", diff)
		}
	})
	t.Run("existing move target", func(t *testing.T) {
		base := diffSpec(map[string]any{
			"/a": map[string]any{"get": map[string]any{"operationId": "shared"}},
			"/c": map[string]any{"get": map[string]any{"operationId": "other"}},
		})
		next := diffSpec(map[string]any{"/c": map[string]any{"get": map[string]any{"operationId": "shared"}}})
		diff, err := CompareSpecDocuments(base, next)
		if err != nil {
			t.Fatalf("CompareSpecDocuments: %v", err)
		}
		if len(diff.Moved) != 0 || !reflect.DeepEqual(diff.Removed, []Change{{Operation: "GET /a"}}) {
			t.Fatalf("diff = %+v", diff)
		}
	})
}

func TestCovCoreCompareSpecDocumentsChecksServerFieldsAndResolvedRefs(t *testing.T) {
	for _, key := range []string{"host", "basePath"} {
		t.Run(key, func(t *testing.T) {
			base := diffSpec(map[string]any{})
			next := diffSpec(map[string]any{})
			next[key] = "changed"
			diff, err := CompareSpecDocuments(base, next)
			if err != nil {
				t.Fatalf("CompareSpecDocuments: %v", err)
			}
			if want := []Change{{Operation: "servers"}}; !reflect.DeepEqual(diff.Changed, want) {
				t.Fatalf("changed = %+v, want %+v", diff.Changed, want)
			}
		})
	}
	makeSpec := func(url, extension string) map[string]any {
		spec := diffSpec(map[string]any{})
		spec["servers"] = map[string]any{"$ref": "#/components/servers/Main"}
		spec["components"] = map[string]any{"servers": map[string]any{"Main": map[string]any{"url": url, "x-meta": extension}}}
		return spec
	}
	diff, err := CompareSpecDocuments(makeSpec("https://example.test", "one"), makeSpec("https://example.test", "two"))
	if err != nil || !diff.InSync {
		t.Fatalf("extension-only server diff = %+v, %v", diff, err)
	}
	diff, err = CompareSpecDocuments(makeSpec("https://one.example.test", "one"), makeSpec("https://two.example.test", "one"))
	if err != nil || !reflect.DeepEqual(diff.Changed, []Change{{Operation: "servers"}}) {
		t.Fatalf("resolved server diff = %+v, %v", diff, err)
	}
}

func TestCovCoreCompareSpecDocumentsPropagatesFingerprintErrors(t *testing.T) {
	valid := diffSpec(map[string]any{})
	invalidOperation := diffSpec(map[string]any{"/pets": map[string]any{"get": map[string]any{"description": make(chan int)}}})
	invalidServers := diffSpec(map[string]any{})
	invalidServers["servers"] = []any{make(chan int)}
	tests := []struct {
		name    string
		base    map[string]any
		next    map[string]any
		wantErr string
	}{
		{name: "base operation", base: invalidOperation, next: valid, wantErr: "fingerprinting GET /pets"},
		{name: "next operation", base: valid, next: invalidOperation, wantErr: "fingerprinting GET /pets"},
		{name: "base servers", base: invalidServers, next: valid, wantErr: "fingerprinting the base servers"},
		{name: "next servers", base: valid, next: invalidServers, wantErr: "fingerprinting the next servers"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := CompareSpecDocuments(tc.base, tc.next); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("CompareSpecDocuments error = %v, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}
