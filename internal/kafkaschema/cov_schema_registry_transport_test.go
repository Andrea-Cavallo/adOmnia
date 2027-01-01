package kafkaschema

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/sr"
	"github.com/twmb/franz-go/pkg/sr/srfake"
)

type covSchemaRoundTripFunc func(*http.Request) (*http.Response, error)

func (f covSchemaRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func covSchemaResponse(req *http.Request, status int, body string, header http.Header) *http.Response {
	if header == nil {
		header = make(http.Header)
	}
	return &http.Response{
		StatusCode:    status,
		Status:        fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header:        header,
		Body:          io.NopCloser(strings.NewReader(body)),
		ContentLength: int64(len(body)),
		Request:       req,
	}
}

func covSchemaFakeConfig(fake *srfake.Registry, address string, inspect func(*http.Request)) Config {
	return Config{URL: address, Transport: covSchemaRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if err := req.Context().Err(); err != nil {
			return nil, err
		}
		if inspect != nil {
			inspect(req)
		}
		recorder := httptest.NewRecorder()
		fake.Handler().ServeHTTP(recorder, req)
		response := recorder.Result()
		response.Request = req
		return response, nil
	})}
}

func covSchemaNewServerless(t *testing.T, address string, inspect func(*http.Request), opts ...srfake.Option) (*srfake.Registry, *Registry) {
	t.Helper()
	fake := srfake.NewRegistry(opts...)
	t.Cleanup(fake.Close)
	return fake, open(t, covSchemaFakeConfig(fake, address, inspect))
}

func covSchemaRegistryError(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body)) // The in-memory response writer cannot fail.
}

func TestCovSchemaRegistryBearerAuthWithFakeTransport(t *testing.T) {
	const token = "secret-token"
	fake := srfake.NewRegistry(srfake.WithAuth("Bearer " + token))
	t.Cleanup(fake.Close)
	register(t, fake, "orders-value", sr.Schema{Schema: `"string"`, Type: sr.TypeAvro})
	cfg := covSchemaFakeConfig(fake, "  http://cov-schema-auth.invalid  ", func(req *http.Request) {
		if got := req.Header.Get("Authorization"); got != "Bearer "+token {
			t.Errorf("Authorization = %q", got)
		}
		if got := req.Header.Get("User-Agent"); got != "adOmnia" {
			t.Errorf("User-Agent = %q", got)
		}
	})
	cfg.Auth, cfg.Password = "bearer", token
	registry := open(t, cfg)
	subjects, err := registry.ListSubjects(t.Context())
	if err != nil || len(subjects) != 1 || subjects[0] != "orders-value" {
		t.Fatalf("ListSubjects() = %v, %v", subjects, err)
	}
	framed, _, err := registry.EncodePayload(t.Context(), "AVRO", `"hi"`, Selection{Subject: "orders-value"})
	if err != nil {
		t.Fatal(err)
	}
	result, recognized, err := registry.DecodePayload(t.Context(), framed, nil, "orders-value")
	if err != nil || !recognized || string(result.JSON) != `"hi"` {
		t.Fatalf("DecodePayload() = %s, %v, %v", result.JSON, recognized, err)
	}
}

