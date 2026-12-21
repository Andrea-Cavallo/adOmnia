package codestudio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/langserver"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/java"
)

// jcovFakeVineflowerJava is a stand-in for the project JVM: in vine-* modes it writes a fake
// decompiled source into the staging folder, or fails, like Vineflower does.
const jcovFakeVineflowerJava = `package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"time"
)

func main() {
	mode := os.Getenv("JCOV_FAKE_JAVA_MODE")
	switch mode {
	case "sleep":
		time.Sleep(10 * time.Minute)
	case "vine-fail":
		os.Stderr.WriteString("vineflower exploded\nsecond line")
		os.Exit(2)
	case "vine-folder":
		staging := os.Args[len(os.Args)-1]
		_ = os.MkdirAll(filepath.Join(staging, "gen"), 0o755)
		_ = os.WriteFile(filepath.Join(staging, "gen", "Foo.java"), []byte("package gen; class Foo {}\n"), 0o644)
	case "vine-archive":
		jar := os.Args[len(os.Args)-2]
		staging := os.Args[len(os.Args)-1]
		_ = os.MkdirAll(staging, 0o755)
		out, _ := os.Create(filepath.Join(staging, filepath.Base(jar)))
		archive := zip.NewWriter(out)
		entry, _ := archive.Create("gen/Bar.java")
		_, _ = entry.Write([]byte("package gen; class Bar {}\n"))
		_ = archive.Close()
		_ = out.Close()
	default:
		os.Exit(1)
	}
}
`

func TestJavaDecompilerInstallPreviewAndValidation(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	service.toolsRoot = t.TempDir()
	session, err := service.OpenProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	if _, err := service.PreviewJavaDecompilerInstall("missing"); err == nil {
		t.Fatal("preview for missing session must fail")
	}
	plan, err := service.PreviewJavaDecompilerInstall(id)
	if err != nil || plan.Task != "java-decompiler" {
		t.Fatalf("decompiler plan = %+v, %v", plan, err)
	}
	if _, err := service.InstallJavaDecompiler(id, false); err == nil || !strings.Contains(err.Error(), "confirmation") {
		t.Fatalf("unconfirmed install = %v", err)
	}
	if _, err := service.InstallJavaDecompiler("missing", true); err == nil {
		t.Fatal("missing session install must fail")
	}
	if _, err := service.InstallJavaDecompiler(id, true); err == nil || !strings.Contains(err.Error(), "trust") {
		t.Fatalf("untrusted install = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	originalTools := service.toolsRoot
	service.toolsRoot = ""
	if _, err := service.InstallJavaDecompiler(id, true); err == nil || !strings.Contains(err.Error(), "tools folder") {
		t.Fatalf("install without tools root = %v", err)
	}
	original, err := service.PreviewJavaDecompilerInstall(id)
	if err == nil || !strings.Contains(err.Error(), "tools folder") {
		t.Fatalf("preview without tools root = %+v, %v", original, err)
	}
	service.toolsRoot = originalTools

	// DecompileJavaJar validation: session, trust, relative path and absolute missing jar.
	if _, err := service.DecompileJavaJar("missing", "lib.jar"); err == nil {
		t.Fatal("missing session must fail")
	}
	untrustedService := NewService(&memoryStore{}, nil)
	t.Cleanup(untrustedService.Shutdown)
	untrusted, err := untrustedService.OpenProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := untrustedService.DecompileJavaJar(string(untrusted.ID), "lib.jar"); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted decompile = %v", err)
	}
	if _, err := service.DecompileJavaJar(id, "missing.jar"); err == nil {
		t.Fatal("missing relative jar must fail")
	}
	if _, err := service.DecompileJavaJar(id, filepath.Join(t.TempDir(), "missing.jar")); err == nil {
		t.Fatal("missing absolute jar must fail")
	}
}

func TestJavaDecompilerRunsTheJVMAndFillsTheCache(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	service.toolsRoot = t.TempDir()
	jdkHome := jcovJDKWithGoProgram(t, "17.0.9", jcovFakeVineflowerJava)
	root := t.TempDir()
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if err := service.SetJavaJDK(id, jdkHome); err != nil {
		t.Fatal(err)
	}
	// Install a placeholder decompiler jar next to the tools root.
	decompiler := java.DecompilerJar(service.toolsRoot)
	if err := os.MkdirAll(filepath.Dir(decompiler), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(decompiler, []byte("jar"), 0o644); err != nil {
		t.Fatal(err)
	}

	jar := jcovWrite(t, root, "libs/demo.jar", "not really a jar, only a file for the fake decompiler")
	directory, err := java.DecompiledJarDirectory(langserver.VirtualDocumentsRoot(), jar)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(directory) })

	// Failure path: fake JVM writes to stderr and exits non-zero; the staging folder is removed.
	t.Setenv("JCOV_FAKE_JAVA_MODE", "vine-fail")
	if err := service.decompileInto(session, jar, directory); err == nil || !strings.Contains(err.Error(), "decompiler failed on demo.jar") || !strings.Contains(err.Error(), "vineflower exploded") {
		t.Fatalf("failing decompile = %v", err)
	}

	// Folder layout success path.
	t.Setenv("JCOV_FAKE_JAVA_MODE", "vine-folder")
	if err := service.decompileInto(session, jar, directory); err != nil {
		t.Fatal(err)
	}
	if !java.Decompiled(directory) {
		t.Fatal("cache folder must be marked decompiled")
	}
	if _, err := os.Stat(filepath.Join(directory, "gen", "Foo.java")); err != nil {
		t.Fatalf("decompiled source missing: %v", err)
	}
	// Already decompiled: a second run is a no-op.
	t.Setenv("JCOV_FAKE_JAVA_MODE", "vine-fail")
	if err := service.decompileInto(session, jar, directory); err != nil {
		t.Fatalf("cached decompile = %v", err)
	}

	// Archive layout success path through DecompileJavaJar with a relative jar.
	archiveJar := jcovWrite(t, root, "libs/archive.jar", "archive placeholder")
	archiveDir, err := java.DecompiledJarDirectory(langserver.VirtualDocumentsRoot(), archiveJar)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(archiveDir) })
	t.Setenv("JCOV_FAKE_JAVA_MODE", "vine-archive")
	source, err := service.DecompileJavaJar(id, "libs/archive.jar")
	if err != nil {
		t.Fatal(err)
	}
	if source.Kind != "java-decompiled" || source.ModulePath != "archive.jar" || len(source.Files) == 0 {
		t.Fatalf("decompiled source = %+v", source)
	}
}

