package client

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh"
)

const isoRoot = "/home/dev/iso01"

// isoSite is one of the three projects of ISO-01, all named iso01 with the same files. Its marker is in
// everything it stores or prints, so a marker seen under another session is a leak.
type isoSite struct {
	marker  string
	session string
	docID   string
	invoke  func(method string, args ...any) (any, error)
	read    func(path string) string
	append  func(path, text string)
}

func (s *isoSite) must(t *testing.T, method string, args ...any) any {
	t.Helper()
	result, err := s.invoke(method, args...)
	if err != nil {
		t.Fatalf("%s %s: %v", s.marker, method, err)
	}
	return result
}

// isoEvents keeps every event of the desktop, whichever project it comes from.
type isoEvents struct {
	mu     sync.Mutex
	events []map[string]any
}

func (e *isoEvents) add(event map[string]any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, event)
}

// of returns the events of a session as text or, with others, those of every other session.
func (e *isoEvents) of(session string, others bool) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out strings.Builder
	for _, event := range e.events {
		if (event["sessionId"] == session) == others {
			continue
		}
		raw, _ := json.Marshal(event) // maps decoded from JSON always encode
		out.Write(raw)
		out.WriteByte('\n')
	}
	return out.String()
}

func isoFiles(marker string) map[string]string {
	return map[string]string{
		"go.mod":  "module iso01\n\ngo 1.24\n",
		"main.go": "package main\n\n// " + marker + "\nfunc main() {\n\tprintln()\n}\n",
	}
}

// isoMap gives a value of the local service the shape a remote answer has.
func isoMap(t *testing.T, value any) map[string]any {
	raw, err := json.Marshal(value)
	if err != nil {
		t.Error(err)
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Error(err)
	}
	return out
}

