package java

import (
	json "encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
	idetesting "github.com/Andrea-Cavallo/adOmnia/internal/ide/testing"
)

func covJavaCacheBase(t *testing.T, base string) {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", base)
	t.Setenv("LocalAppData", base)
}

func covJavaCacheFile(t *testing.T) {
	t.Helper()
	base := filepath.Join(t.TempDir(), "cache-file")
	if err := os.WriteFile(base, []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}
	covJavaCacheBase(t, base)
}

func covJavaGradleWrapperProject(t *testing.T, buildFile string) string {
	t.Helper()
	root := t.TempDir()
	wrapper := "gradlew"
	if runtime.GOOS == "windows" {
		wrapper = "gradlew.bat"
	}
	write(t, filepath.Join(root, buildFile), `plugins { java }`)
	write(t, filepath.Join(root, wrapper), "")
	write(t, filepath.Join(root, "gradle", "wrapper", "gradle-wrapper.properties"), "")
	return root
}

func TestCovJavaMainCommandValidatesArgumentsAndBuildTool(t *testing.T) {
	if _, _, _, _, err := MainCommandWith(t.TempDir(), MainOptions{MainClass: "a.App"}, make([]string, maxMainArguments+1)); err == nil {
		t.Fatal("too many program arguments must be rejected")
	}
	stubTools(t)
	root := t.TempDir()
	write(t, filepath.Join(root, "pom.xml"), `<project><artifactId>app</artifactId></project>`)
	if _, _, _, _, err := MainCommandWith(root, MainOptions{MainClass: "a.App"}, nil); err == nil || !strings.Contains(err.Error(), "neither the project wrapper") {
		t.Fatalf("missing build tool error = %v", err)
	}
}

func TestCovJavaMainCommandBuildsAndReusesTheGradleScript(t *testing.T) {
	covJavaCacheBase(t, t.TempDir())
	root := covJavaGradleWrapperProject(t, "build.gradle.kts")
	wrapper := "gradlew"
	if runtime.GOOS == "windows" {
		wrapper = "gradlew.bat"
	}

	executable, arguments, display, _, err := MainCommandWith(root, MainOptions{MainClass: "a.App", VMOptions: []string{"-Xmx1g"}}, []string{"one", "two"})
	if err != nil {
		t.Fatal(err)
	}
	if executable != filepath.Join(root, wrapper) || !strings.Contains(display, "adomniaRun") {
		t.Fatalf("executable = %q, display = %q", executable, display)
	}
	for _, want := range []string{"-PadomniaMain=a.App", "-PadomniaVm0=-Xmx1g", "-PadomniaArg0=one", "-PadomniaArg1=two", "adomniaRun"} {
		if !slices.Contains(arguments, want) {
			t.Errorf("arguments miss %q: %v", want, arguments)
		}
	}
	script := ""
	for index, argument := range arguments {
		if argument == "-I" && index+1 < len(arguments) {
			script = arguments[index+1]
		}
	}
	if script == "" {
		t.Fatalf("no init script in %v", arguments)
	}
	content, err := os.ReadFile(script)
	if err != nil || string(content) != gradleInitSource {
		t.Fatalf("init script = %q, %v", content, err)
	}
	again, err := gradleInitScript()
	if err != nil || again != script {
		t.Fatalf("cached init script = %q, %v, want %q", again, err, script)
	}
}

func TestCovJavaMainCommandReturnsGradleScriptErrors(t *testing.T) {
	covJavaCacheFile(t)
	root := covJavaGradleWrapperProject(t, "build.gradle.kts")
	if _, _, _, _, err := MainCommandWith(root, MainOptions{MainClass: "a.App"}, nil); err == nil || !strings.Contains(err.Error(), "cannot prepare the Gradle run script") {
		t.Fatalf("main command script error = %v", err)
	}
}

func TestCovJavaGradleScriptsReportFilesystemErrors(t *testing.T) {
	t.Run("prepare main script", func(t *testing.T) {
		covJavaCacheFile(t)
		if _, err := gradleInitScript(); err == nil || !strings.Contains(err.Error(), "cannot prepare") {
			t.Fatalf("main script preparation error = %v", err)
		}
	})
	t.Run("write main script", func(t *testing.T) {
		base := t.TempDir()
		covJavaCacheBase(t, base)
		path := filepath.Join(base, "adomnia", "java", "adomnia-main.init.gradle")
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := gradleInitScript(); err == nil || !strings.Contains(err.Error(), "cannot write") {
			t.Fatalf("main script write error = %v", err)
		}
	})
	t.Run("prepare coverage script", func(t *testing.T) {
		covJavaCacheFile(t)
		if _, err := withCoverage(UnitGradle, []string{"test"}); err == nil {
			t.Fatal("a coverage script preparation failure must be returned")
		}
	})
}

