package rust

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestCovRustConvertLCOVStatementsAtLeastTheLineCount: quando la LF dichiarata è minore delle righe
// DA effettive, i statements del file sono almeno il numero di righe con una DA.
func TestCovRustConvertLCOVStatementsAtLeastTheLineCount(t *testing.T) {
	root := t.TempDir()
	lcov := strings.Join([]string{
		"SF:" + filepath.Join(root, "src", "lib.rs"),
		"DA:1,1",
		"DA:2,1",
		"DA:3,0",
		"LF:1",
		"LH:1",
		"end_of_record",
	}, "\n")
	report := convertLCOV(root, []byte(lcov))
	if report == nil || len(report.Files) != 1 {
		t.Fatalf("report = %+v", report)
	}
	file := report.Files[0]
	if file.Path != "src/lib.rs" {
		t.Fatalf("path = %q, want src/lib.rs", file.Path)
	}
	if file.Statements != 3 || file.Covered != 1 {
		t.Fatalf("file = %+v, want 3 statements 1 covered", file)
	}
	if len(file.Blocks) != 3 {
		t.Fatalf("blocks = %+v", file.Blocks)
	}
}

// TestCovRustConvertLCOVCapsTheFileCount: la vista si ferma a maxCoverageFiles file, anche se il
// report ne contiene di più.
func TestCovRustConvertLCOVCapsTheFileCount(t *testing.T) {
	root := t.TempDir()
	var build strings.Builder
	for i := 0; i < maxCoverageFiles+1; i++ {
		build.WriteString("SF:")
		build.WriteString(filepath.Join(root, "f"+strconv.Itoa(i)+".rs"))
		build.WriteString("\nDA:1,1\nend_of_record\n")
	}
	report := convertLCOV(root, []byte(build.String()))
	if report == nil {
		t.Fatal("report must not be nil")
	}
	if len(report.Files) != maxCoverageFiles {
		t.Fatalf("files = %d, want the cap %d", len(report.Files), maxCoverageFiles)
	}
}

// TestCovRustConvertLCOVCapsTheLineBlocks: i blocchi di riga si fermano a maxCoverageLines anche
// dentro un singolo file più grande del limite.
func TestCovRustConvertLCOVCapsTheLineBlocks(t *testing.T) {
	root := t.TempDir()
	var build strings.Builder
	build.WriteString("SF:")
	build.WriteString(filepath.Join(root, "big.rs"))
	build.WriteString("\n")
	for line := 1; line <= maxCoverageLines+1; line++ {
		build.WriteString("DA:")
		build.WriteString(strconv.Itoa(line))
		build.WriteString(",1\n")
	}
	build.WriteString("end_of_record\n")
	report := convertLCOV(root, []byte(build.String()))
	if report == nil || len(report.Files) != 1 {
		t.Fatalf("report = %+v", report)
	}
	if len(report.Files[0].Blocks) != maxCoverageLines {
		t.Fatalf("blocks = %d, want the cap %d", len(report.Files[0].Blocks), maxCoverageLines)
	}
}
