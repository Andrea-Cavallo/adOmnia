package opencode

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/milk"
)

func TestReplaceEnvCov(t *testing.T) {
	env := []string{"FOO=1", "adomnia_ollama_url=http://old", "BAR=2"}
	out := replaceEnv(env, EndpointKey, "http://new")
	if len(out) != 3 || out[2] != EndpointKey+"=http://new" {
		t.Fatalf("replaceEnv = %v", out)
	}
	if strings.Contains(strings.Join(out, "\n"), "http://old") {
		t.Fatalf("old value kept: %v", out)
	}
	out = replaceEnv(nil, "NEW", "v")
	if len(out) != 1 || out[0] != "NEW=v" {
		t.Fatalf("append = %v", out)
	}
}

func TestModelsAndCheckModelErrorPathsCov(t *testing.T) {
	// Invalid endpoint is rejected before any request.
	if _, err := Models(context.Background(), "http://example.com"); err == nil {
		t.Fatal("non-local endpoint must fail")
	}
	if err := CheckModel(context.Background(), "http://example.com", "model"); err == nil {
		t.Fatal("non-local endpoint must fail")
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			w.WriteHeader(http.StatusInternalServerError)
		case "/api/show":
			var body map[string]string
			_ = jsonUnmarshalBody(r, &body)
			if body["model"] == "bad-json" {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{not json`))
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer server.Close()

	if _, err := Models(context.Background(), server.URL); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("models http error = %v", err)
	}
	if err := CheckModel(context.Background(), server.URL, "bad-json"); err == nil || !strings.Contains(err.Error(), "invalid Ollama model metadata") {
		t.Fatalf("check model bad metadata = %v", err)
	}
	if err := CheckModel(context.Background(), server.URL, "missing"); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("check model http error = %v", err)
	}

	// Connection failure after the server is closed.
	closed := httptest.NewServer(http.NotFoundHandler())
	closedURL := closed.URL
	closed.Close()
	if _, err := Models(context.Background(), closedURL); err == nil || !strings.Contains(err.Error(), "cannot connect to local Ollama") {
		t.Fatalf("models connect error = %v", err)
	}
	if err := CheckModel(context.Background(), closedURL, "m"); err == nil || !strings.Contains(err.Error(), "cannot connect to local Ollama") {
		t.Fatalf("check model connect error = %v", err)
	}
}

func TestResolveLaunchCov(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/show" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"capabilities":["tools"]}`))
	}))
	defer server.Close()

	dir := t.TempDir()
	binary := filepath.Join(dir, "opencode-fake.exe")
	if err := os.WriteFile(binary, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	settings := milk.Settings{
		BinaryPath: binary,
		Env:        map[string]string{EndpointKey: server.URL, ModelKey: "local:test"},
	}
	launch, err := resolve(settings, dir)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if launch.Binary != binary || len(launch.Args) != 1 || launch.Args[0] != "acp" || launch.Key == "" {
		t.Fatalf("launch = %+v", launch)
	}
	joined := strings.Join(launch.Env, "\n")
	for _, want := range []string{"OPENCODE_CONFIG_CONTENT=", "OPENCODE_DISABLE_AUTOUPDATE=true", "DO_NOT_TRACK=1"} {
		if !strings.Contains(joined, want) {
			t.Errorf("env missing %q", want)
		}
	}

	// Missing model in resolver.
	missingModel := milk.Settings{BinaryPath: binary, Env: map[string]string{EndpointKey: server.URL}}
	if _, err := resolve(missingModel, dir); err == nil || !strings.Contains(err.Error(), "choose an installed Ollama model") {
		t.Fatalf("missing model error = %v", err)
	}

	// Missing executable yields a not-installed error.
	missingBinary := milk.Settings{BinaryPath: filepath.Join(dir, "nope.exe"), Env: map[string]string{EndpointKey: server.URL, ModelKey: "local:test"}}
	if _, err := resolve(missingBinary, dir); err == nil {
		t.Fatal("missing executable must fail")
	}

	// Invalid settings propagate before binary lookup.
	if _, err := resolve(milk.Settings{Enabled: true, Env: map[string]string{EndpointKey: "http://remote", ModelKey: "x"}}, dir); err == nil {
		t.Fatal("invalid endpoint must fail")
	}
	// CheckModel failure propagates and returns the found binary.
	closed := httptest.NewServer(http.NotFoundHandler())
	closedURL := closed.URL
	closed.Close()
	broken := milk.Settings{BinaryPath: binary, Env: map[string]string{EndpointKey: closedURL, ModelKey: "local:test"}}
	launch, err = resolve(broken, dir)
	if err == nil || launch.Binary != binary {
		t.Fatalf("check model failure: launch=%+v err=%v", launch, err)
	}
}
