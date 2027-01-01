package java

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCovJavaEclipseResolutionHandlesProjectVariableAndRelativeEntries(t *testing.T) {
	root := t.TempDir()
	projectDir := filepath.Join(root, "app")
	commonDir := filepath.Join(root, "common")
	variableDir := filepath.Join(root, "variables")
	write(t, filepath.Join(projectDir, "src", "A.java"), "class A {}")
	write(t, filepath.Join(projectDir, "lib", "local.jar"), "local")
	write(t, filepath.Join(commonDir, "lib", "common.jar"), "common")
	write(t, filepath.Join(variableDir, "lib", "variable.jar"), "variable")
	t.Setenv("COV_JAVA_ECLIPSE_VARIABLE", variableDir)
	t.Setenv("COV_JAVA_ECLIPSE_MISSING", "")

	project := eclipseProject{Name: "app", Dir: projectDir, Entries: []eclipseClasspathEntry{
		{Kind: "src", Path: "src"},
		{Kind: "src", Path: "/common"},
		{Kind: "src", Path: "/common"},
		{Kind: "src", Path: "/app"},
		{Kind: "lib", Path: "lib/local.jar"},
		{Kind: "lib", Path: "/common/lib/common.jar"},
		{Kind: "var", Path: "COV_JAVA_ECLIPSE_VARIABLE/lib/variable.jar"},
		{Kind: "var", Path: "COV_JAVA_ECLIPSE_MISSING/lib/missing.jar"},
		{Kind: "con", Path: jreContainerPrefix + "/default"},
		{Kind: "con", Path: junitContainerPrefix + "/4"},
	}}
	byName := map[string]eclipseProject{
		"app":    project,
		"common": {Name: "common", Dir: commonDir},
	}
	shadow, problems := resolveEclipseProject(project, byName, "", root)
	if len(problems) != 0 {
		t.Fatalf("unexpected resolution problems: %v", problems)
	}
	if !slices.Contains(shadow.Sources, filepath.Join(projectDir, "src")) {
		t.Fatalf("relative source folder missing: %+v", shadow.Sources)
	}
	if !slices.Contains(shadow.Projects, "common") || slices.Contains(shadow.Projects, "app") || len(shadow.Projects) != 1 {
		t.Fatalf("project dependencies = %+v", shadow.Projects)
	}
	for _, want := range []string{
		filepath.Join(projectDir, "lib", "local.jar"),
		filepath.Join(commonDir, "lib", "common.jar"),
		filepath.Join(variableDir, "lib", "variable.jar"),
	} {
		if !slices.Contains(shadow.Libraries, want) {
			t.Errorf("library %q missing from %+v", want, shadow.Libraries)
		}
	}
	if slices.Contains(shadow.Libraries, filepath.Join(variableDir, "lib", "missing.jar")) {
		t.Fatal("an unset Eclipse variable must not produce a library")
	}
	if !slices.Contains(shadow.Containers, junitContainerPrefix+"/4") {
		t.Fatalf("JUnit container missing: %+v", shadow.Containers)
	}
	if shadow.Output != "" {
		t.Fatalf("project without an output entry got %q", shadow.Output)
	}
}

func TestCovJavaEclipseLibraryPathsAndJarListing(t *testing.T) {
	root := t.TempDir()
	project := eclipseProject{Name: "app", Dir: filepath.Join(root, "app")}
	owner := eclipseProject{Name: "common", Dir: filepath.Join(root, "common")}
	byName := map[string]eclipseProject{"common": owner}
	if got, want := eclipseLibraryPath(project, "lib/local.jar", byName), filepath.Join(project.Dir, "lib", "local.jar"); got != want {
		t.Fatalf("relative library = %q, want %q", got, want)
	}
	if got, want := eclipseLibraryPath(project, "/common/lib/common.jar", byName), filepath.Join(owner.Dir, "lib", "common.jar"); got != want {
		t.Fatalf("workspace library = %q, want %q", got, want)
	}
	absolute := filepath.Join(root, "absolute.jar")
	if got := eclipseLibraryPath(project, absolute, byName); got != filepath.FromSlash(absolute) {
		t.Fatalf("absolute library = %q, want %q", got, filepath.FromSlash(absolute))
	}
	unknown := "/unknown/lib/unknown.jar"
	if got := eclipseLibraryPath(project, unknown, byName); got != filepath.FromSlash(unknown) {
		t.Fatalf("unknown workspace library = %q, want %q", got, filepath.FromSlash(unknown))
	}

	folder := filepath.Join(root, "jars")
	write(t, filepath.Join(folder, "a.jar"), "a")
	write(t, filepath.Join(folder, "B.JAR"), "b")
	write(t, filepath.Join(folder, "not.txt"), "x")
	if err := os.MkdirAll(filepath.Join(folder, "directory.jar"), 0o755); err != nil {
		t.Fatal(err)
	}
	jars := jarsIn(folder)
	if len(jars) != 2 || !slices.Contains(jars, filepath.Join(folder, "a.jar")) || !slices.Contains(jars, filepath.Join(folder, "B.JAR")) {
		t.Fatalf("jarsIn() = %+v", jars)
	}
	if got := jarsIn(filepath.Join(root, "missing")); got != nil {
		t.Fatalf("missing jar folder = %+v, want nil", got)
	}
}

