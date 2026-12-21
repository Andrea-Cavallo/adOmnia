package codestudio

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func csb2WriteRg(t *testing.T, dir, name, stdout, stderr string, code int) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name+".out"), []byte(stdout), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".err"), []byte(stderr), 0o644); err != nil {
		t.Fatal(err)
	}
	bat := fmt.Sprintf("type \"%%~dp0%s.out\"\nif exist \"%%~dp0%s.err\" type \"%%~dp0%s.err\" 1>&2\nexit /b %d\n", name, name, name, code)
	sh := fmt.Sprintf("cat \"$(dirname \"$0\")/%s.out\"\nif [ -f \"$(dirname \"$0\")/%s.err\" ]; then cat \"$(dirname \"$0\")/%s.err\" >&2; fi\nexit %d\n", name, name, name, code)
	return writeFakeScript(t, dir, name, bat, sh)
}

func csb2MatchEvent(path string, line int, text string, subs ...[2]int) string {
	var b strings.Builder
	fmt.Fprintf(&b, `{"type":"match","data":{"path":{"text":%q},"lines":{"text":%q},"line_number":%d,"submatches":[`, path, text, line)
	for i, sub := range subs {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"start":%d,"end":%d}`, sub[0], sub[1])
	}
	b.WriteString(`]}}`)
	return b.String()
}

func csb2RgName() string {
	if runtime.GOOS == "windows" {
		return "rg.exe"
	}
	return "rg"
}

func TestCSB2RipgrepBinaryResolutionAndStatus(t *testing.T) {
	t.Setenv("ADOMNIA_RG", "")
	dir := t.TempDir()
	custom := filepath.Join(dir, "custom-rg")
	if err := os.WriteFile(custom, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ADOMNIA_RG", custom)
	if got, ok := RipgrepBinary(""); !ok || got != custom {
		t.Fatalf("ADOMNIA_RG override = %q, %v", got, ok)
	}
	t.Setenv("ADOMNIA_RG", dir)
	if _, ok := RipgrepBinary(t.TempDir()); ok {
		t.Fatal("ADOMNIA_RG pointing to a directory must not fall through")
	}
	t.Setenv("ADOMNIA_RG", filepath.Join(dir, "missing-rg"))
	if _, ok := RipgrepBinary(""); ok {
		t.Fatal("missing ADOMNIA_RG must return not found")
	}

	t.Setenv("ADOMNIA_RG", "")
	toolsRoot := t.TempDir()
	binDir := filepath.Join(toolsRoot, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	toolPath := filepath.Join(binDir, csb2RgName())
	if err := os.WriteFile(toolPath, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, ok := RipgrepBinary(toolsRoot); !ok || got != toolPath {
		t.Fatalf("toolsRoot binary = %q, %v; want %q", got, ok, toolPath)
	}

	pathDir := t.TempDir()
	pathBin := filepath.Join(pathDir, csb2RgName())
	if err := os.WriteFile(pathBin, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", pathDir)
	if got, ok := RipgrepBinary(""); !ok || !strings.Contains(got, pathDir) {
		t.Fatalf("PATH binary = %q, %v", got, ok)
	}
	t.Setenv("PATH", t.TempDir())
	if _, ok := RipgrepBinary(""); ok {
		t.Fatal("binary must not be found with empty PATH")
	}

	// RipgrepStatus with a fake binary reporting a version.
	statusDir := t.TempDir()
	versionBin := writeFakeScript(t, statusDir, "rg-status", "echo ripgrep 14.1.1\n", "echo 'ripgrep 14.1.1'\n")
	t.Setenv("ADOMNIA_RG", versionBin)
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	info := service.RipgrepStatus()
	if !info.Available || info.Path != versionBin || info.Version != "ripgrep 14.1.1" {
		t.Fatalf("status = %+v", info)
	}
	if got := ripgrepVersion(filepath.Join(dir, "missing-rg")); got != "" {
		t.Fatalf("missing version = %q", got)
	}
	multi := writeFakeScript(t, dir, "rg-multi", "echo ripgrep line one\necho second line\n", "printf 'ripgrep line one\\nsecond line\\n'\n")
	if got := ripgrepVersion(multi); got != "ripgrep line one" {
		t.Fatalf("multi-line version = %q", got)
	}
	t.Setenv("ADOMNIA_RG", filepath.Join(dir, "missing-rg"))
	if status := service.RipgrepStatus(); status.Available || status.Path != "" {
		t.Fatalf("unavailable status = %+v", status)
	}
}

func TestCSB2RipgrepArgsMatchesAndClamp(t *testing.T) {
	args := ripgrepArgs(SearchQuery{
		Pattern: "foo", WholeWord: true, CaseSensitive: true, Regex: true,
		Include: []string{" *.go ", "  "}, Exclude: []string{" vendor/** ", ""},
	}, true)
	joined := strings.Join(args, "\x00")
	for _, want := range []string{"--case-sensitive", "--word-regexp", "--sort\x00path", "--glob=*.go", "--glob=!vendor/**", "--\x00foo"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in %v", want, args)
		}
	}
	if strings.Contains(joined, "--fixed-strings") || strings.Contains(joined, "--ignore-case") {
		t.Fatalf("unexpected flags: %v", args)
	}
	if args[len(args)-1] != "foo" || args[len(args)-2] != "--" {
		t.Fatalf("pattern terminator missing: %v", args)
	}

	ranges := []struct{ start, end, wantStart, wantEnd int }{
		{-1, 2, 0, 2},
		{10, 12, 4, 4},
		{3, 1, 3, 3},
		{1, 99, 1, 4},
	}
	for _, tc := range ranges {
		start, end := clampByteRange("abcd", tc.start, tc.end)
		if start != tc.wantStart || end != tc.wantEnd {
			t.Errorf("clampByteRange(%d,%d) = %d,%d; want %d,%d", tc.start, tc.end, start, end, tc.wantStart, tc.wantEnd)
		}
	}

	data := rgMatchData{LineNumber: 3}
	data.Path.Text = `pkg\main.go`
	data.Lines.Text = "héllo world\r\n"
	data.Submatches = append(data.Submatches, struct {
		Start int `json:"start"`
		End   int `json:"end"`
	}{Start: 1, End: 1})
	data.Submatches = append(data.Submatches, struct {
		Start int `json:"start"`
		End   int `json:"end"`
	}{Start: 3, End: 5})
	data.Submatches = append(data.Submatches, struct {
		Start int `json:"start"`
		End   int `json:"end"`
	}{Start: -5, End: 1})
	matches := ripgrepMatches(data)
	if len(matches) != 2 {
		t.Fatalf("matches = %+v", matches)
	}
	if matches[0].Preview != "héllo world" || matches[0].Column != 3 || matches[0].EndColumn != 5 {
		t.Fatalf("first match = %+v", matches[0])
	}
	if matches[1].Column != 1 || matches[1].EndColumn != 2 {
		t.Fatalf("clamped match = %+v", matches[1])
	}

	unsorted := []SearchMatch{
		{RelativePath: "b.go", Line: 1, Column: 1},
		{RelativePath: "a.go", Line: 2, Column: 1},
		{RelativePath: "a.go", Line: 1, Column: 5},
		{RelativePath: "a.go", Line: 1, Column: 2},
	}
	sortSearchMatches(unsorted)
	got := fmt.Sprintf("%s:%d:%d,%s:%d:%d,%s:%d:%d,%s:%d:%d",
		unsorted[0].RelativePath, unsorted[0].Line, unsorted[0].Column,
		unsorted[1].RelativePath, unsorted[1].Line, unsorted[1].Column,
		unsorted[2].RelativePath, unsorted[2].Line, unsorted[2].Column,
		unsorted[3].RelativePath, unsorted[3].Line, unsorted[3].Column)
	if got != "a.go:1:2,a.go:1:5,a.go:2:1,b.go:1:1" {
		t.Fatalf("sorted = %s", got)
	}
}

func TestCSB2RipgrepStreamEventsAndSummary(t *testing.T) {
	dir := t.TempDir()
	output := strings.Join([]string{
		"not json at all",
		`{"type":"begin","data":{}}`,
		`{"type":"match","data":"oops"}`,
		csb2MatchEvent("zero.go", 1, "abc", [2]int{1, 1}),
		csb2MatchEvent("a.go", 2, "abc", [2]int{0, 3}),
		`{"type":"summary","data":{"stats":{"matched_lines":1,"searches":9}}}`,
	}, "\n") + "\n"
	binary := csb2WriteRg(t, dir, "rg-events", output, "", 0)
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	root := t.TempDir()
	var batches [][]SearchMatch
	var lastScanned int
	var lastTruncated bool
	err := service.ripgrepStream(context.Background(), binary, root, SearchQuery{Pattern: "abc"}, 80, false, func(matches []SearchMatch, scanned int, truncated bool) bool {
		batches = append(batches, append([]SearchMatch(nil), matches...))
		lastScanned, lastTruncated = scanned, truncated
		return true
	})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	if len(batches) != 1 || len(batches[0]) != 1 || batches[0][0].RelativePath != "a.go" || lastScanned != 9 || lastTruncated {
		t.Fatalf("batches=%+v scanned=%d truncated=%v", batches, lastScanned, lastTruncated)
	}
}

func TestCSB2RipgrepStreamStopsOnCapAndEmit(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	root := t.TempDir()

	// emit returns false: batch stream stops early and reports truncation.
	dir := t.TempDir()
	two := csb2MatchEvent("a.go", 1, "abc", [2]int{0, 1}) + "\n" + csb2MatchEvent("a.go", 2, "abc", [2]int{0, 1}) + "\n"
	binary := csb2WriteRg(t, dir, "rg-stop", two, "", 0)
	calls := 0
	err := service.ripgrepStream(context.Background(), binary, root, SearchQuery{Pattern: "abc"}, 1, false, func(matches []SearchMatch, scanned int, isTruncated bool) bool {
		calls++
		return false
	})
	if err != nil || calls != 1 {
		t.Fatalf("emit stop: calls=%d err=%v", calls, err)
	}

	// Context cancelled from emit stops the stream and returns context.Canceled.
	cancelDir := t.TempDir()
	cancelBin := csb2WriteRg(t, cancelDir, "rg-cancel", two, "", 0)
	ctx, cancel := context.WithCancel(context.Background())
	err = service.ripgrepStream(ctx, cancelBin, root, SearchQuery{Pattern: "abc"}, 1, false, func(matches []SearchMatch, scanned int, isTruncated bool) bool {
		cancel()
		return true
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel err = %v", err)
	}

	// More than maxSearchResults matches in one event are trimmed to the cap.
	line := strings.Repeat("a", maxSearchResults+1)
	var subs []string
	for i := range maxSearchResults + 1 {
		subs = append(subs, fmt.Sprintf(`{"start":%d,"end":%d}`, i, i+1))
	}
	bigEvent := fmt.Sprintf(`{"type":"match","data":{"path":{"text":"big.go"},"lines":{"text":%q},"line_number":1,"submatches":[%s]}}`, line, strings.Join(subs, ",")) + "\n"
	capDir := t.TempDir()
	capBin := csb2WriteRg(t, capDir, "rg-cap", bigEvent, "", 0)
	var collected []SearchMatch
	capTruncated := false
	err = service.ripgrepStream(context.Background(), capBin, root, SearchQuery{Pattern: "a"}, 100, false, func(matches []SearchMatch, scanned int, isTruncated bool) bool {
		collected = append(collected, matches...)
		capTruncated = capTruncated || isTruncated
		return true
	})
	if err != nil || len(collected) != maxSearchResults || !capTruncated {
		t.Fatalf("cap: len=%d truncated=%v err=%v", len(collected), capTruncated, err)
	}
}

func TestCSB2RipgrepStreamExitCodes(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	root := t.TempDir()
	dir := t.TempDir()
	emit := func([]SearchMatch, int, bool) bool { return true }

	missing := filepath.Join(dir, "no-such-rg")
	if err := service.ripgrepStream(context.Background(), missing, root, SearchQuery{Pattern: "a"}, 10, false, emit); err == nil {
		t.Fatal("missing binary should error")
	}

	detail := csb2WriteRg(t, dir, "rg-detail", "", "ERROR boom\n", 2)
	if err := service.ripgrepStream(context.Background(), detail, root, SearchQuery{Pattern: "a"}, 10, false, emit); err == nil || !strings.Contains(err.Error(), "ERROR boom") {
		t.Fatalf("exit 2 detail = %v", err)
	}
	plain := csb2WriteRg(t, dir, "rg-plain", "", "", 2)
	if err := service.ripgrepStream(context.Background(), plain, root, SearchQuery{Pattern: "a"}, 10, false, emit); err == nil || !strings.Contains(err.Error(), "search failed") {
		t.Fatalf("exit 2 plain = %v", err)
	}
	other := csb2WriteRg(t, dir, "rg-other", "", "", 3)
	if err := service.ripgrepStream(context.Background(), other, root, SearchQuery{Pattern: "a"}, 10, false, emit); err == nil {
		t.Fatal("exit 3 should error")
	}
	noMatch := csb2WriteRg(t, dir, "rg-nomatch", "", "", 1)
	if err := service.ripgrepStream(context.Background(), noMatch, root, SearchQuery{Pattern: "a"}, 10, false, emit); err != nil {
		t.Fatalf("exit 1 should be success: %v", err)
	}
}
