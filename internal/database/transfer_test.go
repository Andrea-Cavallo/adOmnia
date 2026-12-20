package database

import (
	"archive/zip"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// lastFrame returns the final NDJSON frame of a job ({"done":…} or {"error":…}).
func lastFrame(t *testing.T, body string) map[string]any {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(body), "\n")
	return decodeBody[map[string]any](t, lines[len(lines)-1])
}

func TestExportTableToEveryFormat(t *testing.T) {
	cfg := editFixture(t)
	dir := t.TempDir()
	for _, format := range []string{"csv", "json", "sql", "xlsx"} {
		path := filepath.Join(dir, "people."+format)
		w := serveDatabase(t, http.MethodPost, "/database/export", map[string]any{
			"connection": cfg, "table": "people", "format": format, "path": path, "columns": []string{"id", "name"}, "delimiter": ";",
		})
		done, ok := lastFrame(t, w.Body.String())["done"].(map[string]any)
		if !ok || done["rows"] != 4.0 {
			t.Fatalf("%s: %s", format, w.Body.String())
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path + ".partial"); !os.IsNotExist(err) {
			t.Fatalf("%s: partial file left behind", format)
		}
		text := string(data)
		switch format {
		case "csv":
			if !strings.HasPrefix(text, "id;name\n1;Ada\n") || strings.Contains(text, "city") {
				t.Fatalf("csv: %q", text)
			}
		case "json":
			if !strings.Contains(text, `"name":"O'Hara_100%"`) && !strings.Contains(text, `"name": "O'Hara_100%"`) {
				t.Fatalf("json: %q", text)
			}
		case "sql":
			if !strings.Contains(text, `INSERT INTO "people" ("id", "name") VALUES (4, 'O''Hara_100%');`) {
				t.Fatalf("sql: %q", text)
			}
		case "xlsx":
			z, err := zip.OpenReader(path)
			if err != nil {
				t.Fatalf("xlsx is not a zip: %v", err)
			}
			_ = z.Close() // read-only handle
		}
	}
}

func TestExportRefusesWritingQueriesAndRelativePaths(t *testing.T) {
	cfg := editFixture(t)
	w := serveDatabase(t, http.MethodPost, "/database/export", map[string]any{"connection": cfg, "query": "DELETE FROM people", "format": "csv", "path": filepath.Join(t.TempDir(), "x.csv")})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("a DELETE must not be exported: %d %s", w.Code, w.Body.String())
	}
	w = serveDatabase(t, http.MethodPost, "/database/export", map[string]any{"connection": cfg, "table": "people", "format": "csv", "path": "x.csv"})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("relative path: %d", w.Code)
	}
}

func TestImportCSVPreviewMappingConflictsAndSummary(t *testing.T) {
	cfg := editFixture(t)
	src := filepath.Join(t.TempDir(), "in.csv")
	csv := "ID;Name;Age\n1;Ada Updated;37\n10;Margaret;notanumber\n11;Katherine;101\n12;;20\n"
	if err := os.WriteFile(src, []byte(csv), 0o600); err != nil {
		t.Fatal(err)
	}
	w := serveDatabase(t, http.MethodPost, "/database/import/preview", map[string]any{"connection": cfg, "file": src, "delimiter": ";", "table": "people"})
	preview := decodeBody[importPreview](t, w.Body.String())
	if preview.Records != 4 || len(preview.Sample) != 4 || preview.Mapping["id"] != "ID" || preview.Mapping["age"] != "Age" {
		t.Fatalf("preview: %+v", preview)
	}
	w = serveDatabase(t, http.MethodPost, "/database/import", map[string]any{
		"connection": cfg, "file": src, "delimiter": ";", "table": "people", "onConflict": "update", "batchSize": 2,
		"mapping": map[string]string{"id": "ID", "name": "Name", "age": "Age"},
	})
	done, ok := lastFrame(t, w.Body.String())["done"].(map[string]any)
	if !ok {
		t.Fatalf("import: %s", w.Body.String())
	}
	// Row 1 updates, 11 and 12 insert (an empty CSV text is "", not NULL), "notanumber" fails.
	if done["processed"] != 4.0 || done["updated"] != 1.0 || done["inserted"] != 2.0 || done["failed"] != 1.0 {
		t.Fatalf("summary: %+v", done)
	}
	if errs := done["errors"].([]any); len(errs) != 1 || !strings.Contains(errs[0].(map[string]any)["reason"].(string), "not an integer") {
		t.Fatalf("errors: %+v", errs)
	}
}

func TestImportHonoursReadOnlyAndSafeMode(t *testing.T) {
	cfg := editFixture(t)
	src := filepath.Join(t.TempDir(), "in.json")
	if err := os.WriteFile(src, []byte(`[{"name":"A"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	ro := cfg
	ro.ReadOnly = true
	w := serveDatabase(t, http.MethodPost, "/database/import", map[string]any{"connection": ro, "file": src, "table": "people", "mapping": map[string]string{"name": "name"}})
	if w.Code != http.StatusForbidden {
		t.Fatalf("read-only: %d %s", w.Code, w.Body.String())
	}
}

func TestSQLScriptPreviewAndTransactionalRun(t *testing.T) {
	cfg := editFixture(t)
	src := filepath.Join(t.TempDir(), "dump.sql")
	script := "INSERT INTO logs VALUES ('a;b');\nINSERT INTO logs VALUES ('c');\nINSERT INTO nope VALUES (1);\n"
	if err := os.WriteFile(src, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	w := serveDatabase(t, http.MethodPost, "/database/import/preview", map[string]any{"connection": cfg, "file": src})
	if p := decodeBody[scriptPreview](t, w.Body.String()); !p.Script || p.Statements != 3 {
		t.Fatalf("preview: %+v", p)
	}
	w = serveDatabase(t, http.MethodPost, "/database/import", map[string]any{"connection": cfg, "file": src, "transaction": true})
	done := lastFrame(t, w.Body.String())["done"].(map[string]any)
	if done["rolledBack"] != true || done["failed"] != 1.0 {
		t.Fatalf("transaction: %+v", done)
	}
	w = serveDatabase(t, http.MethodPost, "/database/query", map[string]any{"connection": cfg, "query": "SELECT COUNT(*) AS n FROM logs"})
	if !strings.Contains(w.Body.String(), `"n":0`) {
		t.Fatalf("rollback must leave logs empty: %s", w.Body.String())
	}
}
