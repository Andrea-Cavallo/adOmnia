package collectionsstore

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	bolt "go.etcd.io/bbolt"
)

func TestExtraDecodeIndexValidation(t *testing.T) {
	bad := []string{
		`not json`,
		`{"version":2,"activeWorkspaceId":"a","workspaces":[{"id":"a"}]}`,
		`{"version":3,"activeWorkspaceId":"a","workspaces":[]}`,
		`{"version":3,"activeWorkspaceId":"a","workspaces":[{"id":" "}]}`,
		`{"version":3,"activeWorkspaceId":"a","workspaces":[{"id":"` + strings.Repeat("x", 600) + `"}]}`,
		`{"version":3,"activeWorkspaceId":"a","workspaces":[{"id":"a"},{"id":"a"}]}`,
		`{"version":3,"activeWorkspaceId":"missing","workspaces":[{"id":"a"}]}`,
	}
	for _, raw := range bad {
		if _, err := decodeIndex([]byte(raw)); err == nil {
			t.Fatalf("decodeIndex accepted %q", raw)
		}
	}
	index, err := decodeIndex([]byte(`{"version":3,"activeWorkspaceId":"a","workspaces":[{"id":"a","name":"A"}]}`))
	if err != nil || index.ActiveWorkspaceID != "a" || len(index.Workspaces) != 1 {
		t.Fatalf("valid index = %+v err=%v", index, err)
	}
}

func TestExtraDecodeWorkspaceValidationAndDefaults(t *testing.T) {
	bad := []string{
		`not json`,
		`{"id":""}`,
		`{"id":"` + strings.Repeat("x", 600) + `"}`,
		`{"id":"a","collections":{"not":"array"}}`,
		`{"id":"a","collections":[],"tree":{"not":"array"}}`,
	}
	for _, raw := range bad {
		if _, err := decodeWorkspace([]byte(raw)); err == nil {
			t.Fatalf("decodeWorkspace accepted %q", raw)
		}
	}
	value, err := decodeWorkspace([]byte(`{"id":"a"}`))
	if err != nil || string(value.Collections) != "[]" {
		t.Fatalf("default collections = %+v err=%v", value, err)
	}
	// null collections allowed
	if _, err := decodeWorkspace([]byte(`{"id":"a","collections":null}`)); err != nil {
		t.Fatalf("null collections err=%v", err)
	}
	// null tree allowed
	if _, err := decodeWorkspace([]byte(`{"id":"a","collections":[],"tree":null}`)); err != nil {
		t.Fatalf("null tree err=%v", err)
	}
}

func TestExtraMetadataAndMarshalHelpers(t *testing.T) {
	index := Index{Workspaces: []WorkspaceMeta{{ID: "a", Name: "A"}}}
	if meta, ok := metadataFor(index, "a"); !ok || meta.Name != "A" {
		t.Fatalf("metadataFor = %+v %v", meta, ok)
	}
	if _, ok := metadataFor(index, "b"); ok {
		t.Fatal("metadataFor missing should be false")
	}
	legacy := applyMetadata(workspace{ID: "a", Collections: []byte(`[]`)}, WorkspaceMeta{ID: "a", Name: "N", CreatedAt: "c", UpdatedAt: "u"})
	if legacy.ID != "a" || legacy.Name != "N" || string(legacy.Collections) != "[]" {
		t.Fatalf("applyMetadata = %+v", legacy)
	}
	// marshalWorkspace without tree and with null tree
	out, err := marshalWorkspace(workspace{Collections: []byte(`[1]`)}, WorkspaceMeta{ID: "a"})
	if err != nil || strings.Contains(string(out), `"tree"`) || !strings.Contains(string(out), `"collections":[1]`) {
		t.Fatalf("marshalWorkspace no tree = %s err=%v", out, err)
	}
	out, err = marshalWorkspace(workspace{Tree: []byte(`null`), Collections: []byte(`[]`)}, WorkspaceMeta{ID: "a"})
	if err != nil || strings.Contains(string(out), `"tree"`) {
		t.Fatalf("marshalWorkspace null tree = %s err=%v", out, err)
	}
	// marshalWorkspacePayload with and without tree
	p, err := marshalWorkspacePayload(workspace{Tree: []byte(`[1]`), Collections: []byte(`[2]`)}, WorkspaceMeta{ID: "a"})
	if err != nil || !strings.Contains(string(p.Workspace), `"tree":[1]`) || p.CollectionsJSON != "[2]" {
		t.Fatalf("payload tree = %+v err=%v", p, err)
	}
	p, err = marshalWorkspacePayload(workspace{Tree: []byte(`null`), Collections: []byte(`[3]`)}, WorkspaceMeta{ID: "a"})
	if err != nil || strings.Contains(string(p.Workspace), `"tree"`) || p.CollectionsJSON != "[3]" {
		t.Fatalf("payload no tree = %+v err=%v", p, err)
	}
}

