package codestudio

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCSB2ProcessListParsesWindowsAndUnixOutput(t *testing.T) {
	dir := t.TempDir()
	csvLines := strings.Join([]string{
		`"chrome.exe","4242","Console","1","10 K"`,
		`"badpid","abc","Console","1","1 K"`,
		`"srv.exe","7","Services","0","1 K"`,
	}, "\n")
	writeFakeScript(t, dir, "tasklist",
		strings.Join([]string{
			`@echo "chrome.exe","4242","Console","1","10 K"`,
			`@echo "badpid","abc","Console","1","1 K"`,
			`@echo "srv.exe","7","Services","0","1 K"`,
		}, "\n"),
		"cat <<'CSB2EOF'\n"+csvLines+"\nCSB2EOF\n")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	processes, err := listWindowsProcesses(context.Background())
	if err != nil {
		t.Fatalf("listWindowsProcesses: %v", err)
	}
	if len(processes) != 2 {
		t.Fatalf("processes = %+v", processes)
	}
	if processes[0].PID != 4242 || processes[0].Name != "chrome.exe" || processes[1].PID != 7 || processes[1].Name != "srv.exe" {
		t.Fatalf("unexpected processes: %+v", processes)
	}

	shortDir := t.TempDir()
	writeFakeScript(t, shortDir, "tasklist", `@echo "short"`, "printf '%s\\n' '\"short\"'\n")
	t.Setenv("PATH", shortDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	short, err := listWindowsProcesses(context.Background())
	if err != nil || len(short) != 0 {
		t.Fatalf("short records = %+v %v", short, err)
	}

	psDir := t.TempDir()
	psLines := strings.Join([]string{
		"123 /usr/bin/foo --arg bar",
		"4545 foo",
		"bad name",
		"123",
		"",
	}, "\n")
	writeFakeScript(t, psDir, "ps",
		strings.Join([]string{
			`@echo 123 /usr/bin/foo --arg bar`,
			`@echo 4545 foo`,
			`@echo bad name`,
			`@echo 123`,
		}, "\n"),
		"cat <<'CSB2EOF'\n"+psLines+"\nCSB2EOF\n")
	t.Setenv("PATH", psDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	unix, err := listUnixProcesses(context.Background())
	if err != nil {
		t.Fatalf("listUnixProcesses: %v", err)
	}
	if len(unix) != 2 {
		t.Fatalf("unix processes = %+v", unix)
	}
	if unix[0].PID != 123 || unix[0].Name != "foo" || unix[0].Command != "--arg bar" {
		t.Fatalf("unexpected first unix process: %+v", unix[0])
	}
	if unix[1].PID != 4545 || unix[1].Name != "foo" || unix[1].Command != "" {
		t.Fatalf("unexpected second unix process: %+v", unix[1])
	}
}

func TestCSB2ProcessListErrorsAndCap(t *testing.T) {
	empty := t.TempDir()
	t.Setenv("PATH", empty)
	if _, err := listWindowsProcesses(context.Background()); err == nil {
		t.Fatal("listWindowsProcesses should fail without tasklist")
	}
	if _, err := listUnixProcesses(context.Background()); err == nil {
		t.Fatal("listUnixProcesses should fail without ps")
	}
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if _, err := service.ListProcesses(); err == nil {
		t.Fatal("ListProcesses should fail when the process tool fails")
	}

	dir := t.TempDir()
	writeFakeScript(t, dir, "tasklist",
		`for /L %%i in (1,1,2005) do @echo "p%%i.exe","%%i","Console","1","1 K"`,
		`i=1; while [ $i -le 2005 ]; do echo "$i p$i"; i=$((i+1)); done`)
	writeFakeScript(t, dir, "ps",
		`for /L %%i in (1,1,2005) do @echo %%i p%%i`,
		`i=1; while [ $i -le 2005 ]; do echo "$i p$i"; i=$((i+1)); done`)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	processes, err := service.ListProcesses()
	if err != nil {
		t.Fatalf("ListProcesses capped: %v", err)
	}
	if len(processes) != maxListedProcesses {
		t.Fatalf("expected cap %d, got %d", maxListedProcesses, len(processes))
	}
	if processes[0].PID != 2005 {
		t.Fatalf("expected descending pids, first = %+v", processes[0])
	}
}

func TestCSB2ProcessListMalformedCSVAndScriptFailure(t *testing.T) {
	dir := t.TempDir()
	writeFakeScript(t, dir, "tasklist",
		`@echo "unterminated`,
		"printf '%s\\n' '\"unterminated'\n")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if _, err := listWindowsProcesses(context.Background()); err == nil {
		t.Fatal("malformed CSV should be rejected")
	}

	failDir := t.TempDir()
	writeFakeScript(t, failDir, "tasklist", "exit /b 1\n", "exit 1\n")
	writeFakeScript(t, failDir, "ps", "exit /b 1\n", "exit 1\n")
	t.Setenv("PATH", failDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if _, err := listWindowsProcesses(context.Background()); err == nil {
		t.Fatal("failing tasklist should error")
	}
	if _, err := listUnixProcesses(context.Background()); err == nil {
		t.Fatal("failing ps should error")
	}
}

func TestCSB2QuickOpenDeltaBranches(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, []string{"a.go"})
	manager := NewDocumentManager()
	project := Project{RealPath: root}

	// Overflow invalidates the cached index.
	if _, err := manager.QuickOpen(project, "", 10); err != nil {
		t.Fatal(err)
	}
	manager.ApplyFileChanges(root, FilesChanged{Overflow: true})
	if _, ok := manager.files.byRoot[root]; ok {
		t.Fatal("overflow must drop the index")
	}

	// No changes leaves the index untouched.
	if _, err := manager.QuickOpen(project, "", 10); err != nil {
		t.Fatal(err)
	}
	manager.ApplyFileChanges(root, FilesChanged{})

	// A created path that cannot be stat-ed is ignored.
	manager.ApplyFileChanges(root, FilesChanged{Changes: []DiskChange{{Path: filepath.Join(root, "missing.go"), RelativePath: "missing.go", Kind: FileCreated}}})
	if results, _ := manager.QuickOpen(project, "missing", 10); len(results) != 0 {
		t.Fatalf("missing file appeared: %+v", results)
	}

	// Build index cap invalidates.
	bigRoot := t.TempDir()
	writeTree(t, bigRoot, []string{"b.go"})
	big := NewDocumentManager()
	big.files.byRoot[bigRoot] = make([]indexedFile, MaxQuickOpenFiles)
	big.ApplyFileChanges(bigRoot, FilesChanged{Changes: []DiskChange{{Path: filepath.Join(bigRoot, "b.go"), RelativePath: "b.go", Kind: FileCreated}}})
	if _, ok := big.files.byRoot[bigRoot]; ok {
		t.Fatal("index at MaxQuickOpenFiles must be invalidated")
	}
	if big.files.generation[bigRoot] != 1 {
		t.Fatalf("generation = %d", big.files.generation[bigRoot])
	}

	// Delta on an unindexed root bumps generation without creating an index.
	freshRoot := t.TempDir()
	writeTree(t, freshRoot, []string{"c.go"})
	fresh := NewDocumentManager()
	fresh.ApplyFileChanges(freshRoot, FilesChanged{Changes: []DiskChange{{Path: filepath.Join(freshRoot, "c.go"), RelativePath: "c.go", Kind: FileCreated}}})
	if _, ok := fresh.files.byRoot[freshRoot]; ok {
		t.Fatal("delta must not create an index from scratch")
	}
	if fresh.files.generation[freshRoot] != 1 {
		t.Fatalf("generation = %d", fresh.files.generation[freshRoot])
	}
	results, err := fresh.QuickOpen(Project{RealPath: freshRoot}, "c.go", 10)
	if err != nil || len(results) != 1 || results[0].RelativePath != "c.go" {
		t.Fatalf("rebuild after unindexed delta: %+v %v", results, err)
	}
}

func TestCSB2ApplyFileDeltaAndRemovedOrInside(t *testing.T) {
	current := []indexedFile{newIndexedFile("a.go"), newIndexedFile("dir/b.go"), newIndexedFile("dir/sub/c.go")}
	removed := map[string]bool{"dir": true, "gone.go": true}
	created := []string{"a.go", "new.go", "gone.go"}
	next := applyFileDelta(current, removed, created)
	if len(next) != 2 || next[0].relative != "a.go" || next[1].relative != "new.go" {
		t.Fatalf("delta result = %+v", next)
	}
	if !removedOrInside("dir/sub/c.go", map[string]bool{"dir": true}) {
		t.Fatal("nested file under removed directory must be removed")
	}
	if !removedOrInside("x.go", map[string]bool{"x.go": true}) {
		t.Fatal("exact removed file must be removed")
	}
	if removedOrInside("dirx/a.go", map[string]bool{"dir": true}) {
		t.Fatal("prefix without slash boundary must not match")
	}
	if len(applyFileDelta(nil, nil, nil)) != 0 {
		t.Fatal("empty delta should be empty")
	}
}

func TestCSB2WalkProjectFilesHonorsGitIgnore(t *testing.T) {
	root := t.TempDir()
	writeFixtureFile(t, root, ".gitignore", "ignored.go\nignoredir/\n")
	writeTree(t, root, []string{"kept.go", "ignored.go", "ignoredir/x.go", "sub/kept2.go"})
	files, err := walkProjectFiles(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, file := range files {
		names[file.relative] = true
	}
	if !names["kept.go"] || !names["sub/kept2.go"] || names["ignored.go"] || names["ignoredir/x.go"] {
		t.Fatalf("walked files = %v", names)
	}
}

func TestCSB2QuickOpenLimitAndScoring(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, []string{"alpha.go", "beta.go"})
	manager := NewDocumentManager()
	project := Project{RealPath: root}
	if results, err := manager.QuickOpen(project, "", 0); err != nil || len(results) != 2 {
		t.Fatalf("limit 0: %+v %v", results, err)
	}
	if results, err := manager.QuickOpen(project, "", 9999); err != nil || len(results) != 2 {
		t.Fatalf("limit over max: %+v %v", results, err)
	}

	cases := []struct {
		needle string
		file   string
		score  int
		match  bool
	}{
		{"", "pkg/main.go", 0, true},
		{"main.go", "pkg/main.go", 1000, true},
		{"main", "pkg/main.go", 800, true},
		{"ain", "pkg/main.go", 600, true},
		{"g/main.go", "pkg/main.go", 500, true},
		{"pkg", "pkg/main.go", 400, true},
		{"mgO", "pkg/main.go", 0, false},
	}
	for _, tc := range cases {
		score, ok := quickOpenScore(tc.needle, new(newIndexedFile(tc.file)))
		if ok != tc.match || (ok && score != tc.score) {
			t.Errorf("quickOpenScore(%q, %q) = %d, %v; want %d, %v", tc.needle, tc.file, score, ok, tc.score, tc.match)
		}
	}
}
