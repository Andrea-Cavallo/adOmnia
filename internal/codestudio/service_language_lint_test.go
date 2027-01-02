package codestudio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lint"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/declared/blood"
)

const (
	bloodLintFinding = `{"rule":"unused_local","severity":"warning","def_name":"shop.main","span":{"file":"src/main.blood","line":1,"col":8},"message":"unused","suggestion":"remove it","fixable":true}`
	bloodMainFile    = "apps/shop/src/main.blood"
	bloodMainText    = "module shop\n"
)

func bloodLintOutput(findings string) string {
	return `echo '{"schema_version":1,"count":1,"findings":[` + findings + `]}'`
}

// fakeBloodFix answers a fix that rewrites the main file.
const fakeBloodFix = `printf 'module fixed\n' > src/main.blood; echo '{"ok":true,"lint":{"findings":[]},"sites":1,"written":true}'`

func TestLintLanguageProjectReportsTheFindings(t *testing.T) {
	fakeBloodOnPath(t, bloodLintOutput(bloodLintFinding)+"; exit 1")
	service, session := openBloodProject(t, true)
	result, err := service.LintLanguageProject(t.Context(), string(session.ID), blood.ID)
	if err != nil || result.IssueCount != 1 || len(result.Reports) != 1 || result.Error != "" {
		t.Fatalf("result = %+v, %v", result, err)
	}
	report := result.Reports[0]
	if report.RelativePath != bloodMainFile || report.URI != fileURI(filepath.Join(session.Project.RealPath, filepath.FromSlash(bloodMainFile))) || report.DocumentID == "" {
		t.Errorf("report = %+v", report)
	}
	want := EditorDiagnostic{Range: EditorRange{StartLine: 1, StartColumn: 8, EndLine: 1, EndColumn: 9}, Severity: 2, Message: "unused\nhelp: remove it", Source: "blood lint", Code: "unused_local"}
	if got := report.Diagnostics[0]; got.Range != want.Range || got.Severity != want.Severity || got.Message != want.Message || got.Source != want.Source || got.Code != want.Code {
		t.Errorf("diagnostic = %+v", got)
	}
}

func TestLintLanguageProjectKeepsTheFindingsOfTheOtherProjects(t *testing.T) {
	fakeBloodOnPath(t, `if [ -e broken ]; then echo '{"ok":false,"diagnostics":["src/main.blood:1:1: unknown name y"]}'; exit 1; fi; `+bloodLintOutput(bloodLintFinding))
	root := t.TempDir()
	for _, name := range []string{"apps/shop", "apps/broken"} {
		writeFixtureFile(t, root, name+"/package.blood", bloodTestManifest)
		writeFixtureFile(t, root, name+"/src/main.blood", bloodMainText)
	}
	writeFixtureFile(t, root, "apps/broken/broken", "")
	service, id := openTrustedFolder(t, root)
	result, err := service.LintLanguageProject(t.Context(), id, blood.ID)
	if err != nil || result.IssueCount != 1 || !strings.Contains(result.Error, "apps/broken: src/main.blood:1:1: unknown name y") {
		t.Fatalf("result = %+v, %v", result, err)
	}
	// A fix that covers only a part of the projects is not offered.
	if _, err := service.PreviewLanguageLintFix(t.Context(), id, blood.ID); err == nil || !strings.Contains(err.Error(), "unknown name y") {
		t.Fatalf("preview = %v", err)
	}
}

func TestLintLanguageProjectShowsTheCompilerError(t *testing.T) {
	fakeBloodOnPath(t, `echo '{"ok":false,"diagnostics":["src/main.blood:1:1: unknown name y"]}'; exit 1`)
	service, session := openBloodProject(t, true)
	if _, err := service.LintLanguageProject(t.Context(), string(session.ID), blood.ID); err == nil || !strings.Contains(err.Error(), "unknown name y") {
		t.Fatalf("error = %v", err)
	}
}

