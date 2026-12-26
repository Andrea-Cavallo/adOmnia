package declared

import (
	"context"
	"fmt"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/process"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

const (
	cmakeManifest         = "CMakeLists.txt"
	compilationDatabase   = "compile_commands.json"
	cmakeConfigureTimeout = 60 * time.Second
	cmakeErrorLimit       = 400
	// cmakeListsBytes caps the CMakeLists.txt read when looking for the target of a main file.
	cmakeListsBytes = 1 << 20
)

// cmakeConfigure serializes configurations: two sessions on one project share the cache folder.
// ponytail: one lock for every project, a lock per folder if parallel configures ever matter.
var cmakeConfigure sync.Mutex

// cmakeDatabase configures the CMake project in root inside directory (adOmnia's cache, never the
// project) and returns the arguments that make clangd use the resulting compile_commands.json: the
// real language standard, include folders and defines. The caller has already checked project trust,
// because configuring executes the project's CMake code. nil means CMake could not describe it.
func cmakeDatabase(root, directory string) []string {
	if !exists(filepath.Join(root, cmakeManifest)) {
		return nil
	}
	cmake, err := lookPath("cmake")
	if err != nil {
		return nil
	}
	cmakeConfigure.Lock()
	defer cmakeConfigure.Unlock()
	if !exists(filepath.Join(directory, compilationDatabase)) {
		// A cache without a database is a failed configure or a generator that cannot export one: start
		// over, because Ninja may have been installed since. Missing file is the normal case.
		_ = os.Remove(filepath.Join(directory, "CMakeCache.txt"))
	}
	arguments := append(cmakeConfigureArguments(root, directory), "-DCMAKE_EXPORT_COMPILE_COMMANDS=ON")
	arguments = append(arguments, offlineFetchContent(root)...)
	ctx, cancel := context.WithTimeout(context.Background(), cmakeConfigureTimeout)
	defer cancel()
	command := procutil.CommandContext(ctx, cmake, arguments...)
	command.WaitDelay = 2 * time.Second
	if output, err := command.CombinedOutput(); err != nil {
		// A database of an earlier configuration is still better than none.
		log.Printf("[clangd] cmake could not configure %s: %v: %s", root, err, process.CleanToolError(output, cmakeErrorLimit))
	}
	if !exists(filepath.Join(directory, compilationDatabase)) {
		return nil
	}
	flags := []string{"--compile-commands-dir=" + directory}
	if drivers := cmakeCompilers(directory); len(drivers) > 0 {
		flags = append(flags, "--query-driver="+strings.Join(drivers, ","))
	}
	return flags
}

// cmakeConfigureArguments configures root into directory. Only Ninja and Makefile generators can
// export a compilation database, while CMake's default on Windows is Visual Studio.
func cmakeConfigureArguments(root, directory string) []string {
	arguments := []string{"-S", root, "-B", directory}
	if exists(filepath.Join(directory, "CMakeCache.txt")) {
		return arguments // the generator of a configured folder cannot change
	}
	if _, err := lookPath("ninja"); err == nil {
		return append(arguments, "-G", "Ninja")
	}
	if runtime.GOOS == "windows" {
		if _, err := lookPath("mingw32-make"); err == nil {
			return append(arguments, "-G", "MinGW Makefiles")
		}
	}
	return arguments
}

// offlineFetchContent keeps a configuration the user did not start off the network: FetchContent uses
// the sources the user's own build already downloaded, and nothing else.
func offlineFetchContent(root string) []string {
	arguments := []string{"-DFETCHCONTENT_FULLY_DISCONNECTED=ON"}
	for _, build := range cmakeBuildDirectories(root) {
		sources, _ := filepath.Glob(filepath.Join(build, "_deps", "*-src"))
		for _, source := range sources {
			name := strings.ToUpper(strings.TrimSuffix(filepath.Base(source), "-src"))
			arguments = append(arguments, "-DFETCHCONTENT_SOURCE_DIR_"+name+"="+filepath.ToSlash(source))
		}
		if len(sources) > 0 {
			break
		}
	}
	return arguments
}

// cmakeBuildDirectories are the conventional build folders of a project.
func cmakeBuildDirectories(root string) []string {
	directories := []string{filepath.Join(root, "build"), filepath.Join(root, "out")}
	matches, _ := filepath.Glob(filepath.Join(root, "cmake-build-*"))
	return append(directories, matches...)
}

var cmakeCompilerEntry = regexp.MustCompile(`(?m)^CMAKE_(?:C|CXX)_COMPILER:[A-Z]+=(.+?)\r?$`)

// cmakeCompilers are the compilers CMake chose. clangd may ask exactly these for their system headers
// (a MinGW or cross GCC has its own). cl.exe has no such query and clangd already finds its headers.
func cmakeCompilers(directory string) []string {
	data, err := os.ReadFile(filepath.Join(directory, "CMakeCache.txt"))
	if err != nil {
		return nil
	}
	var compilers []string
	for _, match := range cmakeCompilerEntry.FindAllStringSubmatch(string(data), -1) {
		compiler := filepath.ToSlash(match[1])
		name := strings.TrimSuffix(strings.ToLower(path.Base(compiler)), ".exe")
		if !filepath.IsAbs(match[1]) || strings.ContainsAny(compiler, ",*") || name == "cl" || name == "clang-cl" || slices.Contains(compilers, compiler) {
			continue
		}
		compilers = append(compilers, compiler)
	}
	return compilers
}

var (
	cmakeComment      = regexp.MustCompile(`(?m)#.*$`)
	cmakeSubdirectory = regexp.MustCompile(`(?i)\badd_subdirectory\s*\(\s*("[^"]+"|[^\s)]+)`)
	cmakeExecutable   = regexp.MustCompile(`(?i)\badd_executable\s*\(\s*([A-Za-z0-9_.+-]+)\s+([^)]*)\)`)
)

// cmakeTarget finds the executable target that compiles source and the CMake project to configure for
// it: the outermost one that includes the target's folder, so a standalone project nested in another
// is built by itself.
// ponytail: only literal target, source and add_subdirectory names; a target built from variables or
// globs falls back to the plain folder build. Read CMake's file API if that turns out to be common.
func cmakeTarget(root, source string) (projectRoot, target string) {
	for directory := filepath.Dir(source); project.EnsureWithin(root, directory) == nil; directory = filepath.Dir(directory) {
		if text := cmakeLists(directory); text != "" {
			switch {
			case target == "":
				if target = executableTarget(text, directory, source); target != "" {
					projectRoot = directory
				}
			case addsSubdirectory(text, directory, projectRoot):
				projectRoot = directory
			}
		}
		if directory == filepath.Dir(directory) {
			break
		}
	}
	return projectRoot, target
}

// cmakeLists is the CMakeLists.txt of directory without comments, empty when there is none.
func cmakeLists(directory string) string {
	data, err := readHead(filepath.Join(directory, cmakeManifest), cmakeListsBytes)
	if err != nil {
		return ""
	}
	return cmakeComment.ReplaceAllString(string(data), "")
}

func addsSubdirectory(text, directory, child string) bool {
	relative, err := filepath.Rel(directory, child)
	if err != nil {
		return false
	}
	for _, match := range cmakeSubdirectory.FindAllStringSubmatch(text, -1) {
		if cmakePath(match[1]) == filepath.ToSlash(relative) {
			return true
		}
	}
	return false
}

// cmakePath is a literal path argument relative to its CMakeLists.txt.
func cmakePath(argument string) string {
	return path.Clean(strings.TrimPrefix(strings.Trim(argument, `"`), "${CMAKE_CURRENT_SOURCE_DIR}/"))
}

func executableTarget(text, directory, source string) string {
	relative, err := filepath.Rel(directory, source)
	if err != nil {
		return ""
	}
	for _, match := range cmakeExecutable.FindAllStringSubmatch(text, -1) {
		for _, item := range strings.Fields(match[2]) {
			if cmakePath(item) == filepath.ToSlash(relative) {
				return match[1]
			}
		}
	}
	return ""
}

// writeCMakeRunMakefile writes the Makefile that configures and builds one target and then runs it.
// The build folder is kept in the user's cache, so the next Play only compiles what changed.
func writeCMakeRunMakefile(cmake, projectRoot, target string) (output, makefile string, err error) {
	base, err := clangdCacheDirectory(projectRoot, "")
	if err != nil {
		return "", "", fmt.Errorf("could not prepare the build folder: %w", err)
	}
	build := filepath.Join(base, "run")
	name := target
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	output = filepath.Join(build, "bin", name)
	// The generator expression stops multi-config generators from appending Debug/ or Release/.
	configure := append(cmakeConfigureArguments(projectRoot, build),
		"-DCMAKE_RUNTIME_OUTPUT_DIRECTORY=$<1:"+filepath.ToSlash(filepath.Join(build, "bin"))+">", "--log-level=WARNING")
	// Private, unpredictable folder: see writeBuildRunMakefile.
	directory, err := os.MkdirTemp("", "adomnia-build-")
	if err != nil {
		return "", "", fmt.Errorf("could not prepare the build folder: %w", err)
	}
	makefile, err = writeMakefile(directory, []string{
		recipe(cmake, configure...),
		recipe(cmake, "--build", build, "--target", target),
		recipe(output),
	})
	return output, makefile, err
}

func recipe(executable string, arguments ...string) string {
	parts := []string{makePath(executable)}
	for _, argument := range arguments {
		parts = append(parts, makePath(argument))
	}
	return strings.Join(parts, " ")
}