func TestCovSchemaRegistryRedirectPolicy(t *testing.T) {
	t.Run("allowed redirect succeeds", func(t *testing.T) {
		calls := 0
		transport := covSchemaRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			if req.URL.Path == "/subjects" {
				return covSchemaResponse(req, http.StatusFound, "", http.Header{"Location": []string{"https://cov-schema-redirect.invalid/final"}}), nil
			}
			return covSchemaResponse(req, http.StatusOK, `["orders-value"]`, nil), nil
		})
		registry := open(t, Config{URL: "http://cov-schema-redirect.invalid", Transport: transport})
		subjects, err := registry.ListSubjects(t.Context())
		if err != nil || len(subjects) != 1 || calls != 2 {
			t.Fatalf("ListSubjects() = %v, %v, calls %d", subjects, err, calls)
		}
	})

	t.Run("https downgrade is refused", func(t *testing.T) {
		transport := covSchemaRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			return covSchemaResponse(req, http.StatusFound, "", http.Header{"Location": []string{"http://cov-schema-downgrade.invalid/subjects"}}), nil
		})
		registry := open(t, Config{URL: "https://cov-schema-downgrade.invalid", Transport: transport})
		if _, err := registry.ListSubjects(t.Context()); err == nil || !strings.Contains(err.Error(), "refused a redirect from https to http") {
			t.Fatalf("ListSubjects() error = %v", err)
		}
	})

	t.Run("redirect loop is bounded", func(t *testing.T) {
		calls := 0
		transport := covSchemaRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			return covSchemaResponse(req, http.StatusFound, "", http.Header{"Location": []string{"/subjects"}}), nil
		})
		registry := open(t, Config{URL: "http://cov-schema-loop.invalid", Transport: transport})
		if _, err := registry.ListSubjects(t.Context()); err == nil || !strings.Contains(err.Error(), "too many redirects") {
			t.Fatalf("ListSubjects() error = %v", err)
		}
		if calls < 5 {
			t.Fatalf("redirect loop stopped after %d calls", calls)
		}
	})
}

func TestCovSchemaRegistryLimitsResponseBody(t *testing.T) {
	transport := covSchemaRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		return covSchemaResponse(req, http.StatusOK, strings.Repeat("x", maxSchemaBytes+1), nil), nil
	})
	registry := open(t, Config{URL: "http://cov-schema-large.invalid", Transport: transport})
	if _, err := registry.ListSubjects(t.Context()); err == nil || !strings.Contains(err.Error(), "larger than 4 MiB") {
		t.Fatalf("ListSubjects() error = %v", err)
	}

	reader := &limitedReader{next: strings.NewReader("abcd"), left: 3}
	buffer := make([]byte, 4)
	if n, err := reader.Read(buffer); n != 0 || err == nil || !strings.Contains(err.Error(), "larger than 4 MiB") {
		t.Fatalf("limitedReader.Read() = %d, %v", n, err)
	}
}

func TestCovSchemaRegistryDescribesTransportAndHTTPErrors(t *testing.T) {
	sentinel := errors.New("dial failed")
	err := describe(&url.Error{Op: "Get", URL: "http://registry.invalid", Err: sentinel})
	if !errors.Is(err, sentinel) || !strings.Contains(err.Error(), "could not reach the Schema Registry") {
		t.Fatalf("describe() error = %v", err)
	}
	for _, test := range []struct {
		status int
		want   string
	}{
		{status: http.StatusUnauthorized, want: "rejected the sign-in (401)"},
		{status: http.StatusForbidden, want: "no access to this schema (403)"},
	} {
		if got := describe(&sr.ResponseError{StatusCode: test.status}); !strings.Contains(got.Error(), test.want) {
			t.Errorf("describe(%d) = %q", test.status, got)
		}
	}
	long := describe(&sr.ResponseError{StatusCode: http.StatusBadRequest, Message: strings.Repeat("x", 301)})
	want := "the Schema Registry answered 400: " + strings.Repeat("x", 300) + "…"
	if long.Error() != want {
		t.Fatalf("describe(long) = %q, want %q", long, want)
	}
}

