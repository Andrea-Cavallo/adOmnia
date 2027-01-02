package rust

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestDocPlanSaysThatItRunsProjectCode(t *testing.T) {
	project := fakeCargoProject(t)
	plan, err := project.DocPlan(false)
	if err != nil || plan.Command != "cargo doc --no-deps --package app" || !strings.Contains(plan.Note, "build.rs") || !strings.Contains(plan.Note, "procedural macros") || !strings.Contains(plan.Note, filepath.Dir(project.Workspace)) {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	if plan, err = project.DocPlan(true); err != nil || plan.Command != "cargo doc --package app" {
		t.Fatalf("with dependencies = %q, %v", plan.Command, err)
	}
	project.Package = ""
	if plan, err = project.DocPlan(false); err != nil || plan.Command != "cargo doc --no-deps --workspace" {
		t.Fatalf("virtual workspace = %q, %v", plan.Command, err)
	}
}

func TestDocOutputKeepsThePageCargoReports(t *testing.T) {
	for line, want := range map[string]string{
		"   Generated /work/target/doc/app/index.html":                                         "/work/target/doc/app/index.html",
		"   Generated /my work/target/doc/app/index.html and 1 other file":                     "/my work/target/doc/app/index.html",
		"\x1b[1m\x1b[92m   Generated\x1b[0m /work/target/doc/app/index.html and 3 other files": "/work/target/doc/app/index.html",
		"    Finished `dev` profile":                                                           "",
	} {
		output := &DocOutput{}
		output.Tap("stdout", []byte("   Generated /printed/by/a/macro/doc/x/index.html\n"))
		for _, piece := range strings.SplitAfter(line+"\r\n", " ") { // cargo writes a status line in pieces
			output.Tap("stderr", []byte(piece))
		}
		if got := output.Index(); got != want {
			t.Errorf("%q = %q, want %q", line, got, want)
		}
	}
}

func TestDocSiteServesOnlyADocumentationFolder(t *testing.T) {
	root := t.TempDir()
	index := writeFile(t, root, "target/doc/app/index.html", "<html>")
	site, page, err := DocSite(index)
	if err != nil || site != filepath.Join(root, "target", "doc") || page != "app/index.html" {
		t.Errorf("site = %q, %q, %v", site, page, err)
	}
	for _, path := range []string{"", "target/doc/app/index.html", writeFile(t, root, "etc/app/index.html", ""), writeFile(t, root, "doc/app/other.html", ""), filepath.Join(root, "doc", "gone", "index.html")} {
		if site, _, err := DocSite(path); err == nil {
			t.Errorf("%q = %q, want an error", path, site)
		}
	}
}
