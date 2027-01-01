package python

import (
	"path/filepath"
	"testing"
)

func TestCovPythonCoverageBlocksDeduplicateAndSort(t *testing.T) {
	blocks := coverageBlocks([]int{3, 1, 3, 0, -4}, []int{2, 1, 4, 2})
	want := []struct {
		line    int
		covered bool
	}{
		{line: 1, covered: true},
		{line: 2, covered: false},
		{line: 3, covered: true},
		{line: 4, covered: false},
	}
	if len(blocks) != len(want) {
		t.Fatalf("coverage blocks: %+v", blocks)
	}
	for index, expected := range want {
		block := blocks[index]
		if block.StartLine != expected.line || block.EndLine != expected.line || block.Covered != expected.covered ||
			block.StartColumn != 1 || block.EndColumn != 2 || block.Statements != 1 {
			t.Errorf("block %d = %+v, want line %d covered %v", index, block, expected.line, expected.covered)
		}
	}
}

func TestCovPythonCoverageBlocksHonorsLineCap(t *testing.T) {
	executed := make([]int, maxCoverageLines+1)
	for index := range executed {
		executed[index] = index + 1
	}
	blocks := coverageBlocks(executed, nil)
	if len(blocks) != maxCoverageLines || blocks[len(blocks)-1].StartLine != maxCoverageLines {
		t.Fatalf("coverage cap produced %d blocks", len(blocks))
	}
}

func TestCovPythonCoverageDerivesTotalsAndCachesReport(t *testing.T) {
	root := t.TempDir()
	path := writeFile(t, root, "coverage.json", `{
  "totals": {"percent_covered": 0, "covered_lines": 0, "num_statements": 0},
  "files": {
    "b.py": {"executed_lines": [2], "missing_lines": [3], "summary": {"covered_lines": 1, "num_statements": 2, "percent_covered": 50}},
    "a.py": {"executed_lines": [1, 2, 3], "missing_lines": [], "summary": {"covered_lines": 3, "num_statements": 3, "percent_covered": 100}}
  }
}`)
	parser := newPytestParser(root, filepath.Join(root, "events.jsonl"), path)
	report := parser.Coverage()
	if report == nil || report.Statements != 5 || report.Covered != 4 || report.Percent != 80 {
		t.Fatalf("derived coverage totals: %+v", report)
	}
	if len(report.Files) != 2 || report.Files[0].Path != "a.py" || report.Files[1].Path != "b.py" {
		t.Fatalf("coverage files are not sorted: %+v", report.Files)
	}
	if again := parser.Coverage(); again != report {
		t.Fatal("coverage report was not cached")
	}
}

func TestCovPythonCoverageRejectsMissingAndMalformedReports(t *testing.T) {
	root := t.TempDir()
	malformed := writeFile(t, root, "bad.json", "{bad")
	tests := []struct {
		name string
		path string
	}{
		{name: "not requested", path: ""},
		{name: "missing", path: filepath.Join(root, "missing.json")},
		{name: "malformed", path: malformed},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			parser := newPytestParser(root, filepath.Join(root, "events.jsonl"), test.path)
			if report := parser.Coverage(); report != nil {
				t.Fatalf("invalid report accepted: %+v", report)
			}
			if report := parser.Coverage(); report != nil {
				t.Fatalf("cached invalid report accepted: %+v", report)
			}
		})
	}
}
