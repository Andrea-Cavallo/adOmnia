package kube

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestListContextsSortsAndDropsEmptyNames(t *testing.T) {
	useFakeKubectl(t)
	result, err := ListContexts(context.Background())
	if err != nil {
		t.Fatalf("ListContexts: %v", err)
	}
	if result.Current != "dev" || len(result.Contexts) != 2 || result.Contexts[0].Name != "dev" || result.Contexts[1].Name != "prod" {
		t.Fatalf("unexpected contexts: %+v", result)
	}
}

func TestListContextsErrors(t *testing.T) {
	cases := []struct {
		name, env, value, want string
	}{
		{"stderr", envFail, "1", "server is unreachable"},
		{"exit code only", envFail, "silent", "exit status 3"},
		{"bad json", envBadJSON, "1", "could not read contexts"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			useFakeKubectl(t)
			t.Setenv(c.env, c.value)
			if _, err := ListContexts(context.Background()); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("expected %q, got %v", c.want, err)
			}
		})
	}
}

func TestMissingKubectl(t *testing.T) {
	useNoKubectl(t)
	if Available() {
		t.Fatal("kubectl should not be available")
	}
	if _, err := ListContexts(context.Background()); err == nil {
		t.Fatal("ListContexts: expected an error")
	}
	if _, err := ListNamespaces(context.Background(), ""); err == nil {
		t.Fatal("ListNamespaces: expected an error")
	}
	if _, err := StartForward("", "default", "pod/api", 1, 80); err == nil {
		t.Fatal("StartForward: expected an error")
	}
}

func TestListNamespacesAndPods(t *testing.T) {
	useFakeKubectl(t)
	log := filepath.Join(t.TempDir(), "args")
	t.Setenv(envLog, log)

	namespaces, err := ListNamespaces(context.Background(), "prod")
	if err != nil || len(namespaces) != 2 || namespaces[0].Name != "default" {
		t.Fatalf("namespaces: %+v %v", namespaces, err)
	}
	if args := readArgs(t, log); !strings.HasSuffix(strings.Join(args, " "), "--context prod") {
		t.Fatalf("context not passed: %q", args)
	}

	pods, err := ListPods(context.Background(), "", "payments")
	if err != nil || len(pods) != 1 || pods[0].Ready != "1/1" || pods[0].Restarts != 1 {
		t.Fatalf("pods: %+v %v", pods, err)
	}
}

func TestListReadErrors(t *testing.T) {
	ctx := context.Background()
	if _, err := ListNamespaces(ctx, "bad\nctx"); err == nil {
		t.Fatal("expected invalid context")
	}
	if _, err := ListPods(ctx, "", ""); err == nil {
		t.Fatal("expected a namespace error")
	}
	useFakeKubectl(t)
	if _, err := runWith(ctx, "bad\x00", nil, time.Second, "get"); err == nil {
		t.Fatal("runWith: expected invalid context")
	}
	t.Setenv(envBadJSON, "1")
	if _, err := ListNamespaces(ctx, ""); err == nil || !strings.Contains(err.Error(), "could not read namespaces") {
		t.Fatalf("namespaces: %v", err)
	}
	if _, err := ListPods(ctx, "", "default"); err == nil || !strings.Contains(err.Error(), "could not read pods") {
		t.Fatalf("pods: %v", err)
	}
	if _, err := ListResources(ctx, "", "default", "secrets"); err == nil || !strings.Contains(err.Error(), "could not read secrets") {
		t.Fatalf("resources: %v", err)
	}
	t.Setenv(envBadJSON, "")
	t.Setenv(envFail, "1")
	for _, call := range []func() error{
		func() error { _, err := ListNamespaces(ctx, ""); return err },
		func() error { _, err := ListPods(ctx, "", "default"); return err },
		func() error { _, err := ListResources(ctx, "", "default", "services"); return err },
	} {
		if err := call(); err == nil || !strings.Contains(err.Error(), "kubectl get") {
			t.Fatalf("expected the kubectl error, got %v", err)
		}
	}
}