func TestDecompiledLibraryCacheAndFallback(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	service.toolsRoot = t.TempDir()
	root := t.TempDir()
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}

	group, artifact, version := "com.acme", "demo", "1.0.0"
	cached := java.DecompiledLibraryDirectory(langserver.VirtualDocumentsRoot(), group, artifact, version)
	t.Cleanup(func() { _ = os.RemoveAll(cached) })
	if err := os.MkdirAll(filepath.Join(cached, "gen"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cached, "gen", "Cached.java"), []byte("class Cached {}"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A pre-existing cache is returned even for an untrusted project.
	if err := os.WriteFile(filepath.Join(cached, ".adomnia-sources-ready"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cached, ".adomnia-decompiled"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if dir, ok := service.decompiledLibrary(session, group, artifact, version); !ok || dir != cached {
		t.Fatalf("cached library = %q, %v", dir, ok)
	}

	// Not cached: untrusted or missing decompiler returns false.
	otherGroup, otherVersion := "com.acme.other", "2.0.0"
	if _, ok := service.decompiledLibrary(session, otherGroup, artifact, otherVersion); ok {
		t.Fatal("untrusted project must not decompile")
	}
	if _, err := service.SetToolAuthorization(string(session.ID), true); err != nil {
		t.Fatal(err)
	}
	session, err = service.session(string(session.ID))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := service.decompiledLibrary(session, otherGroup, artifact, otherVersion); ok {
		t.Fatal("without a decompiler jar the library cannot be decompiled")
	}

	// With the decompiler and a project JDK that can run it, a cached Maven jar is decompiled.
	decompiler := java.DecompilerJar(service.toolsRoot)
	if err := os.MkdirAll(filepath.Dir(decompiler), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(decompiler, []byte("jar"), 0o644); err != nil {
		t.Fatal(err)
	}
	jdkHome := jcovJDKWithGoProgram(t, "17.0.9", jcovFakeVineflowerJava)
	if err := service.SetJavaJDK(string(session.ID), jdkHome); err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	t.Setenv("MAVEN_OPTS", "-Dmaven.repo.local="+repo)
	jarPath := java.ArtifactPath(repo, otherGroup, artifact, otherVersion, "")
	if err := os.MkdirAll(filepath.Dir(jarPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jarPath, []byte("jar placeholder"), 0o644); err != nil {
		t.Fatal(err)
	}
	decDir := java.DecompiledLibraryDirectory(langserver.VirtualDocumentsRoot(), otherGroup, artifact, otherVersion)
	t.Cleanup(func() { _ = os.RemoveAll(decDir) })
	t.Setenv("JCOV_FAKE_JAVA_MODE", "vine-folder")
	if dir, ok := service.decompiledLibrary(session, otherGroup, artifact, otherVersion); !ok || dir != decDir {
		t.Fatalf("decompiled library = %q, %v", dir, ok)
	}
	if _, err := os.Stat(filepath.Join(decDir, "gen", "Foo.java")); err != nil {
		t.Fatalf("decompiled file missing: %v", err)
	}

	// JavaLibrarySource falls back to the decompiled cache when no sources jar exists.
	source, err := service.JavaLibrarySource(string(session.ID), otherGroup, artifact, otherVersion)
	if err != nil || source.Kind != "java-decompiled" || !source.Found {
		t.Fatalf("JavaLibrarySource = %+v, %v", source, err)
	}
	// And reports the reason when nothing can be decompiled either.
	source, err = service.JavaLibrarySource(string(session.ID), otherGroup, artifact, "9.9.9")
	if err != nil || source.Reason == "" || len(source.Files) != 0 {
		t.Fatalf("missing source = %+v, %v", source, err)
	}
}
