package mcpsetup

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// format.go

func TestFindReportsDuplicateAdomniaEntries(t *testing.T) {
	servers := []entry{
		{name: "adomnia", command: []string{"adomnia", "mcp"}},
		{name: "adomnia", command: []string{"adomnia", "mcp", "--write"}},
		{name: "toolbox", command: []string{`D:\old\adomnia.exe`, "mcp"}},
		{name: "rea", command: []string{"node"}},
	}
	current, others := find(servers)
	// The canonical name wins over the first match; further adOmnia entries are reported.
	if current.name != "adomnia" || !slices.Equal(current.command, []string{"adomnia", "mcp", "--write"}) {
		t.Fatalf("current = %+v", current)
	}
	if !slices.Equal(others, []string{"adomnia", "toolbox"}) {
		t.Fatalf("others = %v", others)
	}
}

func TestMembersRejectsMalformedObjects(t *testing.T) {
	t.Run("not an object", func(t *testing.T) {
		data := []byte("[]")
		found, err := members(data, span{0, len(data)})
		// "an object was expected" is this package's own error, stable to assert.
		if err == nil || !strings.Contains(err.Error(), "an object was expected") || found != nil {
			t.Fatalf("members([]) = %v, %v", found, err)
		}
	})
	// The remaining cases assert behavior only: jsontext's error wording is
	// library-owned and can change between Go releases.
	for name, data := range map[string]string{
		"empty":             "",
		"open brace":        "{",
		"key without value": `{"a":`,
	} {
		t.Run(name, func(t *testing.T) {
			b := []byte(data)
			found, err := members(b, span{0, len(b)})
			if err == nil || found != nil {
				t.Fatalf("members(%q) = %v, %v; want an error and no members", data, found, err)
			}
		})
	}
}

func TestLookupPropagatesMembersErrors(t *testing.T) {
	data := []byte(`{"a":`)
	if _, found, err := lookup(data, span{0, len(data)}, []string{"a"}); err == nil || found {
		t.Fatalf("lookup on truncated input = found %v, err %v; want an error", found, err)
	}
}

func TestJsonCommandReadsBothShapes(t *testing.T) {
	if got := jsonCommand("{"); got != nil {
		t.Fatalf("jsonCommand on invalid JSON = %v, want nil", got)
	}
	if got := jsonCommand(`{"command": "node", "args": ["a"]}`); !slices.Equal(got, []string{"node", "a"}) {
		t.Fatalf("command+args shape = %v", got)
	}
	if got := jsonCommand(`{"command": ["node", "a"]}`); !slices.Equal(got, []string{"node", "a"}) {
		t.Fatalf("command list shape = %v", got)
	}
}

func TestBuildRejectsInvalidPreviousEntry(t *testing.T) {
	f := jsonFormat{containers: [][]string{{"mcpServers"}}, entry: standardEntry}
	if _, err := f.build("adomnia", "{bad", []string{"adomnia", "mcp"}); err == nil {
		t.Fatal("expected an error for an invalid previous entry")
	}
}

func TestPutJsonBranches(t *testing.T) {
	standard := jsonFormat{containers: [][]string{{"mcpServers"}}, entry: standardEntry}
	nested := jsonFormat{containers: [][]string{{"mcp", "servers"}}, entry: openCodeEntry}

	t.Run("invalid document", func(t *testing.T) {
		if _, err := standard.put([]byte("not json"), "adomnia", "{}"); err == nil {
			t.Fatal("expected a document error")
		}
	})
	t.Run("remove from a missing container keeps the file", func(t *testing.T) {
		data := []byte(`{"other": 1}`)
		got, err := standard.put(data, "adomnia", "")
		if err != nil || string(got) != string(data) {
			t.Fatalf("put = %q, %v; want the file unchanged", got, err)
		}
	})
	t.Run("container with several keys is refused", func(t *testing.T) {
		_, err := nested.put([]byte(`{}`), "adomnia", "{}")
		if err == nil || !strings.Contains(err.Error(), "not where adOmnia expects") {
			t.Fatalf("expected the container error, got %v", err)
		}
	})
	t.Run("remove a missing entry keeps the file", func(t *testing.T) {
		data := []byte(`{"mcpServers":{"rea":{}}}`)
		got, err := standard.put(data, "adomnia", "")
		if err != nil || string(got) != string(data) {
			t.Fatalf("put = %q, %v; want the file unchanged", got, err)
		}
	})
	t.Run("remove the first of several entries", func(t *testing.T) {
		got, err := standard.put([]byte(`{"mcpServers":{"adomnia":{"command":"x"},"rea":{}}}`), "adomnia", "")
		if err != nil {
			t.Fatal(err)
		}
		servers, err := standard.list(got)
		if err != nil {
			t.Fatal(err)
		}
		if len(servers) != 1 || servers[0].name != "rea" {
			t.Fatalf("after removal: %v", servers)
		}
	})
}