func TestCovSchemaRegistryGUIDResolvesIDAndVersions(t *testing.T) {
	idCalls := 0
	fake, registry := covSchemaNewServerless(t, "http://cov-schema-guid.invalid", func(req *http.Request) {
		if strings.HasSuffix(req.URL.Path, "/ids") {
			idCalls++
		}
	})
	id := register(t, fake, "orders-value", sr.Schema{Schema: `"string"`, Type: sr.TypeAvro})
	found, err := registry.client.SchemaByVersion(t.Context(), "orders-value", -1)
	if err != nil || found.GUID == "" {
		t.Fatalf("SchemaByVersion() = %+v, %v", found, err)
	}
	header, err := confluent.AppendEncodeGUID(nil, found.GUID, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		result, recognized, err := registry.DecodePayload(t.Context(), []byte{4, 'h', 'i'}, header, "orders-value")
		if err != nil || !recognized {
			t.Fatalf("DecodePayload() recognized %v, error %v", recognized, err)
		}
		want := Info{ID: id, GUID: found.GUID, Subject: "orders-value", Version: found.Version, Type: "AVRO"}
		if string(result.JSON) != `"hi"` || result.Info != want {
			t.Fatalf("DecodePayload() = %s, %+v, want %+v", result.JSON, result.Info, want)
		}
	}
	if idCalls != 1 {
		t.Fatalf("GUID ID lookup called %d times, want once", idCalls)
	}
}

func TestCovSchemaRegistryDescribeSurvivesVersionListFailure(t *testing.T) {
	fake, registry := covSchemaNewServerless(t, "http://cov-schema-describe.invalid", nil)
	register(t, fake, "items-value", sr.Schema{Schema: `{"required":["id"]}`, Type: sr.TypeJSON})
	register(t, fake, "items-value", sr.Schema{Schema: `{"required":["id"],"title":"two"}`, Type: sr.TypeJSON})
	selection := Selection{Subject: "items-value"}
	details, err := registry.DescribeSchema(t.Context(), selection)
	if err != nil || len(details.Versions) != 2 || details.Versions[0] != 1 || details.Versions[1] != 2 {
		t.Fatalf("DescribeSchema() = %+v, %v", details, err)
	}

	fake.Intercept(func(w http.ResponseWriter, req *http.Request) bool {
		if req.URL.Path != "/subjects/items-value/versions" {
			return false
		}
		covSchemaRegistryError(w, http.StatusInternalServerError, `{"message":"list unavailable"}`)
		return true
	})
	details, err = registry.DescribeSchema(t.Context(), selection)
	if err != nil {
		t.Fatal(err)
	}
	if len(details.Versions) != 1 || details.Versions[0] != details.Version {
		t.Fatalf("fallback versions = %v, current %d", details.Versions, details.Version)
	}
}

func TestCovSchemaRegistrySelectionErrors(t *testing.T) {
	fake, registry := covSchemaNewServerless(t, "http://cov-schema-selection.invalid", nil)
	firstID := register(t, fake, "items-value", sr.Schema{Schema: `{"required":["id"]}`, Type: sr.TypeJSON})
	register(t, fake, "items-value", sr.Schema{Schema: `{"required":["id"],"title":"two"}`, Type: sr.TypeJSON})

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := registry.EncodePayload(ctx, "JSON", `{}`, Selection{Subject: "items-value"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled EncodePayload() error = %v", err)
	}

	fake.Intercept(func(w http.ResponseWriter, req *http.Request) bool {
		if req.URL.Path != fmt.Sprintf("/schemas/ids/%d", firstID) {
			return false
		}
		covSchemaRegistryError(w, http.StatusNotFound, `{"message":"missing schema"}`)
		return true
	})
	if _, _, err := registry.EncodePayload(t.Context(), "JSON", `{}`, Selection{Subject: "items-value", Version: "1"}); err == nil || !strings.Contains(err.Error(), "schema ID") {
		t.Fatalf("schema load error = %v", err)
	}

	fake.ClearInterceptors()
	fake.Intercept(func(w http.ResponseWriter, req *http.Request) bool {
		if req.URL.Path != "/subjects/items-value/versions/latest" {
			return false
		}
		covSchemaRegistryError(w, http.StatusForbidden, `{"message":"denied"}`)
		return true
	})
	if _, _, err := registry.EncodePayload(t.Context(), "JSON", `{}`, Selection{Subject: "items-value"}); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("subject error = %v", err)
	}
	if _, err := registry.DescribeSchema(t.Context(), Selection{Subject: "items-value"}); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("DescribeSchema() error = %v", err)
	}
}
