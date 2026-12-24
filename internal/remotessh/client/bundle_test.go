package client

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

func TestHelperDirName(t *testing.T) {
	valid := []string{
		"dev-0123456789ab",
		"1.2.3-abcdef123456",
		"1.2.3-rc.1-0123456789ab",
		"0.9.65-f0e1d2c3b4a5",
	}
	for _, name := range valid {
		if !helperDirName(name) {
			t.Errorf("valid name refused: %q", name)
		}
	}
	invalid := []string{
		"", ".", "..", "../escape", "a/b", `a\\b`,
		"no-dash-here", "1.2.3-abc", "1.2.3-abcdef1234567", "1.2.3-ABCDEF123456",
		"ver sion-0123456789ab", "ver'sion-0123456789ab", "-0123456789ab", ".hidden-0123456789ab",
		"1.2.3-0123456789ab/extra",
	}
	for _, name := range invalid {
		if helperDirName(name) {
			t.Errorf("invalid name accepted: %q", name)
		}
	}
}

// TestBundleFromManifest covers the digest gate every source (disk, embedded) shares.
func TestBundleFromManifest(t *testing.T) {
	helper := []byte("fake helper binary")
	sum := DigestBytes(helper)
	manifest := func(version string, helpers map[string]HelperEntry) []byte {
		data, err := json.Marshal(Manifest{Version: version, Helpers: helpers}, json.Deterministic(true))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	entry := HelperEntry{Path: "linux-amd64/adomnia-remote", SHA256: sum, Size: int64(len(helper))}
	open := func(name string) ([]byte, error) {
		if name != entry.Path {
			t.Fatalf("open(%q)", name)
		}
		return helper, nil
	}

	bundle, err := BundleFromManifest(manifest("1.2.3", map[string]HelperEntry{"linux-amd64": entry}), open, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if bundle.Version != "1.2.3" || bundle.SHA256 != sum || bundle.InstallDir() != ".adomnia-server/1.2.3-"+sum[:12] {
		t.Fatalf("bundle = %+v", bundle)
	}
	if data, err := bundle.ReadFile(); err != nil || string(data) != string(helper) {
		t.Fatalf("ReadFile = %q, %v", data, err)
	}

	cases := []struct {
		name     string
		manifest []byte
		arch     string
		want     string
	}{
		{"corrupt manifest", []byte("{"), "amd64", "manifest is corrupt"},
		{"missing arch", manifest("1.2.3", map[string]HelperEntry{"linux-amd64": entry}), "arm64", "not bundled"},
		{"empty version", manifest("", map[string]HelperEntry{"linux-amd64": entry}), "amd64", "not bundled"},
		{"bad digest", manifest("1.2.3", map[string]HelperEntry{"linux-amd64": {Path: entry.Path, SHA256: strings.Repeat("0", 64), Size: entry.Size}}), "amd64", "does not match its manifest"},
		{"bad size", manifest("1.2.3", map[string]HelperEntry{"linux-amd64": {Path: entry.Path, SHA256: sum, Size: 1}}), "amd64", "does not match its manifest"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := BundleFromManifest(tc.manifest, open, tc.arch); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want containing %q", err, tc.want)
			}
		})
	}
}
