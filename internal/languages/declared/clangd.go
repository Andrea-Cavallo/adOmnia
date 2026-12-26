package declared

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
)

// clangdFallbackFlag suppresses -Wimplicit-int. Old C code writes `main()` without a return type,
// which ISO C99+ rejects, so clangd marks every such file with an error even when the project
// declares no standard at all. The flag is valid for C and C++ and leaves other diagnostics alone.
const clangdFallbackFlag = "-Wno-implicit-int"

// implicitIntDefinition matches a function definition that starts with its name instead of a return
// type (`main() {`, `static usage() {`). Prototypes end with ';' and typed definitions start with a
// type, so neither matches.
var implicitIntDefinition = regexp.MustCompile(`(?m)^[ \t]*(?:static[ \t]+)?[A-Za-z_][A-Za-z0-9_]*[ \t]*\([^;{}]*\)[ \t]*\{`)

const (
	clangdScanFiles = 200
	clangdScanBytes = 64 << 10
)

// clangdArguments adds the flags that let clangd understand a project with no compilation database.
// A project that has its own database, a .clangd config or a compile_flags.txt is left untouched; a
// CMake project gets the database CMake itself exports. projectRoot is the opened folder, root the unit.
func clangdArguments(projectRoot, root, toolsRoot string, args []string) []string {
	arguments := append(append([]string(nil), args...), "--enable-config")
	if root == "" || hasClangProjectConfig(projectRoot, root) {
		return arguments
	}
	for _, build := range cmakeBuildDirectories(root) {
		if exists(filepath.Join(build, compilationDatabase)) {
			// clangd looks in build/ by itself, not in cmake-build-debug/ or out/.
			return append(arguments, "--compile-commands-dir="+build)
		}
	}
	directory, err := clangdCacheDirectory(root, toolsRoot)
	if err != nil {
		return arguments
	}
	if flags := cmakeDatabase(root, filepath.Join(directory, "cmake")); flags != nil {
		return append(arguments, flags...)
	}
	if !hasImplicitIntSource(root) || writeClangdFallback(directory) != nil {
		return arguments
	}
	return append(arguments, "--compile-commands-dir="+directory)
}

// hasClangProjectConfig reports whether the unit, or a folder above it in the opened project, already
// says how to compile its sources. clangd finds these files by itself.
func hasClangProjectConfig(projectRoot, root string) bool {
	for directory := filepath.Clean(root); ; directory = filepath.Dir(directory) {
		for _, name := range []string{compilationDatabase, "compile_flags.txt", ".clangd"} {
			if exists(filepath.Join(directory, name)) {
				return true
			}
		}
		parent := filepath.Dir(directory)
		if parent == directory || projectRoot == "" || project.EnsureWithin(projectRoot, parent) != nil {
			return false
		}
	}
}

// hasImplicitIntSource scans a bounded number of C sources for a definition without a return type.
func hasImplicitIntSource(root string) bool {
	found, scanned := false, 0
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if path != root && project.SkipDirectory(filepath.Dir(path), entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if scanned >= clangdScanFiles {
			return filepath.SkipAll
		}
		switch strings.ToLower(filepath.Ext(entry.Name())) {
		case ".c":
		default:
			return nil
		}
		scanned++
		data, err := readHead(path, clangdScanBytes)
		if err != nil {
			return nil
		}
		if implicitIntDefinition.Match(data) {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

func readHead(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, limit))
}

// clangdCacheDirectory is the folder of root's generated files, in adOmnia's own folders and never in
// the project: the project is not modified and the files disappear with adOmnia's cache.
func clangdCacheDirectory(root, toolsRoot string) (string, error) {
	base := toolsRoot
	if base == "" {
		cache, err := os.UserCacheDir()
		if err != nil {
			base = os.TempDir()
		} else {
			base = filepath.Join(cache, "adomnia")
		}
	}
	sum := sha256.Sum256([]byte(filepath.Clean(root)))
	directory := filepath.Join(base, "clangd", hex.EncodeToString(sum[:8]))
	return directory, os.MkdirAll(directory, 0o755)
}

func writeClangdFallback(directory string) error {
	content := clangdFallbackFlag + "\n"
	path := filepath.Join(directory, "compile_flags.txt")
	if existing, err := os.ReadFile(path); err == nil && string(existing) == content {
		return nil
	}
	return os.WriteFile(path, []byte(content), 0o644)
}
