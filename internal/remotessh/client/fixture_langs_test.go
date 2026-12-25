package client

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

var targetLangs = target{"remote-ssh-target-langs-1", Profile{ID: "fixture-langs", Host: "127.0.0.1", User: "dev", Port: 2226}}

// langCase is one language of P6 on the server: its server, its debugger and its tests.
type langCase struct {
	name, server string // the folder, and the adapter that owns the language server
	file         string
	// call is the line of a use of greet; complete replaces it with a half-typed name, unsaved.
	call, complete string
	broken         string // appended when the server reports only syntax errors on unsaved text
	breakLine      int
	debugInstall   func(s *shells) any
	debugMethod    string
	debug, tests   map[string]any
	leftovers      []string // processes that must not survive a stop or a cut connection
}

var langCases = []langCase{
	{
		name: "javaapp", server: "java", file: "src/main/java/com/example/Greeter.java",
		call: `System.out.println(greet("remote"));`, complete: "gre", breakLine: 7,
		debugMethod: "StartJavaDebug", debug: map[string]any{"mainClass": "com.example.Greeter"},
		tests:     map[string]any{"language": "java"},
		leftovers: []string{"[j]dtls", "[c]om.example.Greeter"},
	},
	{
		name: "pyapp", server: "python", file: "main.py",
		call: `print(greet("remote"))`, complete: "gre", breakLine: 5,
		debugInstall: func(s *shells) any { return s.invoke("InstallPythonTool", s.session, "", "debugpy", true) },
		debugMethod:  "StartPythonDebug", debug: map[string]any{"kind": "script", "script": "main.py"},
		tests:     map[string]any{"language": "python"},
		leftovers: []string{"[b]asedpyright", "[d]ebugpy"},
	},
	{
		name: "rustapp", server: "rust", file: "src/main.rs",
		call: `println!("{}", greet("remote"));`, complete: "gre", broken: "\nfn (\n", breakLine: 4,
		debugInstall: func(s *shells) any { return s.invoke("InstallRustDebugger", s.session, true) },
		debugMethod:  "StartRustDebug", debug: map[string]any{"bin": "rustapp"},
		tests:     map[string]any{"language": "rust"},
		leftovers: []string{"[r]ust-analyzer", "[c]odelldb", "[d]ebug/rustapp"},
	},
	{
		name: "nodeapp", server: "typescript", file: "src/index.ts",
		call: `console.log(greet('remote'))`, complete: "gre", breakLine: 3,
		debugInstall: func(s *shells) any { return s.invoke("InstallWebDebugger", s.session, true) },
		debugMethod:  "StartWebDebug", debug: map[string]any{"kind": "script", "program": "src/index.ts"},
		tests:     map[string]any{"language": "typescript"},
		leftovers: []string{"[t]ypescript-language-server", "[j]s-debug", "[s]rc/index.ts"},
	},
}

// LSP, DBG, install and tests of the four languages (P6.1–P6.3, P6.6) with their tools on the server only:
// each one starts from a server without its IDE tools. Downloads them on the languages target.
func TestFixtureLanguagesOnTheServer(t *testing.T) {
	key, helpers := fixture(t)
	if os.Getenv("ADOMNIA_REMOTE_SSH_FIXTURE_LANGS") != "1" {
		t.Skip("set ADOMNIA_REMOTE_SSH_FIXTURE_LANGS=1 with wails3 task remote-ssh:fixture-langs up")
	}
	dockerExec(t, targetLangs, `rm -rf ~/.adomnia-server/tools
~/.cargo/bin/rustup component remove rust-analyzer 2>/dev/null
~/pyapp/.venv/bin/pip uninstall -y -q debugpy 2>/dev/null
for p in javaapp pyapp rustapp nodeapp; do git -C ~/$p checkout -q . ; done`)
	first := trusted(t, key, helpers, targetLangs) // installs the helper once for the parallel subtests
	first.Disconnect(first.Statuses()[0].ConnectionID)
	for _, lang := range langCases {
		t.Run(lang.name, func(t *testing.T) {
			t.Parallel()
			lang.check(t, key, helpers)
		})
	}
}

