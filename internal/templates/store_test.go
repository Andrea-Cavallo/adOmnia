package templates

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	bolt "go.etcd.io/bbolt"
)

func openStore(t *testing.T) *TemplateStore {
	t.Helper()
	if err := storage.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(storage.Close)
	return NewTemplateStore()
}

func dropBucket(t *testing.T) {
	t.Helper()
	err := storage.DB().Update(func(tx *bolt.Tx) error {
		if tx.Bucket([]byte("templates")) == nil {
			return nil
		}
		return tx.DeleteBucket([]byte("templates"))
	})
	if err != nil {
		t.Fatal(err)
	}
}

func putRaw(t *testing.T, key, value string) {
	t.Helper()
	err := storage.DB().Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists([]byte("templates"))
		if err != nil {
			return err
		}
		return b.Put([]byte(key), []byte(value))
	})
	if err != nil {
		t.Fatal(err)
	}
}

func ids(ts []Template) []string {
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		out = append(out, t.ID)
	}
	return out
}

func TestBuiltinTemplatesAreValid(t *testing.T) {
	ts := NewTemplateStore()
	builtins := ts.GetBuiltinTemplates()
	if len(builtins) != 8 {
		t.Fatalf("builtins = %d", len(builtins))
	}
	seen := map[string]bool{}
	for _, b := range builtins {
		if seen[b.ID] || !strings.HasPrefix(b.ID, "builtin-") {
			t.Errorf("bad/duplicate id %q", b.ID)
		}
		seen[b.ID] = true
		var v map[string]any
		if err := json.Unmarshal([]byte(b.Content), &v); err != nil {
			t.Errorf("%s content is not JSON: %v", b.ID, err)
		}
	}
}

func TestListingWithoutBucket(t *testing.T) {
	ts := openStore(t)
	dropBucket(t)
	all, err := ts.GetTemplates()
	if err != nil || len(all) != 8 {
		t.Fatalf("GetTemplates = %d, %v", len(all), err)
	}
	flows, err := ts.GetTemplatesByCategory("flow")
	if err != nil || len(flows) != 1 || flows[0].ID != "builtin-health-check-flow" {
		t.Fatalf("flows = %v, %v", ids(flows), err)
	}
	found, err := ts.SearchTemplates("SOAP")
	if err != nil || len(found) != 1 {
		t.Fatalf("search = %v, %v", ids(found), err)
	}
	if _, err := ts.GetTemplate("nope"); err == nil || !strings.Contains(err.Error(), "bucket not found") {
		t.Fatalf("GetTemplate err = %v", err)
	}
	if err := ts.DeleteTemplate("nope"); err != nil {
		t.Fatalf("DeleteTemplate without bucket = %v", err)
	}
	cats, err := ts.GetCategories()
	if err != nil || len(cats) != 5 {
		t.Fatalf("categories = %v, %v", cats, err)
	}
}

