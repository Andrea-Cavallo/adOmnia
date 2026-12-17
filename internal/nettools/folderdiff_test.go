package nettools

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if strings.HasSuffix(rel, "/") {
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func folderDiffFixture(t *testing.T) (string, string) {
	t.Helper()
	left, right := t.TempDir(), t.TempDir()
	writeTree(t, left, map[string]string{
		"same.txt":            "hello",
		"changed.txt":         "one",
		"left-only.txt":       "only left",
		"nested/deep/file.go": "package a",
		"nested/same.md":      "doc",
		"swap":                "a file on the left",
		"bin.dat":             "ab\x00cd",
		"node_modules/x/y.js": "ignored",
		".git/HEAD":           "ignored",
		"emptydir/":           "",
	})
	writeTree(t, right, map[string]string{
		"same.txt":            "hello",
		"changed.txt":         "two!",
		"right-only.txt":      "only right",
		"nested/deep/file.go": "package b",
		"nested/same.md":      "doc",
		"swap/inner.txt":      "a directory on the right",
		"bin.dat":             "ab\x00cd",
		"dist/bundle.js":      "ignored",
		"emptydir/":           "",
	})
	return left, right
}

func flatStatus(t *testing.T, result map[string]any) map[string]string {
	t.Helper()
	flat, ok := result["flat"].([]folderDiffFlat)
	if !ok {
		t.Fatalf("flat has type %T", result["flat"])
	}
	out := map[string]string{}
	for _, item := range flat {
		out[item.Path] = item.Status
	}
	return out
}

func TestScanFolderDiffClassifiesEveryPath(t *testing.T) {
	left, right := folderDiffFixture(t)
	result, err := ScanFolderDiff(left, right, 0)
	if err != nil {
		t.Fatal(err)
	}
	statuses := flatStatus(t, result)
	want := map[string]string{
		"same.txt":            "same",
		"changed.txt":         "modified",
		"left-only.txt":       "left-only",
		"right-only.txt":      "right-only",
		"nested/deep/file.go": "modified",
		"nested/same.md":      "same",
		"nested":              "same",
		"emptydir":            "same",
		"swap":                "type-change",
		"swap/inner.txt":      "right-only",
		"bin.dat":             "same",
	}
	for path, status := range want {
		if statuses[path] != status {
			t.Errorf("%s: status %q, want %q", path, statuses[path], status)
		}
	}
	for path := range statuses {
		if strings.HasPrefix(path, "node_modules") || strings.HasPrefix(path, ".git") || strings.HasPrefix(path, "dist") {
			t.Errorf("ignored folder leaked into the diff: %s", path)
		}
	}

	counts := result["counts"].(map[string]int)
	if counts["same"] != 3 || counts["modified"] != 2 || counts["left-only"] != 1 || counts["right-only"] != 2 || counts["type-change"] != 0 {
		t.Errorf("counts = %v", counts)
	}

	// Directory statuses propagate: "nested" holds a modified file.
	tree := result["tree"].([]folderDiffFile)
	byName := map[string]folderDiffFile{}
	for _, node := range tree {
		byName[node.Name] = node
	}
	if byName["nested"].Status != "modified" || !byName["nested"].IsDir {
		t.Errorf("nested node = %+v", byName["nested"])
	}
	if len(byName["nested"].Children) != 2 {
		t.Errorf("nested children = %+v", byName["nested"].Children)
	}
	if byName["emptydir"].Status != "same" {
		t.Errorf("emptydir = %+v", byName["emptydir"])
	}
	if !byName["bin.dat"].Binary {
		t.Errorf("bin.dat must be flagged binary: %+v", byName["bin.dat"])
	}
	if result["scanId"].(string) == "" || result["leftRoot"] != left || result["rightRoot"] != right {
		t.Errorf("scan metadata = %v %v %v", result["scanId"], result["leftRoot"], result["rightRoot"])
	}
}

func TestScanFolderDiffRejectsBadRoots(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	writeTree(t, dir, map[string]string{"file.txt": "x"})
	cases := []struct {
		name, left, right, want string
	}{
		{"missing left", filepath.Join(dir, "nope"), dir, "left path"},
		{"missing right", dir, filepath.Join(dir, "nope"), "right path"},
		{"left is a file", file, dir, "not a directory"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ScanFolderDiff(tc.left, tc.right, 1); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestReadFolderDiffFilePreviewsBothSides(t *testing.T) {
	left, right := folderDiffFixture(t)
	writeTree(t, left, map[string]string{"big.txt": strings.Repeat("x", 64)})
	result, err := ScanFolderDiff(left, right, 0)
	if err != nil {
		t.Fatal(err)
	}
	scanID := result["scanId"].(string)

	cases := []struct {
		path                  string
		maxBytes              int64
		leftState, rightState string
		leftText, rightText   string
	}{
		{"changed.txt", 0, "ok", "ok", "one", "two!"},
		{"left-only.txt", 0, "ok", "missing", "only left", ""},
		{"bin.dat", 0, "binary", "binary", "", ""},
		{"swap", 0, "ok", "directory", "a file on the left", ""},
		{"big.txt", 10, "too-large", "missing", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			got, err := ReadFolderDiffFile(scanID, tc.path, tc.maxBytes)
			if err != nil {
				t.Fatal(err)
			}
			if got["leftState"] != tc.leftState || got["rightState"] != tc.rightState {
				t.Fatalf("states = %v / %v", got["leftState"], got["rightState"])
			}
			if got["left"] != tc.leftText || got["right"] != tc.rightText {
				t.Fatalf("texts = %q / %q", got["left"], got["right"])
			}
		})
	}

	got, _ := ReadFolderDiffFile(scanID, "bin.dat", 0)
	if got["leftError"] != "binary file" || got["rightError"] != "binary file" {
		t.Errorf("binary errors = %v / %v", got["leftError"], got["rightError"])
	}
	got, _ = ReadFolderDiffFile(scanID, "changed.txt", 0)
	if got["leftError"] != "" {
		t.Errorf("ok preview must have empty error, got %v", got["leftError"])
	}
}

func TestReadFolderDiffFileRejectsUnsafeRequests(t *testing.T) {
	left, right := folderDiffFixture(t)
	result, err := ScanFolderDiff(left, right, 0)
	if err != nil {
		t.Fatal(err)
	}
	scanID := result["scanId"].(string)
	cases := []struct {
		name, scanID, path, want string
	}{
		{"no scan id", "", "same.txt", "scanId required"},
		{"unknown scan", "deadbeef", "same.txt", "invalid or expired scan"},
		{"root itself", scanID, ".", "invalid relative path"},
		{"traversal", scanID, "../outside.txt", "invalid relative path"},
		{"absolute", scanID, left, "invalid relative path"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ReadFolderDiffFile(tc.scanID, tc.path, 0); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestFolderDiffSessionExpires(t *testing.T) {
	storeFolderDiffSession("expired", folderDiffSession{leftRoot: "a", rightRoot: "b", expiresAt: time.Now().Add(-time.Second)})
	if _, ok := getFolderDiffSession("expired"); ok {
		t.Fatal("an expired session must not be returned")
	}
	if _, ok := folderDiffScans.Load("expired"); ok {
		t.Fatal("an expired session must be deleted on access")
	}
	folderDiffScans.Store("wrong-type", "not a session")
	if _, ok := getFolderDiffSession("wrong-type"); ok {
		t.Fatal("a malformed session must not be returned")
	}
}

func TestHashFileAndReadPreviewEdgeCases(t *testing.T) {
	dir := t.TempDir()
	if hash, binary := hashFile(filepath.Join(dir, "missing")); hash != "" || binary {
		t.Fatalf("missing file: hash=%q binary=%v", hash, binary)
	}
	// A NUL byte after the 4 KiB sample is not inspected for the binary flag.
	late := append(bytes.Repeat([]byte("a"), 5000), 0)
	writeTree(t, dir, map[string]string{"late.bin": string(late)})
	hash, binary := hashFile(filepath.Join(dir, "late.bin"))
	if hash == "" || binary {
		t.Fatalf("late NUL: hash=%q binary=%v", hash, binary)
	}
	if errString(nil) != "" {
		t.Fatal("errString(nil) must be empty")
	}
}

func TestFolderDiffHandlers(t *testing.T) {
	left, right := folderDiffFixture(t)
	mux := http.NewServeMux()
	RegisterHandlers(mux)

	post := func(path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		switch v := body.(type) {
		case string:
			buf.WriteString(v)
		default:
			if err := json.NewEncoder(&buf).Encode(v); err != nil {
				t.Fatal(err)
			}
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, &buf))
		return rec
	}

	rec := post("/folderdiff/scan", map[string]any{"left": left, "right": right})
	if rec.Code != http.StatusOK {
		t.Fatalf("scan status %d: %s", rec.Code, rec.Body)
	}
	var scan struct {
		ScanID string           `json:"scanId"`
		Counts map[string]int   `json:"counts"`
		Flat   []map[string]any `json:"flat"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &scan); err != nil {
		t.Fatal(err)
	}
	if scan.ScanID == "" || scan.Counts["modified"] != 2 || len(scan.Flat) == 0 {
		t.Fatalf("scan response = %+v", scan)
	}

	rec = post("/folderdiff/file", map[string]any{"scanId": scan.ScanID, "path": "changed.txt"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"two!"`) {
		t.Fatalf("file status %d: %s", rec.Code, rec.Body)
	}

	errorCases := []struct {
		name, path string
		body       any
		method     string
		code       int
	}{
		{"scan GET", "/folderdiff/scan", "", http.MethodGet, http.StatusMethodNotAllowed},
		{"scan bad json", "/folderdiff/scan", "{", http.MethodPost, http.StatusBadRequest},
		{"scan bad dir", "/folderdiff/scan", map[string]any{"left": filepath.Join(left, "missing"), "right": right}, http.MethodPost, http.StatusBadRequest},
		{"file GET", "/folderdiff/file", "", http.MethodGet, http.StatusMethodNotAllowed},
		{"file bad json", "/folderdiff/file", "{", http.MethodPost, http.StatusBadRequest},
		{"file unknown scan", "/folderdiff/file", map[string]any{"scanId": "x", "path": "a"}, http.MethodPost, http.StatusBadRequest},
	}
	for _, tc := range errorCases {
		t.Run(tc.name, func(t *testing.T) {
			var r *httptest.ResponseRecorder
			if tc.method == http.MethodGet {
				r = httptest.NewRecorder()
				mux.ServeHTTP(r, httptest.NewRequest(http.MethodGet, tc.path, nil))
			} else {
				r = post(tc.path, tc.body)
			}
			if r.Code != tc.code {
				t.Fatalf("status %d, want %d: %s", r.Code, tc.code, r.Body)
			}
		})
	}
}
