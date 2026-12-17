package java

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestQuarkusProfileOverrides(t *testing.T) {
	root := writeFixture(t, map[string]string{"application.properties": "quarkus.http.port=8080\n%dev.quarkus.http.port=9090\n%prod.foo=bar"})
	v := valuesOf([]string{filepath.Join(root, "application.properties")})
	if len(v) != 3 || v[1].Key != "quarkus.http.port" || v[1].Profile != "dev" || v[1].StartColumn != 6 || !v[1].OverridesBase || v[2].OverridesBase {
		t.Fatalf("%+v", v)
	}
}

func TestQuarkusConfigModel(t *testing.T) {
	root := writeFixture(t, map[string]string{"pom.xml": "<project><groupId>io.quarkus</groupId></project>"})
	path := filepath.Join(root, "example.jar")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for name, body := range map[string]string{
		"model":   `{"configRoots":[{"items":[{"items":[{"path":{"property":"quarkus.http.port"},"type":"int","defaultValue":"9090","sourceType":"Http","sourceElementName":"port"}]}]}]}`,
		"javadoc": `{"elements":{"Http.port":{"description":"HTTP listener"}}}`,
	} {
		w, err := z.Create("META-INF/quarkus-config-doc/quarkus-config-" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	index := BuildSpringIndexWithExtensions(root, []string{filepath.Join(root, "pom.xml")}, func() []SpringProperty { return quarkusJarProperties(path) })
	count := 0
	for _, p := range index.Properties {
		if p.Name == "quarkus.http.port" {
			count++
			if p.Default != "9090" || p.Description != "HTTP listener" || p.Source != SourceMetadata {
				t.Fatal(p)
			}
		}
	}
	if count != 1 {
		t.Fatal(count)
	}
}

func TestQuarkusPreviewInput(t *testing.T) {
	for _, id := range []string{"-Dother", "a&b", "x y", "../escape", ""} {
		if _, err := PreviewQuarkusExtension(t.Context(), "<project>io.quarkus</project>", id, nil); err == nil {
			t.Fatal(id)
		}
	}
}

func TestQuarkusLocalIntegration(t *testing.T) {
	dir := os.Getenv("ADOMNIA_TEST_QUARKUS")
	if dir == "" {
		t.Skip("set ADOMNIA_TEST_QUARKUS to a standalone Quarkus project")
	}
	path := filepath.Join(dir, "pom.xml")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	props := quarkusJarProperties(os.Getenv("ADOMNIA_TEST_QUARKUS_JAR"))
	t.Log("properties", len(props))
	if len(props) == 0 {
		t.Error("empty HTTP metadata")
	}
	after, err := PreviewQuarkusExtension(t.Context(), string(before), "smallrye-openapi", os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil || string(saved) != string(before) || !strings.Contains(after, "quarkus-smallrye-openapi") {
		t.Fatal("unexpected preview")
	}
}
