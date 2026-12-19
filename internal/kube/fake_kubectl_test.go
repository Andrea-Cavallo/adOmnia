package kube

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// The test binary doubles as a fake kubectl: copied as kubectl(.exe) into a
// PATH directory, it answers with canned JSON when KUBE_FAKE_KUBECTL=1.
const (
	envFake    = "KUBE_FAKE_KUBECTL"
	envFail    = "KUBE_FAKE_FAIL"     // "1": stderr + exit 1; "silent": exit 1 without stderr
	envBadJSON = "KUBE_FAKE_BAD_JSON" // "1": print invalid JSON
	envBig     = "KUBE_FAKE_BIG"      // number of bytes exec prints
	envLog     = "KUBE_FAKE_LOG"      // file receiving the args (and stdin)
	envPFExit  = "KUBE_FAKE_PF_EXIT"  // "1": port-forward exits with an error
)

var fakeKubectlDir string

func TestMain(m *testing.M) {
	if os.Getenv(envFake) == "1" {
		os.Exit(fakeKubectl(os.Args[1:]))
	}
	dir, err := os.MkdirTemp("", "fake-kubectl-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := installFakeKubectl(dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fakeKubectlDir = dir
	code := m.Run()
	_ = os.RemoveAll(dir) // best effort: a leftover temp dir is harmless
	os.Exit(code)
}

func installFakeKubectl(dir string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	name := "kubectl"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	src, err := os.Open(self)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }() // read-only handle
	dst, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close() // the copy error is the one to report
		return err
	}
	return dst.Close()
}

// useFakeKubectl puts the fake first (and alone) on PATH for this test.
func useFakeKubectl(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", fakeKubectlDir)
	t.Setenv(envFake, "1")
}

// useNoKubectl leaves PATH without any kubectl.
func useNoKubectl(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
}

func fakeKubectl(args []string) int {
	if log := os.Getenv(envLog); log != "" {
		_ = os.WriteFile(log, []byte(strings.Join(args, "\x1f")), 0o600) // test-only trace
		if containsArg(args, "-i") {
			data, _ := io.ReadAll(os.Stdin) // test-only trace
			_ = os.WriteFile(log+".stdin", data, 0o600)
		}
	}
	switch os.Getenv(envFail) {
	case "1":
		fmt.Fprintln(os.Stderr, "error: the server is unreachable")
		return 1
	case "silent":
		return 3
	}
	if os.Getenv(envBadJSON) == "1" {
		fmt.Print("not json")
		return 0
	}
	if len(args) == 0 {
		return 2
	}
	switch args[0] {
	case "config":
		fmt.Print(`{"contexts":[{"name":"prod"},{"name":""},{"name":"dev"}],"current-context":"dev"}`)
	case "get":
		fmt.Print(cannedGet(args[1]))
	case "exec":
		return fakeExec(args)
	case "port-forward":
		return fakePortForward(args)
	default:
		return 2
	}
	return 0
}

func containsArg(args []string, want string) bool {
	return slices.Contains(args, want)
}

func cannedGet(kind string) string {
	switch kind {
	case "namespaces":
		return `{"items":[{"metadata":{"name":"payments"},"status":{"phase":"Active"}},{"metadata":{"name":"default"},"status":{"phase":"Active"}}]}`
	case "pods":
		return `{"items":[{"metadata":{"name":"api-1","namespace":"payments"},"spec":{"containers":[{"name":"api"}]},"status":{"phase":"Running","containerStatuses":[{"ready":true,"restartCount":1}]}}]}`
	case "deployments":
		return `{"items":[{"metadata":{"name":"api"},"spec":{"selector":{"matchLabels":{"app":"api"}},"template":{"spec":{"containers":[{"image":"api:2"}]}}},"status":{"readyReplicas":1}}]}`
	case "services":
		return `{"items":[{"metadata":{"name":"web"},"spec":{"type":"LoadBalancer","externalIPs":["1.2.3.4"],"ports":[{"port":80,"targetPort":8080}]},"status":{"loadBalancer":{"ingress":[{"ip":"5.6.7.8"},{"hostname":"lb.example"},{}]}}}]}`
	case "configmaps":
		return `{"items":[{"metadata":{"name":"settings"},"data":{"mode":"fast"},"binaryData":{"blob":"AAEC"}},{"metadata":{"name":""}}]}`
	case "secrets":
		return `{"items":[{"metadata":{"name":"tls"},"type":"kubernetes.io/tls","data":{"tls.key":"c2VjcmV0"}}]}`
	}
	return `{"items":[]}`
}

func fakeExec(args []string) int {
	sep := 0
	for i, arg := range args {
		if arg == "--" {
			sep = i
			break
		}
	}
	rest := args[sep+1:]
	if n := os.Getenv(envBig); n != "" {
		var size int
		_, _ = fmt.Sscanf(n, "%d", &size) // test-controlled value
		_, _ = os.Stdout.Write([]byte(strings.Repeat("x", size)))
		return 0
	}
	switch {
	case len(rest) >= 3 && rest[0] == "sh" && rest[2] == `cat > "$1"`:
		return 0
	case len(rest) >= 3 && rest[0] == "sh":
		fmt.Print("ran: " + rest[2])
	case len(rest) >= 1 && rest[0] == "head":
		fmt.Print("file:" + rest[len(rest)-1])
	default:
		return 2
	}
	return 0
}

func fakePortForward(args []string) int {
	fmt.Println("Forwarding from 127.0.0.1:" + strings.Split(args[2], ":")[0])
	fmt.Println("")
	if os.Getenv(envPFExit) == "1" {
		fmt.Fprintln(os.Stdout, "lost connection to pod")
		return 1
	}
	time.Sleep(2 * time.Minute) // killed by StopForward / CloseAll
	return 0
}
