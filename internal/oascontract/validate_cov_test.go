package oascontract

import (
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func TestNewCovEmptyAndInvalidDocuments(t *testing.T) {
	if v, err := New("   "); err != nil || v != nil {
		t.Fatalf("empty document: %v %v", v, err)
	}
	if _, err := New(`{"paths":`); err == nil || !strings.Contains(err.Error(), "parse collection OpenAPI document") {
		t.Fatalf("invalid JSON error = %v", err)
	}
	if _, err := New("paths: [unclosed"); err == nil || !strings.Contains(err.Error(), "parse collection OpenAPI document") {
		t.Fatalf("invalid YAML error = %v", err)
	}
	var nilValidator *Validator
	if got := nilValidator.Validate(requestcontract.Request{}, httpexec.HTTPExecResponse{}); got != "" {
		t.Fatalf("nil validator must accept, got %q", got)
	}
}

func TestValidateCovPathsStatusesAndMedia(t *testing.T) {
	spec := `{
	  "paths": {
	    "/users": {
	      "get": {
	        "responses": {
	          "200": {"content": {"application/vnd.api+json": {"schema": {"type": "object"}}}},
	          "204": {"description": "no content"},
	          "2XX": {"content": {"application/json": {"schema": {"type": "string"}}}},
	          "default": {"content": {"text/plain": {"schema": {"type": "string"}}}}
	        }
	      }
	    }
	  }
	}`
	validator, err := New(spec)
	if err != nil {
		t.Fatal(err)
	}
	// Empty OpenAPIPath falls back to matching the URL.
	req := requestcontract.Request{Method: "GET", URL: "https://api.example.test/users?page=1"}
	if got := validator.Validate(req, httpexec.HTTPExecResponse{Status: 200, ContentType: "application/vnd.api+json; charset=utf-8", Body: `[1,2]`}); !strings.Contains(got, "$ must be an object") {
		t.Fatalf("matched path + suffix media: %q", got)
	}
	if got := validator.Validate(req, httpexec.HTTPExecResponse{Status: 200, ContentType: "text/plain", Body: "hello"}); !strings.Contains(got, "is not documented") {
		t.Fatalf("wrong content type: %q", got)
	}
	if got := validator.Validate(req, httpexec.HTTPExecResponse{Status: 200, ContentType: "text/plain", Body: "hello"}); !strings.Contains(got, "text/plain") {
		t.Fatalf("wrong content type message: %q", got)
	}
	// 204 has no content: accepted regardless of body.
	if got := validator.Validate(req, httpexec.HTTPExecResponse{Status: 204, ContentType: "application/json", Body: "x"}); got != "" {
		t.Fatalf("204 with no content: %q", got)
	}
	// 201 is not documented exactly, 2XX wildcard applies.
	if got := validator.Validate(req, httpexec.HTTPExecResponse{Status: 201, ContentType: "application/json", Body: `"ok"`}); got != "" {
		t.Fatalf("2XX wildcard: %q", got)
	}
	// 404 falls back to default, text/plain ignores schema.
	if got := validator.Validate(req, httpexec.HTTPExecResponse{Status: 404, ContentType: "text/plain", Body: "nope"}); got != "" {
		t.Fatalf("default response: %q", got)
	}
	// Unknown status with no default.
	if got := validator.Validate(requestcontract.Request{Method: "POST", OpenAPIPath: "/users"}, httpexec.HTTPExecResponse{Status: 200}); !strings.Contains(got, "no OpenAPI operation") {
		t.Fatalf("missing operation: %q", got)
	}
	// Unknown path and method.
	if got := validator.Validate(requestcontract.Request{Method: "GET", OpenAPIPath: "/missing"}, httpexec.HTTPExecResponse{Status: 200}); !strings.Contains(got, "no OpenAPI operation") {
		t.Fatalf("missing path: %q", got)
	}
	// Documented operation but no response for status and no default -> use dedicated spec.
	validator2, _ := New(`{"paths":{"/x":{"get":{"responses":{"200":{"content":{"application/json":{"schema":{}}}}}}}}}`)
	if got := validator2.Validate(requestcontract.Request{Method: "GET", OpenAPIPath: "/x"}, httpexec.HTTPExecResponse{Status: 500}); !strings.Contains(got, "status 500 is not documented") {
		t.Fatalf("undocumented status: %q", got)
	}
}

func TestValidateCovSchemaTypesAndReferences(t *testing.T) {
	spec := `{
	  "components": {"schemas": {
	    "User": {
	      "type": "object",
	      "required": ["name", "age", 5],
	      "properties": {
	        "name": {"type": "string"},
	        "age": {"type": "integer"},
	        "active": {"type": "boolean"},
	        "score": {"type": "number"},
	        "tags": {"type": "array", "items": {"type": "string"}},
	        "address": {"$ref": "#/components/schemas/Address"}
	      }
	    },
	    "Address": {"type": "object", "properties": {"city": {"type": "string"}}}
	  }},
	  "paths": {"/u": {"post": {"responses": {"200": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/User"}}}}}}}}}
	}`
	validator, err := New(spec)
	if err != nil {
		t.Fatal(err)
	}
	req := requestcontract.Request{Method: "POST", OpenAPIPath: "/u"}
	check := func(body, want string) {
		t.Helper()
		got := validator.Validate(req, httpexec.HTTPExecResponse{Status: 200, ContentType: "application/json", Body: body})
		if want == "" && got != "" {
			t.Fatalf("body %s: unexpected %q", body, got)
		}
		if want != "" && !strings.Contains(got, want) {
			t.Fatalf("body %s: got %q want %q", body, got, want)
		}
	}
	check(`{"name":"a","age":1,"active":true,"score":2.5,"tags":["x"],"address":{"city":"Torino"}}`, "")
	check(`{"name":"a"}`, "age is required")
	check(`{"name":"a","age":"old"}`, "$.age must be a number")
	check(`{"name":"a","age":1,"active":"yes"}`, "must be a boolean")
	check(`{"name":"a","age":1,"score":"high"}`, "must be a number")
	check(`{"name":"a","age":1,"tags":"nope"}`, "must be an array")
	check(`{"name":"a","age":1,"tags":[1]}`, "$.tags[0] must be a string")
	check(`{"name":"a","age":1,"address":{"city":5}}`, "$.address.city must be a string")
	check(`{"name":"a","age":1,"address":"x"}`, "$.address must be an object")
	check(`{"name":5,"age":1}`, "$.name must be a string")
	check(`not json`, "not valid JSON")

	unresolved, _ := New(`{"paths":{"/u":{"get":{"responses":{"200":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Missing"}}}}}}}}}`)
	if got := unresolved.Validate(requestcontract.Request{Method: "GET", OpenAPIPath: "/u"}, httpexec.HTTPExecResponse{Status: 200, ContentType: "application/json", Body: "{}"}); !strings.Contains(got, "unresolved schema reference") {
		t.Fatalf("unresolved ref: %q", got)
	}

	deep := `{"paths":{"/u":{"get":{"responses":{"200":{"content":{"application/json":{"schema":` + strings.Repeat(`{"type":"array","items":`, 32) + `{"type":"string"}` + strings.Repeat(`}`, 32) + `}}}}}}}}`
	deepValidator, err := New(deep)
	if err != nil {
		t.Fatal(err)
	}
	if got := deepValidator.Validate(requestcontract.Request{Method: "GET", OpenAPIPath: "/u"}, httpexec.HTTPExecResponse{Status: 200, ContentType: "application/json", Body: strings.Repeat("[", 33) + `"x"` + strings.Repeat("]", 33)}); !strings.Contains(got, "schema nesting exceeds limit") {
		t.Fatalf("deep schema: %q", got)
	}
}

func TestSelectMediaAndMatchPathHelpers(t *testing.T) {
	content := map[string]any{
		"application/json":         map[string]any{},
		"application/problem+json": map[string]any{},
	}
	if mediaType, _ := selectMedia(content, "APPLICATION/JSON; charset=utf-8"); mediaType != "application/json" {
		t.Fatalf("exact media = %q", mediaType)
	}
	if mediaType, _ := selectMedia(content, "application/vnd.test+json"); mediaType != "application/problem+json" {
		t.Fatalf("suffix media = %q", mediaType)
	}
	if mediaType, media := selectMedia(content, "text/html"); media != nil || mediaType != "" {
		t.Fatalf("missing media = %q %v", mediaType, media)
	}
	paths := map[string]any{"/users/{id}/": map[string]any{}, "/health": map[string]any{}}
	if got := matchPath(paths, "https://api.example.test/health"); got != "/health" {
		t.Fatalf("matchPath = %q", got)
	}
	if got := matchPath(paths, "https://api.example.test/none"); got != "" {
		t.Fatalf("matchPath missing = %q", got)
	}
	if items := stringSlice([]any{"a", 1, "b"}); len(items) != 2 || items[0] != "a" {
		t.Fatalf("stringSlice = %v", items)
	}
}
