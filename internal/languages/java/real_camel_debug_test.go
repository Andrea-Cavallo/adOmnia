package java

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/dap"
)

// Prova reale del route debugger: il DebugManager di adOmnia, il Camel Debug Adapter vero e un'applicazione Camel
// in esecuzione con camel-debug. È opt-in, perché serve l'applicazione avviata:
//
//	ADOMNIA_TEST_CAMEL_DAP_JAR   camel-dap-server-<v>.jar
//	ADOMNIA_TEST_CAMEL_PID       PID della JVM Camel (mvn compile camel:run, quarkus:dev, spring-boot:run…)
//	ADOMNIA_TEST_CAMEL_ROUTE     file Java della route, con una riga `.process(` seguita da `.to(`
//	ADOMNIA_TEST_CAMEL_JAVA      (opzionale) java 17+ che esegue l'adapter
//	ADOMNIA_TEST_CAMEL_SET_HEADER header impostato dal processor (es. validated): assente prima, "true" dopo lo step
//	ADOMNIA_TEST_CAMEL_LOG, _LINE (opzionali) log dell.applicazione e riga che deve continuare a comparire dopo lo stop
func TestRealCamelRouteDebugger(t *testing.T) {
	jar, pid, routeFile := os.Getenv("ADOMNIA_TEST_CAMEL_DAP_JAR"), os.Getenv("ADOMNIA_TEST_CAMEL_PID"), os.Getenv("ADOMNIA_TEST_CAMEL_ROUTE")
	if jar == "" || pid == "" || routeFile == "" {
		t.Skip("set ADOMNIA_TEST_CAMEL_DAP_JAR, ADOMNIA_TEST_CAMEL_PID and ADOMNIA_TEST_CAMEL_ROUTE to run the real Camel debugger check")
	}
	javaBinary := os.Getenv("ADOMNIA_TEST_CAMEL_JAVA")
	if javaBinary == "" {
		var err error
		if javaBinary, err = CamelDebugJava(""); err != nil {
			t.Skip(err)
		}
	}
	processID, err := strconv.Atoi(pid)
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(routeFile)
	if err != nil {
		t.Fatal(err)
	}
	processLine := lineContaining(string(source), ".process(")
	if processLine == 0 {
		t.Fatalf("%s has no .process( line", routeFile)
	}

	root := filepath.Dir(routeFile)
	// Un file che non è una route, con un breakpoint sulla stessa riga: non deve arrivare all'adapter, che
	// abbina i nodi per numero di riga e fermerebbe la route lo stesso.
	other := filepath.Join(t.TempDir(), "NotARoute.java")
	spec, err := CamelDebugAdapterSpec(javaBinary, jar, CamelDebugTarget{PID: processID}, []string{routeFile}, root)
	if err != nil {
		t.Fatal(err)
	}

	manager := dap.NewDebugManager()
	t.Cleanup(manager.Shutdown)
	states := make(chan dap.DebugSessionInfo, 64)
	var mu sync.Mutex
	var transcript []string
	manager.SetEmitter(func(kind string, _ dap.SessionID, _ string, payload any) {
		mu.Lock()
		defer mu.Unlock()
		switch value := payload.(type) {
		case dap.DebugSessionInfo:
			transcript = append(transcript, "state "+value.State+" "+value.StopReason+" "+value.Error)
			if kind == "debug.state" {
				states <- value
			}
		case dap.DebugOutput:
			transcript = append(transcript, "output "+strings.TrimSpace(value.Text))
		}
	})
	log := func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(transcript, "\n") }
	waitState := func(id dap.DebugSessionID, want string) dap.DebugSessionInfo {
		t.Helper()
		deadline := time.After(90 * time.Second)
		for {
			select {
			case state := <-states:
				if state.ID == id && state.State == want {
					return state
				}
				if state.ID == id && state.State == dap.DebugTerminated {
					t.Fatalf("session ended while waiting for %s\n%s", want, log())
				}
			case <-deadline:
				t.Fatalf("no %s state\n%s", want, log())
			}
		}
	}

	sessionID := dap.SessionID("real-camel")
	manager.SetBreakpoints(sessionID, root, routeFile, []dap.Breakpoint{{Line: processLine}})
	manager.SetBreakpoints(sessionID, root, other, []dap.Breakpoint{{Line: processLine}})
	started, err := manager.Start(dap.Launch{SessionID: sessionID, Root: root, Spec: spec})
	if err != nil {
		t.Fatalf("start: %v\n%s", err, log())
	}
	stopped := waitState(started.ID, dap.DebugStopped)

	frames, err := manager.StackTrace(started.ID, stopped.ThreadID)
	if err != nil || len(frames) == 0 {
		t.Fatalf("stack = %+v, %v\n%s", frames, err, log())
	}
	if frames[0].Line != processLine || !strings.EqualFold(filepath.Clean(frames[0].Path), filepath.Clean(routeFile)) {
		t.Fatalf("stopped at %s:%d, want %s:%d", frames[0].Path, frames[0].Line, routeFile, processLine)
	}
	body, headers := exchangeOf(t, manager, started.ID, frames[0].ID)
	if body == "" || headers["Authorization"] == "" {
		t.Fatalf("body = %q, headers = %v", body, headers)
	}
	if _, set := headers[os.Getenv("ADOMNIA_TEST_CAMEL_SET_HEADER")]; set {
		t.Fatal("the processor has not run yet: validated must not be set")
	}

	// Step: il nodo successivo (.to) vede l'effetto del processor.
	if err := manager.Step(started.ID, "next", stopped.ThreadID); err != nil {
		t.Fatalf("next: %v", err)
	}
	next := waitState(started.ID, dap.DebugStopped)
	frames, err = manager.StackTrace(started.ID, next.ThreadID)
	if err != nil || len(frames) == 0 || frames[0].Line <= processLine {
		t.Fatalf("the step did not move to the next node: %+v %v", frames, err)
	}
	if _, headers = exchangeOf(t, manager, started.ID, frames[0].ID); headers[os.Getenv("ADOMNIA_TEST_CAMEL_SET_HEADER")] != "true" {
		t.Fatalf("after the processor the header validated must be true: %v", headers)
	}

	if err := manager.Stop(started.ID); err != nil {
		t.Fatalf("stop: %v", err)
	}
	waitState(started.ID, dap.DebugTerminated)
	if process, err := os.FindProcess(processID); err != nil || process == nil {
		t.Fatal("the Camel application must keep running after the debugger detaches")
	}
	// Con il log dell'applicazione si verifica che i messaggi ripartano: un exchange rimasto sospeso su un
	// breakpoint o in step dopo il distacco fermerebbe la route.
	if logFile, line := os.Getenv("ADOMNIA_TEST_CAMEL_LOG"), os.Getenv("ADOMNIA_TEST_CAMEL_LOG_LINE"); logFile != "" && line != "" {
		before := countLines(t, logFile, line)
		deadline := time.Now().Add(20 * time.Second)
		for countLines(t, logFile, line) <= before+1 {
			if time.Now().After(deadline) {
				t.Fatalf("the route stopped processing after the debugger detached (%q stays at %d)", line, before)
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
}

func countLines(t *testing.T, file, text string) int {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(data), text)
}

// exchangeOf legge body e header dagli scope che l'adapter espone (Message → Body, Headers).
func exchangeOf(t *testing.T, manager *dap.DebugManager, id dap.DebugSessionID, frameID int) (string, map[string]string) {
	t.Helper()
	scopes, err := manager.Scopes(id, frameID)
	if err != nil {
		t.Fatal(err)
	}
	body, headers := "", map[string]string{}
	for _, scope := range scopes {
		variables, err := manager.Variables(id, scope.VariablesReference)
		if err != nil {
			continue
		}
		for _, variable := range variables {
			switch variable.Name {
			case "Body":
				body = variable.Value
			case "Headers":
				children, err := manager.Variables(id, variable.VariablesReference)
				if err != nil {
					t.Fatal(err)
				}
				for _, child := range children {
					headers[child.Name] = child.Value
				}
			}
		}
	}
	return body, headers
}

func lineContaining(source, text string) int {
	for index, line := range strings.Split(source, "\n") {
		if strings.Contains(line, text) {
			return index + 1
		}
	}
	return 0
}
