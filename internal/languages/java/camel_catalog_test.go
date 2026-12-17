package java

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFakeCamelCatalog scrive un jar con due descrittori nel formato del Camel Catalog ufficiale.
func writeFakeCamelCatalog(t *testing.T, toolsRoot, version string) {
	t.Helper()
	path := CamelCatalogJar(toolsRoot, version)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	entries := map[string]string{
		camelCatalogPrefix + "kafka.json": `{"component":{"scheme":"kafka","title":"Kafka","description":"Send and receive messages to/from an Apache Kafka broker.","syntax":"kafka:topic"},
		  "properties":{"topic":{"index":0,"kind":"path","required":true,"type":"string","description":"Name of the topic"},
		                "groupId":{"index":2,"kind":"parameter","type":"string","description":"Consumer group"},
		                "autoOffsetReset":{"index":1,"kind":"parameter","type":"string","enum":["latest","earliest","none"],"defaultValue":"latest"},
		                "additionalProperties":{"index":3,"kind":"parameter","type":"object"}}}`,
		camelCatalogPrefix + "http.json": `{"component":{"scheme":"http","alternativeSchemes":"http,https","title":"HTTP","syntax":"http://httpUri","lenientProperties":true},"properties":{}}`,
		camelCatalogPrefix + "old.json":  `{"component":{"scheme":"old","title":"Old","deprecated":true},"properties":{}}`,
		"META-INF/MANIFEST.MF":           "Manifest-Version: 1.0\n",
	}
	for name, content := range entries {
		writer, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCamelCatalogLoadsComponentsAndAliases(t *testing.T) {
	tools := t.TempDir()
	if _, err := LoadCamelCatalog(tools, "4.14.0"); err == nil {
		t.Fatal("a missing catalog must be an error")
	}
	writeFakeCamelCatalog(t, tools, "4.14.0")
	catalog, err := LoadCamelCatalog(tools, "4.14.0")
	if err != nil {
		t.Fatal(err)
	}
	kafka := catalog.Component("kafka")
	if kafka == nil || kafka.Options[0].Name != "topic" || kafka.Options[1].Default != "latest" {
		t.Fatalf("kafka = %+v (options in catalog order, defaults kept)", kafka)
	}
	if catalog.Component("https") != catalog.Component("http") {
		t.Fatal("https must resolve to the http component")
	}
}

func TestValidateCamelURIsAgainstTheCatalog(t *testing.T) {
	tools := t.TempDir()
	writeFakeCamelCatalog(t, tools, "4.14.0")
	catalog, err := LoadCamelCatalog(tools, "4.14.0")
	if err != nil {
		t.Fatal(err)
	}
	route := CamelRoute{Key: "m#r", From: "kafka:in?groupId=g&autoOffsetReset=earliest&additionalProperties.x=1", File: "R.java", Line: 3, Steps: []CamelStep{
		{Kind: "to", URI: "kafka:out?groupid=g", Line: 4},
		{Kind: "to", URI: "kafka:out?autoOffsetReset=sometimes", Line: 5},
		{Kind: "to", URI: "https://example.org?anything=1", Line: 6},
		{Kind: "to", URI: "kafak:typo", Line: 7},
		{Kind: "to", URI: "old:x", Line: 8},
		{Kind: "toD", URI: "nope:${header.x}", Dynamic: true, Line: 9},
	}}
	diagnostics := ValidateCamelURIs(CamelIndex{Routes: []CamelRoute{route}}, catalog)
	byLine := map[int]string{}
	for _, diagnostic := range diagnostics {
		byLine[diagnostic.Line] += diagnostic.Message
	}
	if len(byLine) != 4 || byLine[3] != "" || byLine[6] != "" || byLine[9] != "" {
		t.Fatalf("diagnostics = %v", byLine)
	}
	for line, want := range map[int]string{4: `no option "groupid"`, 5: "expected one of latest", 7: `"kafak" is not a component`, 8: "deprecated"} {
		if !strings.Contains(byLine[line], want) {
			t.Errorf("line %d = %q, want %q", line, byLine[line], want)
		}
	}
}

func TestCamelIndexWithCatalogState(t *testing.T) {
	tools := t.TempDir()
	index := BuildCamelIndex("testdata/camel-multimodule").WithCatalog(tools)
	if index.Catalog == nil || index.Catalog.Version != "4.14.0" || index.Catalog.Installed {
		t.Fatalf("catalog = %+v", index.Catalog)
	}
	writeFakeCamelCatalog(t, tools, "4.14.0")
	index = BuildCamelIndex("testdata/camel-multimodule").WithCatalog(tools)
	if !index.Catalog.Installed || len(index.Diagnostics) == 0 {
		t.Fatalf("catalog = %+v, diagnostics = %+v (direct, log… are not in the fake catalog)", index.Catalog, index.Diagnostics)
	}
	if _, err := CamelCatalogInstallPlan(tools, "4.14.0; rm -rf /"); err == nil {
		t.Fatal("an unsafe version must not reach the download command")
	}
}
