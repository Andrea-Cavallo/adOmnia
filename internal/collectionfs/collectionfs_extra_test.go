package collectionfs

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func TestExtraExportValidationAndEnvironments(t *testing.T) {
	root := t.TempDir()
	if err := ExportCollection("  ", Collection{ID: "a", Name: "b"}, ExportOptions{}); err == nil || !strings.Contains(err.Error(), "root required") {
		t.Fatalf("empty root err = %v", err)
	}
	if err := ExportCollection(root, Collection{Name: "b"}, ExportOptions{}); err == nil || !strings.Contains(err.Error(), "id required") {
		t.Fatalf("missing id err = %v", err)
	}
	if err := ExportCollection(root, Collection{ID: "a"}, ExportOptions{}); err == nil || !strings.Contains(err.Error(), "name required") {
		t.Fatalf("missing name err = %v", err)
	}
	// Export root path is a file -> MkdirAll error
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ExportCollection(filepath.Join(blocker, "root"), Collection{ID: "a", Name: "b"}, ExportOptions{}); err == nil || !strings.Contains(err.Error(), "create export root") {
		t.Fatalf("root blocker err = %v", err)
	}
	// Export with optional scope fields, unknown node type error, duplicate names
	col := Collection{
		ID: "col", Name: "Col", Scope: "project",
		Headers:   []requestcontract.KVRow{{Key: "H", Value: "v", Enabled: true}},
		Variables: []requestcontract.Variable{{Key: "S", Value: "secret", Enabled: true, Secret: true}, {Key: "P", Value: "pub", Enabled: true}},
		Auth:      requestcontract.Auth{Type: "bearer", Token: "t"},
		PreScript: "pre", PostScript: "post",
		Children: []Node{
			{ID: "f1", Name: "Same Name", Type: "folder", Children: []Node{
				{ID: "r1", Name: "Req", Type: "request", Raw: []byte(`{"id":"r1","name":"Req","type":"request","method":"GET","url":"https://e.test"}`)},
			}},
			{ID: "f2", Name: "Same Name", Type: "folder"},
			{ID: "r2", Name: "Req", Type: "request", Raw: []byte(`{"id":"r2","name":"Req"}`)},
			{ID: "r3", Name: "Req", Type: "request", Raw: []byte(`{"id":"r3","name":"Req"}`)},
		},
	}
	out := filepath.Join(root, "out")
	opts := ExportOptions{
		Environments: []Environment{
			{ID: "e1", Name: "Dev", Variables: []requestcontract.Variable{{Key: "K", Value: "secret", Secret: true}}},
			{ID: "e2", Name: "Dev", Variables: []requestcontract.Variable{{Key: "K", Value: "plain"}}},
			{ID: "e3", Name: "  "},
			{ID: "e4", Name: "Priv", Private: true},
		},
	}
	if err := ExportCollection(out, col, opts); err != nil {
		t.Fatal(err)
	}
	// unique names: two Dev -> dev.json and dev-2.json; empty-name skipped
	entries, err := os.ReadDir(filepath.Join(out, "environments"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("env entries = %v err=%v", entries, err)
	}
	// PreserveSecretValues keeps secret
	out2 := filepath.Join(root, "out2")
	if err := ExportCollection(out2, col, ExportOptions{PreserveSecretValues: true, Environments: []Environment{{ID: "e", Name: "Dev", Variables: []requestcontract.Variable{{Key: "K", Value: "secret", Secret: true}}}}}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(out2, "environments", "dev.json"))
	if !strings.Contains(string(data), "secret") {
		t.Fatalf("preserve secrets failed: %s", data)
	}
	// unknown node type error
	badCol := Collection{ID: "c", Name: "C", Children: []Node{{ID: "bad", Name: "Bad", Type: "weird"}}}
	if err := ExportCollection(filepath.Join(root, "bad"), badCol, ExportOptions{}); err == nil || !strings.Contains(err.Error(), "unknown node type") {
		t.Fatalf("unknown node err = %v", err)
	}
	// Node MarshalJSON for folder and request with raw
	folderJSON, err := json.Marshal(Node{ID: "f", Name: "F", Type: "folder"})
	if err != nil || !strings.Contains(string(folderJSON), `"type":"folder"`) {
		t.Fatalf("folder marshal = %s err=%v", folderJSON, err)
	}
	reqJSON, err := json.Marshal(Node{ID: "r", Type: "request", Raw: []byte(`{"custom":true}`)})
	if err != nil || string(reqJSON) != `{"custom":true}` {
		t.Fatalf("request marshal = %s err=%v", reqJSON, err)
	}
	// UnmarshalJSON captures Raw and rejects invalid
	var n Node
	if err := json.Unmarshal([]byte(`{"id":"r","type":"request","name":"N"}`), &n); err != nil || !strings.Contains(string(n.Raw), `"name":"N"`) {
		t.Fatalf("unmarshal node = %+v err=%v", n, err)
	}
	if err := json.Unmarshal([]byte(`not json`), &n); err == nil {
		t.Fatal("expected node unmarshal error")
	}
	// Environment already private and no public environments removes stale dir
	out3 := filepath.Join(root, "out3")
	if err := ExportCollection(out3, Collection{ID: "c", Name: "C"}, ExportOptions{Environments: []Environment{{ID: "e", Name: "Dev"}}}); err != nil {
		t.Fatal(err)
	}
	if err := ExportCollection(out3, Collection{ID: "c", Name: "C"}, ExportOptions{Environments: []Environment{{ID: "e", Name: "Dev", Private: true}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out3, "environments", "dev.json")); !os.IsNotExist(err) {
		t.Fatal("stale env should be removed when no public environments")
	}
}

func TestExtraExportRequestAndImportErrors(t *testing.T) {
	root := t.TempDir()
	if _, err := ExportRequest(root, requestcontract.Request{}); err == nil || !strings.Contains(err.Error(), "id required") {
		t.Fatalf("empty id err = %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "folders"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ExportRequest(root, requestcontract.Request{ID: "missing"}); err == nil || !strings.Contains(err.Error(), "not present") {
		t.Fatalf("missing request err = %v", err)
	}
	// folders dir has a corrupt .request.json -> findRequestFile error
	if err := os.MkdirAll(filepath.Join(root, "folders", "001"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "folders", "001", "bad.request.json"), []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ExportRequest(root, requestcontract.Request{ID: "x"}); err == nil || !strings.Contains(err.Error(), "scan request projection") {
		t.Fatalf("corrupt projection err = %v", err)
	}
	// findRequestFile ignores non-request files and finds nested target
	root2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root2, "folders", "001"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root2, "folders", "ignore.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root2, "folders", "001", "a.request.json"), []byte(`{"id":"target","seq":3}`), 0o644); err != nil {
		t.Fatal(err)
	}
	p, seq, err := findRequestFile(root2, "target")
	if err != nil || seq != 3 || !strings.HasSuffix(filepath.ToSlash(p), "folders/001/a.request.json") {
		t.Fatalf("findRequestFile = %q %d err=%v", p, seq, err)
	}
	// requestPayload with invalid raw
	if _, err := requestPayload(Node{ID: "x", Raw: []byte("not json")}, 1); err == nil || !strings.Contains(err.Error(), "decode request") {
		t.Fatalf("requestPayload invalid err = %v", err)
	}
	// ExportRequest marshal error via invalid Raw? ExportRequest marshals requestcontract.Request, not Raw. Fine.

	// Import missing metadata
	if _, err := ImportCollection(t.TempDir()); err == nil || !strings.Contains(err.Error(), "read") {
		t.Fatalf("import missing err = %v", err)
	}
	// Import invalid metadata JSON
	badRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(badRoot, "collection.json"), []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportCollection(badRoot); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatalf("import bad meta err = %v", err)
	}
	// Import folders missing -> nil children
	if err := os.WriteFile(filepath.Join(badRoot, "collection.json"), []byte(`{"id":"c","name":"C"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	col, err := ImportCollection(badRoot)
	if err != nil || len(col.Children) != 0 {
		t.Fatalf("import no folders = %+v err=%v", col, err)
	}
	// readNodes errors: folder with missing folder.json, invalid request file
	if err := os.MkdirAll(filepath.Join(badRoot, "folders", "001-folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	// no folder.json -> error
	if _, err := ImportCollection(badRoot); err == nil || !strings.Contains(err.Error(), "folder.json") {
		t.Fatalf("missing folder.json err = %v", err)
	}
	if err := os.WriteFile(filepath.Join(badRoot, "folders", "001-folder", "folder.json"), []byte(`{"seq":1,"id":"f","name":"F","type":"folder","headers":[{"key":"H","value":"v","enabled":true}],"variables":[{"key":"V","value":"x","enabled":true}],"auth":{"type":"bearer"},"preScript":"p","postScript":"q"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// invalid request file -> error
	if err := os.WriteFile(filepath.Join(badRoot, "folders", "bad.request.json"), []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportCollection(badRoot); err == nil || !strings.Contains(err.Error(), "decode request") {
		t.Fatalf("invalid request node err = %v", err)
	}
	// fix request and verify folder metadata import, seq fallback when absent/non-number
	if err := os.WriteFile(filepath.Join(badRoot, "folders", "bad.request.json"), []byte(`{"id":"r","name":"R","type":"request","seq":"not-a-number","schemaVersion":"x"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// Also add a request with no seq to sort tie by name
	if err := os.WriteFile(filepath.Join(badRoot, "folders", "aaa.request.json"), []byte(`{"id":"r2","name":"R2","type":"request"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	col, err = ImportCollection(badRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(col.Children) != 3 {
		t.Fatalf("import children = %+v", col.Children)
	}

	extraExportRequestAndImportErrorsPart2(t, col)
}

// extraExportRequestAndImportErrorsPart2 continues TestExtraExportRequestAndImportErrors with the same fixtures.
func extraExportRequestAndImportErrorsPart2(t *testing.T, col Collection) {
	t.Helper()
	if col.Children[0].ID != "r2" || col.Children[1].ID != "r" || col.Children[2].ID != "f" {
		t.Fatalf("import order = %+v", col.Children)
	}
	folder := col.Children[2]
	if len(folder.Headers) != 1 || len(folder.Variables) != 1 || folder.Auth.Type != "bearer" || folder.PreScript != "p" || folder.PostScript != "q" {
		t.Fatalf("folder metadata = %+v", folder)
	}
	if !strings.Contains(string(col.Children[0].Raw), `"id":"r2"`) {
		t.Fatalf("request raw = %s", col.Children[0].Raw)
	}
}

func TestExtraDriftAndHelpers(t *testing.T) {
	// InspectDrift missing root error
	if _, err := InspectDrift(t.TempDir(), Collection{ID: "c"}); err == nil {
		t.Fatal("expected drift error for missing collection")
	}
	// mismatch when folder collection id differs from current id
	col := Collection{ID: "a", Name: "A", Children: []Node{{ID: "r", Name: "R", Type: "request", Raw: []byte(`{"id":"r"}`)}}}
	root := filepath.Join(t.TempDir(), "c")
	if err := ExportCollection(root, col, ExportOptions{}); err != nil {
		t.Fatal(err)
	}
	other := col
	other.ID = "b"
	rep, err := InspectDrift(root, other)
	if err != nil || rep.InSync || !strings.Contains(rep.Message, "differs") {
		t.Fatalf("drift id mismatch = %+v err=%v", rep, err)
	}
	// CountRequests recursive
	if got := CountRequests([]Node{{Type: "folder", Children: []Node{{Type: "request"}, {Type: "folder", Children: []Node{{Type: "request"}}}}}}); got != 2 {
		t.Fatalf("CountRequests = %d", got)
	}
	// slug edge cases
	if got := slug("  "); got != "unnamed" {
		t.Fatalf("slug empty = %q", got)
	}
	if got := slug("CON"); got != "con-item" {
		t.Fatalf("slug reserved = %q", got)
	}
	if got := slug(strings.Repeat("A", 100)); len(got) != 80 {
		t.Fatalf("slug long len = %d (%q)", len(got), got)
	}
	if got := slug("Hello, World!!"); got != "hello-world" {
		t.Fatalf("slug normalize = %q", got)
	}
	// uniqueName collisions
	used := map[string]int{}
	if got := uniqueName(used, "a.json"); got != "a.json" {
		t.Fatalf("unique first = %q", got)
	}
	if got := uniqueName(used, "a.json"); got != "a-2.json" {
		t.Fatalf("unique second = %q", got)
	}
	if got := uniqueName(used, "a.json"); got != "a-3.json" {
		t.Fatalf("unique third = %q", got)
	}
	// exportableVariables nil and empty
	if exportableVariables(nil) != nil {
		t.Fatal("nil variables should return nil")
	}
	// scopeAuthIsSet
	if scopeAuthIsSet(requestcontract.Auth{}) || scopeAuthIsSet(requestcontract.Auth{Type: "none"}) || !scopeAuthIsSet(requestcontract.Auth{Type: "bearer"}) {
		t.Fatal("scopeAuthIsSet mismatch")
	}
	// addOptionalScopeFields empty does not add keys
	target := map[string]any{}
	addOptionalScopeFields(target, nil, nil, requestcontract.Auth{}, "", "")
	if len(target) != 0 {
		t.Fatalf("unexpected fields = %v", target)
	}
	// HashJSON and EqualSnapshots
	hash1, err := HashJSON([]byte(`{"b":2,"a":1}`))
	if err != nil {
		t.Fatal(err)
	}
	hash2, err := HashJSON([]byte(`{"a":1,"b":2}`))
	if err != nil || hash1 != hash2 {
		t.Fatalf("canonical hashes differ: %s %s err=%v", hash1, hash2, err)
	}
	if _, err := HashJSON([]byte(`not json`)); err == nil {
		t.Fatal("expected invalid hash input error")
	}
	if !EqualSnapshots(map[string][]byte{"a": []byte("1")}, map[string][]byte{"a": []byte("1")}) {
		t.Fatal("equal snapshots should match")
	}
	if EqualSnapshots(map[string][]byte{"a": []byte("1")}, map[string][]byte{"a": []byte("2")}) {
		t.Fatal("different snapshots should not match")
	}
	if EqualSnapshots(map[string][]byte{"a": []byte("1")}, map[string][]byte{"b": []byte("1")}) {
		t.Fatal("different keys should not match")
	}
	// Snapshot on missing root errors
	if _, err := Snapshot(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("expected Snapshot missing root error")
	}
	// writeBytes error path (parent is file)
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeBytes(filepath.Join(blocker, "sub", "x"), []byte("x")); err == nil || !strings.Contains(err.Error(), "create parent") {
		t.Fatalf("writeBytes parent err = %v", err)
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "x.tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeBytes(filepath.Join(dir, "x"), []byte("x")); err == nil || !strings.Contains(err.Error(), "write temp") {
		t.Fatalf("writeBytes temp err = %v", err)
	}
	// readJSON invalid
	if err := readJSON(filepath.Join(t.TempDir(), "missing"), &col); err == nil || !strings.Contains(err.Error(), "read") {
		t.Fatalf("readJSON missing err = %v", err)
	}
	// writeNodes error paths: unknown type covered; dir is file
	if err := writeNodes(blocker, nil); err == nil || !strings.Contains(err.Error(), "create node dir") {
		t.Fatalf("writeNodes file dir err = %v", err)
	}
	// requestPayload error; readRequestNode read error
	if _, _, err := readRequestNode(filepath.Join(t.TempDir(), "missing")); err == nil || !strings.Contains(err.Error(), "read request") {
		t.Fatalf("readRequestNode missing err = %v", err)
	}
}
