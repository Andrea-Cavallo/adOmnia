package java

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCovJavaPropertyLineValueRejectsMalformedLines(t *testing.T) {
	for _, line := range []string{"", "   ", "=value", "key"} {
		if got := propertyLineValue(line, "application.properties", "", 1); got != nil {
			t.Errorf("propertyLineValue(%q) = %+v, want nil", line, got)
		}
	}
	got := propertyLineValue("key value with spaces", "application.properties", "", 7)
	if len(got) != 1 || got[0].Key != "key" || got[0].Value != "value with spaces" || got[0].Line != 7 {
		t.Fatalf("whitespace-separated property = %+v", got)
	}
	got = propertyLineValue("%prod.server.port=80", "application.properties", "", 2)
	if len(got) != 1 || got[0].Profile != "prod" || got[0].Key != "server.port" || got[0].StartColumn != 7 {
		t.Fatalf("profile property = %+v", got)
	}
}

func TestCovJavaPropertyValuesFlushContinuationAtEOF(t *testing.T) {
	values := parsePropertyValues([]byte("acme.eof=left\\"), "application.properties", "")
	if len(values) != 1 || values[0].Key != "acme.eof" || values[0].Value != "left" || values[0].Line != 1 {
		t.Fatalf("EOF continuation = %+v", values)
	}
}

