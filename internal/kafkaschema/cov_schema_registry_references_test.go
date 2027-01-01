package kafkaschema

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/sr"
)

func TestCovSchemaRegistryReferencesDeduplicateNestedGraph(t *testing.T) {
	calls := map[string]int{}
	fake, registry := covSchemaNewServerless(t, "http://cov-schema-references.invalid", func(req *http.Request) {
		calls[req.URL.Path]++
	})
	register(t, fake, "common", sr.Schema{Schema: `{"type":"record","name":"Common","fields":[{"name":"value","type":"string"}]}`, Type: sr.TypeAvro})
	register(t, fake, "mid", sr.Schema{
		Schema:     `{"type":"record","name":"Mid","fields":[{"name":"common","type":"Common"}]}`,
		Type:       sr.TypeAvro,
		References: []sr.SchemaReference{{Name: "Common", Subject: "common", Version: 1}},
	})
	wanted := []sr.SchemaReference{
		{Name: "Mid", Subject: "mid", Version: 1},
		{Name: "Mid", Subject: "mid", Version: 1},
		{Name: "Common", Subject: "common", Version: 1},
	}
	refs, err := registry.references(t.Context(), wanted)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 2 || refs[0].name != "Common" || refs[1].name != "Mid" {
		t.Fatalf("references() = %+v, want depth-first Common then Mid", refs)
	}
	if calls["/subjects/common/versions/1"] != 1 || calls["/subjects/mid/versions/1"] != 1 {
		t.Fatalf("reference calls = %v, want one fetch per schema", calls)
	}
}

func TestCovSchemaRegistryReferencesEnforceLimit(t *testing.T) {
	calls := 0
	transport := covSchemaRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if err := req.Context().Err(); err != nil {
			return nil, err
		}
		calls++
		return covSchemaResponse(req, http.StatusOK, `{"subject":"s","version":1,"id":1,"schema":"\"string\""}`, nil), nil
	})
	registry := open(t, Config{URL: "http://cov-schema-reference-limit.invalid", Transport: transport})
	wanted := make([]sr.SchemaReference, maxReferences+1)
	for i := range wanted {
		wanted[i] = sr.SchemaReference{Name: fmt.Sprintf("ref-%d", i), Subject: fmt.Sprintf("s%d", i), Version: 1}
	}
	if _, err := registry.references(t.Context(), wanted); err == nil || !strings.Contains(err.Error(), "more than 64 references") {
		t.Fatalf("references() error = %v", err)
	}
	if calls != maxReferences {
		t.Fatalf("reference fetches = %d, want %d", calls, maxReferences)
	}
}

func TestCovSchemaRegistryReferenceFailures(t *testing.T) {
	t.Run("direct fetch", func(t *testing.T) {
		transport := covSchemaRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			return covSchemaResponse(req, http.StatusNotFound, `{"error_code":40401,"message":"missing"}`, nil), nil
		})
		registry := open(t, Config{URL: "http://cov-schema-reference-missing.invalid", Transport: transport})
		wanted := []sr.SchemaReference{{Name: "missing.json", Subject: "missing", Version: 1}}
		if _, err := registry.references(t.Context(), wanted); err == nil || !strings.Contains(err.Error(), "reference missing.json") {
			t.Fatalf("references() error = %v", err)
		}
	})

	t.Run("nested fetch wrapped with root schema", func(t *testing.T) {
		transport := covSchemaRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch req.URL.Path {
			case "/schemas/ids/99":
				return covSchemaResponse(req, http.StatusOK, `{"schema":"\"string\"","references":[{"name":"mid.json","subject":"mid","version":1}]}`, nil), nil
			case "/subjects/mid/versions/1":
				return covSchemaResponse(req, http.StatusOK, `{"subject":"mid","version":1,"id":2,"schema":"\"string\"","references":[{"name":"missing.json","subject":"missing","version":1}]}`, nil), nil
			default:
				return covSchemaResponse(req, http.StatusNotFound, `{"error_code":40401,"message":"missing"}`, nil), nil
			}
		})
		registry := open(t, Config{URL: "http://cov-schema-reference-nested.invalid", Transport: transport})
		if _, err := registry.schema(t.Context(), 99, ""); err == nil || !strings.Contains(err.Error(), "schema ID 99") || !strings.Contains(err.Error(), "reference missing.json") {
			t.Fatalf("schema() error = %v", err)
		}
	})
}

