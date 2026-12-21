package eclipsepde

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCov2ExportJarNameRejectsUnsafeParts(t *testing.T) {
	if name, err := exportJarName("core", "1.0.0.v1"); err != nil || name != "core_1.0.0.v1.jar" {
		t.Fatalf("valid = %q %v", name, err)
	}
	for _, bad := range [][2]string{{"", "1"}, {"a/b", "1"}, {".", "1"}, {"..", "1"}, {"a", ".."}, {"a", "."}, {"a b", "1"}} {
		if _, err := exportJarName(bad[0], bad[1]); err == nil {
			t.Errorf("exportJarName(%q,%q) must fail", bad[0], bad[1])
		}
	}
}

func TestCov2ExportBundleErrorsAndWarnings(t *testing.T) {
	root := t.TempDir()
	out := filepath.Join(t.TempDir(), "out")

	// No output folder entry -> outputFolder default? Explicit bad output escapes.
	bad := cov2EclipseProject(t, root, "bad",
		[]ClasspathEntry{{Kind: "src", Path: "src"}, {Kind: "output", Path: "../escape"}},
		map[string]string{"src/A.java": "class A {}"},
		bundleManifest("bad"))
	if _, _, _, err := exportBundle(bad, out, "q"); err == nil {
		t.Fatal("output escaping the project must fail")
	}

	// Source bundle not compiled yet -> error problem, no error.
	unbuilt := cov2EclipseProject(t, root, "unbuilt",
		[]ClasspathEntry{{Kind: "src", Path: "src"}, {Kind: "output", Path: "bin"}},
		map[string]string{"src/A.java": "class A {}"},
		bundleManifest("unbuilt"))
	name, _, problems, err := exportBundle(unbuilt, out, "v1")
	if err != nil {
		t.Fatal(err)
	}
	if name != "" || !hasProblem(problems, "not compiled") {
		t.Fatalf("unbuilt = %q %+v", name, problems)
	}

	// Missing manifest.
	noManifest := cov2EclipseProject(t, root, "nomanifest",
		[]ClasspathEntry{{Kind: "output", Path: "bin"}},
		map[string]string{"bin/a.txt": "x"},
		"")
	if _, _, _, err := exportBundle(noManifest, out, "v1"); err == nil {
		t.Fatal("missing manifest must fail")
	}

	// Invalid symbolic name -> exportJarName error.
	invalid := cov2EclipseProject(t, root, "invalid",
		[]ClasspathEntry{{Kind: "output", Path: "bin"}},
		map[string]string{"bin/a.txt": "x"},
		bundleManifest("bad/name"))
	if _, _, _, err := exportBundle(invalid, out, "v1"); err == nil || !strings.Contains(err.Error(), "invalid bundle or feature") {
		t.Fatalf("invalid name error = %v", err)
	}

	// No bin.includes default, outside project and missing entries all become warnings.
	warn := cov2EclipseProject(t, root, "warn",
		[]ClasspathEntry{{Kind: "output", Path: "bin"}},
		map[string]string{"bin/a.class": "x"},
		bundleManifest("warn"))
	warn.BuildProperties = map[string]string{"bin.includes": "../outside, missing.txt, missingdir/"}
	name, _, problems, err = exportBundle(warn, out, "v1")
	if err != nil {
		t.Fatal(err)
	}
	if name != "warn_1.0.0.jar" {
		t.Fatalf("name = %q", name)
	}
	if !hasProblem(problems, "outside the project") || !hasProblem(problems, "does not exist") {
		t.Fatalf("problems = %+v", problems)
	}

	// No bin.includes at all -> warning + META-INF and classes.
	none := cov2EclipseProject(t, root, "none",
		[]ClasspathEntry{{Kind: "output", Path: "bin"}},
		map[string]string{"bin/a.class": "x"},
		bundleManifest("none"))
	none.BuildProperties = map[string]string{}
	name, _, problems, err = exportBundle(none, out, "v1")
	if err != nil {
		t.Fatal(err)
	}
	if name == "" || !hasProblem(problems, "no bin.includes") {
		t.Fatalf("none = %q %+v", name, problems)
	}
	names, read := zipEntries(t, filepath.Join(out, name))
	if !slices.Contains(names, "a.class") || !slices.Contains(names, "META-INF/MANIFEST.MF") {
		t.Fatalf("entries = %v", names)
	}
	if !strings.Contains(read("META-INF/MANIFEST.MF"), "Bundle-Version: 1.0.0") {
		t.Fatal("manifest must be written in the jar")
	}

	// Export folder is an existing file -> MkdirAll error.
	fileOut := filepath.Join(t.TempDir(), "outfile")
	if err := os.WriteFile(fileOut, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := exportBundle(none, fileOut, "v1"); err == nil {
		t.Fatal("export folder that is a file must fail")
	}
}

func TestCov2ExportFeatureEdgeCases(t *testing.T) {
	root := t.TempDir()
	out := filepath.Join(t.TempDir(), "features")
	// Missing feature.xml.
	project := &EclipseProject{Name: "f", Dir: root, BuildProperties: map[string]string{}}
	if _, _, err := exportFeature(project, out, "q", map[string]string{}, NewBundleIndex()); err == nil {
		t.Fatal("missing feature.xml must fail")
	}

	// No version attribute, plugins without version / non-zero version / no id / unresolved.
	featureDir := filepath.Join(root, "feat")
	writeText(t, filepath.Join(featureDir, "feature.xml"), `<feature id="feat.id">
  <plugin id="core"/>
  <plugin id="pinned" version="2.0.0"/>
  <plugin version="0.0.0"/>
  <plugin id="unknown" version="0.0.0"/>
</feature>`)
	writeText(t, filepath.Join(featureDir, "build.properties"), "bin.includes = feature.xml, missing.txt, ../escape\n")
	proj := &EclipseProject{Name: "feat", Dir: featureDir, BuildProperties: map[string]string{"bin.includes": "feature.xml, missing.txt, ../escape"}}
	versions := map[string]string{"core": "1.2.3.v1"}
	idx := NewBundleIndex()
	name, problems, err := exportFeature(proj, out, "v1", versions, idx)
	if err != nil {
		t.Fatal(err)
	}
	if name != "feat.id_0.0.0.jar" {
		t.Fatalf("name = %q", name)
	}
	if !hasProblem(problems, "unknown") {
		t.Fatalf("problems = %+v", problems)
	}
	_, read := zipEntries(t, filepath.Join(out, name))
	xml := read("feature.xml")
	if !strings.Contains(xml, `<plugin version="1.2.3.v1" id="core"/>`) {
		t.Errorf("missing version must be inserted:\n%s", xml)
	}
	if !strings.Contains(xml, `<plugin id="pinned" version="2.0.0"/>`) {
		t.Errorf("non-zero version must stay:\n%s", xml)
	}
	if !strings.Contains(xml, `<plugin version="0.0.0"/>`) {
		t.Errorf("plugin without id must stay:\n%s", xml)
	}
	if !strings.Contains(xml, `<plugin id="unknown" version="0.0.0"/>`) {
		t.Errorf("unresolved plugin left at 0.0.0:\n%s", xml)
	}

	// Invalid feature id -> exportJarName error.
	badDir := filepath.Join(root, "bad")
	writeText(t, filepath.Join(badDir, "feature.xml"), `<feature id="../escape" version="1.0.0"/>`)
	badProj := &EclipseProject{Name: "bad", Dir: badDir, BuildProperties: map[string]string{}}
	if _, _, err := exportFeature(badProj, out, "v1", map[string]string{}, idx); err == nil {
		t.Fatal("unsafe feature id must fail")
	}

	// Export folder is a file -> MkdirAll error.
	fileOut := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(fileOut, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	goodDir := filepath.Join(root, "good")
	writeText(t, filepath.Join(goodDir, "feature.xml"), `<feature id="good" version="1.0.0"/>`)
	good := &EclipseProject{Name: "good", Dir: goodDir, BuildProperties: map[string]string{}}
	if _, _, err := exportFeature(good, fileOut, "v1", map[string]string{}, idx); err == nil {
		t.Fatal("feature destination that is a file must fail")
	}
}

func TestCov2ExportBundlesErrorsAndPublishP2(t *testing.T) {
	root, _ := keplerWorkspace(t)
	if _, err := ExportBundles(root, "", time.Now()); err == nil {
		t.Fatal("empty destination must fail")
	}
	if _, err := ExportBundles(filepath.Join(t.TempDir(), "none"), t.TempDir(), time.Now()); err == nil {
		t.Fatal("workspace without target must fail")
	}
	// Workspace with a target but no bundle with compiled output/features -> nothing to export.
	emptyRoot := t.TempDir()
	emptyTarget := t.TempDir()
	if err := os.MkdirAll(filepath.Join(emptyTarget, "plugins"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := SetTarget(emptyRoot, emptyTarget); err != nil {
		t.Fatal(err)
	}
	if _, err := ExportBundles(emptyRoot, t.TempDir(), time.Now()); err == nil || !strings.Contains(err.Error(), "nothing to export") {
		t.Fatalf("empty export error = %v", err)
	}

	// PublishP2: no target.
	if _, err := PublishP2(t.TempDir(), t.TempDir()); err == nil {
		t.Fatal("PublishP2 without target must fail")
	}
	// Target without launcher.
	if _, err := PublishP2(root, t.TempDir()); err == nil || !strings.Contains(err.Error(), "equinox.launcher") {
		t.Fatalf("no launcher error = %v", err)
	}
	// Launcher jar but no publisher.
	pubRoot := t.TempDir()
	pubTarget := t.TempDir()
	writeJar(t, filepath.Join(pubTarget, "plugins", "org.eclipse.equinox.launcher_1.3.0.jar"), bundleManifest("org.eclipse.equinox.launcher"))
	if _, err := SetTarget(pubRoot, pubTarget); err != nil {
		t.Fatal(err)
	}
	if _, err := PublishP2(pubRoot, t.TempDir()); err == nil || !strings.Contains(err.Error(), "p2 publisher") {
		t.Fatalf("no publisher error = %v", err)
	}
	// Add the publisher: success.
	writeJar(t, filepath.Join(pubTarget, "plugins", "org.eclipse.equinox.p2.publisher.eclipse_1.1.0.jar"), bundleManifest("org.eclipse.equinox.p2.publisher.eclipse"))
	folder := t.TempDir()
	launch, err := PublishP2(pubRoot, folder)
	if err != nil {
		t.Fatal(err)
	}
	if launch.Directory != folder || len(launch.Arguments) < 5 || launch.Arguments[0] != "-jar" {
		t.Fatalf("launch = %+v", launch)
	}
	if !slices.Contains(launch.Arguments, "org.eclipse.equinox.p2.publisher.FeaturesAndBundlesPublisher") {
		t.Fatalf("arguments = %v", launch.Arguments)
	}
	// PublishP2 with a folder that is a file -> configuration mkdir fails? The config is under root;
	// make root a file to force ImportWorkspace failure first.
	fileRoot := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(fileRoot, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := PublishP2(fileRoot, folder); err == nil {
		t.Fatal("file workspace root must fail")
	}
}