func TestCovJavaEclipsePreferencesDescriptorsAndSourceFolders(t *testing.T) {
	projectDir := t.TempDir()
	write(t, filepath.Join(projectDir, ".settings", "org.eclipse.jdt.core.prefs"), "org.eclipse.jdt.core.compiler.compliance=17\n")
	write(t, filepath.Join(projectDir, ".settings", "org.eclipse.core.resources.prefs"), "encoding/<project>=UTF-8\n")
	if got := eclipseJavaLevel(projectDir); got != "17" {
		t.Fatalf("eclipseJavaLevel() = %q, want 17", got)
	}
	if got := eclipseEncoding(projectDir); got != "UTF-8" {
		t.Fatalf("eclipseEncoding() = %q, want UTF-8", got)
	}
	write(t, filepath.Join(projectDir, ".settings", "org.eclipse.jdt.core.prefs"), "org.eclipse.jdt.core.compiler.compliance=1.7\n")
	if got := eclipseJavaLevel(projectDir); got != "1.8" {
		t.Fatalf("legacy eclipseJavaLevel() = %q, want 1.8", got)
	}
	if got := webRootOf(projectDir); got != filepath.Join(projectDir, "WebContent") {
		t.Fatalf("default web root = %q", got)
	}
	component := `<project-modules><wb-module><wb-resource deploy-path="/" source-path="/CustomRoot"/><dependent-module handle="module:/resource/common/common"/><dependent-module handle="module:/resource/api/api"/></wb-module></project-modules>`
	write(t, filepath.Join(projectDir, ".settings", "org.eclipse.wst.common.component"), component)
	if got := webRootOf(projectDir); got != filepath.Join(projectDir, "CustomRoot") {
		t.Fatalf("declared web root = %q", got)
	}
	if got := dependentModules(projectDir); strings.Join(got, ",") != "common,api" {
		t.Fatalf("dependent modules = %+v", got)
	}
	if got := dependentModules(t.TempDir()); got != nil {
		t.Fatalf("missing component modules = %+v, want nil", got)
	}

	write(t, filepath.Join(projectDir, ".project"), `<projectDescription><name>app</name><natures><nature>org.eclipse.jdt.core.javanature</nature></natures></projectDescription>`)
	write(t, filepath.Join(projectDir, ".classpath"), `<classpath><classpathentry kind="src" path="src"/><classpathentry kind="src" path="/common"/><classpathentry kind="output" path="build/classes"/></classpath>`)
	folders := EclipseSourceFolders(projectDir)
	if len(folders) != 1 || folders[0] != filepath.Join(projectDir, "src") {
		t.Fatalf("EclipseSourceFolders() = %+v", folders)
	}
	if got := EclipseSourceFolders(t.TempDir()); got != nil {
		t.Fatalf(" folders without Eclipse metadata = %+v, want nil", got)
	}
}

func TestCovJavaDeclaredOutputRejectsBlankAndEscapingPaths(t *testing.T) {
	root := t.TempDir()
	project := eclipseProject{Dir: root, Entries: []eclipseClasspathEntry{
		{Kind: "output", Path: "  "},
		{Kind: "output", Path: "../outside"},
	}}
	if got := declaredOutput(project); got != "" {
		t.Fatalf("unsafe declared output = %q", got)
	}
	project.Entries = append(project.Entries, eclipseClasspathEntry{Kind: "output", Path: "build/classes"})
	if got := declaredOutput(project); got != filepath.Join(root, "build", "classes") {
		t.Fatalf("declared output = %q", got)
	}
}

func TestCovJavaWriteEclipseShadowWorkspaceReturnsWriteErrors(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".project"), `<projectDescription><name>app</name><natures><nature>org.eclipse.jdt.core.javanature</nature></natures></projectDescription>`)
	write(t, filepath.Join(root, ".classpath"), `<classpath/>`)
	destination := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(destination, []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteEclipseShadowWorkspace(root, destination, ""); err == nil {
		t.Fatal("a shadow destination that cannot be created must return an error")
	}
}
