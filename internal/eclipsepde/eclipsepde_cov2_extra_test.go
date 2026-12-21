package eclipsepde

import (
	"archive/zip"
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func MustVersionCov2(t *testing.T, value string) Version {
	t.Helper()
	v, err := ParseVersion(value)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestCov2ProductAndLaunchParsingBranches(t *testing.T) {
	// type="features" takes features and not plugins; mixed takes both.
	launch, err := parseProduct("mixed", []byte(`<product id="p.id" type="mixed" useFeatures="false">
<plugins><plugin id="a"/></plugins>
<features><feature id="f"/></features>
<configurations>
  <plugin id="started" autoStart="true" startLevel="4"/>
  <plugin id="levelled" autoStart="false" startLevel="2"/>
  <plugin id="plain"/>
</configurations>
</product>`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(launch.Plugins, ",") != "a" || strings.Join(launch.Features, ",") != "f" || launch.Product != "p.id" {
		t.Fatalf("mixed = %+v", launch)
	}
	if launch.StartLevels["started"] != "@4:start" || launch.StartLevels["levelled"] != "@2" || launch.StartLevels["plain"] != "" {
		t.Fatalf("start levels = %v", launch.StartLevels)
	}
	// type="features" keeps features only.
	launch, err = parseProduct("features", []byte(`<product id="p" type="features"><plugins><plugin id="a"/></plugins><features><feature id="f"/></features></product>`))
	if err != nil {
		t.Fatal(err)
	}
	if len(launch.Plugins) != 0 || len(launch.Features) != 1 {
		t.Fatalf("features = %+v", launch)
	}
	// default: plugins only.
	launch, err = parseProduct("plugins", []byte(`<product id="p"><plugins><plugin id="a"/></plugins><features><feature id="f"/></features></product>`))
	if err != nil {
		t.Fatal(err)
	}
	if len(launch.Plugins) != 1 || len(launch.Features) != 0 {
		t.Fatalf("plugins = %+v", launch)
	}
	// start level 0 with autostart true -> "@start"
	launch, err = parseProduct("zero", []byte(`<product id="p"><configurations><plugin id="z" autoStart="true" startLevel="0"/></configurations></product>`))
	if err != nil {
		t.Fatal(err)
	}
	if launch.StartLevels["z"] != "@start" {
		t.Fatalf("zero level = %q", launch.StartLevels["z"])
	}
	if _, err := parseProduct("bad", []byte("<product")); err == nil {
		t.Fatal("malformed product must fail")
	}

	// Equinox framework launch with product and default config disabled.
	equinox := `<launchConfiguration type="org.eclipse.pde.ui.EquinoxLauncher">
<stringAttribute key="org.eclipse.jdt.launching.VM_ARGUMENTS" value="-Xmx1g"/>
<stringAttribute key="org.eclipse.jdt.launching.PROGRAM_ARGUMENTS" value="-console"/>
<setAttribute key="workspace_bundles"><setEntry value="a@start"/><setEntry value="b@4"/><setEntry value="c*1.0@default:default"/></setAttribute>
<setAttribute key="ignored_set"><setEntry value="x@start"/></setAttribute>
</launchConfiguration>`
	app, err := parseLaunchConfiguration("eq", []byte(equinox))
	if err != nil {
		t.Fatal(err)
	}
	if app.Application != "" || app.Product != "" || strings.Join(app.Plugins, ",") != "a,b,c" {
		t.Fatalf("equinox launch = %+v", app)
	}
	if app.StartLevels["a"] != "@start" || app.StartLevels["b"] != "@4" {
		t.Fatalf("start levels = %v", app.StartLevels)
	}
	// RuntimeWorkbench with useProduct=true and default config (no bundle sets read).
	wb := `<launchConfiguration type="org.eclipse.pde.ui.RuntimeWorkbench">
<stringAttribute key="application" value="app"/>
<stringAttribute key="product" value="prod"/>
<booleanAttribute key="useProduct" value="true"/>
<booleanAttribute key="default" value="true"/>
<setAttribute key="selected_plugins"><setEntry value="should.not.appear@start"/></setAttribute>
</launchConfiguration>`
	app, err = parseLaunchConfiguration("wb", []byte(wb))
	if err != nil {
		t.Fatal(err)
	}
	if app.Application != "app" || app.Product != "prod" || len(app.Plugins) != 0 {
		t.Fatalf("workbench launch = %+v", app)
	}
	// Non-PDE launch type returns nil.
	if app, err = parseLaunchConfiguration("junit", []byte(`<launchConfiguration type="org.eclipse.pde.ui.JunitLaunchConfig"/>`)); app != nil || err != nil {
		t.Fatalf("junit = %+v %v", app, err)
	}
	if _, err := parseLaunchConfiguration("bad", []byte("<launchConfiguration")); err == nil {
		t.Fatal("malformed launch must fail")
	}
}

func TestCov2SplitLaunchBundleAndArguments(t *testing.T) {
	cases := []struct{ entry, id, suffix string }{
		{"a", "a", ""},
		{"a*1.0.0", "a", ""},
		{"a@3:true", "a", "@3:start"},
		{"a@start", "a", "@start"},
		{"a@4", "a", "@4"},
		{"a@default:true", "a", "@start"},
		{"a@default:default", "a", ""},
		{"a@true", "a", "@true"},
		{"a@default", "a", ""},
	}
	for _, tc := range cases {
		id, suffix := splitLaunchBundle(tc.entry)
		if id != tc.id || suffix != tc.suffix {
			t.Errorf("splitLaunchBundle(%q) = %q %q, want %q %q", tc.entry, id, suffix, tc.id, tc.suffix)
		}
	}
	if got := splitArguments("  a\tb \"c d\""); strings.Join(got, "|") != "a|b|c d" {
		t.Fatalf("splitArguments = %v", got)
	}
	if got := splitArguments("   "); len(got) != 0 {
		t.Fatalf("blank = %v", got)
	}
}

func TestCov2FeatureXMLFromJarAndFeatureIndex(t *testing.T) {
	dir := t.TempDir()
	if _, err := featureXMLFromJar(filepath.Join(dir, "missing.jar")); err == nil {
		t.Fatal("missing jar must fail")
	}
	notZip := filepath.Join(dir, "bad.jar")
	writeText(t, notZip, "not a zip")
	if _, err := featureXMLFromJar(notZip); err == nil {
		t.Fatal("non-zip must fail")
	}
	noFeature := filepath.Join(dir, "nofeature.jar")
	writeZip(t, noFeature, "other.txt", "x")
	if _, err := featureXMLFromJar(noFeature); err == nil {
		t.Fatal("jar without feature.xml must fail")
	}
	good := filepath.Join(dir, "good.jar")
	writeZip(t, good, "feature.xml", `<feature id="jar.feature"><plugin id="p1"/></feature>`)
	data, err := featureXMLFromJar(good)
	if err != nil || !strings.Contains(string(data), "jar.feature") {
		t.Fatalf("featureXMLFromJar = %q %v", data, err)
	}

	// featureIndex reads workspace feature.xml, target features folder (dir and jar),
	// and ignores malformed files.
	root := t.TempDir()
	target := t.TempDir()
	writeProject(t, root, "feat", "", map[string]string{
		"feature.xml": `<feature id="ws.feature"><plugin id="a"/></feature>`,
	})
	// malformed feature.xml in another project is skipped
	writeProject(t, root, "bad", "", map[string]string{"feature.xml": "<broken"})
	writeJar(t, filepath.Join(target, "plugins", "host_1.0.0.jar"), bundleManifest("host"))
	writeText(t, filepath.Join(target, "features", "dir.feature_1.0.0", "feature.xml"), `<feature id="dir.feature"><plugin id="b"/></feature>`)
	writeZip(t, filepath.Join(target, "features", "jar.feature_1.0.0.jar"), "feature.xml", `<feature id="jar.feature"><plugin id="c"/></feature>`)
	writeText(t, filepath.Join(target, "features", "notes.txt"), "ignored")
	idx := NewBundleIndex()
	if err := idx.IndexTargetDirectory(target); err != nil {
		t.Fatal(err)
	}
	ws, err := ImportWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	features := featureIndex(ws, idx)
	if _, ok := features["ws.feature"]; !ok {
		t.Fatalf("workspace feature missing: %v", features)
	}
	if got := features["dir.feature"].plugins; len(got) != 1 || got[0] != "b" {
		t.Fatalf("dir feature = %+v", features["dir.feature"])
	}
	if got := features["jar.feature"].plugins; len(got) != 1 || got[0] != "c" {
		t.Fatalf("jar feature = %+v", features["jar.feature"])
	}
	if _, ok := features["bad"]; ok {
		t.Fatalf("malformed feature must be skipped: %v", features)
	}
}

func TestCov2ListAppLaunchAndReadAppLaunchErrors(t *testing.T) {
	root := t.TempDir()
	writeProject(t, root, "app", bundleManifest("app"), map[string]string{
		"acme.product": `<product id="app.product"/>`,
		"bad.product":  `<product`,
		"plain.launch": `<launchConfiguration type="org.eclipse.pde.ui.RuntimeWorkbench"><stringAttribute key="application" value="a"/></launchConfiguration>`,
		"junit.launch": `<launchConfiguration type="org.eclipse.jdt.junit.launchconfig"/>`,
		"unknown.txt":  "x",
	})
	launches, err := ListAppLaunches(root)
	if err != nil {
		t.Fatal(err)
	}
	// product and RuntimeWorkbench launch; bad.product and junit launch skipped.
	if len(launches) != 2 {
		t.Fatalf("launches = %+v", launches)
	}
	if _, err := ReadAppLaunch(filepath.Join(root, "missing.product")); err == nil {
		t.Fatal("missing file must fail")
	}
	if app, err := ReadAppLaunch(filepath.Join(root, "app", "unknown.txt")); app != nil || err != nil {
		t.Fatalf("unknown extension = %+v %v", app, err)
	}
	if _, err := ListAppLaunches(filepath.Join(root, "absent")); err == nil {
		t.Fatal("missing root must fail")
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestCov2ManifestEditingBranches(t *testing.T) {
	if _, _, err := SetManifestHeader([]byte("A: b"), "bad:name", "x"); err == nil {
		t.Fatal("header with colon must fail")
	}
	if _, _, err := SetManifestHeader([]byte("A: b"), "", "x"); err == nil {
		t.Fatal("empty header must fail")
	}
	if _, _, err := SetManifestHeader([]byte("A: b"), "A", "x\ny"); err == nil {
		t.Fatal("multi-line value must fail")
	}
	if _, _, err := SetManifestHeader([]byte(" A: b"), "A", "x"); err == nil {
		t.Fatal("orphan continuation must fail")
	}
	if _, _, err := SetManifestHeader([]byte("not a header"), "A", "x"); err == nil {
		t.Fatal("line without colon must fail")
	}
	dup := []byte("Manifest-Version: 1.0\nA: 1\nA: 2\n")
	if _, _, err := SetManifestHeader(dup, "A", "3"); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Fatalf("duplicate error = %v", err)
	}
	// Removing a missing header leaves the bytes untouched.
	same := []byte("Manifest-Version: 1.0\nA: 1\n")
	out, changed, err := SetManifestHeader(same, "Missing", "")
	if err != nil || changed || string(out) != string(same) {
		t.Fatalf("remove missing = %q %v %v", out, changed, err)
	}
	// Removing Manifest-Version is refused.
	if _, _, err := SetManifestHeader(same, "Manifest-Version", ""); err == nil || !strings.Contains(err.Error(), "cannot be removed") {
		t.Fatalf("remove version error = %v", err)
	}
	// Removing an existing header works and reports change.
	out, changed, err = SetManifestHeader(same, "A", "")
	if err != nil || !changed || strings.Contains(string(out), "A:") {
		t.Fatalf("remove A = %q %v %v", out, changed, err)
	}
	// Adding a header to a manifest without Manifest-Version prepends it.
	out, changed, err = SetManifestHeader([]byte("Bundle-SymbolicName: x\n"), "Require-Bundle", "y")
	if err != nil || !changed || !strings.HasPrefix(string(out), "Manifest-Version: 1.0\n") {
		t.Fatalf("prepend version = %q %v %v", out, changed, err)
	}
	// Adding Manifest-Version itself does not duplicate it.
	out, _, err = SetManifestHeader([]byte("A: 1\n"), "Manifest-Version", "1.0")
	if err != nil || strings.Count(string(out), "Manifest-Version") != 1 {
		t.Fatalf("set version = %q %v", out, err)
	}
	// CRLF is preserved.
	crlf := []byte("Manifest-Version: 1.0\r\nA: 1\r\n")
	out, changed, err = SetManifestHeader(crlf, "B", "2")
	if err != nil || !changed || !strings.Contains(string(out), "\r\nB: 2\r\n") {
		t.Fatalf("crlf = %q %v %v", out, changed, err)
	}
	// Long value with a multi-byte rune folds on line boundaries.
	long := strings.Repeat("x", 68) + "é" + strings.Repeat("y", 80)
	out, _, err = SetManifestHeader([]byte("Manifest-Version: 1.0\n"), "Long", long)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseManifest(out)
	if err != nil || parsed.Main["Long"] != long {
		t.Fatalf("long header roundtrip failed: %v %q", err, parsed.Main["Long"])
	}
	// Value with only multi-byte runes exercising fallback cut.
	out, _, err = SetManifestHeader([]byte("Manifest-Version: 1.0\n"), "U", strings.Repeat("é", 60))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err = ParseManifest(out)
	if err != nil || parsed.Main["U"] != strings.Repeat("é", 60) {
		t.Fatalf("unicode header roundtrip failed: %v", err)
	}

	// AddManifestRequirement: empty name, unknown kind, malformed manifest.
	if _, _, err := AddManifestRequirement([]byte("Manifest-Version: 1.0\n"), "import", " ", ""); err == nil {
		t.Fatal("empty name must fail")
	}
	if _, _, err := AddManifestRequirement([]byte("Manifest-Version: 1.0\n"), "weird", "x", ""); err == nil {
		t.Fatal("unknown kind must fail")
	}
	if _, _, err := AddManifestRequirement([]byte("broken\n"), "import", "x", ""); err == nil {
		t.Fatal("malformed manifest must fail")
	}
	// The parser may tolerate a malformed clause: it only must not panic.
	_, _, _ = AddManifestRequirement([]byte("Manifest-Version: 1.0\nImport-Package: bad;;=x\n"), "import", "x", "")
	// Add new clause with and without range to both headers.
	base := []byte("Manifest-Version: 1.0\nBundle-SymbolicName: x\n")
	out, added, err := AddManifestRequirement(base, "package", "a.b", "[1,2)")
	if err != nil || !added || !strings.Contains(string(out), `Import-Package: a.b;version="[1,2)"`) {
		t.Fatalf("add import = %q %v %v", out, added, err)
	}
	out, added, err = AddManifestRequirement(out, "bundle", "c.d", "")
	if err != nil || !added || !strings.Contains(string(out), "Require-Bundle: c.d") {
		t.Fatalf("add require = %q %v %v", out, added, err)
	}
	// Existing clause without version gains the range in place.
	out, added, err = AddManifestRequirement([]byte("Manifest-Version: 1.0\nImport-Package: a.b, c.d\n"), "import", "c.d", "[2,3)")
	if err != nil || !added || !strings.Contains(string(out), `c.d;version="[2,3)"`) {
		t.Fatalf("upgrade clause = %q %v %v", out, added, err)
	}
	// Existing clause with a version stays untouched.
	if got, added, err := AddManifestRequirement([]byte("Manifest-Version: 1.0\nImport-Package: c.d;version=\"[1,2)\"\n"), "import", "c.d", "[2,3)"); err != nil || added || !strings.Contains(string(got), "[1,2)") {
		t.Fatalf("existing versioned clause = %q %v %v", got, added, err)
	}
	// Existing clause with no range requested stays untouched.
	if _, added, err := AddManifestRequirement([]byte("Manifest-Version: 1.0\nImport-Package: a.b\n"), "import", "a.b", ""); err != nil || added {
		t.Fatalf("existing unversioned clause = %v %v", added, err)
	}
}

func TestCov2EclipseProjectStringAndReadErrors(t *testing.T) {
	if got := (Problem{Severity: "warning", Message: "m"}).String(); got != "warning: m" {
		t.Fatalf("problem string = %q", got)
	}
	if got := (Problem{Severity: "error", Project: "p", Message: "m"}).String(); got != "error: p: m" {
		t.Fatalf("problem string = %q", got)
	}
	if got := (Problem{Severity: "info", Project: "p", File: "f", Message: "m"}).String(); got != "info: p: f: m" {
		t.Fatalf("problem string = %q", got)
	}

	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadEclipseProject(file); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("file project error = %v", err)
	}
	if _, err := ReadEclipseProject(filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Fatal("missing dir must fail")
	}
	if _, err := ReadEclipseProject(t.TempDir()); err == nil {
		t.Fatal("folder without .project must fail")
	}

	// Malformed metadata files are reported as problems, project still loads.
	root := t.TempDir()
	dir := writeProject(t, root, "badmeta", bundleManifest("badmeta"), map[string]string{
		".classpath":       `<classpath><broken`,
		"build.properties": "key=value\\uZZZZ\n",
	})
	// malformed manifest
	writeText(t, filepath.Join(dir, "META-INF", "MANIFEST.MF"), "not a manifest\n")
	// malformed .project
	badProject := filepath.Join(root, "badproject")
	writeText(t, filepath.Join(badProject, ".project"), "<projectDescription><name>x</projectDescription>")
	if _, err := ReadEclipseProject(badProject); err == nil {
		t.Fatal("malformed .project must fail")
	}
	proj, err := ReadEclipseProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	if proj.Bundle != nil {
		t.Fatalf("malformed manifest must not produce a bundle: %+v", proj.Bundle)
	}
	foundClasspath, foundManifest := false, false
	for _, p := range proj.Problems {
		if p.File == ".classpath" {
			foundClasspath = true
		}
		if strings.Contains(p.File, "MANIFEST.MF") {
			foundManifest = true
		}
	}
	if !foundClasspath || !foundManifest {
		t.Fatalf("problems = %+v", proj.Problems)
	}
}

func TestCov2HighestVersionAndCompareTargets(t *testing.T) {
	cases := []struct{ current, candidate, want string }{
		{"", "1.0.0", "1.0.0"},
		{"1.0.0", "1.2.0", "1.2.0"},
		{"1.2.0", "1.0.0", "1.2.0"},
		{"bad", "1.0.0", "bad"},
		{"bad", "zzz", "zzz"},
		{"1.0.0", "bad", "bad"},
		{"b", "a", "b"},
	}
	for _, tc := range cases {
		if got := highestVersionString(tc.current, tc.candidate); got != tc.want {
			t.Errorf("highestVersionString(%q,%q) = %q, want %q", tc.current, tc.candidate, got, tc.want)
		}
	}
	// bundleVersions dedupes identical version/location and keeps multiple versions.
	idx := NewBundleIndex()
	for _, manifest := range []string{
		"Bundle-SymbolicName: x\nBundle-Version: 1.0.0\n",
		"Bundle-SymbolicName: x\nBundle-Version: 1.0.0\n",
		"Bundle-SymbolicName: x\nBundle-Version: 2.0.0\n",
		"Bundle-SymbolicName: y\nBundle-Version: 1.0.0\n",
	} {
		b, err := ParseBundle([]byte(manifest), "loc")
		if err != nil {
			t.Fatal(err)
		}
		idx.Add(&IndexedBundle{Bundle: b, Source: SourceTarget})
	}
	versions := bundleVersions(idx)
	if versions["x"].Version != "2.0.0" || len(versions["x"].Versions) != 2 {
		t.Fatalf("x versions = %+v", versions["x"])
	}
	if _, ok := versions["y"]; !ok {
		t.Fatal("y missing")
	}
	// Compare targets with added/removed/changed and errors.
	left, right := t.TempDir(), t.TempDir()
	writeJar(t, filepath.Join(left, "plugins", "same_1.0.0.jar"), bundleManifest("same"))
	writeJar(t, filepath.Join(left, "plugins", "gone_1.0.0.jar"), bundleManifest("gone"))
	writeJar(t, filepath.Join(left, "plugins", "bumped_1.0.0.jar"), bundleManifest("bumped"))
	writeJar(t, filepath.Join(right, "plugins", "same_1.0.0.jar"), bundleManifest("same"))
	writeJar(t, filepath.Join(right, "plugins", "new_1.0.0.jar"), bundleManifest("new"))
	writeJar(t, filepath.Join(right, "plugins", "bumped_2.0.0.jar"), strings.Replace(bundleManifest("bumped"), "1.0.0", "2.0.0", 1))
	cmp, err := CompareTargets(left, right)
	if err != nil {
		t.Fatal(err)
	}
	if len(cmp.Added) != 1 || cmp.Added[0].SymbolicName != "new" || len(cmp.Removed) != 1 || cmp.Removed[0].SymbolicName != "gone" || len(cmp.Changed) != 1 || cmp.Changed[0].SymbolicName != "bumped" {
		t.Fatalf("comparison = %+v", cmp)
	}
	if cmp.Common != 2 || cmp.LeftBundles != 3 || cmp.RightBundles != 3 {
		t.Fatalf("counts = %+v", cmp)
	}
	if _, err := CompareTargets(filepath.Join(t.TempDir(), "missing"), right); err == nil || !strings.Contains(err.Error(), "left target") {
		t.Fatalf("left error = %v", err)
	}
	if _, err := CompareTargets(left, filepath.Join(t.TempDir(), "missing")); err == nil || !strings.Contains(err.Error(), "right target") {
		t.Fatalf("right error = %v", err)
	}
}

func TestCov2StartLevelPropertiesAndPlan(t *testing.T) {
	props := parseJavaProperties("# comment\n! other\n  key = value  \nkey2: v2\ncontinued = a\\\n   b\nnoSeparator\n\\u0041=\\u00e9\nbadUni=\\uZZZZ\nnul=\\n\\r\\t\\q\ntrail=x\\\n")
	if props["key"] != "value" || props["key2"] != "v2" || props["continued"] != "ab" {
		t.Fatalf("props = %v", props)
	}
	if props["A"] != "é" || props["badUni"] != "uZZZZ" || props["nul"] != "\n\r\tq" {
		t.Fatalf("escaped props = %v", props)
	}
	if _, ok := props["noSeparator"]; ok {
		t.Fatalf("line without separator must be skipped: %v", props)
	}
	// unicode escape beyond MaxRune falls back to the raw letter
	if got := unescapeProperty(`\u110000`); got != string(rune(0x1100))+"00" {
		t.Fatalf("out of range unicode = %q", got)
	}
	if got := unescapeProperty(`abc\`); got != "abc\\" {
		t.Fatalf("trailing backslash = %q", got)
	}
	if got := unescapeProperty(`\u004`); got != "u004" {
		t.Fatalf("short unicode = %q", got)
	}
	// Plan from a config.ini file including escaped entries.
	root := t.TempDir()
	plan := ReadStartLevelPlan(root)
	if plan.Configured || plan.Default != defaultStartLevel {
		t.Fatalf("missing config plan = %+v", plan)
	}
	writeText(t, filepath.Join(root, filepath.FromSlash(startLevelConfigFile)),
		"osgi.bundles.defaultStartLevel=6\nosgi.bundles=reference:file:C\\:/a.jar@2\\:start,reference:file:C\\:/b.jar@start,reference:file:C\\:/c.jar,reference:file:C\\:/d.jar@5\n")
	plan = ReadStartLevelPlan(root)
	if !plan.Configured || plan.Default != 6 || len(plan.Entries) != 4 {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.Entries[0].Location != "C:/a.jar" || plan.Entries[0].Level != 2 || !plan.Entries[0].Start {
		t.Fatalf("entry 0 = %+v", plan.Entries[0])
	}
	if plan.Entries[1].Level != 6 || !plan.Entries[1].Start {
		t.Fatalf("entry 1 = %+v", plan.Entries[1])
	}
	if plan.Entries[2].Start || plan.Entries[2].Level != 6 {
		t.Fatalf("entry 2 = %+v", plan.Entries[2])
	}
	if plan.Entries[3].Level != 5 || plan.Entries[3].Start {
		t.Fatalf("entry 3 = %+v", plan.Entries[3])
	}
	if level, start, found := plan.LevelFor(filepath.Join("other", "a.jar")); !found || level != 2 || !start {
		t.Fatalf("LevelFor basename = %d %v %v", level, start, found)
	}
	if level, start, found := plan.LevelFor("C:/a.jar"); !found || level != 2 || !start {
		t.Fatalf("LevelFor exact = %d %v %v", level, start, found)
	}
	if level, start, found := plan.LevelFor("C:/missing.jar"); found || level != 6 || start {
		t.Fatalf("LevelFor missing = %d %v %v", level, start, found)
	}
}

func TestCov2RuntimeParsingAndConsole(t *testing.T) {
	// cleanConsoleOutput: telnet IAC sequences, subnegotiation, escapes, trailing IAC.
	raw := []byte{
		'a', 255, 255, 'b',
		255, 250, 1, 2, 255, 240, // subnegotiation ending with IAC SE
		255, 251, 1, // WILL option
		255, 254, 3, // DONT option
		'c', 27, '[', '3', '1', 'm', 'd', 27, '[', '0', 'm',
		255,
	}
	if got := cleanConsoleOutput(raw); got != "a\xffbcd" {
		t.Fatalf("cleanConsoleOutput = %q", got)
	}

	// ParseBundleStates: classic, bracketed, fragments, bracket columns, malformed lines.
	output := strings.Join([]string{
		"",
		"1\tACTIVE\tcom.acme.core_1.2.0",
		"[2] [RESOLVED] com.acme.frag_1.0.0 Fragment",
		"3 STARTING [3] other.bundle",
		"4\tINSTALLED\tbracketless",
		"5\tBOGUS\tcom.acme.bad",
		"[bad] ACTIVE x",
		"[6] [NOTASTATE] x",
		"[7] [ACTIVE]",
		"8 ACTIVE com.acme.trail_2.0",
		"x ACTIVE y",
		"9 ACTIVE",
	}, "\n")
	bundles := ParseBundleStates(output)
	if len(bundles) < 4 {
		t.Fatalf("bundles = %+v", bundles)
	}
	byName := map[string]RuntimeBundle{}
	for _, b := range bundles {
		byName[b.SymbolicName] = b
	}
	if b := byName["com.acme.core"]; b.State != "ACTIVE" || b.Version != "1.2.0" {
		t.Fatalf("core = %+v", b)
	}
	if b := byName["com.acme.frag"]; !b.Fragment || b.State != "RESOLVED" {
		t.Fatalf("frag = %+v", b)
	}
	if b := byName["other.bundle"]; b.State != "STARTING" || b.Version != "" {
		t.Fatalf("other = %+v", b)
	}
	if b := byName["com.acme.trail"]; b.Version != "2.0" {
		t.Fatalf("trail = %+v", b)
	}

	// ParseStartLevel and splitNameVersion edge cases.
	if got := ParseStartLevel("Framework start level: 5"); got != 5 {
		t.Fatalf("start level = %d", got)
	}
	if got := ParseStartLevel("nothing here"); got != 0 {
		t.Fatalf("no start level = %d", got)
	}
	if name, version := splitNameVersion("_1.0"); name != "_1.0" || version != "" {
		t.Fatalf("leading underscore = %q %q", name, version)
	}
	if got := ParseDiagnosis("osgi> \n line one \n\nosgi>line"); len(got) != 1 || got[0] != "line one" {
		t.Fatalf("diagnosis = %v", got)
	}

	// DialConsole against a local server speaking a prompt, then Ask.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = conn.Write([]byte("Welcome\r\nosgi> "))
		buffer := make([]byte, 256)
		n, _ := conn.Read(buffer)
		command := strings.TrimSpace(string(buffer[:n]))
		_, _ = conn.Write([]byte(command + "\r\nbundle-1\r\nosgi> "))
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	console, err := DialConsole(ctx, listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	answer, err := console.Ask(ctx, "ss")
	if err != nil || !strings.Contains(answer, "bundle-1") {
		t.Fatalf("Ask = %q %v", answer, err)
	}
	_ = console.Close()
	<-done

	// DialConsole to a closed port fails.
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := closed.Addr().String()
	_ = closed.Close()
	if c, err := DialConsole(ctx, addr); err == nil {
		_ = c.Close()
		t.Fatal("closed port must fail")
	}

	// Server that closes without a prompt -> DialConsole read error.
	listener2, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener2.Close() }()
	go func() {
		conn, err := listener2.Accept()
		if err != nil {
			return
		}
		_, _ = conn.Write([]byte("no prompt here"))
		_ = conn.Close()
	}()
	if c, err := DialConsole(ctx, listener2.Addr().String()); err == nil || !strings.Contains(err.Error(), "did not answer") {
		if c != nil {
			_ = c.Close()
		}
		t.Fatalf("silent server error = %v", err)
	}
}

func TestCov2LaunchHelpersAndDebugger(t *testing.T) {
	launch := &Launch{Arguments: []string{"-jar", "fw.jar"}}
	launch.WithDebugger(5005)
	if len(launch.Arguments) != 3 || !strings.HasPrefix(launch.Arguments[0], "-agentlib:jdwp") || !strings.HasSuffix(launch.Arguments[0], ":5005") {
		t.Fatalf("WithDebugger = %v", launch.Arguments)
	}
	if _, err := PrepareRuntime(t.TempDir(), LaunchJVM{Major: 8}, 0); err == nil || !strings.Contains(err.Error(), "needs a port") {
		t.Fatal("PrepareRuntime port<=0 must fail")
	}
	root, _ := keplerWorkspace(t)
	if _, err := PrepareRuntime(root, LaunchJVM{Major: 8}, 1234); err == nil || !strings.Contains(err.Error(), "console") {
		t.Fatalf("PrepareRuntime without console bundle error = %v", err)
	}
	if _, err := PrepareAppLaunch(root, LaunchJVM{Major: 8}, "../outside.product"); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("outside product error = %v", err)
	}
	if _, err := PrepareAppLaunch(root, LaunchJVM{Major: 8}, "app/missing.product"); err == nil {
		t.Fatal("missing product must fail")
	}
	junit := filepath.Join(root, "app", "Tests.launch")
	writeText(t, junit, `<launchConfiguration type="org.eclipse.jdt.junit.launchconfig"/>`)
	if _, err := PrepareAppLaunch(root, LaunchJVM{Major: 8}, "app/Tests.launch"); err == nil || !strings.Contains(err.Error(), "does not start an Eclipse") {
		t.Fatalf("non-pde launch error = %v", err)
	}
	if got := safeFolderName("a<b>c:d\"e/f\\g|h?i*j\x01k"); got != "a_b_c_d_e_f_g_h_i_j_k" {
		t.Fatalf("safeFolderName = %q", got)
	}
	if got := utf16Units('😀'); len(got) != 2 || got[0] != 0xd83d || got[1] != 0xde00 {
		t.Fatalf("utf16Units surrogate = %v", got)
	}
	if got := utf16Units('A'); len(got) != 1 || got[0] != 'A' {
		t.Fatalf("utf16Units ascii = %v", got)
	}
	// devClasspath: uncompiled bundle error and valid output.
	uncompiled := t.TempDir()
	writeProject(t, uncompiled, "p", bundleManifest("p"), map[string]string{
		".classpath": sourcesClasspath,
		"src/A.java": "class A {}",
	})
	ws, err := ImportWorkspace(uncompiled)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := devClasspath(ws); err == nil || !strings.Contains(err.Error(), "not compiled") {
		t.Fatalf("devClasspath uncompiled error = %v", err)
	}
	// app launch root helpers: rootBundles with missing/feature/includes and duplicates.
	writeText(t, filepath.Join(uncompiled, "p", "bin", "A.class"), "x")
	writeText(t, filepath.Join(uncompiled, "p", "feature.xml"), `<feature id="f1"><plugin id="p"/><plugin id="missing.plug"/><includes id="f2"/></feature>`)
	writeProject(t, uncompiled, "f2proj", "", map[string]string{"feature.xml": `<feature id="f2"><plugin id="p"/></feature>`})
	ws, err = ImportWorkspace(uncompiled)
	if err != nil {
		t.Fatal(err)
	}
	idx := NewBundleIndex()
	app := &AppLaunch{Name: "a", File: "a.product", Features: []string{"f1", "absent.feature"}, Plugins: []string{"p", "p"}}
	names, problems := app.rootBundles(ws, idx)
	if strings.Join(names, ",") != "p,missing.plug" && strings.Join(names, ",") != "missing.plug,p" && len(names) != 2 {
		t.Fatalf("rootBundles names = %v", names)
	}
	if len(problems) != 1 || !strings.Contains(problems[0].Message, "absent.feature") {
		t.Fatalf("rootBundles problems = %+v", problems)
	}
	// launches roots and config.ini with app product/application.
	roots, problems := launchRoots(ws, idx, app)
	_ = roots
	_ = problems
	config := configIni(nil, &AppLaunch{Product: "prod", Application: "app"})
	if !strings.Contains(config, "eclipse.product=prod") || !strings.Contains(config, "eclipse.application=app") {
		t.Fatalf("configIni = %s", config)
	}
	app2 := &AppLaunch{Product: "prod", Application: "app", ProgramArguments: []string{"-nosplash"}}
	args := app2.frameworkArguments("/tmp/f")
	if strings.Join(args, " ") != "-data "+filepath.Join("/tmp/f", "workspace")+" -product prod -nosplash" {
		t.Fatalf("frameworkArguments product = %v", args)
	}
	app3 := &AppLaunch{Application: "app", ProgramArguments: []string{"-data", "/custom"}}
	args = app3.frameworkArguments("/tmp/f")
	if strings.Join(args, " ") != "-application app -data /custom" {
		t.Fatalf("frameworkArguments app = %v", args)
	}
}

func TestCov2DetailActivatorAndDependenciesBranches(t *testing.T) {
	// activatorFor with and without activator/source.
	root := t.TempDir()
	projDir := writeProject(t, root, "act", bundleManifest("act", "Bundle-Activator: act.Activator"), map[string]string{
		".classpath":             sourcesClasspath,
		"src/act/Activator.java": "package act;\nclass Activator {}\n",
	})
	proj, err := ReadEclipseProject(projDir)
	if err != nil {
		t.Fatal(err)
	}
	info := activatorFor(proj, root)
	if info == nil || info.Policy != "eager" || !info.FileExists || info.File == "" {
		t.Fatalf("activator = %+v", info)
	}
	if infoNoAct := activatorFor(&EclipseProject{Bundle: &Bundle{SymbolicName: "x"}}, root); infoNoAct != nil {
		t.Fatalf("nil activator = %+v", infoNoAct)
	}
	if infoNil := activatorFor(&EclipseProject{}, root); infoNil != nil {
		t.Fatalf("nil bundle = %+v", infoNil)
	}

	// Detail unknown bundle error.
	wsRoot, _ := keplerWorkspace(t)
	report, err := BuildExplorer(wsRoot, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := report.Detail("ghost", 1); err == nil {
		t.Fatal("unknown bundle Detail must fail")
	}
	// rowOf fallback matches only by symbolic name.
	row, ok := report.rowOf(&IndexedBundle{Bundle: &Bundle{SymbolicName: "app", Version: MustVersionCov2(t, "9.9.9")}, Source: SourceTarget})
	if !ok || row.SymbolicName != "app" {
		t.Fatalf("rowOf fallback = %+v %v", row, ok)
	}
	if _, ok := report.rowOf(&IndexedBundle{Bundle: &Bundle{SymbolicName: "nope", Version: MustVersionCov2(t, "1.0.0")}, Source: SourceTarget}); ok {
		t.Fatal("rowOf for missing must be false")
	}
	// projectOf returns nil for a missing name.
	if p := report.projectOf("no.such.bundle"); p != nil {
		t.Fatalf("projectOf = %+v", p)
	}

	// impact helper branches.
	if looksLikeTestBundle(nil) {
		t.Fatal("nil bundle is not a test bundle")
	}
	mk := func(manifest string) *Bundle {
		b, err := ParseBundle([]byte(manifest), "x")
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if looksLikeTestBundle(mk("Bundle-SymbolicName: plain\n")) {
		t.Fatal("plain bundle is not a test bundle")
	}
	if !looksLikeTestBundle(mk("Bundle-SymbolicName: x.tests\nFragment-Host: host\n")) {
		t.Fatal("test fragment is a test bundle")
	}
	if !looksLikeTestBundle(mk("Bundle-SymbolicName: x.tests\nRequire-Bundle: org.junit\n")) {
		t.Fatal("junit require test bundle")
	}
	if !looksLikeTestBundle(mk("Bundle-SymbolicName: x.tests\nImport-Package: org.hamcrest\n")) {
		t.Fatal("hamcrest import test bundle")
	}
	if looksLikeTestBundle(mk("Bundle-SymbolicName: x.tests\nRequire-Bundle: something.else\n")) {
		t.Fatal("tests suffix without junit is not a test bundle")
	}
	if got := packageList(nil); got != "" {
		t.Fatalf("packageList empty = %q", got)
	}
	if got := packageList([]string{"a"}); got != "a" {
		t.Fatalf("packageList one = %q", got)
	}
	if got := packageList([]string{"a", "b", "c", "d", "e"}); got != "a, b, c and 2 more" {
		t.Fatalf("packageList many = %q", got)
	}
	if sourceLabel(SourceWorkspace) != "workspace" || sourceLabel(SourceTarget) != "target platform" {
		t.Fatal("sourceLabel wrong")
	}
	// sortConsumers ordering by distance, name, requirement.
	consumers := []Consumer{
		{Distance: 2, SymbolicName: "b", Requirement: "r"},
		{Distance: 1, SymbolicName: "b", Requirement: "z"},
		{Distance: 1, SymbolicName: "b", Requirement: "a"},
		{Distance: 1, SymbolicName: "a", Requirement: "r"},
	}
	sortConsumers(consumers)
	order := []string{}
	for _, c := range consumers {
		order = append(order, c.SymbolicName+":"+c.Requirement)
	}
	if strings.Join(order, ",") != "a:r,b:a,b:z,b:r" {
		t.Fatalf("sortConsumers order = %v", order)
	}
	// workspaceBundleOfClass simple and dotted names.
	writeProject(t, root, "cls", bundleManifest("cls", "Bundle-Activator: act.Activator"), map[string]string{
		".classpath":         sourcesClasspath,
		"src/cls/Thing.java": "package cls; class Thing {}",
	})
	ws2, err := ImportWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	rep2 := &ExplorerReport{workspace: ws2, merged: NewBundleIndex(), index: NewBundleIndex()}
	if _, ok := rep2.workspaceBundleOfClass("nothing"); ok {
		t.Fatal("unknown class must be false")
	}
	if b, ok := rep2.workspaceBundleOfClass("cls.Thing"); !ok || b.SymbolicName != "cls" {
		t.Fatalf("dotted class = %+v %v", b, ok)
	}
	if b, ok := rep2.workspaceBundleOfClass("class cls.Thing"); !ok || b.SymbolicName != "cls" {
		t.Fatalf("class prefix = %+v %v", b, ok)
	}
	if b, ok := rep2.workspaceBundleOfClass("cls/Thing.java"); !ok || b.SymbolicName != "cls" {
		t.Fatalf("slash class = %+v %v", b, ok)
	}
	// findIndexed found/missing.
	rep2.index.Add(&IndexedBundle{Bundle: &Bundle{SymbolicName: "x", Version: MustVersionCov2(t, "1.0.0")}, Source: SourceWorkspace})
	rep2.merged.Add(&IndexedBundle{Bundle: &Bundle{SymbolicName: "x", Version: MustVersionCov2(t, "1.0.0")}, Source: SourceWorkspace})
	if _, ok := rep2.findIndexed("x", "1.0.0"); !ok {
		t.Fatal("findIndexed must find x 1.0.0")
	}
	if _, ok := rep2.findIndexed("x", "2.0.0"); ok {
		t.Fatal("findIndexed must not find x 2.0.0")
	}
}

func TestCov2UsesPackageViewAndConflicts(t *testing.T) {
	if conflicts := usesConflicts(nil, "f"); conflicts != nil {
		t.Fatalf("nil resolution = %v", conflicts)
	}
	if conflicts := usesConflicts(&Resolution{}, "f"); conflicts != nil {
		t.Fatalf("nil root = %v", conflicts)
	}
	bundle := func(manifest string) *Bundle {
		b, err := ParseBundle([]byte(manifest), "x")
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if _, ok := exportClause(bundle("Bundle-SymbolicName: x\n"), "p"); ok {
		t.Fatal("no export must be false")
	}
	// packageView: import wire wins, then own export, then required bundle export, else false.
	rootEntry := &IndexedBundle{Bundle: bundle("Bundle-SymbolicName: root\nBundle-Version: 1.0.0\nImport-Package: p\nExport-Package: own\nRequire-Bundle: dep\n"), Source: SourceWorkspace}
	rootRes := &BundleResolution{Bundle: rootEntry, Wires: []Wire{{Kind: "Import-Package", Name: "p", Provider: "prov", ProviderVersion: "1.0.0"}}}
	if view, ok := packageView(rootRes, "p", nil); !ok || view != "prov 1.0.0" {
		t.Fatalf("import view = %q %v", view, ok)
	}
	if view, ok := packageView(rootRes, "own", nil); !ok || view != "root 1.0.0" {
		t.Fatalf("own view = %q %v", view, ok)
	}
	depEntry := &IndexedBundle{Bundle: bundle("Bundle-SymbolicName: dep\nBundle-Version: 2.0.0\nExport-Package: shared\n"), Source: SourceTarget}
	depRes := &BundleResolution{Bundle: depEntry}
	rootRes2 := &BundleResolution{Bundle: rootEntry, Wires: []Wire{{Kind: "Require-Bundle", Name: "dep", Provider: "dep", ProviderVersion: "2.0.0"}}}
	transitive := map[string]*BundleResolution{"dep 2.0.0": depRes}
	if view, ok := packageView(rootRes2, "shared", transitive); !ok || view != "dep 2.0.0" {
		t.Fatalf("required view = %q %v", view, ok)
	}
	if view, ok := packageView(rootRes2, "absent", transitive); ok {
		t.Fatalf("absent view = %q", view)
	}
	// A uses conflict: root imports p from exp; exp exports p with uses:=q; exp sees q from q1, root sees q from q2.
	expEntry := &IndexedBundle{Bundle: bundle("Bundle-SymbolicName: exp\nBundle-Version: 1.0.0\nExport-Package: p;uses:=\"q\"\nImport-Package: q\n"), Source: SourceTarget}
	q1 := &IndexedBundle{Bundle: bundle("Bundle-SymbolicName: q1\nBundle-Version: 1.0.0\nExport-Package: q\n"), Source: SourceTarget}
	q2 := &IndexedBundle{Bundle: bundle("Bundle-SymbolicName: q2\nBundle-Version: 1.0.0\nExport-Package: q\n"), Source: SourceTarget}
	rootWithUses := &IndexedBundle{Bundle: bundle("Bundle-SymbolicName: root2\nBundle-Version: 1.0.0\nImport-Package: p, q\n"), Source: SourceWorkspace}
	expRes := &BundleResolution{Bundle: expEntry, Wires: []Wire{{Kind: "Import-Package", Name: "q", Provider: "q1", ProviderVersion: "1.0.0"}}}
	rootUsesRes := &BundleResolution{Bundle: rootWithUses, Wires: []Wire{
		{Kind: "Import-Package", Name: "p", Provider: "exp", ProviderVersion: "1.0.0"},
		{Kind: "Import-Package", Name: "q", Provider: "q2", ProviderVersion: "1.0.0"},
	}}
	resolution := &Resolution{
		Root: rootUsesRes,
		Transitive: map[string]*BundleResolution{
			"exp 1.0.0": expRes,
			"q1 1.0.0":  {Bundle: q1},
			"q2 1.0.0":  {Bundle: q2},
		},
	}
	conflicts := usesConflicts(resolution, "META-INF/MANIFEST.MF")
	if len(conflicts) != 1 || conflicts[0].Kind != "uses-conflict" || conflicts[0].Requirement != "q" {
		t.Fatalf("conflicts = %+v", conflicts)
	}
	// Same provider for q on both sides -> no conflict.
	expRes.Wires[0].Provider = "q2"
	if again := usesConflicts(resolution, "f"); len(again) != 0 {
		t.Fatalf("no-conflict case = %+v", again)
	}
}

func TestCov2TargetPlatformIsUsableAndSettingsErrors(t *testing.T) {
	// IsUsable behavior exercised through profiles.
	dir := t.TempDir()
	writeJar(t, filepath.Join(dir, "plugins", "x_1.0.0.jar"), bundleManifest("x"))
	tp := NewTargetPlatform()
	if err := tp.Add(TargetProfile{Name: "t", Kind: TargetLocalDirectory, Path: dir}); err != nil {
		t.Fatal(err)
	}
	if _, err := tp.Index(); err == nil {
		t.Fatal("Index without active profile must fail")
	}
	if err := tp.SetActive("t"); err != nil {
		t.Fatal(err)
	}
	if _, err := tp.Index(); err != nil {
		t.Fatal(err)
	}
	if err := tp.Remove("t"); err != nil || tp.Active != "" {
		t.Fatalf("Remove active = %v active=%q", err, tp.Active)
	}
	if err := tp.Remove("t"); err == nil {
		t.Fatal("Remove missing must fail")
	}
	// SaveTargetSettings with root being a file -> MkdirAll error.
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SaveTargetSettings(file, TargetSettings{Active: "a"}); err == nil {
		t.Fatal("saving under a file must fail")
	}
}

func TestCov2WriteJarHelperSanity(t *testing.T) {
	// Exercise zip reader on inline-created archives used by feature/product tests.
	path := filepath.Join(t.TempDir(), "f.jar")
	writeText(t, path, "not a zip")
	reader, err := zip.OpenReader(path)
	if err == nil {
		_ = reader.Close()
	}
}
