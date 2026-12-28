package mcpsetup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var server = []string{`C:\Program Files\adOmnia\adomnia.exe`, "mcp"}

func newTestSetup(t *testing.T, kind format, content string) (*Setup, client, string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "client", "config")
	if content != "" {
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	item := client{id: "test", name: "Test", file: func() (string, error) { return file, nil }, installed: func() bool { return true }, format: kind}
	setup := New(func() (string, error) { return server[0], nil }, t.TempDir(), true)
	setup.clients = []client{item}
	return setup, item, file
}

func read(t *testing.T, file string) string {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestConfigureIsRepeatableAndRestores(t *testing.T) {
	standard := jsonFormat{containers: [][]string{{"mcpServers"}}, entry: standardEntry}
	openCode := jsonFormat{containers: [][]string{{"mcp", "servers"}, {"mcp"}}, entry: openCodeEntry}
	for name, test := range map[string]struct {
		format   format
		content  string
		restored string // empty: the same as content
	}{
		"json with other servers": {standard, "{\n\t\"big\": 12345678901234567890,\n\t\"mcpServers\": {\n\t\t\"rea\": {\"command\": \"node\",   \"args\": []}\n\t},\n\t\"z\": 1.0\n}\n", ""},
		"json without servers":    {standard, "{\n  \"theme\": \"dark\"\n}\n", "{\n  \"theme\": \"dark\",\n  \"mcpServers\": {}\n}\n"},
		"json old entry":          {standard, `{"mcpServers":{"adomnia":{"command":"old.exe","args":["mcp"],"env":{"A":"1"}},"rea":{"command":"node"}}}`, ""},
		"json other name":         {standard, "{\n  \"mcpServers\": {\n    \"toolbox\": {\"command\": \"D:\\\\old\\\\adomnia.exe\", \"args\": [\"mcp\", \"--write\"]}\n  }\n}", ""},
		"no file":                 {standard, "", "{\n  \"mcpServers\": {}\n}\n"},
		"opencode nested":         {openCode, "{\n  \"mcp\": {\n    \"rea\": {\"type\": \"local\"},\n    \"servers\": {\n      \"ocs\": {\"type\": \"local\"}\n    }\n  }\n}", ""},
		"toml":                    {tomlFormat{}, "model = \"x\"\r\n\r\n[mcp_servers.rea]\r\ncommand = \"node\"\r\nargs = [\r\n  \"[a]\",\r\n  \"b\"\r\n]\r\n\r\n[mcp_servers.rea.env]\r\nK = \"v\"\r\n\r\n", ""},
		"toml old entry":          {tomlFormat{}, "[mcp_servers.adomnia]\ncommand = \"C:\\\\old\\\\adomnia.exe\"\nargs = [\n  \"mcp\",\n]\nstartup_timeout_sec = 40\n\n[mcp_servers.adomnia.env]\nK = \"v\"\n\n[other]\na = 1\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			setup, item, file := newTestSetup(t, test.format, test.content)
			if _, err := setup.configure(item, server); err != nil {
				t.Fatal(err)
			}
			first := read(t, file)
			if _, err := setup.configure(item, server); err != nil {
				t.Fatal(err)
			}
			if again := read(t, file); again != first {
				t.Fatalf("the second run changed the file:\n%s\n---\n%s", first, again)
			}
			servers, err := item.format.list([]byte(first))
			if err != nil {
				t.Fatal(err)
			}
			current, others := find(servers)
			if len(others) != 0 || strings.Join(current.command, " ") != strings.Join(server, " ") {
				t.Fatalf("entry %+v, others %v\n%s", current, others, first)
			}
			before, err := item.format.list([]byte(test.content))
			if err != nil {
				t.Fatal(err)
			}
			for _, old := range before {
				if !old.runsAdomnia() && !strings.Contains(first, old.text) {
					t.Fatalf("server %s changed:\n%s", old.name, first)
				}
			}
			if strings.Contains(test.content, "startup_timeout_sec") && (!strings.Contains(first, "startup_timeout_sec = 40") || !strings.Contains(first, "[mcp_servers.adomnia.env]")) {
				t.Fatalf("the user's settings were lost:\n%s", first)
			}
			if err := setup.Restore("test"); err != nil {
				t.Fatal(err)
			}
			want := test.restored
			if want == "" {
				want = test.content
			}
			if got := read(t, file); got != want {
				t.Fatalf("restored:\n%q\nwant:\n%q", got, want)
			}
		})
	}
}

func TestFilesAdomniaCannotEditStayAsTheyAre(t *testing.T) {
	for name, test := range map[string]struct {
		format  format
		content string
	}{
		"comments":        {jsonFormat{containers: [][]string{{"servers"}}, entry: standardEntry}, "{\n  // mine\n  \"servers\": {}\n}"},
		"not an object":   {jsonFormat{containers: [][]string{{"servers"}}, entry: standardEntry}, `{"servers": []}`},
		"array":           {jsonFormat{containers: [][]string{{"servers"}}, entry: standardEntry}, `[{}]`},
		"inline toml":     {tomlFormat{}, "mcp_servers = { rea = { command = \"node\" } }\n"},
		"dotted toml key": {tomlFormat{}, "mcp_servers.rea.command = \"node\"\n"},
	} {
		t.Run(name, func(t *testing.T) {
			setup, item, file := newTestSetup(t, test.format, test.content)
			if _, err := setup.configure(item, server); err == nil {
				t.Fatal("expected an error")
			}
			if got := read(t, file); got != test.content {
				t.Fatalf("the file changed: %s", got)
			}
		})
	}
}

func TestRestoreKeepsLaterEdits(t *testing.T) {
	setup, item, file := newTestSetup(t, jsonFormat{containers: [][]string{{"mcpServers"}}, entry: plainEntry}, "{\n  \"mcpServers\": {\n    \"rea\": {}\n  }\n}")
	if _, err := setup.configure(item, server); err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(read(t, file), `"rea": {}`, `"rea": {"command": "node"}`, 1)
	if err := os.WriteFile(file, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := setup.Restore("test"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, file); strings.Contains(got, "adomnia") || !strings.Contains(got, `{"command": "node"}`) {
		t.Fatalf("restored: %s", got)
	}
}

func TestFirstRunIsAskedUntilAnswered(t *testing.T) {
	setup, _, _ := newTestSetup(t, tomlFormat{}, "")
	if !setup.FirstRun() {
		t.Fatal("a new installation must be asked")
	}
	if err := setup.Answered(); err != nil {
		t.Fatal(err)
	}
	if setup.FirstRun() || setup.Answered() != nil {
		t.Fatal("answered once is enough")
	}
}

func TestCheckStopsAtTheFailedPhase(t *testing.T) {
	var phases []string
	check([]string{filepath.Join(t.TempDir(), "missing.exe"), "mcp"}, func(id, _ string, err error) bool {
		if err != nil {
			id += " failed"
		}
		phases = append(phases, id)
		return err == nil
	})
	if strings.Join(phases, ",") != "connect failed" {
		t.Fatalf("phases %v", phases)
	}
}