func TestLanguageLintRunsNothingWithoutTrust(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	fakeBloodOnPath(t, "touch '"+marker+"'")
	service, session := openBloodProject(t, false)
	id := string(session.ID)
	for name, run := range map[string]func() error{
		"lint":    func() error { _, err := service.LintLanguageProject(t.Context(), id, blood.ID); return err },
		"preview": func() error { _, err := service.PreviewLanguageLintFix(t.Context(), id, blood.ID); return err },
		"apply":   func() error { _, err := service.ApplyLanguageLintFix(id, blood.ID, "any", true); return err },
	} {
		if err := run(); err == nil || !strings.Contains(err.Error(), "trust the project") {
			t.Errorf("%s = %v", name, err)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("blood ran in an untrusted project")
	}
}

func TestLanguageLintNeedsALinterAndAProject(t *testing.T) {
	service, session := openBloodProject(t, true)
	if _, err := service.LintLanguageProject(t.Context(), string(session.ID), "css"); err == nil || !strings.Contains(err.Error(), "no project linter") {
		t.Errorf("no linter = %v", err)
	}
	root := t.TempDir()
	writeFixtureFile(t, root, "a.txt", "a")
	empty, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetToolAuthorization(string(empty.ID), true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.LintLanguageProject(t.Context(), string(empty.ID), blood.ID); err == nil || !strings.Contains(err.Error(), "no Blood project") {
		t.Errorf("no project = %v", err)
	}
}

func previewBloodFix(t *testing.T) (*Service, string, string, LanguageLintFix) {
	t.Helper()
	fakeBloodOnPath(t, fakeBloodFix)
	service, session := openBloodProject(t, true)
	preview, err := service.PreviewLanguageLintFix(t.Context(), string(session.ID), blood.ID)
	if err != nil {
		t.Fatal(err)
	}
	return service, string(session.ID), filepath.Join(session.Project.RealPath, filepath.FromSlash(bloodMainFile)), preview
}

func assertFile(t *testing.T, path, want string) {
	t.Helper()
	if data, err := os.ReadFile(path); err != nil || string(data) != want {
		t.Fatalf("%s = %q, %v", path, data, err)
	}
}

func TestLanguageLintFixIsPreviewedThenApplied(t *testing.T) {
	service, id, path, preview := previewBloodFix(t)
	assertFile(t, path, bloodMainText)
	files := preview.Change.Files
	if preview.ID == "" || len(files) != 1 || files[0].RelativePath != bloodMainFile || files[0].OriginalContent != bloodMainText || files[0].NewContent != "module fixed\n" {
		t.Fatalf("preview = %+v", preview)
	}
	if _, err := service.ApplyLanguageLintFix(id, blood.ID, preview.ID, false); err == nil || !strings.Contains(err.Error(), "confirmation") {
		t.Fatalf("unconfirmed = %v", err)
	}
	assertFile(t, path, bloodMainText)
	changed, err := service.ApplyLanguageLintFix(id, blood.ID, preview.ID, true)
	if err != nil || len(changed.Files) != 1 || changed.Files[0] != bloodMainFile || len(changed.WithoutHistory) != 0 {
		t.Fatalf("changed = %v, %v", changed, err)
	}
	assertFile(t, path, "module fixed\n")
	revisions, err := service.history.List(SessionID(id), bloodMainFile)
	if err != nil || len(revisions) != 2 || revisions[1].Label != "Before lint fixes" {
		t.Fatalf("history = %+v, %v", revisions, err)
	}
	if _, err := service.ApplyLanguageLintFix(id, blood.ID, preview.ID, true); err == nil || !strings.Contains(err.Error(), "preview the fixes again") {
		t.Fatalf("applied twice = %v", err)
	}
}

func TestLanguageLintFixRefusesAChangedFile(t *testing.T) {
	service, id, path, preview := previewBloodFix(t)
	if err := os.WriteFile(path, []byte("module typed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ApplyLanguageLintFix(id, blood.ID, preview.ID, true); err == nil || !strings.Contains(err.Error(), "changed after the preview") {
		t.Fatalf("error = %v", err)
	}
	assertFile(t, path, "module typed\n")
}

func TestLanguageLintFixWaitsForUnsavedFiles(t *testing.T) {
	service, id, path, preview := previewBloodFix(t)
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "notes.txt"), []byte("notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := service.RememberBuffer(id, "apps/shop/src/notes.txt", "other language", ""); err != nil {
		t.Fatal(err)
	}
	if err := service.RememberBuffer(id, bloodMainFile, "module typing\n", ""); err != nil {
		t.Fatal(err)
	}
	_, previewError := service.PreviewLanguageLintFix(t.Context(), id, blood.ID)
	_, applyError := service.ApplyLanguageLintFix(id, blood.ID, preview.ID, true)
	for _, err := range []error{previewError, applyError} {
		if err == nil || !strings.Contains(err.Error(), "save "+bloodMainFile) {
			t.Fatalf("error = %v", err)
		}
	}
	assertFile(t, path, bloodMainText)
	// The same text as on disk is not an unsaved change.
	if err := service.RememberBuffer(id, bloodMainFile, bloodMainText, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ApplyLanguageLintFix(id, blood.ID, preview.ID, true); err != nil {
		t.Fatal(err)
	}
}

func TestAnEditSavedWhileAnotherProjectIsFixedIsNotOverwritten(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "apps", "a", "src", "main.blood")
	// The fix of the second project runs while the user saves a file of the first one.
	fakeBloodOnPath(t, "if [ -e second ]; then printf 'module typed\\n' > '"+first+"'; fi; "+fakeBloodFix)
	for _, name := range []string{"apps/a", "apps/b"} {
		writeFixtureFile(t, root, name+"/package.blood", bloodTestManifest)
		writeFixtureFile(t, root, name+"/src/main.blood", bloodMainText)
	}
	writeFixtureFile(t, root, "apps/b/second", "")
	service, id := openTrustedFolder(t, root)
	preview, err := service.PreviewLanguageLintFix(t.Context(), id, blood.ID)
	if err != nil || len(preview.Change.Files) != 2 || preview.Change.Files[0].OriginalContent != bloodMainText {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
	if _, err := service.ApplyLanguageLintFix(id, blood.ID, preview.ID, true); err == nil || !strings.Contains(err.Error(), "changed after the preview") {
		t.Fatalf("apply = %v", err)
	}
	assertFile(t, first, "module typed\n")
	assertFile(t, filepath.Join(root, "apps", "b", "src", "main.blood"), bloodMainText)
}

func openTrustedFolder(t *testing.T, root string) (*Service, string) {
	t.Helper()
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetToolAuthorization(string(session.ID), true); err != nil {
		t.Fatal(err)
	}
	return service, string(session.ID)
}

func TestLanguageLintFixWithNothingToChange(t *testing.T) {
	fakeBloodOnPath(t, bloodLintOutput(""))
	service, session := openBloodProject(t, true)
	preview, err := service.PreviewLanguageLintFix(t.Context(), string(session.ID), blood.ID)
	if err != nil || preview.ID != "" || len(preview.Change.Files) != 0 || preview.Change.Files == nil {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
}

func TestLanguageLintFixSaysWhenHistoryKeepsNothing(t *testing.T) {
	service, id, path, _ := previewBloodFix(t)
	large := strings.Repeat("// long\n", maxHistoryRevisionBytes/8+1)
	if err := os.WriteFile(path, []byte(large), 0o600); err != nil {
		t.Fatal(err)
	}
	preview, err := service.PreviewLanguageLintFix(t.Context(), id, blood.ID)
	if err != nil {
		t.Fatal(err)
	}
	applied, err := service.ApplyLanguageLintFix(id, blood.ID, preview.ID, true)
	if err != nil || len(applied.Files) != 1 || len(applied.WithoutHistory) != 1 || applied.WithoutHistory[0] != bloodMainFile {
		t.Fatalf("applied = %+v, %v", applied, err)
	}
}

func TestADiscardedLintFixCannotBeApplied(t *testing.T) {
	service, id, path, preview := previewBloodFix(t)
	service.DiscardLanguageLintFix(id, blood.ID, "another")
	if len(service.lintFixes.pending) != 1 {
		t.Fatal("another preview was dropped")
	}
	service.DiscardLanguageLintFix(id, blood.ID, preview.ID)
	if len(service.lintFixes.pending) != 0 {
		t.Fatal("the preview stayed in memory")
	}
	if _, err := service.ApplyLanguageLintFix(id, blood.ID, preview.ID, true); err == nil {
		t.Fatal("applied")
	}
	assertFile(t, path, bloodMainText)
}

func TestALintFixOfAClosedProjectIsNotKept(t *testing.T) {
	service, id, _, _ := previewBloodFix(t)
	session, err := service.session(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.CloseSession(id); err != nil {
		t.Fatal(err)
	}
	fix := lint.Fix{Files: []lint.FixedFile{{Path: "a", Original: "1", Fixed: "2"}}}
	if _, err := service.rememberLintFix(t.Context(), lintFixKey{session.ID, blood.ID}, fix); err == nil || len(service.lintFixes.pending) != 0 {
		t.Fatalf("kept for a closed project: %v", err)
	}
}

func TestClosingTheProjectDropsItsLintFix(t *testing.T) {
	service, id, _, _ := previewBloodFix(t)
	if err := service.CloseSession(id); err != nil {
		t.Fatal(err)
	}
	if len(service.lintFixes.pending) != 0 {
		t.Fatal("the preview stayed in memory")
	}
}