func TestQuoteFallsBackOnInvalidUTF8(t *testing.T) {
	if got := quote(string([]byte{0xff, 0xfe})); got != `""` {
		t.Fatalf("quote on invalid UTF-8 = %q, want %q", got, `""`)
	}
	if got := quote("adomnia"); got != `"adomnia"` {
		t.Fatalf("quote = %q", got)
	}
}

// clients.go

// fakeHome points both platform home variables at dir: os.UserHomeDir reads
// USERPROFILE on Windows and HOME on Linux.
func fakeHome(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}

func TestClaudeCodeFileEnvOverride(t *testing.T) {
	t.Run("CLAUDE_CONFIG_DIR wins", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("CLAUDE_CONFIG_DIR", dir)
		got, err := claudeCodeFile()
		if err != nil || got != filepath.Join(dir, ".claude.json") {
			t.Fatalf("claudeCodeFile = %q, %v", got, err)
		}
	})
	t.Run("home fallback", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("CLAUDE_CONFIG_DIR", "")
		fakeHome(t, home)
		got, err := claudeCodeFile()
		if err != nil || got != filepath.Join(home, ".claude.json") {
			t.Fatalf("claudeCodeFile = %q, %v", got, err)
		}
	})
}

func TestCodexFileEnvOverride(t *testing.T) {
	t.Run("CODEX_HOME wins", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("CODEX_HOME", dir)
		got, err := codexFile()
		if err != nil || got != filepath.Join(dir, "config.toml") {
			t.Fatalf("codexFile = %q, %v", got, err)
		}
	})
	t.Run("home fallback", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("CODEX_HOME", "")
		fakeHome(t, home)
		got, err := codexFile()
		if err != nil || got != filepath.Join(home, ".codex", "config.toml") {
			t.Fatalf("codexFile = %q, %v", got, err)
		}
	})
}

func TestOpenCodeFileCandidates(t *testing.T) {
	write := func(t *testing.T, path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("jsonc when the plain file is missing", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", dir)
		write(t, filepath.Join(dir, "opencode", "opencode.jsonc"))
		got, err := openCodeFile()
		if err != nil || got != filepath.Join(dir, "opencode", "opencode.jsonc") {
			t.Fatalf("openCodeFile = %q, %v", got, err)
		}
	})
	t.Run("plain when both exist", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", dir)
		write(t, filepath.Join(dir, "opencode", "opencode.json"))
		write(t, filepath.Join(dir, "opencode", "opencode.jsonc"))
		got, err := openCodeFile()
		if err != nil || got != filepath.Join(dir, "opencode", "opencode.json") {
			t.Fatalf("openCodeFile = %q, %v", got, err)
		}
	})
	t.Run("plain when neither exists", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", dir)
		got, err := openCodeFile()
		if err != nil || got != filepath.Join(dir, "opencode", "opencode.json") {
			t.Fatalf("openCodeFile = %q, %v", got, err)
		}
	})
	t.Run("home config fallback", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", "")
		fakeHome(t, home)
		got, err := openCodeFile()
		if err != nil || got != filepath.Join(home, ".config", "opencode", "opencode.json") {
			t.Fatalf("openCodeFile = %q, %v", got, err)
		}
	})
	t.Run("unresolvable home is an error", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", "")
		t.Setenv("HOME", "")
		t.Setenv("USERPROFILE", "")
		if _, err := openCodeFile(); err == nil {
			t.Fatal("expected an error when the home folder is unknown")
		}
	})
}

func TestHomeAndConfigFileJoin(t *testing.T) {
	home := t.TempDir()
	fakeHome(t, home)
	got, err := homeFile("a", "b")()
	if err != nil || got != filepath.Join(home, "a", "b") {
		t.Fatalf("homeFile = %q, %v", got, err)
	}
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config) // Linux
	t.Setenv("AppData", config)         // Windows
	got, err = configFile("a", "b")()
	if err != nil || !strings.HasSuffix(got, filepath.Join("a", "b")) {
		t.Fatalf("configFile = %q, %v", got, err)
	}
}

