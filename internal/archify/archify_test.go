package archify

import (
	"archive/zip"
	"bytes"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackagePath(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		want    string
		wantOk  bool
		wantErr bool
	}{
		{"archify/bin/archify.mjs", "bin/archify.mjs", true, false},
		{"archify/LICENSE", "LICENSE", true, false},
		{"archify/modules/code-analysis/bin/prepare.mjs", "modules/code-analysis/bin/prepare.mjs", true, false},
		{"./archify/SKILL.md", "SKILL.md", true, false},
		{"archify\\bin\\archify.mjs", "bin/archify.mjs", true, false},
		{"archify/", "", false, true},
		{"archify", "", false, false},
		{"other/bin/archify.mjs", "", false, false},
		{"README.md", "", false, false},
		{"archify/../evil", "", false, true},
		{"archify/a/../../evil", "", false, true},
		{"archify/a/..", "", false, true},
		{"archify//evil", "", false, true},
		{"/archify/bin/archify.mjs", "", false, false},
	}
	for _, tc := range cases {
		got, ok, err := packagePath(tc.name)
		if (err != nil) != tc.wantErr || ok != tc.wantOk || got != tc.want {
			t.Errorf("packagePath(%q) = %q, %v, %v; want %q, %v, err=%v", tc.name, got, ok, err, tc.want, tc.wantOk, tc.wantErr)
		}
	}
}

func TestParseNodeVersion(t *testing.T) {
	t.Parallel()
	for _, valid := range []string{"v24.22.3", "v18.0.0\n", "20.11.1", "v22.19.0"} {
		if _, err := parseNodeVersion(valid); err != nil {
			t.Errorf("parseNodeVersion(%q) unexpected error: %v", valid, err)
		}
	}
	for _, invalid := range []string{"v16.20.2", "v17.9.1", "", "node"} {
		if _, err := parseNodeVersion(invalid); err == nil {
			t.Errorf("parseNodeVersion(%q) expected an error", invalid)
		}
	}
}

func TestParseReceipt(t *testing.T) {
	t.Parallel()
	ok := `{"schemaVersion":1,"status":"ok","command":"prepare","summary":{"counts":{"findings":2,"error":1,"warning":1,"info":0},"coverage":{"language":"ts","adapter":"typescript@5.9.3","files":{"analyzed":42}}},"html":"C:\\out\\analysis\\repo.analysis.html"}`
	parsed, err := parseReceipt("some log line\n" + ok + "\n")
	if err != nil {
		t.Fatalf("parseReceipt(ok): %v", err)
	}
	if parsed.Status != "ok" || parsed.HTML != `C:\out\analysis\repo.analysis.html` {
		t.Errorf("unexpected receipt: %+v", parsed)
	}
	if parsed.Summary.Counts.Findings != 2 || parsed.Summary.Coverage.Files.Analyzed != 42 || parsed.Summary.Coverage.Language != "ts" {
		t.Errorf("unexpected summary: %+v", parsed.Summary)
	}

	failure := `{"schemaVersion":1,"status":"error","command":"prepare","diagnostics":[{"code":"analysis/failed","message":"boom"}]}`
	parsed, err = parseReceipt(failure)
	if err != nil {
		t.Fatalf("parseReceipt(error): %v", err)
	}
	if parsed.Status != "error" || len(parsed.Diagnostics) != 1 || parsed.Diagnostics[0].Message != "boom" {
		t.Errorf("unexpected error receipt: %+v", parsed)
	}

	if _, err := parseReceipt("no json here\n{not json}"); err == nil {
		t.Error("parseReceipt(garbage) expected an error")
	}
	if _, err := parseReceipt(`{"status":"ok","command":"other"}`); err == nil {
		t.Error("parseReceipt(wrong command) expected an error")
	}
}

// buildZip costruisce uno zip in memoria con le entry date (nome → contenuto).
func buildZip(t *testing.T, entries map[string]string) *zip.Reader {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, content := range entries {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	reader, err := zip.NewReader(bytes.NewReader(buffer.Bytes()), int64(buffer.Len()))
	if err != nil {
		t.Fatalf("zip reader: %v", err)
	}
	return reader
}

func TestExtract(t *testing.T) {
	t.Parallel()
	target := t.TempDir()
	reader := buildZip(t, map[string]string{
		"archify/bin/archify.mjs":             "#!/usr/bin/env node\n",
		"archify/LICENSE":                     "Apache License\n",
		"archify/modules/code-analysis/x.mjs": "export {}\n",
		"README.md":                           "outside the package root\n",
		"archify-directory/bin/archify.mjs":   "wrong root name\n",
	})
	if err := extract(reader, target); err != nil {
		t.Fatalf("extract: %v", err)
	}
	for _, relative := range []string{"bin/archify.mjs", "LICENSE", "modules/code-analysis/x.mjs"} {
		if _, err := os.Stat(filepath.Join(target, packageDir, filepath.FromSlash(relative))); err != nil {
			t.Errorf("expected extracted file %s: %v", relative, err)
		}
	}
	if _, err := os.Stat(filepath.Join(target, "README.md")); !os.IsNotExist(err) {
		t.Error("files outside the archify/ root must not be extracted")
	}
}

func TestExtractRejectsZipSlip(t *testing.T) {
	t.Parallel()
	target := t.TempDir()
	reader := buildZip(t, map[string]string{
		"archify/bin/archify.mjs": "#!/usr/bin/env node\n",
		"archify/../../evil.txt":  "evil\n",
	})
	err := extract(reader, target)
	if err == nil || !strings.Contains(err.Error(), "unsafe path") {
		t.Fatalf("expected an unsafe path error, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(filepath.Dir(target), "evil.txt")); !os.IsNotExist(statErr) {
		t.Error("zip slip entry must not be written outside the target")
	}
}

func TestExtractRequiresCLI(t *testing.T) {
	t.Parallel()
	target := t.TempDir()
	reader := buildZip(t, map[string]string{"archify/LICENSE": "Apache License\n"})
	if err := extract(reader, target); err == nil {
		t.Fatal("expected an error when the CLI file is missing")
	}
}

func TestDetectEmpty(t *testing.T) {
	t.Parallel()
	status := detect(t.TempDir())
	if status.Installed || status.Managed {
		t.Errorf("a fresh dir must not be installed: %+v", status)
	}
	if status.CliFile != CliFile(status.Dir) {
		t.Errorf("unexpected cli file: %s", status.CliFile)
	}
}

// writeInstall crea una finta installazione nella dir: la CLI e, se version != "", il marker.
func writeInstall(t *testing.T, dir, version, sha string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(CliFile(dir)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(CliFile(dir), []byte("#!/usr/bin/env node\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if version == "" {
		return
	}
	data, err := json.Marshal(marker{Repository: Repository, Version: version, SHA256: sha})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, markerFile), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDetectInstalled(t *testing.T) {
	t.Parallel()
	t.Run("without marker is not managed", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeInstall(t, dir, "", "")
		status := detect(dir)
		if !status.Installed || status.Managed || status.Current {
			t.Errorf("unexpected status: %+v", status)
		}
	})
	t.Run("pinned marker is managed and current", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeInstall(t, dir, Version, SHA256)
		status := detect(dir)
		if !status.Installed || !status.Managed || !status.Current || status.Version != Version {
			t.Errorf("unexpected status: %+v", status)
		}
	})
	t.Run("older marker is managed but not current", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeInstall(t, dir, "v3.3.5", "othersha")
		status := detect(dir)
		if !status.Installed || !status.Managed || status.Current {
			t.Errorf("unexpected status: %+v", status)
		}
	})
}
