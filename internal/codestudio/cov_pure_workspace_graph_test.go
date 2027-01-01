package codestudio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/graph"
)

func TestCovPureGraphFreshnessLifecycle(t *testing.T) {
	var fresh graphFreshness
	if fresh.current("s") != 0 {
		t.Errorf("current = %d", fresh.current("s"))
	}
	if fresh.isClean("s") {
		t.Error("a graph never verified is not clean")
	}
	fresh.bump("s") // initializes the generation map
	if fresh.current("s") != 1 {
		t.Errorf("current after bump = %d", fresh.current("s"))
	}
	if fresh.isClean("s") {
		t.Error("bumped but never verified")
	}
	fresh.markVerified("s", 1) // initializes the verified map
	if !fresh.isClean("s") {
		t.Error("verified at the current generation")
	}
	fresh.bump("s")
	if fresh.isClean("s") {
		t.Error("stale verification still clean")
	}
	// Verifying an older generation does not clean the graph.
	fresh.markVerified("s", 1)
	if fresh.isClean("s") {
		t.Error("old generation verified as clean")
	}
	fresh.markVerified("s", 2)
	if !fresh.isClean("s") {
		t.Error("current generation verified")
	}
	// Sessions are independent.
	fresh.bump("other")
	if fresh.current("other") != 1 || fresh.current("s") != 2 {
		t.Errorf("generations = s:%d other:%d", fresh.current("s"), fresh.current("other"))
	}
	if fresh.isClean("other") {
		t.Error("other session never verified")
	}
	// Forget resets both maps and is safe on unknown sessions.
	fresh.forget("s")
	if fresh.current("s") != 0 || fresh.isClean("s") {
		t.Error("forgotten session still tracked")
	}
	fresh.forget("unknown")
	// A zero value verifies generation 0 as clean.
	var zero graphFreshness
	zero.markVerified("x", 0)
	if !zero.isClean("x") {
		t.Error("generation 0 verified at 0 is clean")
	}
}