func TestCovJavaValuesOfIgnoresMissingFilesAndMarksProfileOverrides(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "application.properties")
	prod := filepath.Join(root, "application-prod.properties")
	qa := filepath.Join(root, "application-qa.properties")
	write(t, base, "server.port=8080\n")
	write(t, prod, "server.port=80\n")
	write(t, qa, "server.address=localhost\n")
	values := valuesOf([]string{filepath.Join(root, "missing.properties"), base, prod, qa})
	if len(values) != 3 {
		t.Fatalf("values = %+v, want three readable entries", values)
	}
	byProfile := map[string]SpringValue{}
	for _, value := range values {
		byProfile[value.Profile] = value
	}
	if byProfile[""].OverridesBase || !byProfile["prod"].OverridesBase || byProfile["qa"].OverridesBase {
		t.Fatalf("profile override flags = %+v", values)
	}
	for path, want := range map[string]string{
		`C:\work\application-prod.properties`: "application-prod.properties",
		"application.yml":                     "application.yml",
		"":                                    "",
	} {
		if got := fileNameOf(path); got != want {
			t.Errorf("fileNameOf(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestCovJavaYamlParserSkipsMultilineAndMalformedLines(t *testing.T) {
	sample := "root:\n" +
		"  multiline: |\n" +
		"    text without colon\n" +
		"  folded: >-\n" +
		"    more text\n" +
		"  empty:\n" +
		"    child: value\n" +
		"invalid line\n" +
		"# comment\n"
	values := parseYamlValues([]byte(sample), "application.yml", "")
	if len(values) != 1 || values[0].Key != "root.empty.child" || values[0].Value != "value" {
		t.Fatalf("YAML values = %+v, want only the scalar child", values)
	}
	for path, want := range map[string]bool{
		"spring.config.activate.on-profile": true,
		"spring.config.activate.other":      true,
		"spring.profiles":                   true,
		"spring.profiles.active":            true,
		"spring.application.name":           false,
		"server.port":                       false,
	} {
		if got := isActivationKey(path); got != want {
			t.Errorf("isActivationKey(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestCovJavaYamlProfilesDocumentsAndPropertiesSelection(t *testing.T) {
	if got := yamlProfileOf([]string{"# on-profile: ignored", `  on-profile: "prod"`}); got != "prod" {
		t.Fatalf("quoted YAML profile = %q", got)
	}
	if got := yamlProfileOf([]string{"# comment", "server: port"}); got != "" {
		t.Fatalf("unexpected YAML profile = %q", got)
	}
	documents := splitYamlDocuments("---\n---\na: 1\n---")
	if len(documents) != 1 || len(documents[0].lines) != 1 || documents[0].lines[0] != "a: 1" {
		t.Fatalf("YAML documents = %+v", documents)
	}
	values := parseSpringValues([]byte("key=value"), "application.properties", "", "APPLICATION.PROPERTIES")
	if len(values) != 1 || values[0].Key != "key" || values[0].Value != "value" {
		t.Fatalf("uppercase properties file = %+v", values)
	}
}

func TestCovJavaSpringExtractionHelperEdges(t *testing.T) {
	if got := beanName(&javaAnnotation{}, ""); got != "" {
		t.Fatalf("empty bean name = %q", got)
	}
	if got := qualifierOf(nil); got != "" {
		t.Fatalf("empty qualifier = %q", got)
	}
	if got := annotationString("  ", "value"); got != "" {
		t.Fatalf("blank annotation arguments = %q", got)
	}
	if got := annotationValue(""); got != "" {
		t.Fatalf("blank annotation value = %q", got)
	}
	if got := mappingPath(`(path = Api.PATH)`); got != "<const:Api.PATH>" {
		t.Fatalf("constant mapping path = %q", got)
	}
	if got := annotationPath(`(produces = "application/json", value = "plain")`); got != "plain" {
		t.Fatalf("mapping path without a media type = %q", got)
	}
	if got := joinPath("", ""); got != "" {
		t.Fatalf("empty joined path = %q", got)
	}
	if got := kebabCase(""); got != "" {
		t.Fatalf("empty kebab-case name = %q", got)
	}
}

func TestCovJavaJavaParserRejectsMalformedDeclarations(t *testing.T) {
	if _, ok := parseJavaType([]byte("class "), javaToken{text: "class ", start: 0, end: 6}, nil, ""); ok {
		t.Fatal("a type declaration without a name must be rejected")
	}
	for _, test := range []struct {
		text      string
		afterName int
		kind      string
	}{
		{text: "class C", kind: "class"},
		{text: "record R", afterName: 8, kind: "record"},
		{text: "record R(", afterName: 8, kind: "record"},
	} {
		if got := recordComponents(test.text, test.afterName, test.kind); got != nil {
			t.Errorf("recordComponents(%q) = %+v, want nil", test.text, got)
		}
	}
	for _, text := range []string{"single", "foo(", "(x)"} {
		name, _, _, isMethod := splitDeclaration(text)
		if name != "" || isMethod {
			t.Errorf("splitDeclaration(%q) returned name %q, method %v", text, name, isMethod)
		}
	}
	params := parseJavaParams("@, String name")
	if len(params) != 1 || params[0].Type != "String" || params[0].Name != "name" {
		t.Fatalf("malformed annotation parameter handling = %+v", params)
	}
}

func TestCovJavaJavaParserBodyAndDelimiterBoundaries(t *testing.T) {
	declaration := javaTypeDecl{declEnd: 0}
	for _, tokens := range [][]javaToken{nil, {{kind: "close", start: 0, end: 1}}} {
		if start, end := bodyRange(tokens, declaration); start != -1 || end != -1 {
			t.Errorf("bodyRange(%+v) = %d, %d, want -1, -1", tokens, start, end)
		}
	}
	if got := declarationEnd([]byte("foo @Bar"), 0); got != 4 {
		t.Fatalf("declaration before annotation ends at %d, want 4", got)
	}
	if got := declarationEnd([]byte("foo"), 0); got != 3 {
		t.Fatalf("unterminated declaration ends at %d, want 3", got)
	}
	if got := indexTopLevel("foo", '('); got != -1 {
		t.Fatalf("missing top-level delimiter = %d", got)
	}
	if got := matchParen("(foo", 0); got != -1 {
		t.Fatalf("unmatched parenthesis = %d", got)
	}
	parts := splitTopLevel("a,(b,c),d", ',')
	if strings.Join(parts, "|") != "a|(b,c)|d" {
		t.Fatalf("top-level split = %+v", parts)
	}
}

func TestCovJavaStripJavaCommentsPreservesStringsAndPositions(t *testing.T) {
	input := []byte(`class A { // hidden
  String s = "// visible";
  /* hidden
     block */
  char quote = '\''; // hidden
}`)
	clean := stripJavaComments(input)
	if len(clean) != len(input) || strings.Count(string(clean), "\n") != strings.Count(string(input), "\n") {
		t.Fatal("comment stripping must preserve byte positions and line breaks")
	}
	text := string(clean)
	if strings.Contains(text, "hidden") || strings.Contains(text, "block") {
		t.Fatalf("comments were not removed: %q", text)
	}
	if !strings.Contains(text, "// visible") || !strings.Contains(text, `char quote = '\'';`) {
		t.Fatalf("string or character literal was changed: %q", text)
	}
}

func TestCovJavaSupertypesAndRelativePaths(t *testing.T) {
	if got := strings.Join(supertypesOf(" extends Base implements One, Two<X> {"), ","); got != "Base,One,Two" {
		t.Fatalf("supertypes = %q", got)
	}
	if got := relativeTo(`C:\work\`, `C:\work\src\A.java`); got != "src/A.java" {
		t.Fatalf("relative source path = %q", got)
	}
	if got := relativeTo(`C:\work`, `D:\other\A.java`); got != "D:/other/A.java" {
		t.Fatalf("outside source path = %q", got)
	}
	if _, ok := readJavaSource(filepath.Join(t.TempDir(), "missing.java"), t.TempDir()); ok {
		t.Fatal("a missing Java source must not be parsed")
	}
}
