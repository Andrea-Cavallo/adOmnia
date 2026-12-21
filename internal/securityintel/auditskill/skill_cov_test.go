package auditskill

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
)

func auditCovHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return home
}

func auditCovTarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func auditCovExtractTar(t *testing.T, data []byte, target string) error {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return extract(tar.NewReader(gz), target)
}

func TestAuditSkillDetectAndPlanInstallCov(t *testing.T) {
	home := auditCovHome(t)
	plan, err := PlanInstall()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.Command, Repository) || !strings.Contains(plan.Command, Commit[:12]) || !strings.Contains(plan.Dir, Name) {
		t.Fatalf("plan = %+v", plan)
	}
	// Nothing installed.
	status, err := Detect()
	if err != nil || status.Installed || status.Managed {
		t.Fatalf("fresh detect = %+v err=%v", status, err)
	}
	dir := filepath.Join(home, ".agents", "skills", Name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// User-managed install without marker.
	status, err = Detect()
	if err != nil || !status.Installed || status.Managed {
		t.Fatalf("unmanaged detect = %+v err=%v", status, err)
	}
	if _, err := Install(context.Background()); err == nil || !strings.Contains(err.Error(), "did not install") {
		t.Fatalf("install over unmanaged = %v", err)
	}
	// Marker with a stale commit.
	if err := os.WriteFile(filepath.Join(dir, markerFile), []byte(`{"repository":"`+Repository+`","commit":"old"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	status, err = Detect()
	if err != nil || !status.Managed || status.Commit != "old" || status.Current {
		t.Fatalf("stale managed detect = %+v err=%v", status, err)
	}
	// Corrupt marker stays unmanaged.
	if err := os.WriteFile(filepath.Join(dir, markerFile), []byte(`{bad`), 0o644); err != nil {
		t.Fatal(err)
	}
	status, _ = Detect()
	if status.Managed {
		t.Fatalf("corrupt marker must not be managed: %+v", status)
	}
}

func TestAuditSkillInstallCov(t *testing.T) {
	auditCovHome(t)
	netpolicy.Configure(t.TempDir())
	originalURL := archiveURL
	t.Cleanup(func() { archiveURL = originalURL })

	archive := auditCovTarGz(t, map[string]string{
		"repo-sha/LICENSE":                             "MIT",
		"repo-sha/README.md":                           "readme",
		"repo-sha/skills/security-audit/SKILL.md":      "skill",
		"repo-sha/skills/security-audit/notes/HUNT.md": "hunt",
		"repo-sha/skills/other/SKILL.md":               "other",
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive)
	}))
	defer server.Close()
	archiveURL = server.URL

	status, err := Install(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !status.Installed || !status.Managed || !status.Current || status.Commit != Commit {
		t.Fatalf("installed status = %+v", status)
	}
	if _, err := os.Stat(filepath.Join(status.Dir, "notes", "HUNT.md")); err != nil {
		t.Fatalf("nested skill file missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(status.Dir, "LICENSE")); err != nil {
		t.Fatalf("LICENSE missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(status.Dir, "README.md")); err == nil {
		t.Fatal("root README must not be extracted")
	}
	// Re-install over managed copy succeeds.
	if _, err := Install(context.Background()); err != nil {
		t.Fatalf("reinstall managed: %v", err)
	}
}

func TestAuditSkillDownloadErrorsCov(t *testing.T) {
	auditCovHome(t)
	netpolicy.Configure(t.TempDir())
	originalURL := archiveURL
	t.Cleanup(func() { archiveURL = originalURL })

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad-gzip" {
			_, _ = w.Write([]byte("not gzip"))
			return
		}
		http.Error(w, "missing", http.StatusNotFound)
	}))
	defer server.Close()
	archiveURL = server.URL
	if _, err := Install(context.Background()); err == nil || !strings.Contains(err.Error(), "GitHub answered") {
		t.Fatalf("404 download = %v", err)
	}
	archiveURL = server.URL + "/bad-gzip"
	if _, err := Install(context.Background()); err == nil || !strings.Contains(err.Error(), "not valid") {
		t.Fatalf("bad gzip download = %v", err)
	}
}

func TestAuditSkillExtractAndSkillPathCov(t *testing.T) {
	cases := map[string]struct {
		rel string
		ok  bool
	}{
		"repo/LICENSE":                          {"LICENSE", true},
		"repo/README.md":                        {"", false},
		"repo/skills/security-audit/SKILL.md":   {"SKILL.md", true},
		"repo/skills/security-audit":            {"", false},
		"repo/skills/security-audit/a/b/c.md":   {"a/b/c.md", true},
		"repo/skills/security-audit/../evil.md": {"", false},
		"repo/skills/other/SKILL.md":            {"", false},
		"single":                                {"", false},
	}
	for name, want := range cases {
		rel, ok := skillPath(name)
		if ok != want.ok || rel != want.rel {
			t.Errorf("skillPath(%q) = %q %v, want %q %v", name, rel, ok, want.rel, want.ok)
		}
	}

	// Header larger than the per-file limit is rejected before writing.
	tooBig := archiveOf(t, map[string]string{"repo/skills/security-audit/SKILL.md": "x"})
	_ = tooBig
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	tw := tar.NewWriter(gz)
	big := bytes.Repeat([]byte("a"), maxFileBytes+1)
	if err := tw.WriteHeader(&tar.Header{Name: "repo/skills/security-audit/BIG.md", Mode: 0o644, Size: int64(len(big)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(big); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gz.Close()
	if err := auditCovExtractTar(t, buffer.Bytes(), t.TempDir()); err == nil || !strings.Contains(err.Error(), "larger than expected") {
		t.Fatalf("oversized file error = %v", err)
	}

	// Empty archive with a pre-existing SKILL.md reaches the files==0 branch.
	target := t.TempDir()
	if err := os.WriteFile(filepath.Join(target, "SKILL.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := auditCovExtractTar(t, auditCovTarGz(t, map[string]string{"repo/README.md": "x"}), target); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("empty archive error = %v", err)
	}

	// Invalid tar stream surfaces an error.
	if err := auditCovExtractTar(t, mustGzipCov(t, []byte("not-a-tar")), t.TempDir()); err == nil || !strings.Contains(err.Error(), "not valid") {
		t.Fatalf("invalid tar error = %v", err)
	}

	// writeFile refuses to overwrite an existing file.
	destination := filepath.Join(t.TempDir(), "f.txt")
	if err := writeFile(destination, strings.NewReader("x"), 1); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(destination, strings.NewReader("y"), 1); err == nil || !strings.Contains(err.Error(), "cannot write f.txt") {
		t.Fatalf("overwrite error = %v", err)
	}
	// Short reader fails copying.
	short := filepath.Join(t.TempDir(), "short.txt")
	if err := writeFile(short, strings.NewReader(""), 5); err == nil || !strings.Contains(err.Error(), "cannot write short.txt") {
		t.Fatalf("short copy error = %v", err)
	}
}

func mustGzipCov(t *testing.T, data []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	if _, err := gz.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestAuditSkillRunsAndReportsCov(t *testing.T) {
	home := auditCovHome(t)
	root := filepath.Join(home, "My Project")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(home, "security-audit-skill", "My-Project")
	// Missing base lists no runs.
	runs, err := Runs(root)
	if err != nil || len(runs) != 0 {
		t.Fatalf("runs before base = %v %v", runs, err)
	}
	run1 := filepath.Join(base, "run-1")
	run2 := filepath.Join(base, "run-2")
	run3 := filepath.Join(base, "run-3")
	run4 := filepath.Join(base, "run-4")
	for _, dir := range []string{run1, run2, run3, run4} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(run1, "run-metadata.json"), []byte(`{"run_status":"completed","profile":"quick"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(run1, "REPORT.md"), []byte("# Report"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(run1, "findings.json"), []byte(`[{"verdict":"confirmed","fingerprint":"f","title":"T","description":"D","trace":[{"kind":"entrypoint","file":"a.go","line":1}]}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(run1, "run-metadata.json"), []byte(`{bad`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(run2, "findings.json"), []byte(`[]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(run3, "findings.json"), []byte(`{bad`), 0o644); err != nil {
		t.Fatal(err)
	}

	runs, err = Runs(root)
	if err != nil || len(runs) != 4 || runs[0].Number != 4 || runs[3].Number != 1 {
		t.Fatalf("runs = %+v err=%v", runs, err)
	}
	// run-1 metadata was corrupt, so no status/profile.
	if runs[3].Status != "" || runs[3].Profile != "" || !runs[3].HasFindings || !runs[3].HasReport {
		t.Fatalf("run-1 = %+v", runs[3])
	}
	// run-2 has findings only.
	if !runs[2].HasFindings || runs[2].HasReport {
		t.Fatalf("run-2 = %+v", runs[2])
	}

	report, err := ReadReport(root, 1)
	if err != nil {
		t.Fatal(err)
	}
	if report.Markdown != "# Report" || len(report.Findings) != 1 || len(report.Missing) != 0 {
		t.Fatalf("run-1 report = %+v", report)
	}
	report, err = ReadReport(root, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Missing) != 1 || report.Missing[0] != "REPORT.md" {
		t.Fatalf("run-2 report = %+v", report)
	}
	report, err = ReadReport(root, 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Missing) != 2 {
		t.Fatalf("run-4 missing = %+v", report.Missing)
	}
	if _, err := ReadReport(root, 3); err == nil || !strings.Contains(err.Error(), "not a valid findings list") {
		t.Fatalf("run-3 invalid findings = %v", err)
	}
	if _, err := ReadReport(root, 0); err == nil {
		t.Fatal("run 0 must be rejected")
	}
	// Invalid roots.
	if _, err := OutputRoot(""); err == nil {
		t.Fatal("empty root must fail")
	}
	if _, err := OutputRoot("relative/path"); err == nil {
		t.Fatal("relative root must fail")
	}
	if _, err := OutputRoot(filepath.Join(home, "!!!")); err == nil {
		t.Fatal("punctuation-only project name must fail")
	}
	// Prepare fails cleanly when the skill is not installed.
	if _, err := Prepare(root, "quick", ""); err == nil || !strings.Contains(err.Error(), "install the security-audit skill first") {
		t.Fatalf("prepare without skill = %v", err)
	}
}
