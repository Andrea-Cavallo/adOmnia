package java

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCovJavaConfigurationPropertiesFromRecordComponents(t *testing.T) {
	source := parseJavaSource([]byte(`package demo;
@ConfigurationProperties(prefix = "app")
public record Props(String userName, int port) {}
`))
	properties := projectProperties(source)
	if len(properties) != 2 {
		t.Fatalf("record properties = %+v", properties)
	}
	byName := map[string]SpringProperty{}
	for _, property := range properties {
		byName[property.Name] = property
	}
	if byName["app.user-name"].Type != "String" || byName["app.port"].Type != "int" {
		t.Fatalf("record property types = %+v", properties)
	}
}

func TestCovJavaPropertyReferencesIgnoreLiteralValues(t *testing.T) {
	source := parseJavaSource([]byte(`package demo;
class Demo {
  @Value("literal") String literal;
  @Value("${app.value:default}") String placeholder;
}
`))
	references := propertyReferencesOf([]javaSource{source})
	if len(references) != 1 || references[0].Key != "app.value" || references[0].Default != "default" || references[0].Member != "placeholder" {
		t.Fatalf("property references = %+v", references)
	}
}

func TestCovJavaBeansIncludeFactoryMethods(t *testing.T) {
	source := parseJavaSource([]byte(`package demo;
@Configuration
class Config {
  @Bean("customService")
  public Service service() { return null; }
}
`))
	beans := beansOf([]javaSource{source})
	if len(beans) != 2 {
		t.Fatalf("beans = %+v, want configuration and factory method", beans)
	}
	factory := beans[1]
	if factory.Name != "customService" || factory.Kind != "bean" || factory.Type != "Service" || factory.Member != "service" || factory.Class != "demo.Config" {
		t.Fatalf("factory bean = %+v", factory)
	}
}

func TestCovJavaEndpointParameterNamesFallbackAndSort(t *testing.T) {
	member := javaMember{Params: []javaParam{
		{Type: "String", Name: "id", Annotations: []javaAnnotation{{Name: "PathVariable"}}},
		{Type: "String", Name: "z", Annotations: []javaAnnotation{{Name: "RequestParam"}}},
		{Type: "String", Name: "a", Annotations: []javaAnnotation{{Name: "RequestParam", Args: "required = false"}}},
		{Type: "String", Name: "token", Annotations: []javaAnnotation{{Name: "RequestHeader"}}},
		{Type: "String", Name: "session", Annotations: []javaAnnotation{{Name: "CookieValue"}}},
		{Type: "String", Name: "form", Annotations: []javaAnnotation{{Name: "FormParam"}}},
	}}
	params, body, array := endpointRequestShape(member, false, "POST")
	if body != "" || array || len(params) != 6 {
		t.Fatalf("endpoint shape = %+v, body %q, array %v", params, body, array)
	}
	got := make([]string, len(params))
	for index, param := range params {
		got[index] = param.In + ":" + param.Name
	}
	want := []string{"cookie:session", "form:form", "header:token", "path:id", "query:a", "query:z"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("endpoint parameters = %v, want %v", got, want)
	}
	if params[1].Required || params[4].Required || !params[5].Required {
		t.Fatalf("form and query required flags = %+v", params)
	}
}

func TestCovJavaMainScanSortsClassesWithinOneModule(t *testing.T) {
	root := t.TempDir()
	module := filepath.Join(root, "module")
	write(t, filepath.Join(module, "pom.xml"), `<project><artifactId>module</artifactId></project>`)
	write(t, filepath.Join(module, "src", "main", "java", "Z.java"), "package p; class Z { public static void main(String[] args) {} }")
	write(t, filepath.Join(module, "src", "main", "java", "A.java"), "package p; class A { public static void main(String[] args) {} }")
	found := findMainClasses(root)
	if len(found) != 2 || found[0].Class != "p.A" || found[1].Class != "p.Z" || found[0].Module != found[1].Module {
		t.Fatalf("same-module main classes = %+v", found)
	}
	if got := findMainClasses(filepath.Join(root, "missing")); len(got) != 0 {
		t.Fatalf("missing main-scan root = %+v", got)
	}
}

func TestCovJavaPropertyValuesHandleMultipleContinuations(t *testing.T) {
	values := parsePropertyValues([]byte("acme.multi=one,\\\n two,\\\n three"), "application.properties", "")
	if len(values) != 1 || values[0].Key != "acme.multi" || values[0].Line != 1 {
		t.Fatalf("multiple continuations = %+v", values)
	}
	for _, part := range []string{"one", "two", "three"} {
		if !strings.Contains(values[0].Value, part) {
			t.Errorf("continuation value %q misses %q", values[0].Value, part)
		}
	}
}

func TestCovJavaEclipseEncodingIgnoresMalformedPreferences(t *testing.T) {
	projectDir := t.TempDir()
	write(t, filepath.Join(projectDir, ".settings", "org.eclipse.core.resources.prefs"), "unrelated=value\n")
	if got := eclipseEncoding(projectDir); got != "" {
		t.Fatalf("malformed Eclipse encoding = %q", got)
	}
}
