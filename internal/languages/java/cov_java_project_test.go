package java

import (
	"context"
	"encoding/xml"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
)

func TestCovJavaDetectUnitsReturnsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	units, err := (&Language{}).DetectUnits(ctx, t.TempDir())
	if err == nil {
		t.Fatal("a cancelled project walk must return its error")
	}
	if len(units) != 0 {
		t.Fatalf("cancelled walk returned units: %+v", units)
	}
}

func TestCovJavaUnitsVisitorHonorsIgnoreDepthAndDoneBoundaries(t *testing.T) {
	root := t.TempDir()
	visitor := &unitsVisitor{}
	ignored := filepath.Join(root, "target")
	visit := project.DirectoryVisit{Path: ignored, Name: "target", Depth: 1, Files: []string{"pom.xml"}}
	if visitor.VisitDirectory(visit) {
		t.Fatal("an ignored output directory must not be descended into")
	}
	if !visitor.skipped(ignored) || !visitor.skipped(filepath.Join(ignored, "nested")) {
		t.Fatal("the ignored directory and its children must be skipped")
	}
	if visitor.VisitDirectory(project.DirectoryVisit{Path: filepath.Join(ignored, "nested"), Name: "nested", Depth: 2, Files: []string{"pom.xml"}}) {
		t.Fatal("a child of an ignored directory must not be visited")
	}
	if visitor.VisitDirectory(project.DirectoryVisit{Path: filepath.Join(root, "deep"), Name: "deep", Depth: maxScanDepth + 1}) {
		t.Fatal("a directory below the scan depth must not be descended into")
	}
	visitor.done = true
	if visitor.VisitDirectory(project.DirectoryVisit{Path: root}) {
		t.Fatal("a completed visitor must stay completed")
	}
}

func TestCovJavaUnitsVisitorStopsAtDirectoryAndUnitLimits(t *testing.T) {
	t.Run("directory limit", func(t *testing.T) {
		visitor := &unitsVisitor{visited: maxScanDirectories}
		if visitor.VisitDirectory(project.DirectoryVisit{Path: t.TempDir()}) {
			t.Fatal("the directory limit must stop the visit")
		}
		if !visitor.done {
			t.Fatal("the directory limit must mark the visitor done")
		}
	})
	t.Run("unit limit", func(t *testing.T) {
		root := t.TempDir()
		write(t, filepath.Join(root, "pom.xml"), `<project><artifactId>last</artifactId></project>`)
		visitor := &unitsVisitor{units: make([]project.Unit, maxUnits-1)}
		if visitor.VisitDirectory(project.DirectoryVisit{Path: root, Files: []string{"pom.xml"}}) {
			t.Fatal("a project root must not be descended into")
		}
		if !visitor.done || len(visitor.units) != maxUnits {
			t.Fatalf("unit limit not applied: done=%v units=%d", visitor.done, len(visitor.units))
		}
	})
}

func covJavaPomInfo(t *testing.T, text string) pomInfo {
	t.Helper()
	var info pomInfo
	if err := xml.Unmarshal([]byte(text), &info); err != nil {
		t.Fatal(err)
	}
	return info
}