func TestSaveGetDeleteRoundTrip(t *testing.T) {
	ts := openStore(t)
	if err := ts.SaveTemplate(Template{Name: "Mine", Content: `{"a":1}`, Tags: nil}); err != nil {
		t.Fatal(err)
	}
	all, err := ts.GetTemplates()
	if err != nil || len(all) != 9 {
		t.Fatalf("all = %d, %v", len(all), err)
	}
	saved := all[8]
	if !strings.HasPrefix(saved.ID, "tpl-") || saved.Version != "1.0.0" || saved.Author != "Local" ||
		saved.Category != "collection" || saved.CreatedAt == "" || saved.UpdatedAt == "" || saved.Tags == nil {
		t.Fatalf("defaults not applied: %+v", saved)
	}

	got, err := ts.GetTemplate(saved.ID)
	if err != nil || got.Name != "Mine" {
		t.Fatalf("GetTemplate = %+v, %v", got, err)
	}
	if _, err := ts.GetTemplate("missing"); err == nil || !strings.Contains(err.Error(), "template not found") {
		t.Fatalf("missing err = %v", err)
	}

	// Explicit fields are preserved on update.
	saved.Version, saved.Author, saved.Category = "2.0.0", "Me", "mock"
	if err := ts.SaveTemplate(saved); err != nil {
		t.Fatal(err)
	}
	mocks, _ := ts.GetTemplatesByCategory("mock")
	if len(mocks) != 2 || mocks[1].Version != "2.0.0" || mocks[1].Author != "Me" {
		t.Fatalf("mocks = %+v", mocks)
	}

	if err := ts.DeleteTemplate(saved.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := ts.GetTemplate(saved.ID); err == nil {
		t.Fatal("template still present after delete")
	}
}

func TestSaveKeepsIDAndFillsCreatedAt(t *testing.T) {
	ts := openStore(t)
	if err := ts.SaveTemplate(Template{ID: "fixed", Name: "F"}); err != nil {
		t.Fatal(err)
	}
	got, err := ts.GetTemplate("fixed")
	if err != nil || got.CreatedAt == "" || got.CreatedAt != got.UpdatedAt {
		t.Fatalf("got = %+v, %v", got, err)
	}
}

func TestCorruptEntriesAreSkipped(t *testing.T) {
	ts := openStore(t)
	putRaw(t, "bad", "{not json")
	if err := ts.SaveTemplate(Template{ID: "good", Name: "Good One", Category: "flow", Tags: []string{"Special"}}); err != nil {
		t.Fatal(err)
	}
	all, err := ts.GetTemplates()
	if err != nil || len(all) != 9 {
		t.Fatalf("all = %v, %v", ids(all), err)
	}
	flows, err := ts.GetTemplatesByCategory("flow")
	if err != nil || len(flows) != 2 || flows[1].ID != "good" {
		t.Fatalf("flows = %v, %v", ids(flows), err)
	}
	cats, _ := ts.GetCategories()
	for _, c := range cats {
		want := map[string]int{"collection": 5, "flow": 2, "mock": 1, "environment": 1, "request": 0}[c.ID]
		if c.Count != want {
			t.Errorf("category %s count = %d, want %d", c.ID, c.Count, want)
		}
	}
}

func TestSearchTemplates(t *testing.T) {
	ts := openStore(t)
	if err := ts.SaveTemplate(Template{ID: "u1", Name: "Alpha", Description: "zzz", Tags: []string{"QuirkyTag"}}); err != nil {
		t.Fatal(err)
	}
	putRaw(t, "bad", "nope")
	tests := []struct {
		query string
		want  []string
	}{
		{"quirky", []string{"u1"}},                 // tag match, case-insensitive
		{"ZZZ", []string{"u1"}},                    // description match
		{"stripe", []string{"builtin-stripe-api"}}, // name match
		{"echo endpoint", []string{"builtin-load-test-basic"}},
		{"no-such-thing", []string{}},
	}
	for _, tc := range tests {
		t.Run(tc.query, func(t *testing.T) {
			got, err := ts.SearchTemplates(tc.query)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Join(ids(got), ",") != strings.Join(tc.want, ",") {
				t.Fatalf("got %v, want %v", ids(got), tc.want)
			}
		})
	}
}

func TestGetBuiltinTemplateFillsTimestamps(t *testing.T) {
	ts := openStore(t)
	got, err := ts.GetTemplate("builtin-jwt-env")
	if err != nil || got.CreatedAt == "" || got.UpdatedAt != got.CreatedAt || got.Category != "environment" {
		t.Fatalf("got = %+v, %v", got, err)
	}
}

func TestExportImportRoundTrip(t *testing.T) {
	ts := openStore(t)
	exported, err := ts.ExportTemplate("builtin-rest-crud")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(exported, "\n  \"") {
		t.Fatalf("export not indented: %s", exported[:80])
	}
	imported, err := ts.ImportTemplate(exported)
	if err != nil {
		t.Fatal(err)
	}
	if imported.ID == "builtin-rest-crud" || !strings.HasPrefix(imported.ID, "tpl-") || imported.Name != "REST API CRUD" {
		t.Fatalf("imported = %+v", imported)
	}
	if _, err := ts.GetTemplate(imported.ID); err != nil {
		t.Fatalf("imported not stored: %v", err)
	}
	if _, err := ts.ExportTemplate("missing"); err == nil {
		t.Fatal("export of missing template succeeded")
	}
}

func TestImportTemplateValidation(t *testing.T) {
	ts := openStore(t)
	tests := []struct {
		name, input, wantErr string
	}{
		{"invalid json", "{", "failed to parse"},
		{"missing name", `{"name":" ","content":"x"}`, "name is required"},
		{"missing content", `{"name":"n","content":""}`, "content is required"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ts.ImportTemplate(tc.input); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestImportTemplateFile(t *testing.T) {
	ts := openStore(t)
	path := filepath.Join(t.TempDir(), "tpl.json")
	if err := os.WriteFile(path, []byte(`{"name":"From file","content":"{}","category":"request"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ts.ImportTemplateFile(path)
	if err != nil || got.Name != "From file" || got.Category != "request" {
		t.Fatalf("got = %+v, %v", got, err)
	}
	if _, err := ts.ImportTemplateFile(filepath.Join(t.TempDir(), "missing.json")); err == nil ||
		!strings.Contains(err.Error(), "failed to read") {
		t.Fatalf("missing file err = %v", err)
	}
}

func TestInstallTemplateCountsDownloads(t *testing.T) {
	ts := openStore(t)
	if err := ts.SaveTemplate(Template{ID: "inst", Name: "I", Content: `{"x":1}`}); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 2; i++ {
		content, err := ts.InstallTemplate("inst")
		if err != nil || content != `{"x":1}` {
			t.Fatalf("install = %q, %v", content, err)
		}
		got, _ := ts.GetTemplate("inst")
		if got.Downloads != i {
			t.Fatalf("downloads = %d, want %d", got.Downloads, i)
		}
	}
	// Installing a builtin returns its content and persists a local copy.
	content, err := ts.InstallTemplate("builtin-github-api")
	if err != nil || !strings.Contains(content, "api.github.com") {
		t.Fatalf("builtin install = %v", err)
	}
	if _, err := ts.InstallTemplate("missing"); err == nil {
		t.Fatal("install of missing template succeeded")
	}
}

func TestOperationsFailOnClosedStore(t *testing.T) {
	ts := openStore(t)
	storage.Close()
	if _, err := ts.GetTemplates(); err == nil {
		t.Error("GetTemplates on closed db succeeded")
	}
	if _, err := ts.GetTemplatesByCategory("flow"); err == nil {
		t.Error("GetTemplatesByCategory on closed db succeeded")
	}
	if _, err := ts.SearchTemplates("x"); err == nil {
		t.Error("SearchTemplates on closed db succeeded")
	}
	if err := ts.SaveTemplate(Template{Name: "x"}); err == nil {
		t.Error("SaveTemplate on closed db succeeded")
	}
	if err := ts.DeleteTemplate("x"); err == nil {
		t.Error("DeleteTemplate on closed db succeeded")
	}
	if _, err := ts.GetCategories(); err == nil {
		t.Error("GetCategories on closed db succeeded")
	}
}
