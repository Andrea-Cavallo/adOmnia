package codestudio

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/languages/java"
)

// jcovFakeJavaLSP is a minimal LSP server that answers workspace/executeCommand from a JSON
// config file (command -> {"result": ..., "error": "..."}). The config is re-read for each command
// so a test can change the JDT LS answers without restarting the server.
const jcovFakeJavaLSP = `package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

type message struct {
	JSONRPC string          ` + "`json:\"jsonrpc\"`" + `
	ID      json.RawMessage ` + "`json:\"id,omitempty\"`" + `
	Method  string          ` + "`json:\"method,omitempty\"`" + `
	Params  json.RawMessage ` + "`json:\"params,omitempty\"`" + `
}

type response struct {
	Result json.RawMessage ` + "`json:\"result,omitempty\"`" + `
	Error  string          ` + "`json:\"error,omitempty\"`" + `
}

func readMessage(reader *bufio.Reader) (*message, error) {
	length := -1
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimSpace(line)
		if line == "" {
			break
		}
		if strings.HasPrefix(strings.ToLower(line), "content-length:") {
			value := strings.TrimSpace(strings.TrimPrefix(strings.ToLower(line), "content-length:"))
			n, _ := strconv.Atoi(value)
			length = n
		}
	}
	if length < 0 {
		return nil, io.EOF
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(reader, body); err != nil {
		return nil, err
	}
	var msg message
	if err := json.Unmarshal(body, &msg); err != nil {
		return nil, err
	}
	return &msg, nil
}

func writeMessage(writer io.Writer, payload any) {
	data, _ := json.Marshal(payload)
	fmt.Fprintf(writer, "Content-Length: %d\r\n\r\n%s", len(data), data)
}

func loadConfig(path string) map[string]response {
	result := map[string]response{}
	data, err := os.ReadFile(path)
	if err != nil {
		return result
	}
	_ = json.Unmarshal(data, &result)
	return result
}

func main() {
	configPath := ""
	if len(os.Args) > 1 {
		configPath = os.Args[1]
	}
	reader := bufio.NewReader(os.Stdin)
	for {
		msg, err := readMessage(reader)
		if err != nil {
			return
		}
		if len(msg.ID) == 0 || string(msg.ID) == "null" {
			if msg.Method == "exit" {
				return
			}
			continue
		}
		switch msg.Method {
		case "initialize":
			writeMessage(os.Stdout, map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"capabilities": map[string]any{}}})
		case "shutdown":
			writeMessage(os.Stdout, map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": nil})
		case "workspace/executeCommand":
			var params struct {
				Command string ` + "`json:\"command\"`" + `
			}
			_ = json.Unmarshal(msg.Params, &params)
			rule, ok := loadConfig(configPath)[params.Command]
			if !ok {
				writeMessage(os.Stdout, map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": nil})
				continue
			}
			if rule.Error != "" {
				writeMessage(os.Stdout, map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32000, "message": rule.Error}})
				continue
			}
			result := rule.Result
			if len(result) == 0 {
				result = json.RawMessage("null")
			}
			writeMessage(os.Stdout, map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
		default:
			writeMessage(os.Stdout, map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": nil})
		}
	}
}
`

var (
	jcovLSPOnce   sync.Once
	jcovLSPBinary string
	jcovLSPErr    error
)

func jcovBuildFakeJavaLSP(t *testing.T) string {
	t.Helper()
	jcovLSPOnce.Do(func() {
		dir, err := os.MkdirTemp("", "jcov-fake-java-lsp-*")
		if err != nil {
			jcovLSPErr = err
			return
		}
		source := filepath.Join(dir, "main.go")
		if err := os.WriteFile(source, []byte(jcovFakeJavaLSP), 0o644); err != nil {
			jcovLSPErr = err
			return
		}
		binary := filepath.Join(dir, "fake-java-lsp")
		if filepath.Separator == '\\' {
			binary += ".exe"
		}
		if output, err := exec.Command("go", "build", "-o", binary, source).CombinedOutput(); err != nil {
			jcovLSPErr = err
			_ = output
			return
		}
		jcovLSPBinary = binary
	})
	if jcovLSPErr != nil {
		t.Fatalf("build fake Java LSP: %v", jcovLSPErr)
	}
	return jcovLSPBinary
}

