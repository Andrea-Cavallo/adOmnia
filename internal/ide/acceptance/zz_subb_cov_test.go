package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSubbLoadAndReadScenarioErrors(t *testing.T) {
	if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Fatalf("blank root = %v", err)
	}
	if _, err := Load("relative/root"); err == nil {
		t.Fatal("relative root must fail")
	}
	root := t.TempDir()
	if _, err := scenarioDir("  "); err == nil {
		t.Fatal("blank scenarioDir must fail")
	}
	dir, err := scenarioDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := readScenario(filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("missing scenario must fail")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Wrong format, oversized and non-JSON files are reported as problems.
	if err := os.WriteFile(filepath.Join(dir, "wrong.json"), []byte(`{"format":"other","version":1,"id":"a","title":"t"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	big := make([]byte, maxFileBytes+1)
	for i := range big {
		big[i] = ' '
	}
	if err := os.WriteFile(filepath.Join(dir, "big.json"), big, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("ignored"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "folder.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Future version is read with the current schema.
	if err := os.WriteFile(filepath.Join(dir, "future.json"), []byte(`{"format":"adomnia-acceptance","version":99,"id":"future","title":"Future"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Scenarios) != 1 || loaded.Scenarios[0].ID != "future" || loaded.Scenarios[0].Version != Version {
		t.Fatalf("scenarios = %+v", loaded.Scenarios)
	}
	if len(loaded.Problems) != 2 {
		t.Fatalf("problems = %v", loaded.Problems)
	}

	// More than maxScenarios files reports a problem and stops.
	many := t.TempDir()
	manyDir, _ := scenarioDir(many)
	if err := os.MkdirAll(manyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"format":"adomnia-acceptance","version":1,"id":"x","title":"T"}`)
	for i := range maxScenarios + 2 {
		name := filepath.Join(manyDir, "s"+itoaSubb(i)+".json")
		if err := os.WriteFile(name, []byte(strings.Replace(string(body), `"x"`, `"x`+itoaSubb(i)+`"`, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	result, err := Load(many)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Scenarios) != maxScenarios || len(result.Problems) != 1 || !strings.Contains(result.Problems[0], "more than") {
		t.Fatalf("limit result = %d scenarios, problems=%v", len(result.Scenarios), result.Problems)
	}
}

func itoaSubb(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

func TestSubbNormalizeValidationBranches(t *testing.T) {
	valid := Scenario{ID: "ok", Title: "Title"}
	normalized, err := Normalize(valid)
	if err != nil || normalized.Version != Version || normalized.Status != StatusDraft || normalized.Format != Format {
		t.Fatalf("normalize defaults = %+v %v", normalized, err)
	}
	// Status values accepted.
	for _, status := range []Status{StatusDraft, StatusActive, StatusRetired} {
		s := valid
		s.Status = status
		if got, err := Normalize(s); err != nil || got.Status != status {
			t.Fatalf("status %s = %v", status, err)
		}
	}
	cases := map[string]Scenario{
		"bad status":        {ID: "a", Title: "t", Status: "weird"},
		"long description":  {ID: "a", Title: "t", Description: strings.Repeat("x", maxTextLength+1)},
		"too many routes":   {ID: "a", Title: "t", Routes: make([]string, maxLinksPerSet+1)},
		"too many files":    {ID: "a", Title: "t", Files: make([]string, maxLinksPerSet+1)},
		"too many criteria": {ID: "a", Title: "t", Criteria: make([]Criterion, maxCriteria+1)},
		"blank criterion":   {ID: "a", Title: "t", Criteria: []Criterion{{Text: "  "}}},
		"long criterion":    {ID: "a", Title: "t", Criteria: []Criterion{{Text: strings.Repeat("x", maxTextLength+1)}}},
		"dup criterion id":  {ID: "a", Title: "t", Criteria: []Criterion{{ID: "c1", Text: "x"}, {ID: "c1", Text: "y"}}},
		"bad criterion id":  {ID: "a", Title: "t", Criteria: []Criterion{{ID: "../x", Text: "x"}}},
		"route method only": {ID: "a", Title: "t", Routes: []string{"GET"}},
		"route colon":       {ID: "a", Title: "t", Files: []string{"C:/secret.txt"}},
		"file dotdot":       {ID: "a", Title: "t", Files: []string{".."}},
	}
	for name, scenario := range cases {
		if _, err := Normalize(scenario); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// Routes with extra spaces normalize upper-case; duplicates collapse; blanks skipped.
	s := valid
	s.Routes = []string{"", "  get   /a  ", "GET /a"}
	s.Files = []string{"", `a\b\c.go`, "a/b/c.go"}
	s.Criteria = []Criterion{{Text: "first", Check: &Check{Kind: "test"}}, {Text: "second", Check: &Check{Kind: "request"}}}
	s.Version = 0
	got, err := Normalize(s)
	if err != nil || len(got.Routes) != 1 || got.Routes[0] != "GET /a" || len(got.Files) != 1 || got.Files[0] != "a/b/c.go" || got.Criteria[0].ID != "c1" || got.Criteria[1].ID != "c2" {
		t.Fatalf("normalize = %+v %v", got, err)
	}
	// Direct helpers.
	if _, err := normalizeFile(`C:\x`); err == nil {
		t.Fatal("absolute Windows file must fail")
	}
	if got, err := normalizeFile("  "); err != nil || got != "" {
		t.Fatalf("blank file = %q %v", got, err)
	}
	if got, err := normalizeRoute("  "); err != nil || got != "" {
		t.Fatalf("blank route = %q %v", got, err)
	}
	if _, err := cleanLinks([]string{"x"}, func(string) (string, error) { return "", errSubbLink }); err == nil {
		t.Fatal("cleanLinks must propagate errors")
	}
}

var errSubbLink = &subbLinkError{}

type subbLinkError struct{}

func (*subbLinkError) Error() string { return "bad link" }

func TestSubbSaveErrorBranches(t *testing.T) {
	if _, err := Save("", Scenario{ID: "a", Title: "t"}); err == nil {
		t.Fatal("blank root save must fail")
	}
	if _, err := Save(t.TempDir(), Scenario{ID: "../bad", Title: "t"}); err == nil {
		t.Fatal("invalid scenario save must fail")
	}
	// .adomnia is a file: MkdirAll fails.
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".adomnia"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Save(root, Scenario{ID: "a", Title: "t"}); err == nil || !strings.Contains(err.Error(), "create") {
		t.Fatalf("mkdir error = %v", err)
	}
	// Target path is a directory: atomic write fails.
	root2 := t.TempDir()
	target := filepath.Join(root2, ".adomnia", "acceptance", "a.json")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Save(root2, Scenario{ID: "a", Title: "t"}); err == nil || !strings.Contains(err.Error(), "save the scenario") {
		t.Fatalf("write error = %v", err)
	}
}