func TestCovJavaMavenCommandRequiresAGoal(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "pom.xml"), `<project/>`)
	if _, err := mavenCommand(run.Request{Root: root, WorkingDirectory: root}); err == nil || !strings.Contains(err.Error(), "select a Maven goal") {
		t.Fatalf("missing goal error = %v", err)
	}
}

func TestCovJavaTestCommandValidatesOptionsAndBuildsArguments(t *testing.T) {
	if _, _, err := New().TestCommand(idetesting.Request{LanguageOptions: json.RawMessage(`{`)}); err == nil || !strings.Contains(err.Error(), "invalid test options") {
		t.Fatalf("invalid options error = %v", err)
	}
	root := t.TempDir()
	request := idetesting.Request{Root: root, WorkingDirectory: root}
	if _, err := testClasses(request, TestOptions{Packages: make([]string, maxTestClasses+1)}); err == nil {
		t.Fatal("too many test classes must be rejected")
	}
	if _, err := testClasses(request, TestOptions{Run: "loads"}); err == nil {
		t.Fatal("a method filter without exactly one class must be rejected")
	}
	if _, err := testClasses(request, TestOptions{Packages: []string{"../outside.java"}}); err == nil {
		t.Fatal("an escaping test class must be rejected")
	}
	arguments := testArguments(UnitGradle, []string{"a.A", "b.B"}, "")
	for _, want := range []string{"--tests", "a.A", "b.B"} {
		if !slices.Contains(arguments, want) {
			t.Errorf("Gradle arguments miss %q: %v", want, arguments)
		}
	}
	coverage, err := withCoverage(UnitMaven, []string{"-B", "test"})
	wantCoverage := []string{"-B", JaCoCoPlugin + ":prepare-agent", "test", JaCoCoPlugin + ":report"}
	if err != nil || !slices.Equal(coverage, wantCoverage) {
		t.Fatalf("Maven coverage arguments = %v, %v", coverage, err)
	}
}

func TestCovJavaTestCommandReportsMissingBuildTools(t *testing.T) {
	stubTools(t)
	for _, test := range []struct {
		name      string
		buildFile string
		content   string
		tool      string
	}{
		{name: "Maven", buildFile: "pom.xml", content: `<project/>`, tool: "Maven"},
		{name: "Gradle", buildFile: "build.gradle", content: `plugins { java }`, tool: "Gradle"},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			write(t, filepath.Join(root, test.buildFile), test.content)
			request := idetesting.Request{Root: root, WorkingDirectory: root}
			_, _, err := New().TestCommand(request)
			want := "neither the project wrapper nor " + test.tool + " was found"
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("missing %s error = %v, want text %q", test.tool, err, want)
			}
		})
	}
}

func TestCovJavaTestCommandReturnsCoverageScriptErrors(t *testing.T) {
	covJavaCacheFile(t)
	root := covJavaGradleWrapperProject(t, "build.gradle.kts")
	options, err := json.Marshal(TestOptions{Coverage: true})
	if err != nil {
		t.Fatal(err)
	}
	request := idetesting.Request{Root: root, WorkingDirectory: root, LanguageOptions: options}
	spec, parser, err := New().TestCommand(request)
	if err == nil || !strings.Contains(err.Error(), "cannot prepare the coverage script") {
		t.Fatalf("test command coverage error = %v", err)
	}
	if parser != nil || spec.Executable != "" {
		t.Fatalf("failed command returned spec %+v and parser %T", spec, parser)
	}
}

func TestCovJavaReactorAndLauncherValidation(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "pom.xml"), `<project><modules><module>api</module></modules></project>`)
	write(t, filepath.Join(root, "api", "pom.xml"), `<project><packaging>jar</packaging></project>`)
	if reactorHasPackaging(root, tychoTestPackaging) {
		t.Fatal("a jar module must not be identified as a Tycho test bundle")
	}
	tools := t.TempDir()
	if got, want := JUnitLauncherJar(tools), filepath.Join(tools, junitLauncherFolder, junitLauncherName); got != want {
		t.Fatalf("JUnitLauncherJar() = %q, want %q", got, want)
	}
	request := idetesting.Request{Root: root, WorkingDirectory: root}
	if _, _, err := serverTestCommand(request, TestOptions{Packages: []string{"../outside.java"}}); err == nil {
		t.Fatal("server test command must reject an escaping class before creating reports")
	}
}
