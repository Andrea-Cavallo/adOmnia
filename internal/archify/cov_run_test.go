package archify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func covArchifyResultPath(outDir string) string {
	return filepath.Join(outDir, "analysis", "repo.analysis.html")
}

func covArchifyAnalyzeFixture(t *testing.T, installed bool, version string) (string, string, string) {
	t.Helper()
	home := t.TempDir()
	covArchifySetHome(t, home)
	logPath := covArchifyFakeNode(t, version, 0)
	dir, err := Dir()
	if err != nil {
		t.Fatalf("Dir: %v", err)
	}
	if installed {
		covArchifyWriteFixture(t, CliFile(dir), "#!/usr/bin/env node\n")
	}
	return t.TempDir(), t.TempDir(), logPath
}

func TestCovArchifyResultHTML(t *testing.T) {
	t.Run("missing result", func(t *testing.T) {
		if _, err := ResultHTML(t.TempDir()); err == nil || !strings.Contains(err.Error(), "no Archify analysis result yet") {
			t.Fatalf("ResultHTML error = %v, want missing-result refusal", err)
		}
	})
	t.Run("round trip", func(t *testing.T) {
		outDir := t.TempDir()
		want := "<!doctype html>\n<html><body>Archify ✓</body></html>\n"
		covArchifyWriteFixture(t, covArchifyResultPath(outDir), want)
		got, err := ResultHTML(outDir)
		if err != nil {
			t.Fatalf("ResultHTML: %v", err)
		}
		if got != want {
			t.Errorf("ResultHTML = %q, want %q", got, want)
		}
	})
	t.Run("oversize result", func(t *testing.T) {
		outDir := t.TempDir()
		path := covArchifyResultPath(outDir)
		covArchifyWriteFixture(t, path, "")
		if err := os.Truncate(path, maxHTMLBytes+1); err != nil {
			t.Fatalf("grow result fixture: %v", err)
		}
		if _, err := ResultHTML(outDir); err == nil || !strings.Contains(err.Error(), "too large") {
			t.Fatalf("ResultHTML error = %v, want oversize refusal", err)
		}
	})
	t.Run("unreadable result", func(t *testing.T) {
		outDir := t.TempDir()
		if err := os.MkdirAll(covArchifyResultPath(outDir), 0o755); err != nil {
			t.Fatalf("create result directory: %v", err)
		}
		if _, err := ResultHTML(outDir); err == nil || !strings.Contains(err.Error(), "cannot read") {
			t.Fatalf("ResultHTML error = %v, want read failure", err)
		}
	})
}

func TestCovArchifyOpenResultMissingFile(t *testing.T) {
	covArchifyEmptyPath(t)
	if err := OpenResult(t.TempDir()); err == nil || !strings.Contains(err.Error(), "no Archify analysis result yet") {
		t.Fatalf("OpenResult error = %v, want missing-result refusal", err)
	}
}

func TestCovArchifyAnalyzePreLaunchValidation(t *testing.T) {
	t.Run("not installed", func(t *testing.T) {
		repo, outDir, logPath := covArchifyAnalyzeFixture(t, false, "v22.14.0")
		if _, err := Analyze(t.Context(), repo, outDir); err == nil || !strings.Contains(err.Error(), "not installed") {
			t.Fatalf("Analyze error = %v, want installation refusal", err)
		}
		covArchifyAssertNoLaunch(t, logPath)
	})
	t.Run("node version", func(t *testing.T) {
		repo, outDir, logPath := covArchifyAnalyzeFixture(t, true, "v16.20.2")
		if _, err := Analyze(t.Context(), repo, outDir); err == nil || !strings.Contains(err.Error(), "Node.js 18 or newer") {
			t.Fatalf("Analyze error = %v, want Node refusal", err)
		}
		covArchifyAssertNoLaunch(t, logPath)
	})
	t.Run("empty and relative project paths", func(t *testing.T) {
		_, outDir, logPath := covArchifyAnalyzeFixture(t, true, "v22.14.0")
		for _, repo := range []string{"", "   ", "relative/project"} {
			if _, err := Analyze(t.Context(), repo, outDir); err == nil || !strings.Contains(err.Error(), "select an absolute project folder") {
				t.Errorf("Analyze(%q) error = %v, want absolute-path refusal", repo, err)
			}
		}
		covArchifyAssertNoLaunch(t, logPath)
	})
	t.Run("missing project folder", func(t *testing.T) {
		_, outDir, logPath := covArchifyAnalyzeFixture(t, true, "v22.14.0")
		repo := filepath.Join(t.TempDir(), "missing")
		if _, err := Analyze(t.Context(), repo, outDir); err == nil || !strings.Contains(err.Error(), "cannot read the project folder") {
			t.Fatalf("Analyze error = %v, want missing-folder refusal", err)
		}
		covArchifyAssertNoLaunch(t, logPath)
	})
	t.Run("project path is a file", func(t *testing.T) {
		_, outDir, logPath := covArchifyAnalyzeFixture(t, true, "v22.14.0")
		repo := filepath.Join(t.TempDir(), "project.txt")
		covArchifyWriteFixture(t, repo, "not a directory\n")
		if _, err := Analyze(t.Context(), repo, outDir); err == nil || !strings.Contains(err.Error(), "cannot read the project folder") {
			t.Fatalf("Analyze error = %v, want non-directory refusal", err)
		}
		covArchifyAssertNoLaunch(t, logPath)
	})
}

func TestCovArchifyAnalyzeHomeErrorPreLaunch(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	if _, err := Analyze(t.Context(), t.TempDir(), t.TempDir()); err == nil || !strings.Contains(err.Error(), "home folder") {
		t.Fatalf("Analyze error = %v, want missing home error", err)
	}
}
