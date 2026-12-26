package client

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSSHLanguagesRestoreBreakpointsKeepsValidEntriesAfterOneFailure(t *testing.T) {
	t.Setenv("PATH", os.Getenv("PATH")) // the in-process helper adopts the PATH of a login shell: undo it
	manager, _ := localHelper(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	session := openSSHLanguagesTrustedSession(t, manager, root)
	session.breakpoints = savedBreakpoints{
		Files: map[string]any{
			"main.go":       []any{map[string]any{"line": 3}},
			"../outside.go": []any{map[string]any{"line": 4}},
		},
		Functions: map[string]any{
			"functions":   []any{map[string]any{"name": "main"}},
			"stopOnPanic": true,
		},
		Exceptions: map[string]any{"filters": []any{"raised"}},
	}

	manager.restoreBreakpoints(t.Context(), "conn", session)

	logs := manager.Logs("conn")
	if !strings.Contains(logs, "breakpoints of ../outside.go not restored") {
		t.Fatalf("invalid path failure was not logged: %q", logs)
	}
	if strings.Contains(logs, "breakpoints of main.go not restored") {
		t.Fatalf("valid path was not restored: %q", logs)
	}
	files, err := manager.call(t.Context(), "conn", "ListBreakpoints", session.remoteID)
	if err != nil || !strings.Contains(string(files), "main.go") || !strings.Contains(string(files), `"line":3`) {
		t.Fatalf("file breakpoints = %s, %v", files, err)
	}
	functions, err := manager.call(t.Context(), "conn", "ListFunctionBreakpoints", session.remoteID)
	if err != nil || !strings.Contains(string(functions), `"name":"main"`) || !strings.Contains(string(functions), `"stopOnPanic":true`) {
		t.Fatalf("function breakpoints = %s, %v", functions, err)
	}
	exceptions, err := manager.call(t.Context(), "conn", "ListExceptionBreakpoints", session.remoteID)
	if err != nil || !strings.Contains(string(exceptions), "raised") {
		t.Fatalf("exception breakpoints = %s, %v", exceptions, err)
	}
}
