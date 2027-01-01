package adomniacli

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/build"
)

func TestCovMoreFilterBuildUnitsMatchesEverySearchField(t *testing.T) {
	units := []build.Unit{
		{Name: "PublicAPI", Kind: "module", Language: "golang", Root: "/work/one"},
		{Name: "worker", Kind: "Gradle", Language: "java", Root: "/work/two"},
		{Name: "web", Kind: "bundle", Language: "JavaScript", Root: "/work/three"},
		{Name: "database", Kind: "module", Language: "sql", Root: "/work/four"},
	}
	tests := []struct {
		name   string
		filter string
		want   []string
	}{
		{name: "name case insensitive", filter: "publicapi", want: []string{"PublicAPI"}},
		{name: "kind case insensitive", filter: "gradle", want: []string{"worker"}},
		{name: "language case insensitive", filter: "JAVASCRIPT", want: []string{"web"}},
		{name: "root case insensitive", filter: "WORK/TWO", want: []string{"worker"}},
		{name: "preserves source order", filter: "module", want: []string{"PublicAPI", "database"}},
		{name: "empty filter keeps all", filter: "", want: []string{"PublicAPI", "worker", "web", "database"}},
		{name: "no match", filter: "missing", want: []string{}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			filtered := filterBuildUnits(units, test.filter)
			got := make([]string, 0, len(filtered))
			for _, unit := range filtered {
				got = append(got, unit.Name)
			}
			if strings.Join(got, ",") != strings.Join(test.want, ",") {
				t.Fatalf("filterBuildUnits(%q) = %v, want %v", test.filter, got, test.want)
			}
		})
	}
}

func TestCovMoreConflictPreviewTruncatesBothSides(t *testing.T) {
	const differingLines = conflictPreviewLines + 2
	var current, proposed strings.Builder
	current.WriteString("common prefix\n")
	proposed.WriteString("common prefix\n")
	for index := 0; index < differingLines; index++ {
		fmt.Fprintf(&current, "current-%02d\r\n", index)
		fmt.Fprintf(&proposed, "proposed-%02d\r\n", index)
	}
	current.WriteString("common suffix")
	proposed.WriteString("common suffix")

	block := differingBlock(current.String(), proposed.String())
	for _, want := range []string{
		"--- on disk\n+++ your version\n@@ line 2 @@\n",
		"-current-00\n",
		"+proposed-00\n",
		"-current-59\n",
		"+proposed-59\n",
		"- … 2 more lines\n",
		"+ … 2 more lines\n",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("conflict preview missing %q:\n%s", want, block)
		}
	}
	for _, unwanted := range []string{"current-60", "current-61", "proposed-60", "proposed-61", "common prefix", "common suffix", "\r"} {
		if strings.Contains(block, unwanted) {
			t.Errorf("conflict preview unexpectedly contains %q:\n%s", unwanted, block)
		}
	}
	if got := strings.Count(block, "\n-current-"); got != conflictPreviewLines {
		t.Errorf("removed preview line count = %d, want %d", got, conflictPreviewLines)
	}
	if got := strings.Count(block, "\n+proposed-"); got != conflictPreviewLines {
		t.Errorf("added preview line count = %d, want %d", got, conflictPreviewLines)
	}
}
