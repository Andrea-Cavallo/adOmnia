package eclipsepde

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCov2ResolveManifestWithoutTargetWarnsAndStops(t *testing.T) {
	root := t.TempDir()
	writeProject(t, root, "demo", bundleManifest("demo"), nil)
	res, err := ResolveManifest(root, []byte(bundleManifest("demo")), 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.HasTarget || res.Status != "" {
		t.Fatalf("without a target there is no resolution: %+v", res)
	}
	if res.SymbolicName != "demo" || res.Version != "1.0.0" {
		t.Fatalf("identity = %q %q", res.SymbolicName, res.Version)
	}
	if len(res.Problems) != 1 || !strings.Contains(res.Problems[0].Message, "no target platform") {
		t.Fatalf("problems = %+v", res.Problems)
	}
}

func TestCov2ResolveManifestErrors(t *testing.T) {
	if _, err := ResolveManifest(filepath.Join(t.TempDir(), "missing"), []byte(bundleManifest("x")), 0); err == nil {
		t.Fatal("missing workspace root must fail")
	}
	root := t.TempDir()
	writeProject(t, root, "demo", bundleManifest("demo"), nil)
	if _, err := ResolveManifest(root, []byte("not a header\n"), 0); err == nil {
		t.Fatal("malformed manifest must fail")
	}
	if _, err := ResolveManifest(root, []byte("Manifest-Version: 1.0\n"), 0); err == nil {
		t.Fatal("manifest without Bundle-SymbolicName must fail")
	}
	if err := os.MkdirAll(filepath.Join(root, ".adomnia"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, TargetSettingsFile), []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveManifest(root, []byte(bundleManifest("demo")), 0); err == nil {
		t.Fatal("invalid target settings must fail")
	}
}

func TestCov2ResolveManifestResolvesAgainstKeplerTarget(t *testing.T) {
	root, target := keplerWorkspace(t)
	manifest := []byte(bundleManifest("app",
		"Bundle-RequiredExecutionEnvironment: JavaSE-1.6",
		"Require-Bundle: core, org.eclipse.swt"))
	res, err := ResolveManifest(root, manifest, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !res.HasTarget || res.TargetPath == "" || filepath.Clean(res.TargetPath) != filepath.Clean(target) {
		t.Fatalf("target = %v %q (want %q)", res.HasTarget, res.TargetPath, target)
	}
	if res.Status != StatusResolved {
		t.Fatalf("status = %s missing=%+v problems=%+v", res.Status, res.Missing, res.Problems)
	}
	if len(res.Wires) == 0 {
		t.Fatal("a resolved manifest must report wires")
	}
	if res.Wires == nil || res.Missing == nil || res.Notes == nil || res.Problems == nil {
		t.Fatal("slices must be non-nil in the JSON shape")
	}

	withJVM, err := ResolveManifest(root, manifest, 8)
	if err != nil {
		t.Fatal(err)
	}
	if withJVM.Status != StatusResolved {
		t.Fatalf("explicit jvm 8 status = %s", withJVM.Status)
	}
	future := []byte(bundleManifest("app", "Bundle-RequiredExecutionEnvironment: JavaSE-21"))
	tooOld, err := ResolveManifest(root, future, 8)
	if err != nil {
		t.Fatal(err)
	}
	if tooOld.Status == StatusResolved {
		t.Fatalf("JavaSE-21 must not be satisfied by JVM 8: %+v", tooOld)
	}
}

func TestCov2ResolveManifestReportsMissingBundle(t *testing.T) {
	root, _ := keplerWorkspace(t)
	res, err := ResolveManifest(root, []byte(bundleManifest("app", "Require-Bundle: does.not.exist")), 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusUnresolved || len(res.Missing) != 1 {
		t.Fatalf("res = %+v", res)
	}
	if res.Missing[0].Name != "does.not.exist" {
		t.Fatalf("missing = %+v", res.Missing)
	}
}

func TestCov2ResolveManifestFileReadsDirectoryFileAndJar(t *testing.T) {
	root, _ := keplerWorkspace(t)
	// Directory: <dir>/META-INF/MANIFEST.MF
	res, err := ResolveManifestFile(root, "core", 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.SymbolicName != "core" || res.Status != StatusResolved {
		t.Fatalf("dir resolution = %+v", res)
	}
	// Relative plain manifest file.
	writeText(t, filepath.Join(root, "extra", "MANIFEST.MF"), bundleManifest("extra"))
	res, err = ResolveManifestFile(root, "extra/MANIFEST.MF", 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.SymbolicName != "extra" || res.Status != StatusResolved {
		t.Fatalf("file resolution = %+v", res)
	}
	// Absolute jar path.
	jar := filepath.Join(t.TempDir(), "core.jar")
	writeJar(t, jar, bundleManifest("core"))
	res, err = ResolveManifestFile(root, jar, 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.SymbolicName != "core" || res.Status != StatusResolved {
		t.Fatalf("jar resolution = %+v", res)
	}
}

func TestCov2ResolveManifestFileErrors(t *testing.T) {
	root := t.TempDir()
	if _, err := ResolveManifestFile(root, "missing.jar", 0); err == nil || !strings.Contains(err.Error(), "manifest not found") {
		t.Fatalf("missing file error = %v", err)
	}
	// Directory without META-INF/MANIFEST.MF.
	if _, err := ResolveManifestFile(root, ".", 0); err == nil {
		t.Fatal("directory without a manifest must fail")
	}
	// Jar without a manifest entry.
	badJar := filepath.Join(root, "bad.jar")
	writeZip(t, badJar, "foo.txt", "x")
	if _, err := ResolveManifestFile(root, badJar, 0); err == nil {
		t.Fatal("jar without a manifest must fail")
	}
}
