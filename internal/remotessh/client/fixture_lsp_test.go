package client

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const lspMain = "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(greet(\"x\"))\n}\n"

// LSP on the server (P3.1): no Go and no gopls on the desktop PATH. Downloads Go and gopls on target b.
func TestFixtureLSPGoplsOnTheServer(t *testing.T) {
	m, id, s, r := lspFixture(t, "p31")
	settings := map[string]any{"hoverKind": "synopsis"}
	if _, err := m.Invoke(t.Context(), "StartAutomaticLanguageServer", []any{s.session, settings}); err == nil {
		t.Fatal("gopls started in an untrusted folder")
	}
	installGopls(t, s, r)

	doc := s.invoke("OpenDocument", s.session, "main.go").(map[string]any)["document"].(map[string]any)
	docID := doc["id"].(string)
	s.invoke("StartAutomaticLanguageServer", s.session, settings)
	mainURI := URIScheme + id + "/home/dev/p31/main.go"
	if doc["uri"] != mainURI {
		t.Fatalf("uri = %v", doc["uri"])
	}
	problems := func(count int) func(map[string]any) bool {
		return func(p map[string]any) bool {
			list, _ := p["diagnostics"].([]any)
			return p["uri"] == mainURI && len(list) >= count && (count > 0 || len(list) == 0)
		}
	}

	// Unsaved text: completion, diagnostics, formatting and a code action see the buffer, not the file.
	unsaved := strings.Replace(lspMain, "\tfmt.Println", "\tgre\n\tfmt.Println", 1)
	s.invoke("UpdateDocumentBuffer", s.session, docID, 2, unsaved)
	items := s.invoke("Completion", s.session, docID, 6, 5).(map[string]any)["items"].([]any)
	if !slices.ContainsFunc(items, func(item any) bool { return strings.HasPrefix(item.(map[string]any)["label"].(string), "greet") }) {
		t.Fatalf("completion on unsaved text = %v", items)
	}
	r.wait("lsp.diagnostics", "", problems(1))
	s.invoke("UpdateDocumentBuffer", s.session, docID, 3, "package main\n\nimport (\"fmt\"; \"os\")\n\nfunc main() {\nfmt.Println(greet(\"x\"))\n}\n")
	format := s.invoke("FormatDocument", s.session, docID).(map[string]any)
	if edits, _ := format["edits"].([]any); len(edits) == 0 || fmt.Sprint(format["version"]) != "3" {
		t.Fatalf("format = %v", format)
	}
	actions := s.invoke("CodeActions", s.session, docID, map[string]any{"startLine": 1, "startColumn": 1, "endLine": 1, "endColumn": 1}, []string{"source.organizeImports"}).([]any)
	if len(actions) == 0 {
		t.Fatal("no code action")
	}
	change := s.invoke("ResolveCodeAction", s.session, actions[0].(map[string]any)["id"]).(map[string]any)
	files := change["files"].([]any)
	if file := files[0].(map[string]any); len(files) != 1 || file["uri"] != mainURI || strings.Contains(file["newContent"].(string), `"os"`) {
		t.Fatalf("organize imports = %v", change)
	}

	s.invoke("UpdateDocumentBuffer", s.session, docID, 4, lspMain)
	r.wait("lsp.diagnostics", "", problems(0))
	hover := s.invoke("Hover", s.session, docID, 6, 16).(map[string]any)
	if text, _ := hover["markdown"].(string); !strings.Contains(text, "greet says hello") {
		t.Fatalf("hover = %v", hover)
	}
	locations := func(kind string, column int) []map[string]any {
		t.Helper()
		var found []map[string]any
		for _, item := range s.invoke("Locations", s.session, docID, kind, 6, column).([]any) {
			found = append(found, item.(map[string]any))
		}
		return found
	}
	if local := locations("definition", 16); len(local) != 1 || local[0]["uri"] != URIScheme+id+"/home/dev/p31/greet.go" {
		t.Fatalf("definition = %v", local)
	}
	if refs := locations("references", 16); len(refs) < 1 {
		t.Fatalf("references = %v", refs)
	}
	library := locations("definition", 7)
	if len(library) != 1 || library[0]["external"] != true {
		t.Fatalf("fmt.Println = %v", library)
	}
	source := s.invoke("OpenExternalDocument", s.session, library[0]["path"]).(map[string]any)["document"].(map[string]any)
	if source["readOnly"] != true {
		t.Fatalf("library source = %v", source)
	}
	if disk := dockerExec(t, targetB, "cat ~/p31/main.go"); strings.TrimSpace(disk) != strings.TrimSpace(lspMain) {
		t.Fatalf("the file changed without a save: %q", disk)
	}

	// The connection drops: the desktop is told, and a new helper serves the same ids from the resent buffer.
	if _, err := m.Reconnect(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	r.wait("lsp.status", "", func(p map[string]any) bool { return p["state"] == "stopped" && p["language"] == "go" })
	s.invoke("UpdateDocumentBuffer", s.session, docID, 5, unsaved)
	s.invoke("StartAutomaticLanguageServer", s.session, settings)
	r.wait("lsp.diagnostics", "", problems(1))
	if again := s.invoke("Hover", s.session, source["id"], 1, 1).(map[string]any); again == nil {
		t.Fatal("the library source was not reopened")
	}
	if after := s.invoke("Completion", s.session, docID, 6, 5).(map[string]any); fmt.Sprint(after["version"]) != "5" {
		t.Fatalf("version after reconnect = %v", after["version"])
	}
}

// lspFixture opens a fresh Go project of target b, not trusted yet, and collects its events.
func lspFixture(t *testing.T, folder string) (*Manager, string, *shells, *runEvents) {
	t.Helper()
	key, helpers := fixture(t)
	if os.Getenv("ADOMNIA_REMOTE_SSH_FIXTURE_NET") != "1" {
		t.Skip("set ADOMNIA_REMOTE_SSH_FIXTURE_NET=1 to download on the fixture")
	}
	withoutDesktopGo(t)
	dockerExec(t, targetB, `rm -rf ~/`+folder+` && mkdir -p ~/`+folder+` && cd ~/`+folder+` && printf 'module `+folder+`\n\ngo 1.24\n' > go.mod &&
printf 'package main\n\nimport "fmt"\n\nfunc main() {\n\tfmt.Println(greet("x"))\n}\n' > main.go &&
printf 'package main\n\n// greet says hello.\nfunc greet(name string) string { return "hello " + name }\n' > greet.go`)
	m := trusted(t, key, helpers, targetB)
	m.Store = NewStore(t.TempDir())
	id := m.Statuses()[0].ConnectionID
	t.Cleanup(func() {
		m.Disconnect(id)
		waitNoHelper(t, targetB)
		dockerExec(t, targetB, "chmod -R u+w ~/go 2>/dev/null; rm -rf ~/"+folder+" ~/go ~/.cache/go-build ~/.cache/gopls ~/.adomnia-server/toolchains ~/.adomnia-server/tools")
	})
	s := openShells(t, m, "/home/dev/"+folder)
	r := &runEvents{t: t, events: make(chan map[string]any, 4096), output: map[string]string{}}
	m.emit = func(name string, payload any) {
		if event, ok := payload.(map[string]any); ok && name == "code-studio:event" {
			r.events <- event
		}
	}
	return m, id, s, r
}

const greetFile = "package main\n\n// greet says hello.\nfunc greet(name string) string { return \"hello \" + name }\n"

// LSP-01 and the P3 gate: rename across files on unsaved text, gopls killed on the server, network cut.
func TestFixtureLSP01RenameCrashAndNetworkCut(t *testing.T) {
	m, id, s, r := lspFixture(t, "p32")
	installGopls(t, s, r)
	settings := map[string]any{"hoverKind": "synopsis"}
	open := func(name string) (string, string) {
		opened := s.invoke("OpenDocument", s.session, name).(map[string]any)
		return opened["document"].(map[string]any)["id"].(string), opened["diskToken"].(string)
	}
	uri := func(name string) string { return URIScheme + id + "/home/dev/p32/" + name }
	mainID, mainToken := open("main.go")
	s.invoke("StartAutomaticLanguageServer", s.session, settings)

	// Rename: main.go is unsaved, greet.go is not even open. Nothing is written on the server.
	unsaved := lspMain + "\nfunc twice() string { return greet(greet(\"y\")) }\n"
	s.invoke("UpdateDocumentBuffer", s.session, mainID, 2, unsaved)
	if target := s.invoke("PrepareRename", s.session, mainID, 6, 16).(map[string]any); target["placeholder"] != "greet" || fmt.Sprint(target["version"]) != "2" {
		t.Fatalf("prepare rename = %v", target)
	}
	files := s.invoke("Rename", s.session, mainID, 6, 16, "salute").(map[string]any)["files"].([]any)
	if len(files) != 2 {
		t.Fatalf("rename = %v", files)
	}
	greet, main := files[0].(map[string]any), files[1].(map[string]any)
	if greet["uri"] != uri("greet.go") || main["uri"] != uri("main.go") || main["documentId"] != mainID || main["originalContent"] != unsaved {
		t.Fatalf("rename targets = %v", files)
	}
	renamedMain, renamedGreet := main["newContent"].(string), greet["newContent"].(string)
	if strings.Count(renamedMain, "salute(") != 3 || !strings.Contains(renamedGreet, "func salute(") {
		t.Fatalf("rename = %q %q", renamedMain, renamedGreet)
	}
	if disk := dockerExec(t, targetB, "cat ~/p32/main.go ~/p32/greet.go"); strings.Contains(disk, "salute") {
		t.Fatalf("rename wrote on the server: %q", disk)
	}
	greetID, greetToken := open("greet.go")
	s.invoke("UpdateDocumentBuffer", s.session, mainID, 3, renamedMain)
	s.invoke("UpdateDocumentBuffer", s.session, greetID, 2, renamedGreet)

	// A problem in one unsaved buffer that names a place in the other one.
	broken := renamedMain + "\nfunc salute() {}\n"
	s.invoke("UpdateDocumentBuffer", s.session, mainID, 4, broken)
	redeclared := func(p map[string]any) bool {
		list, _ := p["diagnostics"].([]any)
		return slices.ContainsFunc(list, func(item any) bool {
			related, _ := item.(map[string]any)["related"].([]any)
			return slices.ContainsFunc(related, func(place any) bool {
				other := place.(map[string]any)["location"].(map[string]any)["uri"]
				return p["uri"] != other && (other == uri("main.go") || other == uri("greet.go"))
			})
		})
	}
	r.wait("lsp.diagnostics", "", redeclared)

	// gopls killed: the old problems go, then come back from the unsaved text without any call.
	state := func(want string) func(map[string]any) bool {
		return func(p map[string]any) bool { return p["language"] == "go" && p["state"] == want }
	}
	killGopls := func() { dockerExec(t, targetB, "pkill -9 -x gopls") }
	killGopls()
	r.wait("lsp.status", "", state("starting"))
	r.wait("lsp.status", "", state("ready"))
	r.wait("lsp.diagnostics", "", redeclared)
	// The restart is bounded: the fourth crash in two minutes stops it, and Restart still works.
	for range 2 {
		killGopls()
		r.wait("lsp.status", "", state("starting"))
		r.wait("lsp.status", "", state("ready"))
	}
	killGopls()
	r.wait("lsp.status", "", state("crashed"))
	s.invoke("RestartLanguageServer", s.session, settings)
	r.wait("lsp.diagnostics", "", redeclared)

	// The connection is cut with unsaved text in both files, and greet.go changes on the server meanwhile.
	dockerExec(t, targetB, "pkill -9 -f '[a]domnia-remote'")
	r.wait("lsp.status", "", state("stopped"))
	if _, err := m.Invoke(t.Context(), "Rename", []any{s.session, mainID, 6, 16, "late"}); err == nil {
		t.Fatal("a rename was answered without a connection")
	}
	dockerExec(t, targetB, "echo '// external' >> ~/p32/greet.go")
	if _, err := m.Reconnect(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	s.invoke("UpdateDocumentBuffer", s.session, mainID, 5, broken)
	s.invoke("UpdateDocumentBuffer", s.session, greetID, 3, renamedGreet)
	s.invoke("StartAutomaticLanguageServer", s.session, settings)
	r.wait("lsp.diagnostics", "", redeclared)
	s.invoke("UpdateDocumentBuffer", s.session, mainID, 6, renamedMain)
	again := s.invoke("Rename", s.session, mainID, 6, 16, "hail").(map[string]any)["files"].([]any)
	if len(again) != 2 || again[0].(map[string]any)["documentId"] != greetID || again[0].(map[string]any)["originalContent"] != renamedGreet {
		t.Fatalf("rename after the cut = %v", again)
	}
	s.invoke("SaveDocument", s.session, mainID, renamedMain, mainToken, false)
	if _, err := m.Invoke(t.Context(), "SaveDocument", []any{s.session, greetID, renamedGreet, greetToken, false}); err == nil || !strings.Contains(err.Error(), "modified externally") {
		t.Fatalf("stale save after the cut: %v", err)
	}
	if disk := dockerExec(t, targetB, "cat ~/p32/greet.go"); disk != strings.TrimSpace(greetFile+"// external") {
		t.Fatalf("greet.go on the server = %q", disk)
	}
}

// installGo trusts the folder and installs Go on the server.
func installGo(t *testing.T, s *shells, r *runEvents) {
	t.Helper()
	s.invoke("SetToolAuthorization", s.session, true)
	releases := s.invoke("ListToolchainReleases", s.session).([]any)
	stable := slices.IndexFunc(releases, func(item any) bool { return item.(map[string]any)["stable"] == true })
	s.invoke("InstallToolchain", map[string]any{"sessionId": s.session, "version": releases[stable].(map[string]any)["version"], "confirmed": true, "activate": false})
	installed := r.wait("toolchain.install.progress", "", func(p map[string]any) bool { return p["status"] == "installed" || p["status"] == "failed" })
	if _, err := s.m.SetServerTool(t.Context(), s.session, "go", installed["goBinary"].(string)); err != nil {
		t.Fatal(err)
	}
}

// installGopls trusts the folder and installs Go, then gopls, on the server.
func installGopls(t *testing.T, s *shells, r *runEvents) {
	t.Helper()
	installGo(t, s, r)
	s.invoke("InstallGopls", s.session, true)
	for deadline := time.Now().Add(5 * time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		if runs := s.invoke("ListRuns", s.session).([]any); len(runs) > 0 && runs[0].(map[string]any)["status"] != "running" {
			break
		}
	}
	gopls := toolNamed(t, serverTools(t, s), "gopls")
	if !gopls.Available || !strings.HasPrefix(gopls.Binary, "/home/dev/.adomnia-server/tools/") {
		t.Fatalf("gopls = %+v", gopls)
	}
}
