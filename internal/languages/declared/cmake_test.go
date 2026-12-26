package declared

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

const billingLists = `cmake_minimum_required(VERSION 3.20)
project(billing CXX)
set(CMAKE_CXX_STANDARD 20)
add_library(core STATIC src/tariff.cpp)
target_include_directories(core PUBLIC src third_party)
# add_executable(old src/main.cpp)
add_executable(billing-service src/main.cpp)
target_link_libraries(billing-service PRIVATE core)
`

// writeBilling is a monorepo whose C++ service needs CMake's include folders and C++20 to compile.
func writeBilling(t *testing.T) (root, unit string) {
	t.Helper()
	root = t.TempDir()
	writeProjectFile(t, root, "orders/go.mod", "module orders\n")
	writeProjectFile(t, root, "billing/CMakeLists.txt", billingLists)
	writeProjectFile(t, root, "billing/third_party/vendor.h", "#pragma once\n#define VENDOR 7\n")
	writeProjectFile(t, root, "billing/src/tariff.cpp", "#include <vendor.h>\n#include <span>\nint tariff() { std::span<int> s; return VENDOR + int(s.size()); }\n")
	writeProjectFile(t, root, "billing/src/main.cpp", "#include <vendor.h>\n#include <cstdio>\nint tariff();\nint main() { std::printf(\"tariff %d\\n\", tariff()); }\n")
	return root, filepath.Join(root, "billing")
}

func needTools(t *testing.T, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s unavailable", tool)
		}
	}
}

func TestClangdUsesTheCMakeCompilationDatabase(t *testing.T) {
	needTools(t, "cmake", "ninja", "c++")
	root, unit := writeBilling(t)
	directory := clangdFallbackDirOf(clangdArguments(root, unit, t.TempDir(), nil))
	if directory == "" {
		t.Fatal("a CMake project without a database got no compile flags")
	}
	data, err := os.ReadFile(filepath.Join(directory, compilationDatabase))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "third_party") || !strings.Contains(string(data), "20") {
		t.Fatalf("database misses include folders or the standard:\n%s", data)
	}
	if exists(filepath.Join(unit, "CMakeCache.txt")) || exists(filepath.Join(unit, "build")) {
		t.Fatal("the project folder was modified")
	}
}

func TestClangdRespectsADatabaseAboveTheUnit(t *testing.T) {
	root, unit := writeBilling(t)
	writeProjectFile(t, root, compilationDatabase, "[]")
	if directory := clangdFallbackDirOf(clangdArguments(root, unit, t.TempDir(), nil)); directory != "" {
		t.Fatalf("the project database was overridden by %s", directory)
	}
}

func TestClangdRunsPerUnitOnlyForCAndCpp(t *testing.T) {
	for _, language := range Languages() {
		perUnit := language.(interface{ ServersPerUnit() bool }).ServersPerUnit()
		if perUnit != (language.ID() == "cpp") {
			t.Errorf("%s: ServersPerUnit = %v", language.ID(), perUnit)
		}
	}
}

func TestCMakeTarget(t *testing.T) {
	root, unit := writeBilling(t)
	if directory, target := cmakeTarget(root, filepath.Join(unit, "src", "main.cpp")); directory != unit || target != "billing-service" {
		t.Fatalf("target = %q in %q", target, directory)
	}
	if _, target := cmakeTarget(root, filepath.Join(unit, "src", "tariff.cpp")); target != "" {
		t.Fatalf("a library source got the target %q", target)
	}
}

func TestCMakeTargetOfNestedProjects(t *testing.T) {
	root := t.TempDir()
	writeProjectFile(t, root, "CMakeLists.txt", "project(all)\nadd_subdirectory(apps/tool)\n")
	for _, folder := range []string{"apps/tool", "demo"} {
		writeProjectFile(t, root, folder+"/CMakeLists.txt", "project(x)\nadd_executable(app main.cpp)\n")
	}
	tool, demo := filepath.Join(root, "apps", "tool"), filepath.Join(root, "demo")
	if directory, target := cmakeTarget(root, filepath.Join(tool, "main.cpp")); directory != root || target != "app" {
		t.Errorf("included project: %q in %q", target, directory)
	}
	if directory, target := cmakeTarget(root, filepath.Join(demo, "main.cpp")); directory != demo || target != "app" {
		t.Errorf("standalone project: %q in %q", target, directory)
	}
}

func TestClangdRecoversFromACacheWithoutDatabase(t *testing.T) {
	needTools(t, "cmake", "ninja", "c++")
	_, unit := writeBilling(t)
	directory := t.TempDir()
	writeProjectFile(t, directory, "CMakeCache.txt", "CMAKE_GENERATOR:INTERNAL=Visual Studio 17 2022\n")
	if cmakeDatabase(unit, directory) == nil {
		t.Fatal("a stale cache still blocks the database")
	}
}

func TestCMakeCompilersSkipsMSVC(t *testing.T) {
	directory := t.TempDir()
	gcc := filepath.ToSlash(filepath.Join(directory, "g++.exe"))
	writeProjectFile(t, directory, "CMakeCache.txt", "CMAKE_CXX_COMPILER:STRING="+gcc+"\r\nCMAKE_C_COMPILER:FILEPATH="+filepath.ToSlash(directory)+"/cl.exe\nCMAKE_CXX_COMPILER_AR:FILEPATH=x\n")
	if got := cmakeCompilers(directory); len(got) != 1 || got[0] != gcc {
		t.Fatalf("compilers = %q", got)
	}
}

func TestRealCMakeBuildRun(t *testing.T) {
	needTools(t, "cmake", "ninja", "make", "c++")
	root, unit := writeBilling(t)
	cache := t.TempDir()
	for _, name := range []string{"LocalAppData", "XDG_CACHE_HOME", "HOME"} {
		t.Setenv(name, cache)
	}
	spec, err := nativeAdapterFor(t, "cpp").CommandSpec(run.Request{Kind: KindBuildRun, Root: root, WorkingDirectory: unit,
		LanguageOptions: []byte(`{"source":"src/main.cpp"}`)})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	command := procutil.CommandContext(ctx, spec.Executable, spec.Arguments...)
	command.Dir = spec.WorkingDirectory
	output, err := command.CombinedOutput()
	if err != nil || !strings.Contains(string(output), "tariff 7") {
		t.Fatalf("%v\n%s", err, output)
	}
}

func TestUnitKindTellsCFromCpp(t *testing.T) {
	root := t.TempDir()
	for name, content := range map[string]string{
		"plus/CMakeLists.txt": "", "plus/src/a.cpp": "", "plus/src/a.h": "",
		"plain/CMakeLists.txt": "", "plain/src/a.c": "", "plain/src/a.h": "",
		"mixed/CMakeLists.txt": "", "mixed/a.c": "", "mixed/b.cc": "",
	} {
		writeProjectFile(t, root, name, content)
	}
	units, err := nativeAdapterFor(t, "cpp").DetectUnits(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"plus": UnitCpp, "plain": UnitC, "mixed": UnitProject}
	if len(units) != len(want) {
		t.Fatalf("units = %+v", units)
	}
	for _, unit := range units {
		if unit.Kind != want[unit.Name] {
			t.Errorf("%s kind = %q, want %q", unit.Name, unit.Kind, want[unit.Name])
		}
	}
}
