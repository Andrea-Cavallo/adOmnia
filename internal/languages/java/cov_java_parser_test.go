package java

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCovJavaParsePomDependenciesHandlesSectionsAndUnresolvedProperties(t *testing.T) {
	text := `<project>
  <properties><known.version>1.0</known.version></properties>
  <dependencyManagement><dependencies><dependency>
    <groupId>g</groupId><artifactId>managed</artifactId><version>${missing.version}</version>
  </dependency></dependencies></dependencyManagement>
  <build><plugins><plugin>
    <groupId>g</groupId><artifactId>plugin</artifactId><version>2.0</version>
  </plugin></plugins></build>
  <dependencies><dependency>
    <groupId>g</groupId><artifactId>regular</artifactId><version>${known.version}</version><scope>test</scope>
    <exclusions><exclusion><groupId>excluded</groupId><artifactId>ignored</artifactId></exclusion></exclusions>
  </dependency></dependencies>
</project>`
	dependencies, err := ParsePomDependencies([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	if len(dependencies) != 3 {
		t.Fatalf("dependencies = %+v, want managed, plugin and regular only", dependencies)
	}
	managed := dependencies[0]
	if managed.Section != SectionManagement || managed.Property != "missing.version" || managed.Resolved != "" || managed.PropertyLine != 0 {
		t.Fatalf("unresolved managed dependency = %+v", managed)
	}
	if plugin := dependencies[1]; plugin.Section != SectionPlugin || plugin.Key() != "g:plugin" || plugin.Resolved != "2.0" {
		t.Fatalf("plugin dependency = %+v", plugin)
	}
	if regular := dependencies[2]; regular.Section != SectionDependency || regular.Scope != "test" || regular.Resolved != "1.0" || regular.PropertyLine == 0 {
		t.Fatalf("regular dependency = %+v", regular)
	}
	for _, dependency := range dependencies {
		if dependency.GroupID == "excluded" || dependency.ArtifactID == "ignored" {
			t.Fatalf("exclusion became a dependency: %+v", dependency)
		}
	}
}

func TestCovJavaParsePomDependenciesRejectsMalformedXML(t *testing.T) {
	if _, err := ParsePomDependencies([]byte(`<project><dependencies><dependency>`)); err == nil {
		t.Fatal("malformed POM XML must return an error")
	}
}

func TestCovJavaPropertyNameAndLocationValidation(t *testing.T) {
	for _, test := range []struct {
		version string
		name    string
		ok      bool
	}{
		{version: "${revision}", name: "revision", ok: true},
		{version: "${nested.${value}}", ok: false},
		{version: "1.0", ok: false},
		{version: "${unterminated", ok: false},
	} {
		name, ok := propertyName(test.version)
		if name != test.name || ok != test.ok {
			t.Errorf("propertyName(%q) = %q, %v, want %q, %v", test.version, name, ok, test.name, test.ok)
		}
	}

	data := []byte("αβ\n  value")
	start := strings.Index(string(data), "value")
	line, startColumn, endColumn := locate(data, pomText{start: start, end: start + len("value")})
	if line != 2 || startColumn != 3 || endColumn != 8 {
		t.Fatalf("Unicode location = %d, %d, %d", line, startColumn, endColumn)
	}
	for _, text := range []pomText{{start: -1, end: 1}, {start: 0, end: len(data) + 1}, {start: len(data) + 1, end: len(data) + 1}} {
		if line, startColumn, endColumn := locate(data, text); line != 0 || startColumn != 0 || endColumn != 0 {
			t.Errorf("invalid location %+v = %d, %d, %d", text, line, startColumn, endColumn)
		}
	}
}

func TestCovJavaDependencyTreeRejectsInvalidCoordinateShapes(t *testing.T) {
	for _, coordinate := range []string{"", "g:a", "g:a:jar", "g:a:jar:1:compile:extra:too-many"} {
		if node, ok := treeNode(coordinate, 0, TreeResolved); ok {
			t.Errorf("treeNode(%q) = %+v, true; want false", coordinate, node)
		}
	}
	text := "g:a:jar:1\nnot a node\n+- bad\n+- g:lib:jar:2:compile\n"
	nodes := ParseDependencyTree(text)
	if len(nodes) != 2 || nodes[0].ArtifactID != "a" || nodes[1].ArtifactID != "lib" {
		t.Fatalf("malformed tree lines were not ignored: %+v", nodes)
	}
}

func TestCovJavaGradleLibraryOutputRejectsMalformedRows(t *testing.T) {
	text := strings.Join([]string{
		"ADOMNIA|LIB|/p|compileClasspath|g|a|1|TRUE",
		"ADOMNIA|LIB|/p|compileClasspath|g||1|true",
		"ADOMNIA|LIB|too|few",
		"ADOMNIA|SOURCE|/tmp/a.jar",
		"  ADOMNIA|LIB|/p|runtimeClasspath|g|b|2|true  ",
	}, "\r\n")
	refs := ParseGradleLibrariesOutput(text)
	if len(refs) != 2 {
		t.Fatalf("refs = %+v, want two valid rows", refs)
	}
	if refs[0].Direct || refs[0].ArtifactID != "a" {
		t.Fatalf("non-boolean true must be false: %+v", refs[0])
	}
	if !refs[1].Direct || refs[1].Configuration != "runtimeClasspath" || refs[1].ArtifactID != "b" {
		t.Fatalf("trimmed valid row = %+v", refs[1])
	}
}

func TestCovJavaGradleScopeNameCoversProvidedVariants(t *testing.T) {
	for configuration, want := range map[string]string{
		"compileOnlyApi":       "provided",
		"providedCompile":      "provided",
		"providedRuntime":      "provided",
		"unknownConfiguration": "compile",
		"":                     "compile",
	} {
		if got := GradleScopeName(configuration); got != want {
			t.Errorf("GradleScopeName(%q) = %q, want %q", configuration, got, want)
		}
	}
}

func TestCovJavaParseResolveMainClassHandlesEmptyAndWrongShapes(t *testing.T) {
	for _, raw := range []string{`null`, `[]`, `{}`, `{"mainClass":"a.A"}`} {
		if got := ParseResolveMainClass(json.RawMessage(raw)); len(got) != 0 {
			t.Errorf("ParseResolveMainClass(%s) = %+v, want no classes", raw, got)
		}
	}
	raw := json.RawMessage(`[{"mainClass":"z.Z","filePath":"C:\\work\\Z.java"},{"mainClass":"a.A","filePath":"/work/A.java"},{"mainClass":"not a class"}]`)
	got := ParseResolveMainClass(raw)
	if len(got) != 2 || got[0].Class != "a.A" || got[1].Class != "z.Z" || got[1].File != "C:/work/Z.java" {
		t.Fatalf("main classes = %+v", got)
	}
}
