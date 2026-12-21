package eclipsepde

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func cov2EclipseProject(t *testing.T, root, name string, entries []ClasspathEntry, props map[string]string, manifest string) *EclipseProject {
	t.Helper()
	dir := writeProject(t, root, name, manifest, props)
	proj, err := ReadEclipseProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	proj.ClasspathEntries = entries
	return proj
}

func TestCov2WriteJavaShadowProjectFullShapeAndIdempotence(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	src := t.TempDir()
	lib := filepath.Join(t.TempDir(), "lib.jar")
	output := filepath.Join(t.TempDir(), "out", "bin")
	if err := os.WriteFile(lib, []byte("jar"), 0o644); err != nil {
		t.Fatal(err)
	}
	project := JavaShadowProject{
		Name:       "demo",
		Sources:    []string{src},
		Libraries:  []string{lib},
		Projects:   []string{"other"},
		Containers: []string{"org.eclipse.jdt.launching.JRE_CONTAINER/org.eclipse.jdt.internal.debug.ui.launcher.StandardVMType/JavaSE-17"},
		Level:      "17",
		Encoding:   "UTF-8",
		Output:     output,
	}
	if err := WriteJavaShadowProject(dir, project); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(output); err != nil {
		t.Fatalf("output folder must be created: %v", err)
	}
	read := func(rel string) string {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	desc := read(".project")
	if !strings.Contains(desc, "<name>demo</name>") || !strings.Contains(desc, "<name>output</name>") {
		t.Fatalf(".project = %s", desc)
	}
	cp := read(".classpath")
	for _, want := range []string{`kind="src" path="src0"`, `kind="con" path="org.eclipse.jdt.launching.JRE_CONTAINER/`, `kind="lib" path="` + filepath.ToSlash(lib) + `"`, `path="/other"`, `kind="output" path="output"`} {
		if !strings.Contains(cp, want) {
			t.Errorf(".classpath missing %s:\n%s", want, cp)
		}
	}
	prefs := read(".settings/org.eclipse.jdt.core.prefs")
	if !strings.Contains(prefs, "compliance=17") || !strings.Contains(prefs, "encoding/<project>=UTF-8") {
		t.Fatalf("prefs = %s", prefs)
	}
	// A second identical write must leave files unchanged (same mod time/content).
	before, err := os.Stat(filepath.Join(dir, ".project"))
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteJavaShadowProject(dir, project); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(filepath.Join(dir, ".project"))
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("identical metadata must not be rewritten")
	}
}