func (lang langCase) check(t *testing.T, key string, helpers Helpers) {
	m := trusted(t, key, helpers, targetLangs)
	m.Store = NewStore(t.TempDir())
	id := m.Statuses()[0].ConnectionID
	t.Cleanup(func() { m.Disconnect(id) })
	s := openShells(t, m, "/home/dev/"+lang.name)
	r := &runEvents{t: t, events: make(chan map[string]any, 16384), output: map[string]string{}, limit: 2 * time.Minute}
	m.emit = func(name string, payload any) {
		if event, ok := payload.(map[string]any); ok && name == "code-studio:event" {
			r.events <- event
		}
	}
	begin := time.Now()
	step := func(name string) { t.Logf("%s at %.1f s", name, time.Since(begin).Seconds()) }
	s.fails("trust this remote folder", "StartProvidedLanguageServer", s.session, lang.server)
	s.invoke("SetToolAuthorization", s.session, true)

	// The server is missing, one confirmed command installs it on the server.
	s.fails("confirmation", "InstallProvidedLanguageServer", s.session, lang.server, false)
	lang.finish(t, r, s.invoke("InstallProvidedLanguageServer", s.session, lang.server, true))
	doc := s.invoke("OpenDocument", s.session, lang.file).(map[string]any)["document"].(map[string]any)
	docID, text := doc["id"].(string), dockerExec(t, targetLangs, "cat ~/"+lang.name+"/"+lang.file)+"\n"
	status := s.invoke("StartProvidedLanguageServer", s.session, lang.server).(map[string]any)
	if status["state"] != "ready" && status["state"] != "starting" {
		t.Fatalf("server = %v", status)
	}
	t.Logf("language server %v", status["state"])
	lang.intelligence(t, s, r, docID, text, 2)
	if disk := dockerExec(t, targetLangs, "cat ~/"+lang.name+"/"+lang.file); disk+"\n" != text {
		t.Fatalf("written without a save: %q", disk)
	}

	step("code intelligence")
	// Tests, then the debugger.
	started := s.invoke("StartTests", merge(lang.tests, map[string]any{"sessionId": s.session, "workingDirectory": "", "packages": []string{}})).(map[string]any)
	if done := r.wait("tests.updated", started["runId"].(string), finishedTests); done["status"] != "finished" {
		t.Fatalf("tests = %v", done)
	}
	if lang.debugInstall != nil {
		lang.finish(t, r, lang.debugInstall(s))
	}
	step("tests and debugger install")
	s.invoke("SetBreakpoints", s.session, lang.file, []any{map[string]any{"line": lang.breakLine}})
	debugID, thread := lang.pause(t, s, r)
	s.invoke("DebugStep", debugID, "next", thread)
	r.wait("debug.state", debugID, debugIn("stopped"))
	s.invoke("StopDebug", debugID)
	r.wait("debug.state", debugID, debugIn("terminated"))

	step("first debug")
	// A cut connection while paused leaves nothing of this language on the server.
	debugID, _ = lang.pause(t, s, r)
	m.mu.Lock()
	conn := m.conns[id].conn
	m.mu.Unlock()
	conn.kill()
	if ended := r.wait("debug.state", debugID, debugIn("terminated")); ended["error"] != connectionLost {
		t.Fatalf("after the cut = %v", ended)
	}
	lang.gone(t)

	step("cut")
	// Reconnect: the installed tools are still there, the same document id is served from the resent buffer.
	if _, err := m.Reconnect(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	s.invoke("StartProvidedLanguageServer", s.session, lang.server)
	lang.intelligence(t, s, r, docID, text, 20)
	step("intelligence after reconnect")
	lang.pause(t, s, r)
	m.Disconnect(id)
	lang.gone(t)
}

// intelligence asks for completion, diagnostics and a definition on unsaved text.
func (lang langCase) intelligence(t *testing.T, s *shells, r *runEvents, docID, text string, version int) {
	t.Helper()
	unsaved := strings.Replace(text, lang.call, lang.complete, 1) + lang.broken
	line, column := positionOf(text, lang.call)
	s.invoke("UpdateDocumentBuffer", s.session, docID, version, unsaved)
	r.wait("lsp.diagnostics", "", func(p map[string]any) bool {
		list, _ := p["diagnostics"].([]any)
		return len(list) > 0 && strings.HasSuffix(fmt.Sprint(p["uri"]), lang.file)
	})
	lang.eventually(t, "completion", func() bool {
		result, err := s.m.Invoke(t.Context(), "Completion", []any{s.session, docID, line, column + len(lang.complete)})
		if err != nil {
			return false
		}
		items, _ := result.(map[string]any)["items"].([]any)
		return slices.ContainsFunc(items, func(item any) bool {
			return strings.HasPrefix(fmt.Sprint(item.(map[string]any)["label"]), "greet")
		})
	})
	s.invoke("UpdateDocumentBuffer", s.session, docID, version+1, text)
	lang.eventually(t, "definition", func() bool {
		found, err := s.m.Invoke(t.Context(), "Locations", []any{s.session, docID, "definition", line, column + strings.Index(lang.call, "greet") + 1})
		if err != nil {
			return false
		}
		list, _ := found.([]any)
		return len(list) > 0 && strings.HasPrefix(fmt.Sprint(list[0].(map[string]any)["uri"]), URIScheme) && strings.HasSuffix(fmt.Sprint(list[0].(map[string]any)["uri"]), lang.file)
	})
}

// pause starts the debugger and checks the program stopped in greet with its argument.
func (lang langCase) pause(t *testing.T, s *shells, r *runEvents) (string, any) {
	t.Helper()
	debugID := s.invoke(lang.debugMethod, merge(lang.debug, map[string]any{"sessionId": s.session})).(map[string]any)["id"].(string)
	stopped := r.wait("debug.state", debugID, func(p map[string]any) bool { return p["state"] == "stopped" || p["state"] == "terminated" })
	if stopped["state"] != "stopped" {
		t.Fatalf("debug = %v; output %q", stopped, r.output[debugID])
	}
	thread := stopped["threadId"]
	top := s.invoke("DebugStackTrace", debugID, thread).([]any)[0].(map[string]any)
	if top["relativePath"] != lang.file || top["line"] != float64(lang.breakLine) {
		t.Fatalf("top frame = %v", top)
	}
	if who := s.invoke("DebugEvaluate", debugID, "who", top["id"], "watch").(map[string]any); !strings.Contains(fmt.Sprint(who["result"]), "remote") {
		t.Fatalf("who = %v", who)
	}
	if scopes := s.invoke("DebugScopes", debugID, top["id"]).([]any); len(scopes) == 0 {
		t.Fatal("no scopes")
	}
	return debugID, thread
}

func (lang langCase) finish(t *testing.T, r *runEvents, execution any) {
	t.Helper()
	run := execution.(map[string]any)["id"].(string)
	if done := r.wait("run.finished", run, nil); done["status"] != "exited" {
		t.Fatalf("install = %v\n%s", done, r.output[run])
	}
}

func (lang langCase) gone(t *testing.T) {
	t.Helper()
	pattern := strings.Join(lang.leftovers, "|")
	lang.eventually(t, "end of "+pattern, func() bool {
		return dockerExec(t, targetLangs, "pgrep -a -f '"+pattern+"' || true") == ""
	})
}

func (lang langCase) eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(90 * time.Second); !ok(); time.Sleep(300 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s: no %s", lang.name, what)
		}
	}
}

// positionOf is the 1-based line and column of the first occurrence of part.
func positionOf(text, part string) (line, column int) {
	before := text[:strings.Index(text, part)]
	return strings.Count(before, "\n") + 1, len(before) - strings.LastIndex(before, "\n")
}

func merge(first, second map[string]any) map[string]any {
	out := make(map[string]any, len(first)+len(second))
	for _, from := range []map[string]any{first, second} {
		for key, value := range from {
			out[key] = value
		}
	}
	return out
}
