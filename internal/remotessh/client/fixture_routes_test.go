package client

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/devcontext"
)

// P6.7: the routes of a Spring and of a FastAPI project on the server are entities of the Developer Context,
// also after a change and in the helper of a new connection, and a request through the forwarded port reaches them.
func TestFixtureRoutesOfRemoteProjects(t *testing.T) {
	key, helpers := fixture(t)
	if os.Getenv("ADOMNIA_REMOTE_SSH_FIXTURE_LANGS") != "1" {
		t.Skip("set ADOMNIA_REMOTE_SSH_FIXTURE_LANGS=1 with wails3 task remote-ssh:fixture-langs up")
	}
	for _, app := range []struct {
		name, runs, file, says string
		port                   int
	}{
		{"springapp", "spring-boot:run", "src/main/java/com/example/HelloApplication.java", "spring says hello remote", 8081},
		{"fastapiapp", "", "main.py", `{"message":"fastapi says hello remote"}`, 8000},
	} {
		t.Run(app.name, func(t *testing.T) {
			m := trusted(t, key, helpers, targetLangs)
			m.Store = NewStore(t.TempDir())
			id := m.Statuses()[0].ConnectionID
			t.Cleanup(func() { m.Disconnect(id) })
			s := openShells(t, m, "/home/dev/"+app.name)
			r := &runEvents{t: t, events: make(chan map[string]any, 16384), output: map[string]string{}, limit: 2 * time.Minute}
			m.emit = func(name string, payload any) {
				if event, ok := payload.(map[string]any); ok && name == "code-studio:event" {
					r.events <- event
				}
			}
			route := func(path string) bool {
				t.Helper()
				snapshot, err := Call[devcontext.Snapshot](m, "DevContextSnapshot", s.session, []any{}, false)
				if err != nil {
					t.Fatal(err)
				}
				if snapshot.SessionID != s.session {
					t.Fatalf("snapshot of %q", snapshot.SessionID)
				}
				for _, entity := range snapshot.Entities {
					if entity.Kind == "route" && entity.Attrs["method"] == "GET" && entity.Attrs["path"] == path {
						return entity.Attrs["declFile"] == app.file || entity.Sources[0].File == app.file
					}
				}
				return false
			}
			if !route("/hello/{name}") {
				t.Fatal("no route entity")
			}
			// A change on the server is seen by the check the desktop makes after a save.
			dockerExec(t, targetLangs, "sed -i 's|/hello/{name}|/hi/{name}|' ~/"+app.name+"/"+app.file)
			if changed, err := Call[bool](m, "DevContextStale", s.session); err != nil || !changed || !route("/hi/{name}") {
				t.Fatalf("change not seen: %v %v", changed, err)
			}
			dockerExec(t, targetLangs, "git -C ~/"+app.name+" checkout -q .")
			if _, err := m.Reconnect(t.Context(), id); err != nil {
				t.Fatal(err)
			}
			if changed, err := Call[bool](m, "DevContextStale", s.session); err != nil || !changed || !route("/hello/{name}") {
				t.Fatalf("after reconnect: %v %v", changed, err)
			}

			s.invoke("SetToolAuthorization", s.session, true)
			run := startSuggested(t, s, app.runs)
			tunnel := mustOpenTunnel(t, m, s.session, app.port)
			if m.LocalPort(s.session, app.port) != tunnel.LocalPort {
				t.Fatal("the live session would not find the tunnel")
			}
			body, client := "", http.Client{Timeout: 5 * time.Second}
			for deadline := time.Now().Add(2 * time.Minute); body == "" && time.Now().Before(deadline); time.Sleep(300 * time.Millisecond) {
				if response, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/hello/remote", tunnel.LocalPort)); err == nil {
					raw, _ := io.ReadAll(response.Body)
					_ = response.Body.Close()
					body = strings.TrimSpace(string(raw))
				}
			}
			s.invoke("StopRun", run)
			r.wait("run.finished", run, nil)
			if body != app.says {
				t.Fatalf("answer = %q, output %q", body, r.output[run])
			}
		})
	}
}
