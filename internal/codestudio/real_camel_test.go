package codestudio

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/languages/java"
)

// Prova reale di Camel attraverso il Service, come la usa la UI: run Camel JBang proposto da adOmnia, JVM
// trovata dallo stato del route debugger, attach, breakpoint su una riga YAML, Exchange, stop. È opt-in:
//
//	ADOMNIA_TEST_JBANG_DIR      cartella con jbang(.cmd)
//	ADOMNIA_TEST_CAMEL_DAP_JAR  camel-dap-server-<v>.jar
func TestRealCamelJBangRunAndRouteDebugger(t *testing.T) {
	jbangDir, jar := os.Getenv("ADOMNIA_TEST_JBANG_DIR"), os.Getenv("ADOMNIA_TEST_CAMEL_DAP_JAR")
	if jbangDir == "" || jar == "" {
		t.Skip("set ADOMNIA_TEST_JBANG_DIR and ADOMNIA_TEST_CAMEL_DAP_JAR to run the real Camel JBang check")
	}
	t.Setenv("PATH", jbangDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	root := t.TempDir()
	route := "- route:\n    id: orders\n    from:\n      uri: timer:orders\n      parameters:\n        period: 1000\n      steps:\n" +
		"        - setBody:\n            constant: '{\"order\": 42}'\n        - setHeader:\n            name: priority\n            constant: high\n" +
		"        - to: direct:audit\n- route:\n    id: audit\n    from:\n      uri: direct:audit\n      steps:\n        - log: \"audit ${body}\"\n"
	if err := os.WriteFile(filepath.Join(root, "orders.camel.yaml"), []byte(route), 0o644); err != nil {
		t.Fatal(err)
	}
	const breakpointLine = 13 // `- to: direct:audit`

	events := make(chan EventEnvelope, 4096)
	service := NewService(&memoryStore{}, func(event EventEnvelope) {
		select {
		case events <- event:
		default: // l'output di Camel è abbondante: il test guarda solo gli eventi che gli servono
		}
	})
	t.Cleanup(service.Shutdown)
	service.toolsRoot = t.TempDir()
	copyTestFile(t, jar, java.CamelDebuggerJar(service.toolsRoot))
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetToolAuthorization(string(session.ID), true); err != nil {
		t.Fatal(err)
	}

	// Run: la configurazione proposta da adOmnia, salvata e avviata come fa il pulsante "Run with JBang".
	proposed, err := service.CamelJBangConfiguration(string(session.ID))
	if err != nil {
		t.Fatal(err)
	}
	saved, err := service.SaveRunConfiguration(string(session.ID), proposed)
	if err != nil {
		t.Fatal(err)
	}
	execution, err := service.StartConfiguredRun(string(session.ID), saved.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.StopRun(string(execution.ID)) })
	waitServiceEventFor(t, events, 4*time.Minute, func(event EventEnvelope) bool {
		output, ok := event.Payload.(ProcessOutput)
		return ok && output.RunID == execution.ID && strings.Contains(output.Text, "audit {")
	})

	// Debug: la JVM di JBang compare nello stato e il route debugger vi si collega.
	status, err := service.CamelDebugStatus(string(session.ID))
	if err != nil || !status.Installed || status.JavaError != "" {
		t.Fatalf("status = %+v, %v", status, err)
	}
	pid := 0
	for _, jvm := range status.JVMs {
		if strings.Contains(jvm.MainClass, "CamelJBang") {
			pid = jvm.PID
		}
	}
	if pid == 0 {
		t.Fatalf("the JBang JVM is not in the list: %+v", status.JVMs)
	}
	if _, err := service.SetBreakpoints(string(session.ID), "orders.camel.yaml", []Breakpoint{{Line: breakpointLine}}); err != nil {
		t.Fatal(err)
	}
	started, err := service.StartCamelDebug(string(session.ID), java.CamelDebugTarget{PID: pid})
	if err != nil {
		t.Fatal(err)
	}
	stopped := waitServiceEventFor(t, events, 90*time.Second, func(event EventEnvelope) bool {
		info, ok := event.Payload.(DebugSessionInfo)
		return ok && info.ID == started.ID && info.State == DebugStopped
	}).Payload.(DebugSessionInfo)
	frames, err := service.DebugStackTrace(string(started.ID), stopped.ThreadID)
	if err != nil || len(frames) == 0 || frames[0].Line != breakpointLine || !strings.HasSuffix(filepath.ToSlash(frames[0].Path), "orders.camel.yaml") {
		t.Fatalf("frames = %+v, %v", frames, err)
	}
	scopes, err := service.DebugScopes(string(started.ID), frames[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	for _, scope := range scopes {
		variables, _ := service.DebugVariables(string(started.ID), scope.VariablesReference)
		for _, variable := range variables {
			found[variable.Name] = variable.Value
			if variable.Name == "Headers" {
				headers, _ := service.DebugVariables(string(started.ID), variable.VariablesReference)
				for _, header := range headers {
					found["header:"+header.Name] = header.Value
				}
			}
		}
	}
	if !strings.Contains(found["Body"], "order") || found["header:priority"] != "high" || found["Route ID"] != "orders" {
		t.Fatalf("exchange = %v", found)
	}
	// Uno step e poi lo stop: il caso che lasciava l'exchange sospeso in modalità step dopo il detach.
	if err := service.DebugStep(string(started.ID), "next", stopped.ThreadID); err != nil {
		t.Fatal(err)
	}
	waitServiceEventFor(t, events, 30*time.Second, func(event EventEnvelope) bool {
		info, ok := event.Payload.(DebugSessionInfo)
		return ok && info.ID == started.ID && info.State == DebugStopped
	})
	if err := service.StopDebug(string(started.ID)); err != nil {
		t.Fatal(err)
	}
	// L'applicazione continua dopo il distacco del debugger: arriva altro output.
	waitServiceEventFor(t, events, 30*time.Second, func(event EventEnvelope) bool {
		output, ok := event.Payload.(ProcessOutput)
		return ok && output.RunID == execution.ID && strings.Contains(output.Text, "audit {")
	})
}

func waitServiceEventFor(t *testing.T, events <-chan EventEnvelope, timeout time.Duration, predicate func(EventEnvelope) bool) EventEnvelope {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case event := <-events:
			if predicate(event) {
				return event
			}
		case <-deadline:
			t.Fatal("the expected event did not arrive")
		}
	}
}

func copyTestFile(t *testing.T, from, to string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }() // read-only
	out, err := os.Create(to)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}