func TestListResourcesEveryKind(t *testing.T) {
	useFakeKubectl(t)
	ctx := context.Background()

	items, err := ListResources(ctx, "", "default", "deployments")
	deployments, _ := items.([]Deployment)
	if err != nil || len(deployments) != 1 || deployments[0].Ready != "1/1" {
		t.Fatalf("deployments: %+v %v", items, err)
	}
	items, err = ListResources(ctx, "", "default", "services")
	services, _ := items.([]Service)
	if err != nil || len(services) != 1 || services[0].External != "1.2.3.4, 5.6.7.8, lb.example" || services[0].Ports[0].TargetPort != "8080" {
		t.Fatalf("services: %+v %v", items, err)
	}
	items, err = ListResources(ctx, "", "default", "configmaps")
	configMaps, _ := items.([]ConfigMap)
	if err != nil || len(configMaps) != 1 || configMaps[0].Data["mode"] != "fast" || configMaps[0].Data["blob"] != "(binary data)" {
		t.Fatalf("configmaps: %+v %v", items, err)
	}
	items, err = ListResources(ctx, "", "default", "secrets")
	secrets, _ := items.([]Secret)
	if err != nil || len(secrets) != 1 || secrets[0].Keys[0].Bytes != 6 {
		t.Fatalf("secrets: %+v %v", items, err)
	}

	if _, err := ListResources(ctx, "", "default", "pods/exec"); err == nil {
		t.Fatal("expected an unsupported kind")
	}
	if _, err := ListResources(ctx, "", " ", "secrets"); err == nil {
		t.Fatal("expected a namespace error")
	}
}

func TestParseResourceErrors(t *testing.T) {
	for kind, parse := range resourceParsers {
		if _, err := parse([]byte("{")); err == nil {
			t.Fatalf("%s: expected an error for malformed JSON", kind)
		}
	}
}

func TestExec(t *testing.T) {
	useFakeKubectl(t)
	log := filepath.Join(t.TempDir(), "args")
	t.Setenv(envLog, log)
	ctx := context.Background()
	target := PodTarget{Context: "dev", Namespace: "payments", Pod: "api-1", Container: "api"}

	result := Exec(ctx, target, "  ls | wc -l ")
	if result.Error != "" || result.Output != "ran: ls | wc -l" || result.Truncated {
		t.Fatalf("exec: %+v", result)
	}
	want := "exec api-1 -n payments -c api -- sh -c ls | wc -l --context dev"
	if got := strings.Join(readArgs(t, log), " "); got != want {
		t.Fatalf("args:\n got %q\nwant %q", got, want)
	}

	if got := Exec(ctx, target, "  "); got.Error == "" {
		t.Fatal("expected an empty command error")
	}
	for _, bad := range []PodTarget{
		{Namespace: "", Pod: "p"},
		{Namespace: "ns", Pod: ""},
		{Namespace: "ns", Pod: "p", Container: "a\tb"},
	} {
		if got := Exec(ctx, bad, "ls"); got.Error == "" {
			t.Fatalf("expected a target error for %+v", bad)
		}
	}

	t.Setenv(envBig, "1048600")
	if got := Exec(ctx, target, "yes"); !got.Truncated || len(got.Output) != maxExecOutput {
		t.Fatalf("expected truncation, got %d bytes truncated=%v", len(got.Output), got.Truncated)
	}
	t.Setenv(envBig, "")
	t.Setenv(envFail, "1")
	if got := Exec(ctx, target, "ls"); !strings.Contains(got.Error, "unreachable") {
		t.Fatalf("expected the kubectl error, got %+v", got)
	}
}

func TestReadAndWriteFile(t *testing.T) {
	useFakeKubectl(t)
	log := filepath.Join(t.TempDir(), "args")
	t.Setenv(envLog, log)
	ctx := context.Background()
	target := PodTarget{Namespace: "payments", Pod: "api-1"}

	data, err := ReadFile(ctx, target, " /etc/hosts ")
	if err != nil || string(data) != "file:/etc/hosts" {
		t.Fatalf("read: %q %v", data, err)
	}
	if err := WriteFile(ctx, target, "/tmp/a b.txt", []byte("hello")); err != nil {
		t.Fatalf("write: %v", err)
	}
	args := readArgs(t, log)
	if !containsArg(args, "-i") || args[len(args)-1] != "/tmp/a b.txt" {
		t.Fatalf("write args: %q", args)
	}
	stdin, err := os.ReadFile(log + ".stdin")
	if err != nil || string(stdin) != "hello" {
		t.Fatalf("stdin: %q %v", stdin, err)
	}

	if _, err := ReadFile(ctx, target, ""); err == nil {
		t.Fatal("expected an empty path error")
	}
	if _, err := ReadFile(ctx, PodTarget{Namespace: "ns"}, "/a"); err == nil {
		t.Fatal("expected a pod error")
	}
	if err := WriteFile(ctx, target, "\x7f", nil); err == nil {
		t.Fatal("expected an invalid path error")
	}
	if err := WriteFile(ctx, target, "/a", make([]byte, maxFileBytes+1)); err == nil {
		t.Fatal("expected a size error")
	}
	if err := WriteFile(ctx, PodTarget{Pod: "p"}, "/a", nil); err == nil {
		t.Fatal("expected a namespace error")
	}

	t.Setenv(envBig, "16777217")
	if _, err := ReadFile(ctx, target, "/big"); err == nil || !strings.Contains(err.Error(), "larger") {
		t.Fatalf("expected a size error, got %v", err)
	}
	t.Setenv(envBig, "")
	t.Setenv(envFail, "1")
	if _, err := ReadFile(ctx, target, "/a"); err == nil {
		t.Fatal("expected the kubectl error")
	}
}