func TestFolderExists(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		folder func() (string, error)
		want   bool
	}{
		"existing directory": {func() (string, error) { return dir, nil }, true},
		"missing path":       {func() (string, error) { return filepath.Join(dir, "nope"), nil }, false},
		"plain file":         {func() (string, error) { return file, nil }, false},
		"folder error":       {func() (string, error) { return "", errors.New("boom") }, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := folderExists(test.folder)(); got != test.want {
				t.Fatalf("folderExists = %v, want %v", got, test.want)
			}
		})
	}
}

func TestAgentInstalledUnknownID(t *testing.T) {
	before := os.Getenv("PATH")
	t.Cleanup(func() { _ = os.Setenv("PATH", before) }) // RefreshPath may merge system folders into PATH
	if agentInstalled("adomnia-test-no-such-agent")() {
		t.Fatal("an unknown agent id must not report as installed")
	}
}

// toml.go

func TestTomlMultilineStringsHideFakeHeaders(t *testing.T) {
	data := []byte("[mcp_servers.rea]\n" +
		"command = \"\"\"\n" +
		"[mcp_servers.fake]\n" +
		"\"\"\"\n" +
		"args = [\"node\"]\n" +
		"\n" +
		"[mcp_servers.real]\n" +
		"command = \"node2\"\n")
	servers, err := tomlFormat{}.list(data)
	if err != nil {
		t.Fatal(err)
	}
	// The header inside the multiline string is content, not a table; the real
	// table after the string closes is still found.
	if len(servers) != 2 || servers[0].name != "rea" || servers[1].name != "real" {
		t.Fatalf("servers = %v", servers)
	}
	if !slices.Equal(servers[1].command, []string{"node2"}) {
		t.Fatalf("real entry command = %v", servers[1].command)
	}
}

func TestTomlBuildQuotingEdges(t *testing.T) {
	t.Run("names outside the plain charset are quoted", func(t *testing.T) {
		text, err := tomlFormat{}.build("my server", "", []string{"adomnia", "mcp"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(text, "[mcp_servers.'my server']") {
			t.Fatalf("build = %q", text)
		}
	})
	t.Run("words with control characters are refused", func(t *testing.T) {
		_, err := tomlFormat{}.build("adomnia", "", []string{"a\tb", "mcp"})
		if err == nil || !strings.Contains(err.Error(), "cannot be written") {
			t.Fatalf("expected the path error, got %v", err)
		}
	})
}

func TestTomlQuoteEscapes(t *testing.T) {
	if got := tomlQuote("plain"); got != "'plain'" {
		t.Fatalf("tomlQuote(plain) = %q", got)
	}
	if got := tomlQuote("it's"); got != `"it's"` {
		t.Fatalf("tomlQuote(it's) = %q", got)
	}
	if got := tomlQuote(`a\b"c'd`); got != `"a\\b\"c'd"` {
		t.Fatalf("tomlQuote with backslash and quote = %q", got)
	}
}

func TestTomlPutBranches(t *testing.T) {
	text := "[mcp_servers.new]\ncommand = 'x'\n"
	t.Run("inline servers are refused", func(t *testing.T) {
		tf := tomlFormat{}
		if _, err := tf.put([]byte("mcp_servers = {}\n"), "new", text); err == nil {
			t.Fatal("expected the inline-servers error")
		}
	})
	t.Run("removing a missing table keeps the file", func(t *testing.T) {
		data := []byte("[mcp_servers.rea]\ncommand = 'node'\n")
		got, err := tomlFormat{}.put(data, "missing", "")
		if err != nil || string(got) != string(data) {
			t.Fatalf("put = %q, %v; want the file unchanged", got, err)
		}
	})
	for name, data := range map[string]string{
		"no trailing newline": "[other]\na = 1",
		"single trailing LF":  "[other]\na = 1\n",
		"already spaced":      "[other]\na = 1\n\n",
		"crlf line endings":   "[other]\r\na = 1\r\n",
		"empty file":          "",
	} {
		t.Run("append to "+name, func(t *testing.T) {
			got, err := tomlFormat{}.put([]byte(data), "new", text)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasSuffix(string(got), text) {
				t.Fatalf("put = %q, want it to end with the new table", got)
			}
			if data != "" && !strings.Contains(string(got), "\n\n[mcp_servers.new]") {
				t.Fatalf("put = %q, want a blank line before the new table", got)
			}
		})
	}
}
