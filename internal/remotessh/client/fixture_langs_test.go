package client

import (
	"fmt"
	"maps"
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
	runs           string   // part of the title of the suggested run that prints the greeting
	leftovers      []string // processes that must not survive a stop or a cut connection
}

var langCases = []langCase{
	{
		name: "javaapp", server: "java", file: "src/main/java/com/example/Greeter.java",
		call: `System.out.println(greet("remote"));`, complete: "gre", breakLine: 7,
		debugMethod: "StartJavaDebug", debug: map[string]any{"mainClass": "com.example.Greeter"},
		tests: map[string]any{"language": "java"}, runs: "Greeter",
		leftovers: []string{"[j]dtls", "[c]om.example.Greeter"},
	},
	{
		name: "pyapp", server: "python", file: "main.py",
		call: `print(greet("remote"))`, complete: "gre", breakLine: 5,
		debugInstall: func(s *shells) any { return s.invoke("InstallPythonTool", s.session, "", "debugpy", true) },
		debugMethod:  "StartPythonDebug", debug: map[string]any{"kind": "script", "script": "main.py"},
		tests: map[string]any{"language": "python"}, runs: "main.py",
		leftovers: []string{"[b]asedpyright", "[d]ebugpy"},
	},
	{
		name: "rustapp", server: "rust", file: "src/main.rs",
		call: `println!("{}", greet("remote"));`, complete: "gre", broken: "\nfn (\n", breakLine: 4,
		debugInstall: func(s *shells) any { return s.invoke("InstallRustDebugger", s.session, true) },
		debugMethod:  "StartRustDebug", debug: map[string]any{"bin": "rustapp"},
		tests: map[string]any{"language": "rust"}, runs: "run",
		leftovers: []string{"[r]ust-analyzer", "[c]odelldb", "[d]ebug/rustapp"},
	},
	{
		name: "nodeapp", server: "typescript", file: "src/index.ts",
		call: `console.log(greet('remote'))`, complete: "gre", breakLine: 3,
		debugInstall: func(s *shells) any { return s.invoke("InstallWebDebugger", s.session, true) },
		debugMethod:  "StartWebDebug", debug: map[string]any{"kind": "script", "program": "src/index.ts"},
		tests: map[string]any{"language": "typescript"}, runs: "start",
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
	dockerExec(t, targetLangs, `rm -rf ~/.cache/adomnia/virtual/decompiled ~/.adomnia-server/tools
~/.cargo/bin/rustup component remove rust-analyzer 2>/dev/null
~/pyapp/.venv/bin/pip uninstall -y -q debugpy 2>/dev/null
for p in javaapp springapp pyapp fastapiapp rustapp nodeapp; do git -C ~/$p checkout -q . ; git -C ~/$p clean -fdq; done`)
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
	lang.saveAndRun(t, s, r, docID, text, "hello")
	step("save and run")
	// Tests, then the debugger.
	started := s.invoke("StartTests", merge(lang.tests, map[string]any{"sessionId": s.session, "workingDirectory": "", "packages": []string{}})).(map[string]any)
	if done := r.wait("tests.updated", started["runId"].(string), finishedTests); done["status"] != "finished" {
		t.Fatalf("tests = %v", done)
	}
	cut := func() {
		m.mu.Lock()
		conn := m.conns[id].conn
		m.mu.Unlock()
		conn.kill()
	}
	if lang.name == "rustapp" {
		// An install cut halfway leaves nothing where the debugger is looked for, and can be started again.
		lang.debugInstall(s)
		lang.eventually(t, "download", func() bool {
			return dockerExec(t, targetLangs, "ls -d ~/.adomnia-server/tools/codelldb*/extract.part 2>/dev/null || true") != ""
		})
		cut()
		lang.eventually(t, "end of the download", func() bool { return dockerExec(t, targetLangs, "pgrep -f '[c]url -fsSL' || true") == "" })
		if left := dockerExec(t, targetLangs, "find ~/.adomnia-server/tools/codelldb*/ -path '*/extract/*' -o -name install-report.json"); left != "" {
			t.Fatalf("a cut install left %s", left)
		}
		if _, err := m.Reconnect(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	if lang.debugInstall != nil {
		lang.finish(t, r, lang.debugInstall(s))
	}
	step("tests and debugger install")
	if lang.name == "rustapp" {
		dockerExec(t, targetLangs, "sh -lc 'rustup component remove rustfmt' >/dev/null 2>&1 || true")
		s.fails("confirmation", "InstallRustComponent", s.session, "rustfmt", false)
		lang.finish(t, r, s.invoke("InstallRustComponent", s.session, "rustfmt", true))
		if version := dockerExec(t, targetLangs, "sh -lc 'rustfmt --version'"); !strings.HasPrefix(version, "rustfmt ") {
			t.Fatalf("rustfmt = %q", version)
		}
	}
	if lang.name == "javaapp" {
		jar := dockerExec(t, targetLangs, `find ~/.m2 -name "junit-jupiter-api-*.jar" ! -name "*sources*" | head -1`)
		s.fails("", "DecompileJavaJar", s.session, jar) // the decompiler is not installed yet
		lang.finish(t, r, s.invoke("InstallJavaDecompiler", s.session, true))
		source := s.invoke("DecompileJavaJar", s.session, jar).(map[string]any)
		if directory, _ := source["directory"].(string); dockerExec(t, targetLangs, `find "`+directory+`" -name Assertions.java | wc -l`) != "1" {
			t.Fatalf("decompiled = %v", source)
		}
	}
	if method := map[string]string{"javaapp": "JavaLibraries", "pyapp": "PythonLibraries"}[lang.name]; method != "" {
		if found, _ := s.invoke(method, s.session).(map[string]any)["libraries"].([]any); len(found) == 0 {
			t.Fatalf("%s found no library on the server", method)
		}
	}
	if lang.name == "nodeapp" {
		webPages(t, s, r, lang)
		step("HTML, CSS and JSON")
	}
	s.invoke("SetBreakpoints", s.session, lang.file, []any{map[string]any{"line": lang.breakLine}})
	debugID, thread := lang.pause(t, s, r)
	// Every debugger listens on the loopback of the server.
	if exposed := exposedPorts(t); exposed != "" {
		t.Fatalf("listening beyond loopback: %s", exposed)
	}
	s.invoke("DebugStep", debugID, "next", thread)
	r.wait("debug.state", debugID, debugIn("stopped"))
	s.invoke("StopDebug", debugID)
	r.wait("debug.state", debugID, debugIn("terminated"))

	step("first debug")
	// A cut connection while paused leaves nothing of this language on the server.
	debugID, _ = lang.pause(t, s, r)
	cut()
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
	lang.saveAndRun(t, s, r, docID, text, "welcome")
	started = s.invoke("StartTests", merge(lang.tests, map[string]any{"sessionId": s.session, "workingDirectory": "", "packages": []string{}})).(map[string]any)
	if done := r.wait("tests.updated", started["runId"].(string), finishedTests); done["status"] != "finished" {
		t.Fatalf("tests after reconnect = %v", done)
	}
	step("save, run and tests after reconnect")
	lang.pause(t, s, r)
	m.Disconnect(id)
	lang.gone(t)
}

// exposedPorts lists the processes of dev that listen on more than the loopback of the target.
func exposedPorts(t *testing.T) string {
	t.Helper()
	return dockerExec(t, targetLangs, `for inode in $(awk '$4 == "0A" && $2 !~ /7F:|0+1000000:|:0016$/ { print $10 }' /proc/net/tcp /proc/net/tcp6); do
  fd=$(find /proc/[0-9]*/fd -lname "socket:\\[$inode\\]" 2>/dev/null | head -1); pid=${fd#/proc/}; pid=${pid%%/*}
  test -n "$pid" && tr "\0" " " < /proc/$pid/cmdline | cut -c1-300 ; done; true`)
}

// saveAndRun saves another greeting on the server, runs the project as its Run menu suggests and reads it.
func (lang langCase) saveAndRun(t *testing.T, s *shells, r *runEvents, docID, text, word string) {
	t.Helper()
	path := "~/" + lang.name + "/" + lang.file
	token := s.invoke("OpenDocument", s.session, lang.file).(map[string]any)["diskToken"]
	save := func(content string) {
		token = s.invoke("SaveDocument", s.session, docID, content, token, false).(map[string]any)["diskToken"]
		if disk := dockerExec(t, targetLangs, "cat "+path); disk != strings.TrimSpace(content) {
			t.Fatalf("saved = %q", disk)
		}
	}
	save(strings.Replace(text, "hello ", word+" new ", 1))
	run := startSuggested(t, s, lang.runs)
	if done := r.wait("run.finished", run, nil); done["status"] != "exited" || !strings.Contains(r.output[run], word+" new remote") {
		t.Fatalf("run = %v %q", done, r.output[run])
	}
	save(text)
}

// startSuggested saves and starts the first run the project suggests whose title contains part.
func startSuggested(t *testing.T, s *shells, part string) string {
	t.Helper()
	var titles []string
	for _, item := range s.invoke("GetRunSuggestions", s.session).([]any) {
		suggestion := item.(map[string]any)
		titles = append(titles, fmt.Sprint(suggestion["title"]))
		if suggestion["action"] != "run" || !strings.Contains(fmt.Sprint(suggestion["title"]), part) {
			continue
		}
		config := merge(suggestion["configuration"].(map[string]any), map[string]any{"id": "", "sessionId": s.session})
		saved := s.invoke("SaveRunConfiguration", s.session, config).(map[string]any)
		return s.invoke("StartConfiguredRun", s.session, saved["id"], map[string]string{}).(map[string]any)["id"].(string)
	}
	t.Fatalf("no run suggested with %q in %q", part, titles)
	return ""
}

// webPages completes in an HTML, a CSS and a JSON file with their servers (LSP-web).
func webPages(t *testing.T, s *shells, r *runEvents, lang langCase) {
	t.Helper()
	for _, page := range []struct{ language, file, text, broken string }{
		{"html", "page/index.html", "<", ""}, {"css", "page/style.css", "body { col", "{"}, {"json", "page/data.json", "{ ", "["},
	} {
		if _, err := s.m.Invoke(t.Context(), "StartProvidedLanguageServer", []any{s.session, page.language}); err != nil {
			lang.finish(t, r, s.invoke("InstallProvidedLanguageServer", s.session, page.language, true))
			s.invoke("StartProvidedLanguageServer", s.session, page.language)
		}
		docID := s.invoke("OpenDocument", s.session, page.file).(map[string]any)["document"].(map[string]any)["id"].(string)
		s.invoke("UpdateDocumentBuffer", s.session, docID, 2, page.text+page.broken)
		if page.broken != "" {
			r.wait("lsp.diagnostics", "", func(p map[string]any) bool {
				list, _ := p["diagnostics"].([]any)
				return len(list) > 0 && strings.HasSuffix(fmt.Sprint(p["uri"]), page.file)
			})
		}
		if page.language == "json" {
			continue // no schema, nothing to complete: the diagnostics are the answer of its server
		}
		s.invoke("UpdateDocumentBuffer", s.session, docID, 3, page.text)
		lang.eventually(t, page.language+" completion", func() bool {
			result, err := s.m.Invoke(t.Context(), "Completion", []any{s.session, docID, 1, len(page.text) + 1})
			if err != nil {
				return false
			}
			items, _ := result.(map[string]any)["items"].([]any)
			return len(items) > 0
		})
	}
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
	maps.Copy(out, first)
	maps.Copy(out, second)
	return out
}