// isoLocal opens a project of this computer with the service the desktop uses for it.
func isoLocal(t *testing.T, events *isoEvents) *isoSite {
	t.Helper()
	root := filepath.Join(t.TempDir(), "iso01")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	site := &isoSite{marker: "marker-local"}
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	site.read = func(name string) string {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	site.append = func(name, text string) { write(name, site.read(name)+text+"\n") }
	for name, content := range isoFiles(site.marker) {
		write(name, content)
	}
	service := codestudio.NewService(&remotessh.MemoryStore{}, func(event codestudio.EventEnvelope) { events.add(isoMap(t, event)) })
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	site.session = string(session.ID)
	site.invoke = func(method string, args ...any) (any, error) {
		switch method {
		case "OpenDocument":
			result, err := service.OpenDocument(site.session, args[1].(string))
			return isoMap(t, result), err
		case "SetBreakpoints":
			line := args[2].([]any)[0].(map[string]any)["line"].(int)
			return service.SetBreakpoints(site.session, args[1].(string), []codestudio.Breakpoint{{Line: line}})
		case "ListBreakpoints":
			result, err := service.ListBreakpoints(site.session)
			return isoMap(t, map[string]any{"list": result})["list"], err
		}
		return nil, fmt.Errorf("unexpected %s", method)
	}
	return site
}

// isoRemote prepares and opens the project on a server. Git there has its own identity and credentials.
func isoRemote(t *testing.T, m *Manager, tg target, marker string) *isoSite {
	t.Helper()
	server := func(script string) string { t.Helper(); return dockerExec(t, tg, "cd "+isoRoot+" && "+script) }
	dockerExec(t, tg, "rm -rf "+isoRoot+" && mkdir "+isoRoot)
	for name, content := range isoFiles(marker) {
		server("printf %s " + quote(content) + " > " + name)
	}
	server("git init -q -b main && git config user.name " + marker + " && git config user.email dev@fixture && " +
		`git config credential.helper '!f() { echo username=dev; echo password=token-` + marker + `; }; f' && git add . && git commit -q -m seed`)
	site := &isoSite{marker: marker}
	site.read = func(name string) string { t.Helper(); return server("cat " + name) }
	site.append = func(name, text string) { t.Helper(); server("echo " + quote(text) + " >> " + name) }
	site.invoke = func(method string, args ...any) (any, error) { return m.Invoke(t.Context(), method, args) }
	for _, status := range m.Statuses() {
		if status.HostKey.Port != tg.profile.Port {
			continue
		}
		session, err := m.OpenFolder(t.Context(), status.ConnectionID, isoRoot)
		if err != nil {
			t.Fatal(err)
		}
		site.session = session["id"].(string)
	}
	site.must(t, "SetToolAuthorization", site.session, true)
	return site
}

// checkIsoBreakpoints expects the line that each site was given: its index plus 3.
func checkIsoBreakpoints(t *testing.T, sites []*isoSite) {
	t.Helper()
	for index, site := range sites {
		var got strings.Builder
		for _, item := range site.must(t, "ListBreakpoints", site.session).([]any) {
			file := item.(map[string]any)
			if file["sessionId"] != site.session {
				t.Fatalf("%s: breakpoints of session %v", site.marker, file["sessionId"])
			}
			for _, breakpoint := range file["breakpoints"].([]any) {
				fmt.Fprintf(&got, "%s:%v;", file["relativePath"], breakpoint.(map[string]any)["line"])
			}
		}
		if want := fmt.Sprintf("main.go:%d;", index+3); got.String() != want {
			t.Fatalf("%s breakpoints = %q, want %q", site.marker, got.String(), want)
		}
	}
}

// ISO-01: two servers and this computer, each with a project of the same name (the servers with the same path).
func TestFixtureISO01SameProjectOnTwoServersAndHere(t *testing.T) {
	key, helpers := fixture(t)
	// Secrets of the desktop: nothing may carry them to a server.
	t.Setenv("GH_TOKEN", "desktop-secret")
	t.Setenv("GIT_ASKPASS", "desktop-secret")
	events := &isoEvents{}
	m := trusted(t, key, helpers, targetA, targetB)
	m.Store = NewStore(t.TempDir())
	m.emit = func(name string, payload any) {
		if event, ok := payload.(map[string]any); ok && name == "code-studio:event" {
			events.add(event)
		}
	}
	t.Cleanup(func() {
		for _, status := range m.Statuses() {
			m.Disconnect(status.ConnectionID)
		}
		for _, tg := range []target{targetA, targetB} {
			waitNoHelper(t, tg)
			dockerExec(t, tg, "rm -rf "+isoRoot)
		}
	})
	a := isoRemote(t, m, targetA, "marker-alpha")
	b := isoRemote(t, m, targetB, "marker-beta")
	sites := []*isoSite{a, b, isoLocal(t, events)}
	s := &shells{t: t, m: m} // only for until

	checkIsoFiles(t, s, events, sites)
	checkIsoShellsAndCredentials(t, s, events, a, b)

	// Breakpoints: same file, another line in each project.
	for index, site := range sites {
		site.must(t, "SetBreakpoints", site.session, "main.go", []any{map[string]any{"line": index + 3}})
	}
	checkIsoBreakpoints(t, sites)

	// A reconnects: its new helper gets its own breakpoints back, the others do not notice.
	connection, _ := ConnectionOf(a.session)
	if _, err := m.Reconnect(t.Context(), connection); err != nil {
		t.Fatal(err)
	}
	checkIsoBreakpoints(t, sites)

	// A goes away: B and the local project keep working.
	m.Disconnect(connection)
	if _, err := a.invoke("OpenDocument", a.session, "main.go"); err == nil {
		t.Fatal("a closed connection answered")
	}
	for _, site := range sites[1:] {
		site.must(t, "OpenDocument", site.session, "main.go")
	}

	// Nothing of a project was ever reported under another one.
	for _, site := range sites {
		if leaked := events.of(site.session, true); strings.Contains(leaked, site.marker) {
			t.Fatalf("%s in the events of another session:\n%s", site.marker, leaked)
		}
	}
}

func checkIsoFiles(t *testing.T, s *shells, events *isoEvents, sites []*isoSite) {
	t.Helper()
	owner, tokens := map[string]string{}, map[string]string{}
	for _, site := range sites {
		result := site.must(t, "OpenDocument", site.session, "main.go").(map[string]any)
		document := result["document"].(map[string]any)
		site.docID, tokens[site.marker] = document["id"].(string), result["diskToken"].(string)
		if !strings.Contains(result["content"].(string), site.marker) || document["sessionId"] != site.session {
			t.Fatalf("%s opened %v", site.marker, result)
		}
		for _, id := range []string{site.docID, document["uri"].(string)} {
			if other := owner[id]; other != "" {
				t.Fatalf("%s and %s share %q", site.marker, other, id)
			}
			owner[id] = site.marker
		}
	}
	// A save on A reaches only A, and a document of B cannot be saved through A.
	a, b := sites[0], sites[1]
	a.must(t, "SaveDocument", a.session, a.docID, "package main\n\n// marker-alpha saved\n", tokens[a.marker], false)
	if _, err := a.invoke("SaveDocument", a.session, b.docID, "lost", tokens[b.marker], true); err == nil {
		t.Fatal("a document of B was saved through A")
	}
	for index, site := range sites {
		if got := site.read("main.go"); strings.Contains(got, "saved") != (index == 0) || !strings.Contains(got, site.marker) {
			t.Fatalf("%s after a save on A: %q", site.marker, got)
		}
	}
	// A file that changes on one disk is reported to that project only.
	for index, site := range sites {
		name := fmt.Sprintf("external%d.txt", index)
		if index == 2 {
			name = "go.mod" // the local helper appends to a file that exists
		}
		site.append(name, "changed")
		s.until("change of "+site.marker, func() bool { return strings.Contains(events.of(site.session, false), name) })
		if index < 2 && strings.Contains(events.of(site.session, true), name) {
			t.Fatalf("%s of %s reported to another project", name, site.marker)
		}
	}
}

func checkIsoShellsAndCredentials(t *testing.T, s *shells, events *isoEvents, a, b *isoSite) {
	t.Helper()
	terminals := map[string]*isoSite{}
	for _, site := range []*isoSite{a, b} {
		opened := site.must(t, "OpenTerminal", map[string]any{"sessionId": site.session, "name": "", "workingDirectory": "", "columns": 200, "rows": 30})
		terminals[opened.(map[string]any)["id"].(string)] = site
	}
	if len(terminals) != 2 {
		t.Fatal("two servers share a terminal id")
	}
	for id, site := range terminals {
		site.must(t, "WriteTerminal", id, `printf 'protocol=https\nhost=git.test\n\n' | git credential fill; echo "desktop=[$GH_TOKEN$GIT_ASKPASS]"`+"\r")
	}
	for _, site := range terminals {
		s.until("credentials of "+site.marker, func() bool {
			out := events.of(site.session, false)
			return strings.Contains(out, "password=token-"+site.marker) && strings.Contains(out, "desktop=[]")
		})
	}
	// A commit made from the desktop has the identity of its server, and only that repository gets it.
	a.must(t, "VCSCommitFiles", a.session, "from the desktop", []string{"main.go"})
	if got := dockerExec(t, targetA, "git -C "+isoRoot+" log -1 --format='%an %s'"); got != "marker-alpha from the desktop" {
		t.Fatalf("commit on A = %q", got)
	}
	if got := dockerExec(t, targetB, "git -C "+isoRoot+" log --format='%an %s'"); got != "marker-beta seed" {
		t.Fatalf("commits on B = %q", got)
	}
}
