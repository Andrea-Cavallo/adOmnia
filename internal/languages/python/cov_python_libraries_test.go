package python

import (
	"path/filepath"
	"testing"
)

func TestCovPythonDistributionMetadataReadsHeaders(t *testing.T) {
	root := t.TempDir()
	metadata := writeFile(t, root, "METADATA", "Metadata-Version: 2.1\r\ninvalid header\r\nname: Demo_Pkg\r\nVersion: 1.2.3\r\n\r\nName: ignored\r\n")
	name, version, ok := distributionMetadata(metadata)
	if !ok || name != "Demo_Pkg" || version != "1.2.3" {
		t.Fatalf("metadata = %q, %q, %v", name, version, ok)
	}
	incomplete := writeFile(t, root, "PKG-INFO", "Name: only\n\nVersion: 9.0\n")
	if _, _, ok := distributionMetadata(incomplete); ok {
		t.Fatal("metadata without a version was accepted")
	}
	if _, _, ok := distributionMetadata(filepath.Join(root, "missing")); ok {
		t.Fatal("missing metadata was accepted")
	}
}

func TestCovPythonNormalizedDependencyName(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "PEP 503 separators and case", input: ` "My_Pkg.Name" `, want: "my-pkg-name"},
		{name: "already normalized", input: "requests", want: "requests"},
		{name: "empty", input: "", want: ""},
		{name: "whitespace", input: " \t ", want: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := NormalizedDependencyName(test.input); got != test.want {
				t.Fatalf("NormalizedDependencyName(%q) = %q, want %q", test.input, got, test.want)
			}
		})
	}
}

func TestCovPythonSitePackagesWithoutPrefixReturnsNil(t *testing.T) {
	if got := SitePackages(t.TempDir(), ""); got != nil {
		t.Fatalf("site-packages without an environment: %v", got)
	}
}

func TestCovPythonInterpreterPrefixLayouts(t *testing.T) {
	prefix := t.TempDir()
	for _, directory := range []string{"bin", "Scripts"} {
		interpreter := filepath.Join(prefix, directory, "python")
		if got := interpreterPrefix(interpreter); got != prefix {
			t.Errorf("interpreterPrefix(%q) = %q, want %q", interpreter, got, prefix)
		}
	}
	interpreter := filepath.Join(prefix, "python")
	if got := interpreterPrefix(interpreter); got != prefix {
		t.Fatalf("root interpreter prefix = %q, want %q", got, prefix)
	}
}

func TestCovPythonPackageDirectoryReturnsSiteForSingleModule(t *testing.T) {
	site := t.TempDir()
	metadata := filepath.Join(site, "single-1.0.dist-info")
	writeFile(t, metadata, "METADATA", "Name: single\nVersion: 1.0\n")
	writeFile(t, site, "single.py", "")
	if got := packageDirectory(site, metadata, "single"); got != site {
		t.Fatalf("single-module package directory = %q, want %q", got, site)
	}
}

func TestCovPythonInstalledDistributionsReadsEggInfoAndSkipsInvalidEntries(t *testing.T) {
	site := t.TempDir()
	writeFile(t, site, "demo-1.0.egg-info/PKG-INFO", "Name: Demo_Pkg\nVersion: 1.0\n")
	writeFile(t, site, "demo_pkg/__init__.py", "")
	writeFile(t, site, "broken-1.0.dist-info/METADATA", "Name: broken\n")
	writeFile(t, site, "plain.txt", "not a directory")
	writeFile(t, site, "random/__init__.py", "")

	distributions := InstalledDistributions([]string{filepath.Join(site, "missing"), site})
	if len(distributions) != 1 {
		t.Fatalf("distributions: %+v", distributions)
	}
	got := distributions[0]
	if got.Name != "demo-pkg" || got.Version != "1.0" || got.Directory != filepath.Join(site, "demo_pkg") || got.SitePackages != site {
		t.Fatalf("egg distribution: %+v", got)
	}
}
