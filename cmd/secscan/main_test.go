package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/securityintel"
)

func TestRun(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/demo\n\ngo 1.22\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(t.TempDir(), "report.json")

	cases := []struct {
		name string
		args []string
		code int
		out  string
	}{
		{"unknown flag", []string{"-nope"}, 2, ""},
		{"ecosystem filter", []string{"-root", root, "-offline", "-ecosystems", "Maven, "}, 0, "0 findings"},
		// go 1.22 carries known standard-library advisories in the bundled offline data.
		{"gate passes at none", []string{"-root", root, "-offline", "-fail-on", "none", "-format", "json", "-out", report}, 0, "0 at or above \"none\""},
		{"gate fails at informational", []string{"-root", root, "-offline", "-fail-on", "informational"}, 1, "INFORMATIONAL"},
		{"unknown format", []string{"-root", root, "-offline", "-format", "pdf"}, 2, ""},
		{"unknown severity", []string{"-root", root, "-offline", "-fail-on", "spicy"}, 2, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if code := run(tc.args, &out, &errOut); code != tc.code {
				t.Fatalf("code %d, want %d; stdout %q stderr %q", code, tc.code, out.String(), errOut.String())
			}
			if !strings.Contains(out.String(), tc.out) {
				t.Fatalf("stdout %q, want %q", out.String(), tc.out)
			}
		})
	}
	if _, err := os.Stat(report); err != nil {
		t.Fatalf("report not written: %v", err)
	}
}

func TestWorkspaceSettingsForScan(t *testing.T) {
	settings := securityintel.WorkspaceSettings{
		Suppressions:    []securityintel.Suppression{{Component: "example.com/dependency"}},
		SourceEndpoints: map[string]string{"osv": "http://repo.invalid/querybatch"},
		Offline:         true,
		IncludeOptional: true,
	}

	untrusted := workspaceSettingsForScan(settings, false)
	if len(untrusted.Suppressions) != 0 || len(untrusted.SourceEndpoints) != 0 || untrusted.Offline {
		t.Fatalf("repo-controlled gate settings were honored: %+v", untrusted)
	}
	if !untrusted.IncludeOptional {
		t.Fatal("unrelated scan options must be preserved")
	}

	trusted := workspaceSettingsForScan(settings, true)
	if len(trusted.Suppressions) != 1 || trusted.SourceEndpoints["osv"] == "" || !trusted.Offline {
		t.Fatalf("explicit operator opt-in was not preserved: %+v", trusted)
	}
}