func TestCovSchemaRegistryWrapsCodecCompilationErrors(t *testing.T) {
	for _, test := range []struct {
		name       string
		id         int
		schemaType string
		schema     string
	}{
		{name: "avro", id: 9101, schemaType: "AVRO", schema: `{"type":"record"`},
		{name: "protobuf", id: 9102, schemaType: "PROTOBUF", schema: `syntax=`},
		{name: "json", id: 9103, schemaType: "JSON", schema: `{`},
	} {
		t.Run(test.name, func(t *testing.T) {
			transport := covSchemaRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				body := fmt.Sprintf(`{"schema":%q,"schemaType":%q}`, test.schema, test.schemaType)
				return covSchemaResponse(req, http.StatusOK, body, nil), nil
			})
			registry := open(t, Config{URL: "http://cov-schema-compile-" + test.name + ".invalid", Transport: transport})
			if _, _, err := registry.DecodePayload(t.Context(), frame(t, test.id, nil, nil), nil, ""); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("schema ID %d", test.id)) {
				t.Fatalf("DecodePayload() error = %v", err)
			}
		})
	}
}

func TestCovSchemaCacheEvictsAtBound(t *testing.T) {
	cache := schemaCache{entries: map[schemaKey]*loadedSchema{}}
	for i := range maxCachedSchemas {
		key := schemaKey{id: i + 1}
		cache.put(key, &loadedSchema{info: Info{ID: i + 1}})
	}
	if len(cache.entries) != maxCachedSchemas {
		t.Fatalf("cache size = %d", len(cache.entries))
	}
	newKey := schemaKey{id: maxCachedSchemas + 1}
	cache.put(newKey, &loadedSchema{info: Info{ID: newKey.id}})
	if len(cache.entries) != 1 || cache.get(newKey) == nil || cache.get(schemaKey{id: 1}) != nil {
		t.Fatalf("cache after eviction has %d entries", len(cache.entries))
	}
}

func TestCovSchemaLoadedSchemaInfoForSubject(t *testing.T) {
	loaded := &loadedSchema{
		info: Info{ID: 7, Type: "AVRO"},
		versions: []sr.SubjectVersion{
			{Subject: "orders", Version: 1},
			{Subject: "other", Version: 4},
			{Subject: "orders", Version: 3},
		},
	}
	for _, test := range []struct {
		subject string
		want    sr.SubjectVersion
	}{
		{subject: "", want: sr.SubjectVersion{Subject: "orders", Version: 1}},
		{subject: "orders", want: sr.SubjectVersion{Subject: "orders", Version: 3}},
		{subject: "other", want: sr.SubjectVersion{Subject: "other", Version: 4}},
		{subject: "missing", want: sr.SubjectVersion{Subject: "orders", Version: 1}},
	} {
		info := loaded.infoFor(test.subject)
		if info.ID != 7 || info.Type != "AVRO" || info.Subject != test.want.Subject || info.Version != test.want.Version {
			t.Errorf("infoFor(%q) = %+v, want %+v", test.subject, info, test.want)
		}
	}
}

func TestCovSchemaDecodePayloadIgnoresInvalidHeaders(t *testing.T) {
	fake, registry := covSchemaNewServerless(t, "http://cov-schema-header-fallback.invalid", nil)
	id := register(t, fake, "orders-value", sr.Schema{Schema: `"string"`, Type: sr.TypeAvro})
	framed := frame(t, id, nil, []byte{4, 'h', 'i'})
	for _, header := range [][]byte{{0}, {0, 0, 0, 0, 0}, {1, 2, 3}} {
		result, recognized, err := registry.DecodePayload(t.Context(), framed, header, "")
		if err != nil || !recognized || string(result.JSON) != `"hi"` {
			t.Errorf("DecodePayload(header %v) = %s, %v, %v", header, result.JSON, recognized, err)
		}
	}
	if _, recognized, err := registry.DecodePayload(t.Context(), []byte{4, 'h', 'i'}, []byte{0}, ""); recognized || err != nil {
		t.Fatalf("unframed DecodePayload() recognized %v, error %v", recognized, err)
	}
}