func jcovWriteLSPConfig(t *testing.T, path string, config map[string]any) {
	t.Helper()
	data, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func jcovStartFakeJavaLSP(t *testing.T, service *Service, session Session) string {
	t.Helper()
	configPath := filepath.Join(t.TempDir(), "lsp-responses.json")
	jcovWriteLSPConfig(t, configPath, map[string]any{})
	options := LanguageServerOptions{
		Language: java.ID, Name: "fake-java-lsp", Binary: jcovBuildFakeJavaLSP(t),
		Arguments: []string{configPath}, Environment: os.Environ(),
	}
	if _, err := service.lsp.Start(session, options); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.lsp.Stop(session.ID, java.ID) })
	deadline := time.Now().Add(15 * time.Second)
	for {
		status := service.lsp.Status(session.ID, java.ID)
		if status.State == LanguageServerReady {
			return configPath
		}
		if time.Now().After(deadline) {
			t.Fatalf("fake Java LSP not ready: %+v", status)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func jcovJavaDebugProject(t *testing.T, withPom bool) (*Service, Session, string) {
	t.Helper()
	root := t.TempDir()
	if withPom {
		jcovWrite(t, root, "pom.xml", `<project><groupId>com.acme</groupId><artifactId>demo</artifactId><version>1.0</version></project>`)
	}
	jcovWrite(t, root, "src/main/java/com/acme/App.java", "package com.acme;\npublic class App { public static void main(String[] args) {} }\n")
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetToolAuthorization(string(session.ID), true); err != nil {
		t.Fatal(err)
	}
	return service, session, root
}

func jcovLSPResolveMain(class, project string) map[string]any {
	return map[string]any{"result": []any{map[string]any{"mainClass": class, "projectName": project, "filePath": "/p/App.java"}}}
}

func TestJavaDebugHostPortsAndRetryHelpers(t *testing.T) {
	for name, want := range map[string]bool{
		"": false, "localhost": true, "127.0.0.1": true, "my-host.example.com": true,
		"bad host": false, "host_name": false, strings.Repeat("a", 254): false, strings.Repeat("a", 253): true,
	} {
		if got := validHostName(name); got != want {
			t.Errorf("validHostName(%q) = %v, want %v", name, got, want)
		}
	}
	port, err := freeLocalPort()
	if err != nil || port <= 0 {
		t.Fatalf("freeLocalPort = %d, %v", port, err)
	}
	if !localPortFree(port) {
		t.Fatal("a just-allocated port must be free")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	if localPortFree(port) {
		t.Fatal("a listening port must not be free")
	}
	_ = listener.Close()

	// retryJavaCommand: immediate success, canceled context before and after a failed attempt.
	if err := retryJavaCommand(context.Background(), "x", func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := retryJavaCommand(canceled, "the project", func() error { return nil }); err == nil || !strings.Contains(err.Error(), "could not prepare the project") {
		t.Fatalf("canceled retry = %v", err)
	}
	cancelAfterFail, cancelFail := context.WithCancel(context.Background())
	err = retryJavaCommand(cancelAfterFail, "demo", func() error {
		cancelFail()
		return context.Canceled
	})
	if err == nil || !strings.Contains(err.Error(), "demo") || !strings.Contains(err.Error(), "context canceled") {
		t.Fatalf("retry after failed attempt = %v", err)
	}

	// listenWatcher: tail truncation, marker split across chunks, finish idempotent and waits.
	watcher := newListenWatcher()
	watcher.tap("stdout", []byte(strings.Repeat("x", 4*len(jdwpListeningMarker))))
	watcher.tap("stdout", []byte("Listening for trans"))
	watcher.tap("stdout", []byte("port dt_socket at address: 5005"))
	if err := watcher.wait(1, time.Second); err != nil {
		t.Fatalf("watcher marker = %v", err)
	}
	watcher.finish()
	watcher.finish()

	timeoutWatcher := newListenWatcher()
	freePort, err := freeLocalPort()
	if err != nil {
		t.Fatal(err)
	}
	if err := timeoutWatcher.wait(freePort, 350*time.Millisecond); err == nil || !strings.Contains(err.Error(), "did not open the debug port") {
		t.Fatalf("watcher timeout = %v", err)
	}
	// A finished build with the port already occupied still counts as ready.
	occupiedPort, err := freeLocalPort()
	if err != nil {
		t.Fatal(err)
	}
	occupied, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(occupiedPort))
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	finished := newListenWatcher()
	finished.finish()
	if err := finished.wait(occupiedPort, time.Second); err != nil {
		t.Fatalf("finished watcher with occupied port = %v", err)
	}

	// No Java language server: the debug commands fail fast.
	service, session, _ := jcovJavaDebugProject(t, true)
	if _, err := service.requestJavaDebugAddress(context.Background(), session); err == nil {
		t.Fatal("request address without LSP must fail")
	}
	canceledCtx, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if _, err := service.startJavaDebugServer(canceledCtx, session); err == nil {
		t.Fatal("start debug server with canceled context must fail")
	}
	if _, err := service.resolveJavaRuntime(session, "com.acme.App", false); err == nil {
		t.Fatal("resolve runtime without LSP must fail")
	}
}

func TestJavaDebugResolveRuntimeDebugAndMainClassesWithFakeLSP(t *testing.T) {
	service, session, root := jcovJavaDebugProject(t, true)
	config := jcovStartFakeJavaLSP(t, service, session)
	jcovWriteLSPConfig(t, config, map[string]any{
		java.CommandResolveMainClass:  jcovLSPResolveMain("com.acme.App", "demo"),
		java.CommandBuildWorkspace:    map[string]any{"result": 1},
		java.CommandResolveClasspath:  map[string]any{"result": [][]string{{"/mod"}, {"/cp/a.jar"}}},
		java.CommandResolveJavaExec:   map[string]any{"result": "/jdk/bin/java"},
		java.CommandStartDebugSession: map[string]any{"result": 51234},
	})
	_ = root

	options, err := service.resolveJavaRuntime(session, "com.acme.App", true)
	if err != nil {
		t.Fatal(err)
	}
	if options.ProjectName != "demo" || options.JavaExec != "/jdk/bin/java" || len(options.ClassPaths) != 1 || options.ClassPaths[0] != "/cp/a.jar" || len(options.ModulePaths) != 1 {
		t.Fatalf("runtime options = %+v", options)
	}
	resolved, err := service.resolveJavaDebug(session, JavaDebugRequest{SessionID: session.ID, MainClass: "com.acme.App"})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Address != "127.0.0.1:51234" || resolved.MainClass != "com.acme.App" {
		t.Fatalf("debug options = %+v", resolved)
	}
	address, err := service.startJavaDebugServer(context.Background(), session)
	if err != nil || address != "127.0.0.1:51234" {
		t.Fatalf("start debug server = %q, %v", address, err)
	}
	mainClasses, err := service.JavaMainClasses(string(session.ID))
	if err != nil || len(mainClasses) != 1 || mainClasses[0].Class != "com.acme.App" || mainClasses[0].Source != java.MainSourceJDT {
		t.Fatalf("main classes via JDT = %+v, %v", mainClasses, err)
	}
	if _, err := service.JavaMainClasses("missing"); err == nil {
		t.Fatal("missing session main classes must fail")
	}

	// Compilation failures stop debug before any DAP launch.
	jcovWriteLSPConfig(t, config, map[string]any{
		java.CommandResolveMainClass: jcovLSPResolveMain("com.acme.App", "demo"),
		java.CommandBuildWorkspace:   map[string]any{"result": 2},
	})
	if _, err := service.resolveJavaRuntime(session, "com.acme.App", true); err == nil || !strings.Contains(err.Error(), "compilation failed") {
		t.Fatalf("failed build resolve = %v", err)
	}
	jcovWriteLSPConfig(t, config, map[string]any{
		java.CommandResolveMainClass: jcovLSPResolveMain("com.acme.App", "demo"),
		java.CommandBuildWorkspace:   map[string]any{"result": 3},
	})
	if _, err := service.resolveJavaRuntime(session, "com.acme.App", true); err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Fatalf("cancelled build resolve = %v", err)
	}
	jcovWriteLSPConfig(t, config, map[string]any{
		java.CommandResolveMainClass: jcovLSPResolveMain("com.acme.App", "demo"),
		java.CommandBuildWorkspace:   map[string]any{"result": 1},
		java.CommandResolveClasspath: map[string]any{"result": []string{"not-a-pair"}},
	})
	if _, err := service.resolveJavaRuntime(session, "com.acme.App", true); err == nil || !strings.Contains(err.Error(), "unexpected classpath") {
		t.Fatalf("bad classpath resolve = %v", err)
	}
	// Non-waiting resolve fails immediately when the main class is unknown.
	jcovWriteLSPConfig(t, config, map[string]any{
		java.CommandResolveMainClass: jcovLSPResolveMain("other.Class", "demo"),
	})
	if _, err := service.resolveJavaRuntime(session, "com.acme.App", false); err == nil || !strings.Contains(err.Error(), "not a main class") {
		t.Fatalf("unknown main class = %v", err)
	}

	// Invalid port from JDT LS.
	jcovWriteLSPConfig(t, config, map[string]any{java.CommandStartDebugSession: map[string]any{"result": 0}})
	if _, err := service.requestJavaDebugAddress(context.Background(), session); err == nil || !strings.Contains(err.Error(), "did not return a port") {
		t.Fatalf("zero port = %v", err)
	}
}

func TestJavaDebugStartValidationBuildServerAndAttach(t *testing.T) {
	service, session, root := jcovJavaDebugProject(t, true)
	config := jcovStartFakeJavaLSP(t, service, session)
	jcovWriteLSPConfig(t, config, map[string]any{
		java.CommandResolveMainClass:  jcovLSPResolveMain("com.acme.App", "demo"),
		java.CommandStartDebugSession: map[string]any{"result": 51234},
	})

	if _, err := service.StartJavaDebug(JavaDebugRequest{SessionID: "missing", MainClass: "com.acme.App"}); err == nil {
		t.Fatal("missing session debug must fail")
	}
	untrusted := NewService(&memoryStore{}, nil)
	t.Cleanup(untrusted.Shutdown)
	untrustedRoot := t.TempDir()
	untrustedSession, err := untrusted.OpenProject(untrustedRoot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := untrusted.StartJavaDebug(JavaDebugRequest{SessionID: untrustedSession.ID, MainClass: "com.acme.App"}); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted debug = %v", err)
	}
	if _, err := service.StartJavaDebug(JavaDebugRequest{SessionID: session.ID, WorkingDirectory: "../outside", MainClass: "com.acme.App"}); err == nil {
		t.Fatal("working directory outside the project must fail")
	}
	if _, err := service.StartJavaDebug(JavaDebugRequest{SessionID: session.ID, MainClass: "not a class"}); err == nil || !strings.Contains(err.Error(), "is not a Java class name") {
		t.Fatalf("invalid main class = %v", err)
	}
	// Server path: unknown kind fails in ServerCommand.
	if _, err := service.StartJavaDebug(JavaDebugRequest{SessionID: session.ID, ServerKind: "unknown"}); err == nil || !strings.Contains(err.Error(), "not an application server configuration") {
		t.Fatalf("unknown server kind = %v", err)
	}
	// Attach validation.
	if _, err := service.StartJavaDebug(JavaDebugRequest{SessionID: session.ID, AttachHost: "127.0.0.1", AttachPort: 70000}); err == nil || !strings.Contains(err.Error(), "between 1 and 65535") {
		t.Fatalf("bad attach port = %v", err)
	}
	if _, err := service.StartJavaDebug(JavaDebugRequest{SessionID: session.ID, AttachHost: "bad host!", AttachPort: 5005}); err == nil || !strings.Contains(err.Error(), "is not a host name or IP address") {
		t.Fatalf("bad attach host = %v", err)
	}

	// debugJavaBuild validation: missing test file, file outside a module, and invalid test method.
	if _, err := service.StartJavaDebug(JavaDebugRequest{SessionID: session.ID, TestFile: "missing.java"}); err == nil {
		t.Fatalf("missing test file = %v", err)
	}
	if _, err := service.StartJavaDebug(JavaDebugRequest{SessionID: session.ID, TestFile: "../outside.java"}); err == nil {
		t.Fatal("test file outside the project must fail")
	}
	jcovWrite(t, root, "src/test/java/com/acme/AppTest.java", "class AppTest {}\n")
	// No Maven wrapper or system Maven is required: an invalid method can only be rejected once a build tool is found.
	// Create a fake Maven wrapper so the build tool is resolved deterministically.
	jcovWrite(t, root, "mvnw.cmd", "@echo off\r\n")
	jcovWrite(t, root, ".mvn/wrapper/maven-wrapper.properties", "distributionUrl=https://example.invalid/maven.zip\n")
	if _, err := service.StartJavaDebug(JavaDebugRequest{SessionID: session.ID, TestFile: "src/test/java/com/acme/AppTest.java", TestMethod: "bad method!"}); err == nil || !strings.Contains(err.Error(), "invalid test method") {
		t.Fatalf("invalid test method = %v", err)
	}
	// BuildArguments in a folder without a build file.
	if _, err := service.StartJavaDebug(JavaDebugRequest{SessionID: session.ID, WorkingDirectory: "src", BuildArguments: []string{"test"}}); err == nil || !strings.Contains(err.Error(), "no pom.xml or build.gradle") {
		t.Fatalf("build arguments without build tool = %v", err)
	}
	// A Java test in a folder with a build file but no build tool (wrapper missing) is rejected.
	noToolRoot := t.TempDir()
	jcovWrite(t, noToolRoot, "pom.xml", `<project><groupId>com.acme</groupId><artifactId>x</artifactId><version>1</version></project>`)
	jcovWrite(t, noToolRoot, "src/main/java/com/acme/App.java", "class App {}\n")
	noToolService := NewService(&memoryStore{}, nil)
	t.Cleanup(noToolService.Shutdown)
	noToolSession, err := noToolService.OpenProject(noToolRoot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := noToolService.SetToolAuthorization(string(noToolSession.ID), true); err != nil {
		t.Fatal(err)
	}
	noToolLSP := jcovStartFakeJavaLSP(t, noToolService, noToolSession)
	jcovWriteLSPConfig(t, noToolLSP, map[string]any{java.CommandResolveMainClass: jcovLSPResolveMain("com.acme.App", "x")})
	// Hide any system Maven so the missing build tool is deterministic.
	previousPath := os.Getenv("PATH")
	if err := os.Setenv("PATH", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Setenv("PATH", previousPath) }()
	if _, err := noToolService.StartJavaDebug(JavaDebugRequest{SessionID: noToolSession.ID, TestFile: "src/main/java/com/acme/App.java"}); err == nil || !strings.Contains(err.Error(), "build tool") {
		t.Fatalf("test debug without build tool = %v", err)
	}

	// openJavaDebugAdapter rejects incomplete options before touching the DAP manager.
	if _, err := service.openJavaDebugAdapter(session, java.DebugOptions{}, root); err == nil || !strings.Contains(err.Error(), "needs an adapter address") {
		t.Fatalf("incomplete debug options = %v", err)
	}

	// Attach resolution failure while resolving the module: startDebugServer succeeds, ResolveAttachProject rejects two projects.
	jcovWriteLSPConfig(t, config, map[string]any{
		java.CommandResolveMainClass:  map[string]any{"result": []any{map[string]any{"mainClass": "a.A", "projectName": "one"}, map[string]any{"mainClass": "b.B", "projectName": "two"}}},
		java.CommandStartDebugSession: map[string]any{"result": 51234},
	})
	if _, err := service.StartJavaDebug(JavaDebugRequest{SessionID: session.ID, AttachHost: "127.0.0.1", AttachPort: 5005}); err == nil || !strings.Contains(err.Error(), "single Java module") {
		t.Fatalf("ambiguous attach = %v", err)
	}

	// A server configuration with malformed options fails cleanly after the port and environment are resolved.
	if _, err := service.StartJavaDebug(JavaDebugRequest{SessionID: session.ID, ServerKind: java.KindTomcat, Server: "{not json"}); err == nil {
		t.Fatal("malformed server options must fail")
	}
}

func TestJavaDebugNoLanguageServerAndMainScanFallback(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	root := t.TempDir()
	jcovWrite(t, root, "pom.xml", `<project><groupId>com.acme</groupId><artifactId>demo</artifactId><version>1.0</version></project>`)
	jcovWrite(t, root, "src/main/java/com/acme/App.java", "package com.acme;\npublic class App { public static void main(String[] args) {} }\n")
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetToolAuthorization(string(session.ID), true); err != nil {
		t.Fatal(err)
	}
	// StartJavaDebug tries to start the Java language server and reports the actionable error.
	if _, err := service.StartJavaDebug(JavaDebugRequest{SessionID: session.ID, MainClass: "com.acme.App"}); err == nil || !strings.Contains(err.Error(), "Java language server is needed to debug") {
		t.Fatalf("debug without JDT LS = %v", err)
	}
	classes, err := service.JavaMainClasses(string(session.ID))
	if err != nil || len(classes) != 1 || classes[0].Class != "com.acme.App" || classes[0].Source != java.MainSourceScan {
		t.Fatalf("scan fallback = %+v, %v", classes, err)
	}
	// A trusted project with a fake LSP whose resolveMainClass answer is empty falls back to scanning too.
	config := jcovStartFakeJavaLSP(t, service, session)
	jcovWriteLSPConfig(t, config, map[string]any{java.CommandResolveMainClass: map[string]any{"result": []any{}}})
	classes, err = service.JavaMainClasses(string(session.ID))
	if err != nil || len(classes) != 1 || classes[0].Source != java.MainSourceScan {
		t.Fatalf("empty JDT answer fallback = %+v, %v", classes, err)
	}
}
