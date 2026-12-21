package graph

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestSubbBuilderAnnotateStatsAndConfidence(t *testing.T) {
	b := NewBuilder()
	b.Node(Node{ID: "a", Kind: KindFunction, Label: "a"})
	b.Node(Node{ID: "b", Kind: KindPackage, Label: "b"})
	b.Annotate("a", "bundle", "com.example")
	b.Annotate("a", "bundle", "ignored-second")
	b.Annotate("a", "", "value")
	b.Annotate("a", "key", "")
	b.Annotate("missing", "key", "value")
	g := b.Graph()
	if g.Nodes[0].Attrs["bundle"] != "ignored-second" {
		t.Fatalf("annotate attrs = %+v", g.Nodes[0].Attrs)
	}
	stats := g.Stats()
	if stats[KindFunction] != 1 || stats[KindPackage] != 1 {
		t.Fatalf("stats = %v", stats)
	}
	b.EdgeWithConfidence("a", "b", EdgeCalls, "", ConfidenceDeclared)
	b.EdgeWithConfidence("a", "b", EdgeCalls, "", ConfidenceDeclared) // duplicate
	b.EdgeWithConfidence("a", "a", EdgeCalls, "", ConfidenceDeclared) // self
	b.EdgeWithConfidence("a", "missing", EdgeCalls, "", ConfidenceDeclared)
	if edges := b.Graph().Edges; len(edges) != 1 || edges[0].Confidence != ConfidenceDeclared {
		t.Fatalf("edges = %+v", edges)
	}
}

func TestSubbStoreDirLoadSaveErrors(t *testing.T) {
	var nilStore *Store
	if nilStore.Dir() != "" {
		t.Fatal("nil store Dir must be empty")
	}
	if _, ok := nilStore.Load("root", "go"); ok {
		t.Fatal("nil store load must fail")
	}
	if err := nilStore.Save(Graph{}); err == nil {
		t.Fatal("nil store save must fail")
	}
	empty := NewStore("")
	if empty.Dir() != "" || empty.Save(Graph{}) == nil {
		t.Fatal("unconfigured store must report errors")
	}
	dir := t.TempDir()
	store := NewStore(dir)
	if store.Dir() != dir {
		t.Fatalf("Dir = %q", store.Dir())
	}
	// Corrupt JSON is treated as absent.
	path := store.path("/root", "go")
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Load("/root", "go"); ok {
		t.Fatal("corrupt graph must not load")
	}
	// Root mismatch is rejected.
	g := Graph{Root: "/other", Language: "go", BuiltAt: time.Now()}
	if err := store.Save(g); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.Load("/root", "go"); ok {
		t.Fatal("root mismatch must not load")
	}
	// Save failure when the store directory is a regular file.
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := NewStore(blocker).Save(g); err == nil {
		t.Fatal("save into file path must fail")
	}
}

func TestSubbGraphHelpersAndLoadRules(t *testing.T) {
	root := t.TempDir()
	if rules, ok, err := LoadRules(root); err != nil || ok {
		t.Fatalf("missing rules = %+v %v %v", rules, ok, err)
	}
	rulesPath := filepath.Join(root, RulesFile)
	if err := os.MkdirAll(filepath.Dir(rulesPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rulesPath, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := LoadRules(root); ok || err == nil {
		t.Fatal("invalid rules JSON must error")
	}
	if err := os.WriteFile(rulesPath, []byte(`{"layers":{"domain":["internal/domain/..."]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if rules, ok, err := LoadRules(root); err != nil || !ok || len(rules.Layers) != 1 {
		t.Fatalf("valid rules = %+v %v %v", rules, ok, err)
	}

	if got := relativePackage(Node{Label: "example.com/x", Attrs: map[string]string{"module": "example.com/x"}}); got != "." {
		t.Fatalf("relativePackage root = %q", got)
	}
	if got := relativePackage(Node{Label: "example.com/x/internal/y", Attrs: map[string]string{"module": "example.com/x"}}); got != "internal/y" {
		t.Fatalf("relativePackage nested = %q", got)
	}
	if got := relativePackage(Node{Label: "other/pkg"}); got != "other/pkg" {
		t.Fatalf("relativePackage no module = %q", got)
	}
	if matchPattern("", "a") || !matchPattern("...", "any/thing") {
		t.Fatal("matchPattern empty/ellipsis")
	}
	if !matchPattern("a/*/c", "a/b/c") || matchPattern("a/*/c", "a/b/d") {
		t.Fatal("wildcard segment matching")
	}
	if !matchPattern("a/b/...", "a/b/c/d") || matchPattern("a/b/...", "a/bc/d") {
		t.Fatal("prefix matching")
	}

	// dependsOn handles sequence and mapping forms, and serviceLine handles empty/unknown.
	seq := &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{{Value: "db"}, {Value: "cache"}}}
	if got := dependsOn(seq); len(got) != 2 || got[0] != "db" {
		t.Fatalf("dependsOn sequence = %v", got)
	}
	mapping := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{{Value: "db"}, {Value: "cond"}, {Value: "cache"}, {Value: "cond"}}}
	if got := dependsOn(mapping); len(got) != 2 || got[1] != "cache" {
		t.Fatalf("dependsOn mapping = %v", got)
	}
	if got := dependsOn(&yaml.Node{}); len(got) != 0 {
		t.Fatalf("dependsOn scalar = %v", got)
	}
	if line := serviceLine(&yaml.Node{}, "api"); line != 0 {
		t.Fatalf("serviceLine empty = %d", line)
	}
	doc := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Content: []*yaml.Node{
		{Value: "version"}, {Value: "3"},
		{Value: "services"}, {Kind: yaml.MappingNode, Content: []*yaml.Node{{Value: "api", Line: 7}, {Kind: yaml.MappingNode}}},
	}}}}
	if line := serviceLine(doc, "api"); line != 7 {
		t.Fatalf("serviceLine api = %d", line)
	}
	if line := serviceLine(doc, "worker"); line != 0 {
		t.Fatalf("serviceLine missing = %d", line)
	}
}
