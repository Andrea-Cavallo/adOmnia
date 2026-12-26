package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/client"
)

func writeHelpers(t *testing.T, dir string) {
	t.Helper()
	for _, arch := range []string{"amd64", "arm64"} {
		path := filepath.Join(dir, "linux-"+arch, "adomnia-remote")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("helper for "+arch), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// The manifest this tool writes is what the desktop checks before sending a helper: the embed copy
// must verify, and a helper changed after the manifest must be refused.
func TestManifestAndEmbedCopyVerifyAndRefuseATamperedHelper(t *testing.T) {
	src, embed := t.TempDir(), filepath.Join(t.TempDir(), "helpers")
	writeHelpers(t, src)
	var stderr bytes.Buffer
	if code := run([]string{src, "1.2.3", embed}, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	for _, dir := range []string{src, embed} {
		for _, arch := range []string{"amd64", "arm64"} {
			bundle, err := client.Helpers{Dir: dir}.For(arch)
			if err != nil {
				t.Fatalf("%s %s: %v", dir, arch, err)
			}
			if bundle.Version != "1.2.3" || bundle.Size != int64(len("helper for "+arch)) {
				t.Fatalf("%s %s: bundle %+v", dir, arch, bundle)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(embed, "linux-arm64", "adomnia-remote"), []byte("helper for arm6X"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := (client.Helpers{Dir: embed}).For("arm64"); err == nil || !strings.Contains(err.Error(), "does not match its manifest") {
		t.Fatalf("tampered helper: %v", err)
	}
}

func TestRunRefusesBadUsageAndMissingHelpers(t *testing.T) {
	var stderr bytes.Buffer
	if code := run([]string{"only-one"}, &stderr); code != 2 || !strings.Contains(stderr.String(), "usage") {
		t.Fatalf("usage: exit %d %q", code, stderr.String())
	}
	stderr.Reset()
	if code := run([]string{t.TempDir(), "dev"}, &stderr); code != 1 || !strings.Contains(stderr.String(), "linux/amd64") {
		t.Fatalf("missing helper: exit %d %q", code, stderr.String())
	}
	src := t.TempDir()
	writeHelpers(t, src)
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	if code := run([]string{src, "dev", filepath.Join(blocked, "helpers")}, &stderr); code != 1 || !strings.Contains(stderr.String(), "embed") {
		t.Fatalf("unwritable embed dir: exit %d %q", code, stderr.String())
	}
}