func TestCovPureGraphRelevant(t *testing.T) {
	changed := func(path string) FilesChanged {
		return FilesChanged{Changes: []DiskChange{{RelativePath: path, Kind: FileChanged}}}
	}
	cases := []struct {
		name  string
		batch FilesChanged
		want  bool
	}{
		{"empty batch", FilesChanged{}, false},
		{"overflow", FilesChanged{Overflow: true}, true},
		{"limited watcher", FilesChanged{Limited: true}, true},
		{"markdown", changed("README.md"), false},
		{"go source", changed("internal/app/main.go"), true},
		{"go.mod at root", changed("go.mod"), true},
		{"go.mod in subdir", changed("sub/go.mod"), true},
		{"go.work at root", changed("go.work"), true},
		{"go.work in subdir is not matched", changed("sub/go.work"), false},
		{"compose file", changed("compose.yaml"), true},
		{"docker compose override", changed("docker-compose.dev.yml"), true},
		{"compose in subdir", changed("ops/docker-compose.yml"), true},
		{"proto file", changed("api/service.proto"), true},
		{"go-looking suffix", changed("notes.go.txt"), false},
		{"go.mod backup", changed("go.mod.bak"), false},
		{"uppercase go.mod", changed("GO.MOD"), false},
		{"created file is always relevant", FilesChanged{Changes: []DiskChange{{RelativePath: "notes.txt", Kind: FileCreated}}}, true},
		{"deleted folder is always relevant", FilesChanged{Changes: []DiskChange{{RelativePath: "pkg", Kind: FileDeleted}}}, true},
		{"one relevant among many", FilesChanged{Changes: []DiskChange{
			{RelativePath: "a.md", Kind: FileChanged},
			{RelativePath: "b.go", Kind: FileChanged},
		}}, true},
	}
	for _, tc := range cases {
		if got := graphRelevant(tc.batch); got != tc.want {
			t.Errorf("%s: graphRelevant = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestCovPureSourceKinds(t *testing.T) {
	goCases := []struct {
		path string
		want bool
	}{
		{"main.go", true},
		{"a/b/c.go", true},
		{"go.mod", true},
		{"sub/go.mod", true},
		{"go.work", true},
		{"sub/go.work", false}, // only the root go.work matches
		{"compose.yaml", true},
		{"compose.yml", true},
		{"docker-compose.yml", true},
		{"docker-compose.prod.yaml", true},
		{"sub/compose.yaml", true},
		{"mycompose.yaml", false},
		{"compose.json", false},
		{"GO.MOD", false}, // case-sensitive
		{"x.go.txt", false},
		{"", false},
	}
	for _, tc := range goCases {
		if got := isGoSource(tc.path); got != tc.want {
			t.Errorf("isGoSource(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
	protoCases := []struct {
		path string
		want bool
	}{
		{"api.proto", true},
		{"sub/api.proto", true},
		{".proto", true},
		{"api.pb.go", false},
		{"api.proto.txt", false},
		{"proto", false},
		{"", false},
	}
	for _, tc := range protoCases {
		if got := isProtoSource(tc.path); got != tc.want {
			t.Errorf("isProtoSource(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestCovPureRequiredModuleAtEdges(t *testing.T) {
	root := t.TempDir()
	writeProjectFiles(t, root, map[string]string{"go.mod": strings.Join([]string{
		"module example.com/app",             // 1
		"",                                   // 2
		"require example.com/a v1.0.0",       // 3
		"require (",                          // 4
		"\texample.com/b v1.2.0 // indirect", // 5
		")",                                  // 6
		"// require example.com/c v1.0.0",    // 7
		"require",                            // 8
		"require ( example.com/d v1.0.0",     // 9
	}, "\n")})
	service, id := openSweepSession(t, root, false)
	cases := []struct {
		line int
		want string
		ok   bool
	}{
		{0, "", false},
		{-3, "", false},
		{2, "", false}, // empty line
		{3, "example.com/a", true},
		{4, "", false},             // "require (" opens the block
		{5, "example.com/b", true}, // indented, with a trailing comment
		{6, "", false},             // ")"
		{7, "", false},             // comment line
		{8, "", false},             // "require" alone
		{9, "", false},             // fields after "require" start with "("
		{99, "", false},            // beyond the end of the file
	}
	for _, tc := range cases {
		got, ok := service.requiredModuleAt(id, "go.mod", tc.line)
		if got != tc.want || ok != tc.ok {
			t.Errorf("line %d: %q, %v; want %q, %v", tc.line, got, ok, tc.want, tc.ok)
		}
	}
}

func TestCovPureCreateArchitectureRules(t *testing.T) {
	root := t.TempDir()
	writeProjectFiles(t, root, map[string]string{"go.mod": "module example.com/app\n"})
	service, id := openSweepSession(t, root, false)
	rel, err := service.CreateArchitectureRules(id)
	if err != nil {
		t.Fatal(err)
	}
	if rel != graph.RulesFile {
		t.Errorf("rel = %q, want %q", rel, graph.RulesFile)
	}
	path := filepath.Join(root, filepath.FromSlash(graph.RulesFile))
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != graph.RulesTemplate {
		t.Error("the template was not written verbatim")
	}
	// A second call never overwrites existing rules.
	custom := "{\"custom\": true}\n"
	if err := os.WriteFile(path, []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}
	again, err := service.CreateArchitectureRules(id)
	if err != nil || again != rel {
		t.Fatalf("second call = %q, %v", again, err)
	}
	if content, err := os.ReadFile(path); err != nil || string(content) != custom {
		t.Error("existing rules were overwritten")
	}
	// An unknown session is an error.
	if _, err := service.CreateArchitectureRules("missing"); err == nil {
		t.Error("unknown session accepted")
	}
	// A regular file named .adomnia blocks the rules directory.
	blocked := t.TempDir()
	writeProjectFiles(t, blocked, map[string]string{"go.mod": "module example.com/app\n"})
	blockedService, blockedID := openSweepSession(t, blocked, false)
	writeProjectFiles(t, blocked, map[string]string{".adomnia": "not a directory\n"})
	if _, err := blockedService.CreateArchitectureRules(blockedID); err == nil {
		t.Error("a file blocking .adomnia was accepted")
	}
}

func TestCovPureSummary(t *testing.T) {
	builtAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	entry := &cachedGraph{graph: graph.Graph{
		Root:      "/proj",
		BuiltAt:   builtAt,
		Nodes:     []graph.Node{{ID: "a", Kind: "func"}, {ID: "b", Kind: "func"}, {ID: "c", Kind: "type"}},
		Edges:     []graph.Edge{{From: "a", To: "b"}, {From: "b", To: "c"}},
		Truncated: true,
		Problems:  nil,
	}}
	s := summary(entry, true)
	if s.Root != "/proj" || !s.BuiltAt.Equal(builtAt) || s.Edges != 2 || !s.Truncated || !s.Cached {
		t.Errorf("summary = %+v", s)
	}
	if s.Stats["func"] != 2 || s.Stats["type"] != 1 || len(s.Stats) != 2 {
		t.Errorf("stats = %v", s.Stats)
	}
	// Nil problems become an empty list for the frontend.
	if s.Problems == nil || len(s.Problems) != 0 {
		t.Errorf("nil problems must become an empty list: %v", s.Problems)
	}
	// Existing problems pass through and the cached flag follows the argument.
	entry.graph.Problems = []string{"p1"}
	s = summary(entry, false)
	if s.Cached || len(s.Problems) != 1 || s.Problems[0] != "p1" {
		t.Errorf("summary = %+v", s)
	}
}
