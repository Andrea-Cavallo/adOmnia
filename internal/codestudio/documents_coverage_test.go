package codestudio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDocumentsCoveragePathConfinementAndDirectoryErrors(t *testing.T) {
	root := t.TempDir()
	manager := NewDocumentManager()
	project := Project{RealPath: root, RootPath: root}

	if _, err := manager.ResolveProjectPath(Project{}, "x.go"); err == nil || !strings.Contains(err.Error(), "real project root") {
		t.Fatalf("empty project root = %v", err)
	}
	if _, err := manager.ResolveProjectPath(project, "missing.go"); err == nil {
		t.Fatal("missing file resolved")
	}
	if _, err := manager.ResolveProjectPath(project, "../outside.go"); err == nil {
		t.Fatal("escaping file resolved")
	}
	if err := os.MkdirAll(filepath.Join(root, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.ResolveProjectPath(project, "dir"); err == nil || !strings.Contains(err.Error(), "folder") {
		t.Fatalf("directory as document = %v", err)
	}
	large := filepath.Join(root, "large.txt")
	if err := os.WriteFile(large, []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.resolveProjectPathLimit(project, "large.txt", 4); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("size limit = %v", err)
	}
	if _, err := manager.ResolveProjectPath(project, large); err != nil {
		t.Fatalf("absolute file refused: %v", err)
	}

	if _, err := manager.resolveDirectory(project, "missing"); err == nil {
		t.Fatal("missing directory resolved")
	}
	if _, err := manager.resolveDirectory(project, "large.txt"); err == nil || !strings.Contains(err.Error(), "not a folder") {
		t.Fatalf("file as directory = %v", err)
	}
	if _, err := manager.resolveDirectory(project, "../outside"); err == nil {
		t.Fatal("escaping directory resolved")
	}
	if _, err := manager.ListDirectory(project, "missing", false); err == nil {
		t.Fatal("ListDirectory on missing directory succeeded")
	}

	if _, err := manager.OpenDocument(testSession(root), "missing.go"); err == nil {
		t.Fatal("OpenDocument on missing file succeeded")
	}
	if _, err := manager.OpenDocument(testSession(root), "dir"); err == nil {
		t.Fatal("OpenDocument on folder succeeded")
	}

	if got := joinRelative("", "a"); got != "a" {
		t.Fatalf("joinRelative root = %q", got)
	}
	if got := joinRelative("a", "b"); got != "a/b" {
		t.Fatalf("joinRelative nested = %q", got)
	}
	relative, err := relativeDirectory(root, filepath.Join(root, "sub"))
	if err != nil || relative != "sub" {
		t.Fatalf("relativeDirectory = %q, %v", relative, err)
	}
}

func TestDocumentsCoverageSaveCheckCloseBranches(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "main.go")
	if err := os.WriteFile(path, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	manager := NewDocumentManager()
	session := testSession(root)
	opened, err := manager.OpenDocument(session, "main.go")
	if err != nil {
		t.Fatal(err)
	}
	id := opened.Document.ID
	// Reopening keeps the version.
	reopened, err := manager.OpenDocument(session, "main.go")
	if err != nil || reopened.Document.Version != opened.Document.Version {
		t.Fatalf("reopen = %+v, %v", reopened, err)
	}
	if _, err := manager.SaveDocument(session, "missing-id", "x", "", false); err == nil {
		t.Fatal("SaveDocument accepted missing document")
	}
	other := session
	other.ID = "other-session"
	if _, err := manager.SaveDocument(other, id, "x", "", false); err == nil {
		t.Fatal("SaveDocument accepted another session")
	}
	if _, err := manager.SaveDocument(session, id, strings.Repeat("x", int(MaxDocumentBytes)+1), "", false); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("too large save = %v", err)
	}
	if _, err := manager.CheckDocument(other, id, ""); err == nil {
		t.Fatal("CheckDocument accepted another session")
	}
	if _, err := manager.CheckDocument(session, "missing-id", ""); err == nil {
		t.Fatal("CheckDocument accepted missing document")
	}
	// External change reports content; same token reports unchanged.
	state, err := manager.CheckDocument(session, id, opened.DiskToken)
	if err != nil || state.Changed || state.DiskToken == "" {
		t.Fatalf("unchanged CheckDocument = %+v, %v", state, err)
	}
	if err := os.WriteFile(path, []byte("package changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	state, err = manager.CheckDocument(session, id, opened.DiskToken)
	if err != nil || !state.Changed || state.Content != "package changed\n" {
		t.Fatalf("changed CheckDocument = %+v, %v", state, err)
	}
	if _, err := manager.SaveDocument(session, id, "package forced\n", opened.DiskToken, true); err != nil {
		t.Fatal(err)
	}
	if doc, ok := manager.Get(session.ID, id); !ok || doc.Version == 1 {
		t.Fatalf("Get = %+v, %v", doc, ok)
	}
	if _, ok := manager.Get("other-session", id); ok {
		t.Fatal("Get leaked another session's document")
	}
	manager.CloseDocument("other-session", id)
	if _, ok := manager.Get(session.ID, id); !ok {
		t.Fatal("CloseDocument from another session removed the document")
	}
	manager.CloseDocument(session.ID, id)
	if _, ok := manager.Get(session.ID, id); ok {
		t.Fatal("CloseDocument did not remove the document")
	}

	// Read-only image document branches in Save and Check.
	imagePath := filepath.Join(root, "logo.png")
	if err := os.WriteFile(imagePath, []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}, 0o644); err != nil {
		t.Fatal(err)
	}
	image, err := manager.OpenDocument(session, "logo.png")
	if err != nil {
		t.Fatal(err)
	}
	if !image.Document.ReadOnly || image.Document.Language != "image" {
		t.Fatalf("image document = %+v", image.Document)
	}
	if _, err := manager.SaveDocument(session, image.Document.ID, "x", image.DiskToken, true); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("read-only save = %v", err)
	}
	disk, err := manager.CheckDocument(session, image.Document.ID, "token")
	if err != nil || disk.Changed || disk.DiskToken != "token" {
		t.Fatalf("read-only check = %+v, %v", disk, err)
	}
	manager.CloseSession(session.ID)
	if _, ok := manager.Get(session.ID, image.Document.ID); ok {
		t.Fatal("CloseSession did not remove documents")
	}
	manager.CloseSession("unused")
}

func TestDocumentsCoverageExternalAccessAndListing(t *testing.T) {
	root := t.TempDir()
	allowed := filepath.Join(root, "allowed")
	outside := filepath.Join(root, "outside")
	if err := os.MkdirAll(allowed, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(allowed, "lib.go")
	if err := os.WriteFile(file, []byte("package lib\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(outside, "secret.go")
	if err := os.WriteFile(outsideFile, []byte("package secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	manager := NewDocumentManager()
	session := Session{ID: "external"}
	opened, err := manager.OpenExternalDocument(session, file, []string{allowed})
	if err != nil {
		t.Fatal(err)
	}
	if !opened.Document.ReadOnly || !opened.Document.External || opened.Document.RelativePath == "" {
		t.Fatalf("external document = %+v", opened.Document)
	}
	if _, err := manager.OpenExternalDocument(session, outsideFile, []string{allowed}); err == nil {
		t.Fatal("external document outside allowed roots accepted")
	}
	if _, err := manager.OpenExternalDocument(session, filepath.Join(root, "missing.go"), []string{allowed}); err == nil {
		t.Fatal("missing external document accepted")
	}
	if _, err := resolveExternalPath(file, nil); err == nil {
		t.Fatal("resolveExternalPath with no roots accepted")
	}
	if withinAnyRoot(file, []string{"", filepath.Join(root, "missing-root")}) {
		t.Fatal("withinAnyRoot accepted blank/missing roots")
	}

	entries, err := manager.ListExternalDirectory(allowed, []string{allowed})
	if err != nil || len(entries) != 1 || entries[0].Name != "lib.go" || entries[0].Directory {
		t.Fatalf("ListExternalDirectory = %+v, %v", entries, err)
	}
	if _, err := manager.ListExternalDirectory(outside, []string{allowed}); err == nil {
		t.Fatal("ListExternalDirectory outside roots accepted")
	}
	if _, err := manager.ListExternalDirectory(filepath.Join(allowed, "missing"), []string{allowed}); err == nil {
		t.Fatal("ListExternalDirectory missing accepted")
	}
}

func TestDocumentsCoverageImagesAndLanguageHelpers(t *testing.T) {
	cases := map[string]string{
		"a.bmp": "image/bmp", "a.ico": "image/x-icon", "a.avif": "image/avif", "a.svg": "image/svg+xml",
		"a.txt": "", "a": "",
	}
	for name, want := range cases {
		got, ok := imageMimeType(name)
		if got != want || ok != (want != "") {
			t.Fatalf("imageMimeType(%q) = %q, %v", name, got, ok)
		}
	}
	dir := t.TempDir()
	if _, _, _, err := readImageFile(dir); err == nil || !strings.Contains(err.Error(), "folder") {
		t.Fatalf("readImageFile folder = %v", err)
	}
	if _, _, _, err := readImageFile(filepath.Join(dir, "missing.png")); err == nil {
		t.Fatal("readImageFile missing = nil")
	}
	big := filepath.Join(dir, "big.png")
	if err := os.WriteFile(big, make([]byte, int(MaxDocumentBytes)+1), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := readImageFile(big); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("readImageFile too large = %v", err)
	}

	for path, want := range map[string]string{
		"web/static/App.TS": "typescript",
		".env.local":        "ini",
		"go.work":           "go",
		"go.work.sum":       "gosum",
		"Cargo.lock":        "toml",
		"Containerfile":     "dockerfile",
		"Makefile":          "makefile",
		"x.mk":              "makefile",
		"unknown.xyz":       "plaintext",
	} {
		if got := languageForPath(path); got != want {
			t.Fatalf("languageForPath(%q) = %q, want %q", path, got, want)
		}
	}

	// compareFolded ASCII and Unicode branches.
	if compareFolded("alpha", "ALPHA") != 0 || compareFolded("a", "B") >= 0 || compareFolded("longer", "long") <= 0 {
		t.Fatal("compareFolded ASCII branch failed")
	}
	if compareFolded("é", "É") != 0 || compareFolded("é", "z") <= 0 {
		t.Fatal("compareFolded Unicode branch failed")
	}
	if compareFoldedUnicode("a", "ab") >= 0 || compareFoldedUnicode("ab", "a") <= 0 || compareFoldedUnicode("a", "a") != 0 {
		t.Fatal("compareFoldedUnicode prefix branch failed")
	}
	if utf8.RuneLen('é') == 0 {
		t.Fatal("unreachable")
	}

	entries := []FileEntry{
		{Name: "b.go", Directory: false},
		{Name: "A", Directory: true},
		{Name: "a.go", Directory: false},
		{Name: "B", Directory: true},
	}
	sortFileEntries(entries)
	got := []string{entries[0].Name, entries[1].Name, entries[2].Name, entries[3].Name}
	if strings.Join(got, ",") != "A,B,a.go,b.go" {
		t.Fatalf("sortFileEntries = %v", got)
	}
	if !isIgnoredDirectory(".git") {
		t.Fatal(".git should be ignored")
	}
	if skipWalkDirectory(filepath.Join(dir, "node_modules"), "node_modules") != true {
		t.Fatal("node_modules should be skipped")
	}
}
