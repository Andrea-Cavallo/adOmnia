package java

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func covJavaCatalogDescriptor(t *testing.T, body string) *zip.File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "catalog.jar")
	covJavaWriteJar(t, path, []covJavaZipEntry{{name: camelCatalogPrefix + "component.json", body: []byte(body)}})
	return covJavaFirstZipEntry(t, path)
}

func TestCovJavaLoadCamelCatalogValidatesVersionArchiveAndCache(t *testing.T) {
	t.Run("invalid versions", func(t *testing.T) {
		for _, version := range []string{"", "4.14", "v4.14.0", "4.14.0;rm"} {
			if _, err := LoadCamelCatalog(t.TempDir(), version); err == nil || !strings.Contains(err.Error(), "invalid Camel version") {
				t.Errorf("LoadCamelCatalog version %q error = %v", version, err)
			}
		}
	})
	t.Run("unreadable archive", func(t *testing.T) {
		tools := t.TempDir()
		path := CamelCatalogJar(tools, "4.14.0")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("not a zip"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadCamelCatalog(tools, "4.14.0"); err == nil || !strings.Contains(err.Error(), "unreadable") {
			t.Fatalf("unreadable catalog error = %v", err)
		}
	})
	t.Run("unchanged archive uses cache", func(t *testing.T) {
		tools := t.TempDir()
		writeFakeCamelCatalog(t, tools, "4.14.0")
		first, err := LoadCamelCatalog(tools, "4.14.0")
		if err != nil {
			t.Fatal(err)
		}
		second, err := LoadCamelCatalog(tools, "4.14.0")
		if err != nil {
			t.Fatal(err)
		}
		if first != second {
			t.Fatal("an unchanged catalog jar must return the cached catalog")
		}
	})
}

func TestCovJavaReadCamelCatalogSkipsBadDescriptors(t *testing.T) {
	t.Run("valid descriptor survives bad neighbors", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "catalog.jar")
		covJavaWriteJar(t, path, []covJavaZipEntry{
			{name: camelCatalogPrefix + "broken.json", body: []byte("{not-json")},
			{name: camelCatalogPrefix + "missing-scheme.json", body: []byte(`{"component":{}}`)},
			{name: camelCatalogPrefix + "valid.json", body: []byte(`{"component":{"scheme":"valid","title":"Valid"},"properties":{}}`)},
		})
		catalog, err := readCamelCatalog(path, "4.14.0")
		if err != nil {
			t.Fatal(err)
		}
		if len(catalog.Components) != 1 || catalog.Component("valid") == nil || catalog.Component("broken") != nil {
			t.Fatalf("catalog components = %+v", catalog.Components)
		}
	})
	t.Run("no descriptors", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "catalog.jar")
		covJavaWriteJar(t, path, []covJavaZipEntry{{name: "META-INF/MANIFEST.MF", body: []byte("Manifest-Version: 1.0")}})
		if _, err := readCamelCatalog(path, "4.14.0"); err == nil || !strings.Contains(err.Error(), "no component descriptors") {
			t.Fatalf("empty catalog error = %v", err)
		}
	})
}

func TestCovJavaReadCatalogComponentReturnsArchiveAndJSONErrors(t *testing.T) {
	const valid = `{"component":{"scheme":"valid","title":"Valid"},"properties":{}}`
	t.Run("open", func(t *testing.T) {
		entry := covJavaCatalogDescriptor(t, valid)
		entry.Method = 99
		if _, _, err := readCatalogComponent(entry); err == nil {
			t.Fatal("an unsupported descriptor compression must return an error")
		}
	})
	t.Run("read", func(t *testing.T) {
		entry := covJavaCatalogDescriptor(t, valid)
		entry.CompressedSize64 = 0
		if _, _, err := readCatalogComponent(entry); err == nil {
			t.Fatal("a truncated descriptor must return a read error")
		}
	})
	t.Run("malformed JSON", func(t *testing.T) {
		if _, _, err := readCatalogComponent(covJavaCatalogDescriptor(t, "{not-json")); err == nil {
			t.Fatal("malformed descriptor JSON must return an error")
		}
	})
	t.Run("missing scheme", func(t *testing.T) {
		component, aliases, err := readCatalogComponent(covJavaCatalogDescriptor(t, `{"component":{}}`))
		if err != nil || component != nil || aliases != nil {
			t.Fatalf("missing scheme = %+v, %v, %v", component, aliases, err)
		}
	})
}

func TestCovJavaCamelCatalogValidationGuards(t *testing.T) {
	var nilCatalog *CamelCatalog
	if nilCatalog.Component("kafka") != nil {
		t.Fatal("a nil catalog must not have components")
	}
	if got := ValidateCamelURIs(CamelIndex{}, nil); got != nil {
		t.Fatalf("nil catalog diagnostics = %+v", got)
	}
	component := &CamelComponent{Scheme: "kafka", Title: "Kafka", Options: []CamelOption{
		{Name: "groupId", Kind: "parameter"},
		{Name: "additionalProperties", Kind: "parameter"},
	}}
	catalog := &CamelCatalog{Version: "4.14.0", Components: map[string]*CamelComponent{"kafka": component}}
	for _, uri := range []string{"plain", ":missing", "bad scheme:x", "${dynamic}:x"} {
		if got := catalog.validateURI(uri, CamelRoute{}, 0, 0); got != nil {
			t.Errorf("invalid URI %q diagnostics = %+v", uri, got)
		}
	}
	if got := catalog.validateURI("kafka:out?=ignored&${dynamic}=x&groupId=g", CamelRoute{}, 0, 0); len(got) != 0 {
		t.Fatalf("empty and dynamic option names must be ignored: %+v", got)
	}
	if prefixedOption(component, "missing.x") {
		t.Fatal("an unknown option prefix must not match")
	}
	if !prefixedOption(component, "additionalProperties.x") {
		t.Fatal("a declared multi-value option prefix must match")
	}
}