func TestPortForwardLifecycle(t *testing.T) {
	useFakeKubectl(t)
	t.Cleanup(CloseAll)

	forward, err := StartForward("dev", "default", "svc/web", 0, 80)
	if err != nil {
		t.Fatalf("StartForward: %v", err)
	}
	if !validPort(forward.LocalPort) {
		t.Fatalf("no local port picked: %+v", forward)
	}
	waitForward(t, forward.ID, func(f Forward) bool { return strings.HasPrefix(f.Status, "Forwarding from") })

	StopForward(forward.ID)
	StopForward("pf-unknown")
	for _, f := range ListForwards() {
		if f.ID == forward.ID {
			t.Fatal("stopped forward still listed")
		}
	}
	// The watcher marks it stopped once kubectl is gone.
	deadline := time.Now().Add(20 * time.Second)
	for {
		forwardsMu.Lock()
		running, status := forward.Running, forward.Status
		forwardsMu.Unlock()
		if !running {
			if status != "stopped" {
				t.Fatalf("status %q, want stopped", status)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("forward still running")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestPortForwardExitsOnItsOwn(t *testing.T) {
	useFakeKubectl(t)
	t.Setenv(envPFExit, "1")
	t.Cleanup(CloseAll)

	forward, err := StartForward("", "default", "pod/api", 18080, 80)
	if err != nil {
		t.Fatalf("StartForward: %v", err)
	}
	got := waitForward(t, forward.ID, func(f Forward) bool { return !f.Running })
	if !strings.HasPrefix(got.Status, "exited: ") {
		t.Fatalf("status %q", got.Status)
	}
}

func TestPortForwardCloseAll(t *testing.T) {
	useFakeKubectl(t)
	first, err := StartForward("", "default", "pod/a", 0, 80)
	if err != nil {
		t.Fatal(err)
	}
	second, err := StartForward("", "default", "pod/b", 0, 81)
	if err != nil {
		t.Fatal(err)
	}
	if len(ListForwards()) < 2 {
		t.Fatalf("expected both forwards listed")
	}
	CloseAll()
	if len(ListForwards()) != 0 {
		t.Fatal("CloseAll left forwards behind")
	}
	for _, f := range []*Forward{first, second} {
		deadline := time.Now().Add(20 * time.Second)
		for {
			forwardsMu.Lock()
			running := f.Running
			forwardsMu.Unlock()
			if !running {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s still running", f.ID)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}

func TestStartForwardRejectsBadInput(t *testing.T) {
	useFakeKubectl(t)
	cases := []struct {
		context, namespace, target string
	}{
		{"", "", "pod/a"},
		{"", "ns", "pod/a\nb"},
		{"bad\nctx", "ns", "pod/a"},
	}
	for _, c := range cases {
		if _, err := StartForward(c.context, c.namespace, c.target, 8080, 80); err == nil {
			t.Fatalf("expected an error for %+v", c)
		}
	}
}

func waitForward(t *testing.T, id string, done func(Forward) bool) Forward {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		for _, f := range ListForwards() {
			if f.ID == id && done(f) {
				return f
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("forward %s never reached the expected state: %+v", id, ListForwards())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func readArgs(t *testing.T, log string) []string {
	t.Helper()
	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("read args log: %v", err)
	}
	return strings.Split(string(raw), "\x1f")
}

// ─── HTTP handlers ───────────────────────────────────────────────────────────

func newKubeServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	RegisterHandlers(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func call(t *testing.T, server *httptest.Server, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var reader *bytes.Reader
	switch b := body.(type) {
	case nil:
		reader = bytes.NewReader(nil)
	case string:
		reader = bytes.NewReader([]byte(b))
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, server.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }() // read-only
	var out map[string]any
	if err := json.UnmarshalRead(resp.Body, &out); err != nil {
		t.Fatalf("%s %s: decode: %v", method, path, err)
	}
	return resp.StatusCode, out
}

func TestHandlersReadEndpoints(t *testing.T) {
	useFakeKubectl(t)
	server := newKubeServer(t)

	if _, out := call(t, server, http.MethodGet, "/kube/tool", nil); out["kubectl"] != true {
		t.Fatalf("tool: %v", out)
	}
	if _, out := call(t, server, http.MethodGet, "/kube/contexts", nil); out["current"] != "dev" || out["error"] != "" {
		t.Fatalf("contexts: %v", out)
	}
	if _, out := call(t, server, http.MethodGet, "/kube/namespaces?context=dev", nil); len(out["namespaces"].([]any)) != 2 {
		t.Fatalf("namespaces: %v", out)
	}
	if _, out := call(t, server, http.MethodGet, "/kube/pods?namespace=payments", nil); len(out["pods"].([]any)) != 1 {
		t.Fatalf("pods: %v", out)
	}
	if _, out := call(t, server, http.MethodGet, "/kube/resources?namespace=default&kind=secrets", nil); len(out["items"].([]any)) != 1 {
		t.Fatalf("resources: %v", out)
	}

	t.Setenv(envFail, "1")
	for _, path := range []string{"/kube/contexts", "/kube/namespaces", "/kube/pods?namespace=x", "/kube/resources?namespace=x&kind=services"} {
		if _, out := call(t, server, http.MethodGet, path, nil); out["error"] == "" {
			t.Fatalf("%s: expected an error, got %v", path, out)
		}
	}
}

func TestHandlersActions(t *testing.T) {
	useFakeKubectl(t)
	server := newKubeServer(t)
	t.Cleanup(CloseAll)
	target := map[string]any{"namespace": "payments", "pod": "api-1"}

	_, out := call(t, server, http.MethodPost, "/kube/exec", map[string]any{"namespace": "payments", "pod": "api-1", "command": "id"})
	if out["output"] != "ran: id" {
		t.Fatalf("exec: %v", out)
	}

	_, out = call(t, server, http.MethodPost, "/kube/file/read", map[string]any{"namespace": "payments", "pod": "api-1", "path": "/a"})
	data, _ := base64.StdEncoding.DecodeString(out["data"].(string))
	if string(data) != "file:/a" || out["error"] != "" {
		t.Fatalf("read: %v", out)
	}
	if _, out = call(t, server, http.MethodPost, "/kube/file/read", target); out["error"] == "" {
		t.Fatal("read without a path should fail")
	}

	write := map[string]any{"namespace": "payments", "pod": "api-1", "path": "/a", "data": base64.StdEncoding.EncodeToString([]byte("x"))}
	if _, out = call(t, server, http.MethodPost, "/kube/file/write", write); out["error"] != "" {
		t.Fatalf("write: %v", out)
	}
	write["data"] = "%%%not-base64"
	if _, out = call(t, server, http.MethodPost, "/kube/file/write", write); out["error"] == "" {
		t.Fatal("write with bad base64 should fail")
	}

	_, out = call(t, server, http.MethodPost, "/kube/forwards/start", map[string]any{"namespace": "default", "target": "pod/api", "remotePort": 80})
	id, _ := out["id"].(string)
	if id == "" || out["error"] != "" {
		t.Fatalf("forward start: %v", out)
	}
	if _, out = call(t, server, http.MethodGet, "/kube/forwards", nil); len(out["forwards"].([]any)) == 0 {
		t.Fatalf("forwards: %v", out)
	}
	if _, out = call(t, server, http.MethodPost, "/kube/forwards/start", map[string]any{"namespace": "default", "target": "deploy/api", "remotePort": 80}); out["error"] == "" {
		t.Fatal("forward of a deployment should fail")
	}
	if status, _ := call(t, server, http.MethodGet, "/kube/forwards/stop?id="+id, nil); status != http.StatusMethodNotAllowed {
		t.Fatalf("stop via GET: %d", status)
	}
	if _, out = call(t, server, http.MethodPost, "/kube/forwards/stop?id="+id, nil); out["error"] != "" {
		t.Fatalf("stop: %v", out)
	}
}

func TestHandlersRejectBadRequests(t *testing.T) {
	server := newKubeServer(t)
	for _, path := range []string{"/kube/exec", "/kube/file/read", "/kube/file/write", "/kube/forwards/start"} {
		if status, out := call(t, server, http.MethodGet, path, nil); status != http.StatusMethodNotAllowed || out["error"] != "POST required" {
			t.Fatalf("GET %s: %d %v", path, status, out)
		}
		if status, _ := call(t, server, http.MethodPost, path, "{not json"); status != http.StatusBadRequest {
			t.Fatalf("POST %s with bad JSON: %d", path, status)
		}
	}
}
