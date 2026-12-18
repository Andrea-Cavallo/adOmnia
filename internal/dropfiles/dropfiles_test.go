package dropfiles

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRead(t *testing.T) {
	dir := t.TempDir()
	text := filepath.Join(dir, "spec.YAML")
	bin := filepath.Join(dir, "doc.pdf")
	exe := filepath.Join(dir, "x.exe")
	for path, data := range map[string]string{text: "a: 1", bin: "%PDF", exe: "MZ"} {
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Read([]string{text, " ", bin})
	if err != nil || len(got) != 2 || got[0].Text != "a: 1" || got[1].BytesBase64 != "JVBERg==" {
		t.Fatalf("got %+v, %v", got, err)
	}
	for _, bad := range []string{exe, dir, filepath.Join(dir, "missing.json")} {
		if _, err := Read([]string{bad}); err == nil {
			t.Errorf("%s must be rejected", bad)
		}
	}
}

func TestReadDroppedDocuments(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"README.MD", "help.markdown", "query.sql", "service.proto", "graph.mmd", "ca.pem", "server.CRT", "client.key"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("# Caffè"), 0600); err != nil {
			t.Fatal(err)
		}
		files, err := Read([]string{path})
		if err != nil || len(files) != 1 || files[0].Name != name || files[0].Text != "# Caffè" {
			t.Fatalf("%s: %+v %v", name, files, err)
		}
	}
}

func TestWriteUniqueNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	first, err := writeUnique(dir, "orders.adomnia.json", "{}")
	if err != nil {
		t.Fatal(err)
	}
	second, err := writeUnique(dir, "orders.adomnia.json", "{\"v\":2}")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(first) != "orders.adomnia.json" || filepath.Base(second) != "orders (2).adomnia.json" {
		t.Fatalf("got %s and %s", first, second)
	}
	if data, _ := os.ReadFile(first); string(data) != "{}" {
		t.Fatalf("the first export was overwritten: %s", data)
	}
	if _, err := writeUnique(dir, "../escape.json", "{}"); err != nil {
		t.Fatalf("a path is reduced to its base name: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape.json")); err == nil {
		t.Fatal("the export escaped the Desktop folder")
	}
}
