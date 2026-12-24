package codestudio

import (
	"context"
	"strings"
	"testing"
)

func TestSearchProjectWalkFindsMatchesWithFilters(t *testing.T) {
	root := t.TempDir()
	writeProjectFiles(t, root, map[string]string{
		".gitignore":        "ignored.txt\nbuild/\n",
		"main.go":           "package main\n\n// TODO: first\nfunc main() { /* todo again */ }\n",
		"docs/notes.md":     "a TODO here\n",
		"ignored.txt":       "TODO hidden\n",
		"build/out.go":      "TODO hidden\n",
		"vendor/lib/x.go":   "TODO vendored\n",
		"binary.bin":        "TODO\x00",
		"long.txt":          "TODO " + strings.Repeat("é", 300) + "\n",
		"node_modules/a.js": "TODO\n",
	})
	service, id := openSweepSession(t, root, false)
	session, err := service.session(id)
	if err != nil {
		t.Fatal(err)
	}
	walk := func(query SearchQuery) SearchResult {
		t.Helper()
		matcher, err := compileSearch(query)
		if err != nil {
			t.Fatal(err)
		}
		result, err := service.searchProjectWalk(context.Background(), session, query, matcher, nil)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}

	all := walk(SearchQuery{Pattern: "todo"})
	files := map[string]int{}
	for _, match := range all.Matches {
		files[match.RelativePath]++
	}
	if files["main.go"] != 2 || files["docs/notes.md"] != 1 || files["long.txt"] != 1 {
		t.Fatalf("occorrenze senza distinzione di maiuscole: %v", files)
	}
	for _, hidden := range []string{"ignored.txt", "build/out.go", "binary.bin"} {
		if files[hidden] != 0 {
			t.Errorf("%s non va cercato: %v", hidden, files)
		}
	}
	for _, match := range all.Matches {
		if match.RelativePath == "long.txt" && !strings.HasSuffix(match.Preview, "…") {
			t.Errorf("l'anteprima lunga viene troncata: %q", match.Preview)
		}
	}

	exact := walk(SearchQuery{Pattern: "TODO", CaseSensitive: true, Include: []string{"*.go"}, Exclude: []string{"vendor/**"}})
	for _, match := range exact.Matches {
		if !strings.HasSuffix(match.RelativePath, ".go") || strings.HasPrefix(match.RelativePath, "vendor/") {
			t.Fatalf("include/exclude non rispettati: %+v", match)
		}
	}
	if len(exact.Matches) != 1 || exact.Matches[0].Line != 3 || exact.Matches[0].Column != 4 {
		t.Fatalf("una sola occorrenza maiuscola in main.go: %+v", exact.Matches)
	}

	word := walk(SearchQuery{Pattern: "fir", WholeWord: true})
	if len(word.Matches) != 0 {
		t.Fatalf("parola intera: %+v", word.Matches)
	}
	regex := walk(SearchQuery{Pattern: `todo\s+\w+`, Regex: true, Include: []string{"main.go"}})
	if len(regex.Matches) != 1 {
		t.Fatalf("regex: %+v", regex.Matches)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	matcher, _ := compileSearch(SearchQuery{Pattern: "x"})
	if _, err := service.searchProjectWalk(ctx, session, SearchQuery{Pattern: "x"}, matcher, nil); err == nil {
		t.Fatal("una ricerca annullata restituisce l'errore del contesto")
	}
}

func TestSearchProjectValidatesQuery(t *testing.T) {
	service, id := openSweepSession(t, t.TempDir(), false)
	if _, err := service.SearchProject(context.Background(), SearchQuery{SessionID: SessionID(id), Pattern: "  "}); err == nil {
		t.Fatal("testo vuoto")
	}
	if _, err := service.SearchProject(context.Background(), SearchQuery{SessionID: SessionID(id), Pattern: "(", Regex: true}); err == nil {
		t.Fatal("regex non valida")
	}
	if _, err := service.SearchProject(context.Background(), SearchQuery{SessionID: "missing", Pattern: "x"}); err == nil {
		t.Fatal("sessione sconosciuta")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := service.SearchProject(ctx, SearchQuery{SessionID: SessionID(id), Pattern: "x"}); err == nil {
		t.Fatal("contesto annullato")
	}
}

func TestMatchesAnyPatterns(t *testing.T) {
	cases := []struct {
		patterns       []string
		relative, name string
		want           bool
	}{
		{[]string{"*.go"}, "a/b.go", "b.go", true},
		{[]string{"a/*.go"}, "a/b.go", "b.go", true},
		{[]string{"a/**"}, "a/b/c.txt", "c.txt", true},
		{[]string{" ", "*.md"}, "x.go", "x.go", false},
		{nil, "x", "x", false},
	}
	for _, tc := range cases {
		if got := matchesAny(tc.patterns, tc.relative, tc.name); got != tc.want {
			t.Errorf("matchesAny(%v, %q) = %v, want %v", tc.patterns, tc.relative, got, tc.want)
		}
	}
}
