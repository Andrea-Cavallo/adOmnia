package native

import (
	"os"
	"path/filepath"
	"testing"
)

func nativeCovWrite(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestNativeDeclarationsCov(t *testing.T) {
	root := t.TempDir()
	nativeCovWrite(t, root, "CMakeLists.txt", `
find_package(OpenSSL 3.0 REQUIRED)
pkg_check_modules(ZLIB REQUIRED zlib>=1.2)
FetchContent_Declare(
  fmt
  GIT_TAG 10.2.1
)
FetchContent_Declare(
  spdlog
  VERSION 1.13.0
)
CPMAddPackage(NAME yaml-cpp VERSION 0.8.0)
CPMAddPackage(GITHUB_REPOSITORY owner/libfoo.git GIT_TAG v1.0)
CPMAddPackage(URL https://example.test/nope)
`)
	nativeCovWrite(t, root, "meson.build", `dependency('glib-2.0', version: '>= 2.60')`)
	nativeCovWrite(t, root, "vcpkg.json", `{"dependencies":["fmt",{"name":"boost","version>=":"1.80"},{"name":"zlib","version":"1.3"},"",{"name":""},5]}`)
	nativeCovWrite(t, root, "conanfile.txt", `[requires]
fmt/10.2.1

[build_requires]
cmake/3.28@user/stable
# comment
[generators]
cmake
`)
	nativeCovWrite(t, root, "conanfile.py", `requires = ["poco/1.12.4", "zlib/1.3"]
tool_requires = ['ninja/1.11']
`)
	// Ignored directories must not be scanned.
	nativeCovWrite(t, root, "build/CMakeLists.txt", `find_package(ShouldNotAppear)`)
	nativeCovWrite(t, root, "cmake-build-custom/CMakeLists.txt", `find_package(AlsoIgnored)`)
	// FetchContent source directory with matching version metadata.
	nativeCovWrite(t, root, "_deps/fmt-src/vcpkg.spdx.json", `{"packages":[{"versionInfo":"9.9.9"}]}`)
	nativeCovWrite(t, root, "vcpkg_installed/x64/share/boost/vcpkg.spdx.json", `{"packages":[{"versionInfo":"1.83.0"}]}`)
	nativeCovWrite(t, root, "vcpkg_installed/x64/share/boost/file.txt", `x`)

	declarations := Declarations(root)
	byName := map[string]Declaration{}
	for _, d := range declarations {
		byName[d.Name] = d
	}
	for _, name := range []string{"OpenSSL", "zlib", "fmt", "spdlog", "yaml-cpp", "libfoo", "glib-2.0", "boost", "cmake", "poco", "ninja"} {
		if _, ok := byName[name]; !ok {
			t.Errorf("missing declaration %q in %+v", name, declarations)
		}
	}
	if _, exists := byName["ShouldNotAppear"]; exists {
		t.Fatal("ignored build directory was scanned")
	}
	if _, exists := byName["AlsoIgnored"]; exists {
		t.Fatal("ignored cmake-build-* directory was scanned")
	}
	if byName["OpenSSL"].Version != "3.0" || byName["fmt"].Kind != "fetchcontent" {
		t.Fatalf("OpenSSL/fmt = %+v / %+v", byName["OpenSSL"], byName["fmt"])
	}
	// fmt from CPM/CMake merges with FetchContent; _deps version overwrites only when empty.
	if byName["spdlog"].Version != "1.13.0" || byName["yaml-cpp"].Version != "0.8.0" {
		t.Fatalf("spdlog/yaml = %+v / %+v", byName["spdlog"], byName["yaml-cpp"])
	}
	if byName["boost"].Directory == "" || byName["boost"].Version != "1.80" {
		t.Fatalf("boost = %+v", byName["boost"])
	}
	// Version from vcpkg.spdx.json when the declaration has no version.
	nativeCovWrite(t, root, "vcpkg.json", `{"dependencies":["fmt"]}`)
	sources := SourceDirectories(root)
	if sources["fmt"] == "" || VersionFromVcpkgSpdx(sources["fmt"]) != "9.9.9" {
		t.Fatalf("spdx version = %q", VersionFromVcpkgSpdx(sources["fmt"]))
	}
	if got := SourceDirectory(root, "FMT"); got != sources["fmt"] {
		t.Fatalf("SourceDirectory case-insensitive = %q", got)
	}
	// Bad spdx metadata returns empty.
	nativeCovWrite(t, root, "bad-spdx/vcpkg.spdx.json", `{bad`)
	if got := VersionFromVcpkgSpdx(filepath.Join(root, "bad-spdx")); got != "" {
		t.Fatalf("bad spdx = %q", got)
	}
	nativeCovWrite(t, root, "empty-spdx/vcpkg.spdx.json", `{"packages":[]}`)
	if got := VersionFromVcpkgSpdx(filepath.Join(root, "empty-spdx")); got != "" {
		t.Fatalf("empty spdx = %q", got)
	}
	if got := VersionFromVcpkgSpdx(filepath.Join(root, "missing")); got != "" {
		t.Fatalf("missing spdx = %q", got)
	}
	// Missing root returns no declarations.
	if got := Declarations(filepath.Join(root, "does-not-exist")); len(got) != 0 {
		t.Fatalf("missing root declarations = %+v", got)
	}
}

func TestNativeHelpersCov(t *testing.T) {
	for _, dir := range []string{".git", ".svn", "build", "out", "cmake-build-x", "vcpkg_installed", "node_modules"} {
		if !ignoredDirectory(dir) {
			t.Errorf("ignoredDirectory(%q) = false", dir)
		}
	}
	if ignoredDirectory("src") {
		t.Fatal("src must not be ignored")
	}
	if n, v := splitConstraint(""); n != "" || v != "" {
		t.Fatalf("splitConstraint empty = %q %q", n, v)
	}
	name, version := splitConstraint("zlib>=1.2")
	if name != "zlib" || version != ">=1.2" {
		t.Fatalf("splitConstraint = %q %q", name, version)
	}
	name, version = splitConstraint("plain")
	if name != "plain" || version != "" {
		t.Fatalf("splitConstraint plain = %q %q", name, version)
	}
	if lineAt("a\nb\nc", 2) != 2 || lineAt("x", -1) != 0 || lineAt("x", 99) != 0 {
		t.Fatalf("lineAt mismatch: %d %d %d", lineAt("a\nb\nc", 2), lineAt("x", -1), lineAt("x", 99))
	}
	if firstSubmatch(cmakeVersion, "no match") != "" {
		t.Fatal("firstSubmatch miss should be empty")
	}
	if got := vcpkgDeclarations([]byte("<not json>"), "vcpkg.json"); len(got) != 0 {
		t.Fatalf("bad vcpkg json = %+v", got)
	}
	if got := conanPyDeclarations("requires = []", "conanfile.py"); len(got) != 0 {
		t.Fatalf("empty conan py = %+v", got)
	}
	n, v := splitConanReference("")
	if n != "" || v != "" {
		t.Fatalf("splitConanReference empty = %q %q", n, v)
	}
	// merge prefers declaration with a version and sorts directories first.
	merged := merge(t.TempDir(), []Declaration{
		{Name: "b", Kind: "cmake"},
		{Name: "b", Kind: "vcpkg", Version: "1.0", Manifest: "vcpkg.json"},
		{Name: "a", Kind: "cmake"},
		{Name: "", Kind: "cmake"},
	})
	if len(merged) != 2 || merged[0].Name != "a" || merged[1].Version != "1.0" || merged[1].Kind != "vcpkg" {
		t.Fatalf("merged = %+v", merged)
	}
}