func TestCovJavaPomInfoRetainsUsefulFallbacks(t *testing.T) {
	if got := readPom(filepath.Join(t.TempDir(), "missing.xml")); !reflect.DeepEqual(got, pomInfo{}) {
		t.Fatalf("missing pom = %+v, want zero value", got)
	}
	tests := []struct {
		name string
		pom  pomInfo
		want string
	}{
		{name: "final name", pom: pomInfo{ArtifactID: "app", Version: "1", FinalName: "custom"}, want: "custom"},
		{name: "property final name falls back", pom: pomInfo{ArtifactID: "app", Version: "1", FinalName: "${final}"}, want: "app-1"},
		{name: "parent version", pom: pomInfo{ArtifactID: "app", Parent: struct {
			GroupID    string `xml:"groupId"`
			ArtifactID string `xml:"artifactId"`
			Version    string `xml:"version"`
		}{Version: "2"}}, want: "app-2"},
		{name: "missing version", pom: pomInfo{ArtifactID: "app"}, want: "app"},
		{name: "property version", pom: pomInfo{ArtifactID: "app", Version: "${revision}"}, want: "app"},
		{name: "ordinary version", pom: pomInfo{ArtifactID: "app", Version: "3.1"}, want: "app-3.1"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.pom.warName(); got != test.want {
				t.Fatalf("warName() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestCovJavaPomFrameworkMarkersCoverParentsDependenciesAndPlugins(t *testing.T) {
	tests := []struct {
		name       string
		text       string
		springBoot bool
		group      bool
	}{
		{name: "parent", text: `<project><parent><groupId>io.quarkus</groupId><artifactId>spring-boot-parent</artifactId></parent></project>`, springBoot: true, group: true},
		{name: "dependency", text: `<project><dependencies><dependency><groupId>io.quarkus</groupId><artifactId>spring-boot-starter</artifactId></dependency></dependencies></project>`, springBoot: true, group: true},
		{name: "plugin", text: `<project><build><plugins><plugin><groupId>io.quarkus</groupId><artifactId>spring-boot-maven-plugin</artifactId></plugin></plugins></build></project>`, springBoot: true, group: true},
		{name: "unrelated", text: `<project><parent><groupId>com.acme</groupId><artifactId>parent</artifactId></parent></project>`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			info := covJavaPomInfo(t, test.text)
			if got := info.usesSpringBoot(); got != test.springBoot {
				t.Fatalf("usesSpringBoot() = %v, want %v", got, test.springBoot)
			}
			if got := info.usesGroup("io.quarkus"); got != test.group {
				t.Fatalf("usesGroup() = %v, want %v", got, test.group)
			}
		})
	}
}

func TestCovJavaGradleNamesAndManifestChecks(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "settings.gradle"), "rootProject.name = 'single-service'\n")
	if got := gradleName(root); got != "single-service" {
		t.Fatalf("gradleName() = %q", got)
	}
	manifest := filepath.Join(root, "build.gradle")
	write(t, manifest, "plugins { id 'org.springframework.boot' }\n// custom-marker\n")
	if !gradleMentions(manifest, "custom-marker") || gradleMentions(manifest, "absent-marker") {
		t.Fatal("Gradle text mentions were not recognized literally")
	}
	if !gradleUsesSpringBoot(manifest) {
		t.Fatal("Spring Boot Gradle plugin was not recognized")
	}
	missing := filepath.Join(root, "missing.gradle")
	if gradleMentions(missing, "x") || gradleUsesSpringBoot(missing) {
		t.Fatal("a missing Gradle manifest must not match")
	}
	empty := t.TempDir()
	if got := gradleName(empty); got != filepath.Base(empty) {
		t.Fatalf("fallback Gradle name = %q, want %q", got, filepath.Base(empty))
	}
}

func TestCovJavaDepthAndModuleLookupValidatePaths(t *testing.T) {
	root := t.TempDir()
	if got := depth(root, root); got != 0 {
		t.Fatalf("depth(root, root) = %d", got)
	}
	if got := depth(root, filepath.Join(root, "a", "b")); got != 2 {
		t.Fatalf("depth(root, a/b) = %d", got)
	}
	module := filepath.Join(root, "module")
	write(t, filepath.Join(root, "pom.xml"), `<project><artifactId>root</artifactId></project>`)
	write(t, filepath.Join(module, "build.gradle"), ``)
	file := filepath.Join(module, "src", "main", "java", "A.java")
	write(t, file, "class A {}")
	if got, ok := ModuleOf(root, file); !ok || got != module {
		t.Fatalf("ModuleOf() = %q, %v, want %q", got, ok, module)
	}
	empty := t.TempDir()
	if got, ok := ModuleOf(empty, filepath.Join(empty, "src", "A.java")); ok || got != "" {
		t.Fatalf("ModuleOf() without a build file = %q, %v", got, ok)
	}
}

func TestCovJavaMainScanRejectsLargeFilesAndSortsModules(t *testing.T) {
	root := t.TempDir()
	for _, module := range []string{"zmod", "amod"} {
		write(t, filepath.Join(root, module, "pom.xml"), `<project><artifactId>`+module+`</artifactId></project>`)
	}
	write(t, filepath.Join(root, "zmod", "src", "main", "java", "Z.java"), "package z;\npublic class Z { public static void main(String[] args) {} }\n")
	write(t, filepath.Join(root, "amod", "src", "main", "java", "A.java"), "package a;\npublic class A { public static void main(String[] args) {} }\n")
	write(t, filepath.Join(root, "amod", "src", "main", "java", "Large.java"), "public class Large { public static void main(String[] args) {} }\n"+strings.Repeat(" ", (maxMainSourceKB<<10)+1))
	write(t, filepath.Join(root, "amod", "src", "test", "java", "Ignored.java"), "public class Ignored { public static void main(String[] args) {} }\n")

	found := findMainClasses(root)
	if len(found) != 2 {
		t.Fatalf("findMainClasses() = %+v, want two small main classes", found)
	}
	if found[0].Class != "a.A" || found[1].Class != "z.Z" || found[0].Module >= found[1].Module {
		t.Fatalf("main classes are not sorted by module and class: %+v", found)
	}
}

func TestCovJavaReadMainClassFallsBackToTheUnitRoot(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "loose", "src", "main", "java", "Loose.java")
	write(t, path, "public class Loose { public static void main(String... args) {} }\n")
	class, ok := readMainClass(path, root)
	if !ok || class.Module != root || class.Class != "Loose" {
		t.Fatalf("readMainClass() = %+v, %v", class, ok)
	}
	large := filepath.Join(root, "Large.java")
	write(t, large, strings.Repeat("x", (maxMainSourceKB<<10)+1))
	if _, ok := readMainClass(large, root); ok {
		t.Fatal("an oversized source must not be scanned")
	}
	if _, ok := readMainClass(filepath.Join(root, "missing.java"), root); ok {
		t.Fatal("a missing source must not be scanned")
	}
}

func TestCovJavaMainSourcePathRequiresMainTree(t *testing.T) {
	root := t.TempDir()
	inside := filepath.Join(root, "src", "main", "java", "A.java")
	outside := filepath.Join(root, "src", "test", "java", "A.java")
	if !inMainSources(inside) || inMainSources(outside) {
		t.Fatalf("main source detection is wrong for %q and %q", inside, outside)
	}
}
