package blood

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lint"
)

const lintManifest = "Package { name: \"shop\", version: \"0.1.0\" }\n"

// fakeBlood makes body the blood command of this machine.
func fakeBlood(t *testing.T, body string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake command is a shell script")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, ID), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil { //nolint:gosec // it has to run
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func lintProject(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root = filepath.Join(root, "my shop")
	writeProjectFile(t, root, packageManifest, lintManifest)
	writeProjectFile(t, root, "src/main.blood", "namespace shop\nlet città = \"😀\" let unused = 1\n")
	return root
}

func lintDocument(findings string) string {
	return `{"schema_version":1,"count":1,"errors":0,"warnings":1,"advice":0,"findings":[` + findings + `]}`
}

func TestParseLintReport(t *testing.T) {
	root := lintProject(t)
	source := "namespace shop\nlet città = \"😀\" let unused = 1\n"
	low := strings.Index(source, "unused")
	span := func(extra string) string {
		return `"span":{"file":"src/main.blood","line":2,"col":21` + extra + `}`
	}
	head := `{"rule":"unused_local","tier":"style","severity":"warning","def_name":"shop.main","site":{"kind":"whole"},`
	tail := `,"message":"unused is never read","suggestion":"remove it","fixable":true}`
	main := filepath.Join(root, "src", "main.blood")
	want := lint.Finding{
		Path: main, Line: 2, Column: 22, EndLine: 2, EndColumn: 28, Severity: lint.SeverityWarning,
		Code: "unused_local", Message: "unused is never read", Help: "remove it", Fixable: true,
	}
	short := want
	short.EndColumn = 23
	noColumn := want
	noColumn.Column, noColumn.EndColumn = 1, 2
	noSpan := lint.Finding{
		Path: filepath.Join(root, packageManifest), Line: 1, Column: 1, EndLine: 1, EndColumn: 2, Severity: lint.SeverityInformation,
		Code: "public_docs", Message: "shop.main: no documentation",
	}
	for name, test := range map[string]struct {
		finding string
		want    lint.Finding
	}{
		"UTF-16 columns":      {head + span(`,"byte_lo":`+strconv.Itoa(low)+`,"byte_hi":`+strconv.Itoa(low+6)) + tail, want},
		"no byte offsets":     {head + span("") + tail, short},
		"offsets of old text": {head + span(`,"byte_lo":900,"byte_hi":4294967295`) + tail, short},
		"no column":           {head + `"span":{"file":"src/main.blood","line":2,"col":null}` + tail, noColumn},
		"absolute file":       {head + `"span":{"file":` + strconv.Quote(main) + `,"line":2,"col":21}` + tail, short},
		"advice without a span": {`{"rule":"public_docs","severity":"advice","def_name":"shop.main",
			"message":"no documentation","suggestion":null,"fixable":false}`, noSpan},
	} {
		t.Run(name, func(t *testing.T) {
			result, err := parseLint(lintScope{root: root}, lint.Output{Stdout: []byte(lintDocument(test.finding) + "\n"), ExitCode: 1})
			if err != nil || len(result.Findings) != 1 || result.Findings[0] != test.want {
				t.Fatalf("got  %+v, %v\nwant %+v", result.Findings, err, test.want)
			}
		})
	}
}

func TestParseLintErrors(t *testing.T) {
	for name, test := range map[string]struct {
		output lint.Output
		want   string
	}{
		"bad config":     {lint.Output{Stdout: []byte(`{"ok":false,"error":"invalid_config","message":"blood-lint.json: unknown rule x"}`), ExitCode: 2}, "blood-lint.json: unknown rule x"},
		"compile error":  {lint.Output{Stdout: []byte(`{"route":"query-v2","ok":false,"diagnostics":["src/main.blood:2:5: unknown name y","src/b.blood:1:1: bad"]}`), ExitCode: 1}, "src/main.blood:2:5: unknown name y\nsrc/b.blood:1:1: bad"},
		"garbage":        {lint.Output{Stdout: []byte("hello")}, "unexpected output of `blood lint`: hello"},
		"text on stderr": {lint.Output{Stderr: []byte("blood: toolchain 0.0.40 is not installed"), ExitCode: 2}, "toolchain 0.0.40 is not installed"},
		"nothing":        {lint.Output{}, "unexpected output"},
		"another shape":  {lint.Output{Stdout: []byte(`{"ok":true}`)}, "unexpected output"},
		"no rule":        {lint.Output{Stdout: []byte(lintDocument(`{"severity":"warning","message":"x"}`))}, "unexpected output"},
		"new severity":   {lint.Output{Stdout: []byte(lintDocument(`{"rule":"r","severity":"fatal","message":"x"}`))}, "unexpected output"},
	} {
		t.Run(name, func(t *testing.T) {
			result, err := parseLint(lintScope{root: t.TempDir()}, test.output)
			if err == nil || !strings.Contains(err.Error(), test.want) || result.Findings != nil {
				t.Fatalf("got %+v, %v", result, err)
			}
		})
	}
}

func TestAFindingWithoutAPlaceOfAMemberStaysInTheMember(t *testing.T) {
	scope := lintScope{root: lintProject(t), operand: "apps/a b/"}
	document := lintDocument(`{"rule":"r","severity":"advice","message":"m"}`)
	result, err := parseLint(scope, lint.Output{Stdout: []byte(document)})
	if want := filepath.Join(scope.root, "apps", "a b", packageManifest); err != nil || result.Findings[0].Path != want {
		t.Fatalf("got %+v, %v", result, err)
	}
}

func TestLintRunsInTheManifestRoot(t *testing.T) {
	root := lintProject(t)
	log := filepath.Join(t.TempDir(), "log")
	fakeBlood(t, `printf '%s|%s|%s\n' "$PWD" "$*" "$BLOOD_TOOLCHAIN_AUTO" >> '`+log+`'; echo '`+lintDocument("")+`'`)
	writeProjectFile(t, root, workspaceManifest, "Workspace { members: [\"apps/a b\"] }\n")
	if err := os.Remove(filepath.Join(root, packageManifest)); err != nil {
		t.Fatal(err)
	}
	member := filepath.Join(root, "apps", "a b")
	writeProjectFile(t, root, "apps/a b/package.blood", lintManifest)
	linter := New().(lint.ProjectLinter)
	for _, directory := range []string{root, member} {
		if result, err := linter.Lint(t.Context(), directory); err != nil || len(result.Findings) != 0 {
			t.Fatalf("%s: %+v, %v", directory, result, err)
		}
	}
	data, _ := os.ReadFile(log)
	if want := root + "|--json lint|0\n" + root + "|--json lint apps/a b/|0\n"; string(data) != want {
		t.Fatalf("runs:\n%swant:\n%s", data, want)
	}
}

func TestLintRootsRunsAWorkspaceOnce(t *testing.T) {
	root := lintProject(t)
	writeProjectFile(t, root, "mono/workspace.blood", "Workspace { members: [\"a\", \"b\"] }\n")
	for _, name := range []string{"mono/a", "mono/b"} {
		writeProjectFile(t, root, name+"/package.blood", lintManifest)
	}
	mono, a, b := filepath.Join(root, "mono"), filepath.Join(root, "mono", "a"), filepath.Join(root, "mono", "b")
	grouper := New().(lint.RootsGrouper)
	if got := grouper.LintRoots(root, []string{root, a, b}); len(got) != 2 || got[0] != root || got[1] != mono {
		t.Errorf("whole project = %v", got)
	}
	// The workspace is above the opened folder: only the opened member is linted.
	if got := grouper.LintRoots(a, []string{a}); len(got) != 1 || got[0] != a {
		t.Errorf("opened member = %v", got)
	}
}

func TestAMemberFolderIsNeverReadAsAFlag(t *testing.T) {
	root := lintProject(t)
	writeProjectFile(t, root, workspaceManifest, "Workspace { members: [\"-tools\"] }\n")
	writeProjectFile(t, root, "-tools/package.blood", lintManifest)
	fakeBlood(t, "")
	scope, err := newLintScope(filepath.Join(root, "-tools"))
	if err != nil || scope.operand != "./-tools/" {
		t.Fatalf("scope = %+v, %v", scope, err)
	}
}

func TestPreviewFixNeverWritesTheProject(t *testing.T) {
	root := lintProject(t)
	temporary := t.TempDir()
	t.Setenv("TMPDIR", temporary)
	writeProjectFile(t, root, ".blood/store/big", "cache")
	writeProjectFile(t, root, "target/app", "output")
	main := filepath.Join(root, "src", "main.blood")
	before, _ := os.ReadFile(main)
	fakeBlood(t, `[ "$*" = "--json lint --fix" ] || exit 9
[ -e .blood ] || [ -e target ] && exit 8
mkdir .blood; echo x > .blood/cache
printf 'namespace shop\n' > src/main.blood
echo '{"ok":false,"lint":`+lintDocument("")+`,"sites":1,"written":true,"remaining":2,"unported":0}'; exit 1`)
	changes, err := New().(lint.ProjectLinter).PreviewFix(t.Context(), root)
	if err != nil || len(changes) != 1 || changes[0] != (lint.FixedFile{Path: main, Original: string(before), Fixed: "namespace shop\n"}) {
		t.Fatalf("changes = %q, %v", changes, err)
	}
	if after, _ := os.ReadFile(main); string(after) != string(before) {
		t.Fatal("the project changed")
	}
	if left, _ := os.ReadDir(temporary); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}

	fakeBlood(t, `printf 'half' > src/main.blood; echo '{"ok":false,"error":"path_denied","message":"cannot write"}'; exit 1`)
	if changes, err := New().(lint.ProjectLinter).PreviewFix(t.Context(), root); err == nil || !strings.Contains(err.Error(), "cannot write") || changes != nil {
		t.Fatalf("failed fix = %v, %v", changes, err)
	}
}

func TestLintStopsWithItsContext(t *testing.T) {
	root := lintProject(t)
	temporary := t.TempDir()
	t.Setenv("TMPDIR", temporary)
	fakeBlood(t, "sleep 30")
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := New().(lint.ProjectLinter).PreviewFix(ctx, root); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v", err)
	}
	if left, _ := os.ReadDir(temporary); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func TestLintWithoutBloodSaysHowToGetIt(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if _, err := New().(lint.ProjectLinter).Lint(t.Context(), lintProject(t)); err == nil || !strings.Contains(err.Error(), "not on PATH") {
		t.Fatalf("error = %v", err)
	}
}