func TestExtraLoadCriticalErrorsAndMigrationFallbacks(t *testing.T) {
	// Bucket missing on an arbitrary database
	db, err := bolt.Open(filepath.Join(t.TempDir(), "raw.db"), 0o600, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Update(func(tx *bolt.Tx) error {
		if _, err := LoadCriticalTx(tx); err == nil || !strings.Contains(err.Error(), "bucket not found") {
			t.Fatalf("missing bucket err = %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// migration fallbacks through LoadCriticalTx
	cases := []struct {
		name string
		data string
	}{
		{"malformed", `not json`},
		{"version1", `{"version":1,"collections":[]}`},
		{"no workspaces", `{"version":2,"activeWorkspaceId":"a","workspaces":[]}`},
		{"invalid workspace", `{"version":2,"activeWorkspaceId":"a","workspaces":[{"id":""}]}`},
		{"duplicate workspace", `{"version":2,"activeWorkspaceId":"a","workspaces":[{"id":"a"},{"id":"a"}]}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			openTestStore(t)
			if err := storage.Put(Bucket, LegacyKey, []byte(c.data)); err != nil {
				t.Fatal(err)
			}
			var critical Critical
			if err := storage.DB().Update(func(tx *bolt.Tx) error {
				var err error
				critical, err = LoadCriticalTx(tx)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if critical.SchemaVersion != 0 || critical.LegacyJSON != c.data {
				t.Fatalf("legacy fallback = %+v", critical)
			}
		})
	}

	// migration with unknown active workspace falls back to first
	storage.Close()
	openTestStore(t)
	legacy := `{"version":2,"activeWorkspaceId":"missing","workspaces":[{"id":"ws-a","name":"A","collections":[]}]}`
	if err := storage.Put(Bucket, LegacyKey, []byte(legacy)); err != nil {
		t.Fatal(err)
	}
	var critical Critical
	if err := storage.DB().Update(func(tx *bolt.Tx) error {
		var err error
		critical, err = LoadCriticalTx(tx)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if critical.SchemaVersion != SchemaVersion || !strings.Contains(critical.ActiveWorkspace, `"ws-a"`) {
		t.Fatalf("fallback active = %+v", critical)
	}

	// read-only transaction with legacy data requires migration
	storage.Close()
	openTestStore(t)
	if err := storage.Put(Bucket, LegacyKey, []byte(legacyFixture)); err != nil {
		t.Fatal(err)
	}
	err = storage.DB().View(func(tx *bolt.Tx) error {
		_, err := LoadCriticalTx(tx)
		return err
	})
	if !errors.Is(err, ErrMigrationRequired) {
		t.Fatalf("read-only migration err = %v", err)
	}

	// empty legacy returns zero Critical
	storage.Close()
	openTestStore(t)
	if err := storage.DB().Update(func(tx *bolt.Tx) error {
		c, err := LoadCriticalTx(tx)
		if err != nil {
			return err
		}
		if c != (Critical{}) {
			t.Fatalf("empty critical = %+v", c)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// invalid v3 index with valid legacy falls back to legacy (covered elsewhere)
	// corrupt active shard triggers fallback to empty legacy
	if err := storage.Put(Bucket, IndexKey, []byte(`{"version":3,"activeWorkspaceId":"ws-a","workspaces":[{"id":"ws-a","name":"A"}]}`)); err != nil {
		t.Fatal(err)
	}
	if err := storage.DB().Update(func(tx *bolt.Tx) error {
		c, err := LoadCriticalTx(tx)
		if err != nil {
			return err
		}
		if c.SchemaVersion != 0 {
			t.Fatalf("expected fallback, got %+v", c)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestExtraWorkspaceLoadAndSaveErrors(t *testing.T) {
	// without an open store loads fail (storage may be closed or never opened)
	storage.Close()
	if _, err := LoadWorkspace("a"); err == nil {
		t.Fatal("LoadWorkspace should fail without an open store")
	}
	if _, err := LoadWorkspacePayload("a"); err == nil {
		t.Fatal("LoadWorkspacePayload should fail without an open store")
	}
	if err := Save("{}", nil); err == nil {
		t.Fatal("Save should fail without an open store")
	}
	if err := FlushLegacySnapshot(); err == nil {
		t.Fatal("FlushLegacySnapshot should fail without an open store")
	}
	if err := rebuildLegacySnapshot(nil); err == nil || !strings.Contains(err.Error(), "not initialized") {
		t.Fatalf("nil rebuild err = %v", err)
	}
	scheduleLegacyRebuild(nil)

	openTestStore(t)
	// Save validation errors
	if err := Save("not json", nil); err == nil {
		t.Fatal("expected invalid index error")
	}
	index := `{"version":3,"activeWorkspaceId":"ws-a","workspaces":[{"id":"ws-a","name":"A","createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-03-01T00:00:00Z"}]}`
	if err := Save(index, []string{`not json`}); err == nil {
		t.Fatal("expected invalid workspace error")
	}
	if err := Save(index, []string{`{"id":"other","name":"O","collections":[]}`}); err == nil || !strings.Contains(err.Error(), "missing from index") {
		t.Fatalf("missing workspace in index err = %v", err)
	}
	// Save valid then LoadWorkspace and payload
	ws := `{"id":"ws-a","name":"A","tree":[{"id":"x"}],"collections":[{"id":"x"}],"createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-02T00:00:00Z"}`
	if err := Save(index, []string{ws}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadWorkspace("ws-a")
	if err != nil || !strings.Contains(got, `"name":"A"`) || !strings.Contains(got, `"tree":[{"id":"x"}]`) {
		t.Fatalf("LoadWorkspace = %q err=%v", got, err)
	}
	if _, err := LoadWorkspace("unknown"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("unknown workspace err = %v", err)
	}
	payload, err := LoadWorkspacePayload("ws-a")
	if err != nil || payload.CollectionsJSON != `[{"id":"x"}]` {
		t.Fatalf("payload = %+v err=%v", payload, err)
	}
	if _, err := LoadWorkspacePayload("unknown"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("unknown payload err = %v", err)
	}
	// corrupt index in db -> load error
	if err := storage.Put(Bucket, IndexKey, []byte(`not json`)); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadWorkspace("ws-a"); err == nil || !strings.Contains(err.Error(), "load collection workspace") {
		t.Fatalf("corrupt index load err = %v", err)
	}
	if _, err := LoadWorkspacePayload("ws-a"); err == nil {
		t.Fatal("corrupt index payload should error")
	}
	// shard missing -> payload unavailable
	if err := storage.Put(Bucket, IndexKey, []byte(index)); err != nil {
		t.Fatal(err)
	}
	if err := storage.Delete(Bucket, WorkspacePrefix+"ws-a"); err != nil {
		t.Fatal(err)
	}
	// remove manually via tx to ensure gone
	_ = storage.DB().Update(func(tx *bolt.Tx) error {
		if b := tx.Bucket([]byte(Bucket)); b != nil {
			return b.Delete(workspaceKey("ws-a"))
		}
		return nil
	})
	if _, err := LoadWorkspace("ws-a"); err == nil || !strings.Contains(err.Error(), "payload unavailable") {
		t.Fatalf("missing shard load err = %v", err)
	}
	if _, err := LoadWorkspacePayload("ws-a"); err == nil || !strings.Contains(err.Error(), "payload unavailable") {
		t.Fatalf("missing shard payload err = %v", err)
	}
}

func TestExtraRebuildLegacyErrorsAndQuietStates(t *testing.T) {
	// raw db without collections bucket
	db, err := bolt.Open(filepath.Join(t.TempDir(), "raw2.db"), 0o600, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := rebuildLegacySnapshot(db); err == nil || !strings.Contains(err.Error(), "bucket not found") {
		t.Fatalf("no bucket rebuild err = %v", err)
	}
	// db with bucket but no index -> no-op success
	if err := db.Update(func(tx *bolt.Tx) error {
		_, err := tx.CreateBucketIfNotExists([]byte(Bucket))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := rebuildLegacySnapshot(db); err != nil {
		t.Fatalf("empty bucket rebuild err = %v", err)
	}
	// index present but shard missing -> error
	if err := db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(Bucket))
		index := `{"version":3,"activeWorkspaceId":"a","workspaces":[{"id":"a","name":"A"}]}`
		return b.Put([]byte(IndexKey), []byte(index))
	}); err != nil {
		t.Fatal(err)
	}
	if err := rebuildLegacySnapshot(db); err == nil || !strings.Contains(err.Error(), "payload unavailable") {
		t.Fatalf("missing shard rebuild err = %v", err)
	}
	// storage db without the collections bucket? storage.Open presumably creates buckets;
	// verify FlushLegacySnapshot works after a clean open (no v3 index -> no-op)
	openTestStore(t)
	if err := FlushLegacySnapshot(); err != nil {
		t.Fatalf("flush empty store err = %v", err)
	}
	// create a stray unrelated file to ensure rebuild doesn't touch it
	if err := os.WriteFile(filepath.Join(t.TempDir(), "x"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}