func TestCov2WriteJavaShadowProjectDefaultsAndErrors(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "plain")
	if err := WriteJavaShadowProject(dir, JavaShadowProject{Name: "plain", Level: "1.8"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".classpath"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `kind="output" path="bin"`) {
		t.Fatalf(".classpath = %s", data)
	}
	// The project dir path is a file -> MkdirAll fails.
	fileRoot := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(fileRoot, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteJavaShadowProject(fileRoot, JavaShadowProject{Name: "bad"}); err == nil {
		t.Fatal("creating metadata under a file must fail")
	}
	// Output path is an existing file -> MkdirAll fails.
	badOut := filepath.Join(t.TempDir(), "outfile")
	if err := os.WriteFile(badOut, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteJavaShadowProject(filepath.Join(t.TempDir(), "p"), JavaShadowProject{Name: "p", Output: badOut}); err == nil || !strings.Contains(err.Error(), "output folder") {
		t.Fatalf("bad output error = %v", err)
	}
}

func TestCov2RemoveStaleAndPublicWrapper(t *testing.T) {
	dest := t.TempDir()
	if err := RemoveStaleShadowProjects(filepath.Join(dest, "absent"), nil); err != nil {
		t.Fatalf("missing destination is not an error: %v", err)
	}
	writeText(t, filepath.Join(dest, "keep", ".project"), "<x/>")
	writeText(t, filepath.Join(dest, "stale", ".project"), "<x/>")
	writeText(t, filepath.Join(dest, "plain", "file.txt"), "x")
	if err := RemoveStaleShadowProjects(dest, []string{"keep"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "keep", ".project")); err != nil {
		t.Fatal("kept project must survive")
	}
	if _, err := os.Stat(filepath.Join(dest, "stale")); !os.IsNotExist(err) {
		t.Fatal("stale project must be removed")
	}
	if _, err := os.Stat(filepath.Join(dest, "plain", "file.txt")); err != nil {
		t.Fatal("folder without .project must be left alone")
	}
	// writeIfChanged: same content left alone, different content rewritten.
	file := filepath.Join(dest, "one.txt")
	if err := writeIfChanged(file, []byte("a")); err != nil {
		t.Fatal(err)
	}
	if err := writeIfChanged(file, []byte("a")); err != nil {
		t.Fatal(err)
	}
	if err := writeIfChanged(file, []byte("b")); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(file)
	if string(data) != "b" {
		t.Fatalf("content = %q", data)
	}
}

func TestCov2ShadowLevelAndHasActiveTarget(t *testing.T) {
	cases := []struct {
		env  string
		want int
	}{
		{"", 8},
		{"JavaSE-1.6", 8},
		{"JavaSE-1.8", 8},
		{"JavaSE-11", 11},
		{"JavaSE-17", 17},
		{"garbage", 8},
	}
	for _, tc := range cases {
		project := &EclipseProject{Bundle: &Bundle{ExecutionEnvironment: tc.env}}
		if got := shadowLevel(project); got != tc.want {
			t.Errorf("env %q: level = %d, want %d", tc.env, got, tc.want)
		}
	}

	root := t.TempDir()
	if HasActiveTarget(root) {
		t.Fatal("no settings means no active target")
	}
	if HasActiveTarget(filepath.Join(root, "list")) {
		t.Fatal("missing folder means no active target")
	}
	writeText(t, filepath.Join(root, TargetSettingsFile), `{"format":"adomnia-eclipse-target","version":1,"active":"ghost","profiles":[]}`)
	if HasActiveTarget(root) {
		t.Fatal("an active name with no matching profile is not a target")
	}
	wsRoot, _ := keplerWorkspace(t)
	if !HasActiveTarget(wsRoot) {
		t.Fatal("keplerWorkspace has an active target")
	}
}

func TestCov2WriteShadowProjectBranches(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "main")
	existingLib := filepath.Join(root, "lib.jar")
	if err := os.WriteFile(existingLib, []byte("jar"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeText(t, filepath.Join(root, "dep", "src", "A.java"), "class A {}")
	writeText(t, filepath.Join(root, "dep", "lib", "dep.jar"), "jar")
	main := cov2EclipseProject(t, root, "main",
		[]ClasspathEntry{{Kind: "src", Path: "src"}},
		map[string]string{".classpath": sourcesClasspath, "src/Main.java": "class Main {}", "lib/missing.jar": "x", "lib/lib.jar": "x"},
		bundleManifest("main", "Bundle-RequiredExecutionEnvironment: JavaSE-17", "Require-Bundle: dep, binary, ghost"))
	if main.BuildProperties == nil {
		main.BuildProperties = map[string]string{}
	}
	main.BuildProperties["javacDefaultEncoding.."] = "UTF-8"
	// Add a binary dependency with no sources (its libraries become jars on the classpath).
	binary := cov2EclipseProject(t, root, "binary",
		[]ClasspathEntry{{Kind: "src", Path: "src"}, {Kind: "output", Path: "bin"}, {Kind: "lib", Path: "lib/b.jar"}},
		map[string]string{".classpath": `<classpath><classpathentry kind="src" path="src"/><classpathentry kind="output" path="bin"/><classpathentry kind="lib" path="lib/b.jar"/></classpath>`, "lib/b.jar": "jar"},
		bundleManifest("binary"))
	// Remove its sources folder so sourceFolders() returns only existing folders.
	if err := os.RemoveAll(filepath.Join(root, "binary", "src")); err != nil {
		t.Fatal(err)
	}
	dep := cov2EclipseProject(t, root, "dep",
		[]ClasspathEntry{{Kind: "src", Path: "src"}},
		map[string]string{".classpath": sourcesClasspath, "src/A.java": "class A {}"},
		bundleManifest("dep"))

	byName := map[string]*EclipseProject{"main": main, "dep": dep, "binary": binary}
	elements := []ClasspathElement{
		{Kind: "library", Path: existingLib},
		{Kind: "library", Path: existingLib}, // duplicate ignored
		{Kind: "library", Path: filepath.Join(root, "absent.jar")},
		{Kind: "project", Path: "dep"},
		{Kind: "project", Path: "binary"},
		{Kind: "project", Path: "main"},
		{Kind: "project", Path: "ghost"},
	}
	if err := writeShadowProject(dir, "main", main, []string{filepath.Join(root, "main", "src")}, elements, byName); err != nil {
		t.Fatal(err)
	}
	cp, err := os.ReadFile(filepath.Join(dir, ".classpath"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(cp)
	if !strings.Contains(text, `path="/dep"`) {
		t.Errorf(".classpath missing dep project reference:\n%s", text)
	}
	if strings.Contains(text, "ghost") || strings.Contains(text, `path="/main"`) || strings.Contains(text, "absent.jar") || strings.Contains(text, `path="/binary"`) {
		t.Errorf("unexpected entries:\n%s", text)
	}
	if strings.Count(text, filepath.ToSlash(existingLib)) != 1 {
		t.Errorf("duplicate library must appear once:\n%s", text)
	}
	if !strings.Contains(text, filepath.ToSlash(filepath.Join(root, "binary", "lib", "b.jar"))) {
		t.Errorf("binary dependency libraries must be added:\n%s", text)
	}
	prefs, _ := os.ReadFile(filepath.Join(dir, ".settings", "org.eclipse.jdt.core.prefs"))
	if !strings.Contains(string(prefs), "compliance=1.17") || !strings.Contains(string(prefs), "encoding/<project>=UTF-8") {
		t.Fatalf("prefs = %s", prefs)
	}
}

func TestCov2WriteShadowWorkspaceErrors(t *testing.T) {
	if _, err := WriteShadowWorkspace(t.TempDir(), t.TempDir()); err == nil {
		t.Fatal("workspace without target must fail")
	}
	root, _ := keplerWorkspace(t)
	fileRoot := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(fileRoot, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteShadowWorkspace(root, fileRoot); err == nil {
		t.Fatal("shadow destination that is a file must fail")
	}
}
