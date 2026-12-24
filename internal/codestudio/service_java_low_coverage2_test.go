package codestudio

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/java"
)

func csc2Write(t *testing.T, root, rel, content string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func csc2Project(t *testing.T, files map[string]string, trusted bool) (*Service, Session, string) {
	t.Helper()
	root := t.TempDir()
	for rel, content := range files {
		csc2Write(t, root, rel, content)
	}
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if trusted {
		if _, err := service.SetToolAuthorization(string(session.ID), true); err != nil {
			t.Fatal(err)
		}
	}
	return service, session, root
}

func csc2MavenWrapper(t *testing.T, root, script string) {
	t.Helper()
	csc2Write(t, root, ".mvn/wrapper/maven-wrapper.properties", "distributionUrl=https://example.invalid/maven.zip\n")
	if runtime.GOOS == "windows" {
		csc2Write(t, root, "mvnw.cmd", script)
		return
	}
	if !strings.HasPrefix(script, "#!") {
		script = csc2ShellScript(script)
	}
	path := csc2Write(t, root, "mvnw", script)
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

// csc2ShellScript turns the small batch bodies of these tests into their sh equivalent.
func csc2ShellScript(batch string) string {
	return "#!/bin/sh\n" + strings.NewReplacer("@echo off\r\n", "", "\r\n", "\n", "exit /b", "exit", "^|", `\|`).Replace(batch) + "\n"
}

func csc2GradleWrapper(t *testing.T, root, body string) {
	t.Helper()
	csc2Write(t, root, "gradle/wrapper/gradle-wrapper.properties", "distributionUrl=file:stub\n")
	if runtime.GOOS == "windows" {
		csc2Write(t, root, "gradlew.bat", "@echo off\r\n"+body+"\r\n")
		csc2Write(t, root, "gradlew", "#!/bin/sh\nexit 0\n")
		return
	}
	path := csc2Write(t, root, "gradlew", csc2ShellScript(body))
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestCsc2JavaDependencyTreePaths(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if _, err := service.JavaDependencyTree("missing", "."); err == nil {
		t.Fatal("missing session must fail")
	}

	untrustedService, untrusted, _ := csc2Project(t, map[string]string{
		"pom.xml": `<project><groupId>com.acme</groupId><artifactId>demo</artifactId><version>1</version></project>`,
	}, false)
	if _, err := untrustedService.JavaDependencyTree(string(untrusted.ID), "."); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted = %v", err)
	}
	if _, err := untrustedService.SetToolAuthorization(string(untrusted.ID), true); err != nil {
		t.Fatal(err)
	}
	if _, err := untrustedService.JavaDependencyTree(string(untrusted.ID), "../outside"); err == nil || !strings.Contains(err.Error(), "outside the project") {
		t.Fatalf("outside = %v", err)
	}

	noPomService, noPom, _ := csc2Project(t, map[string]string{"readme.txt": "x"}, true)
	if _, err := noPomService.JavaDependencyTree(string(noPom.ID), "."); err == nil || !strings.Contains(err.Error(), "pom.xml") {
		t.Fatalf("no pom = %v", err)
	}

	gradleService, gradle, _ := csc2Project(t, map[string]string{
		"build.gradle": "plugins { id 'java' }\n",
		"gradlew":      "#!/bin/sh\nexit 0\n",
		"gradlew.bat":  "@echo off\r\nexit /b 0\r\n",
		"gradle/wrapper/gradle-wrapper.properties": "distributionUrl=https://example.invalid/gradle.zip\n",
	}, true)
	if _, err := gradleService.JavaDependencyTree(string(gradle.ID), "."); err == nil || !strings.Contains(err.Error(), "Gradle is not covered") {
		t.Fatalf("gradle = %v", err)
	}

	// Wrapper exits 0 without writing a tree.
	emptyService, empty, _ := csc2Project(t, map[string]string{
		"pom.xml": `<project><groupId>com.acme</groupId><artifactId>demo</artifactId><version>1</version></project>`,
	}, true)
	csc2MavenWrapper(t, empty.Project.RealPath, "@echo off\r\nexit /b 0\r\n")
	if _, err := emptyService.JavaDependencyTree(string(empty.ID), "."); err == nil || !strings.Contains(err.Error(), "wrote no dependency tree") {
		t.Fatalf("empty tree = %v", err)
	}

	// Wrapper fails and its output is reported.
	failService, failSession, _ := csc2Project(t, map[string]string{
		"pom.xml": `<project><groupId>com.acme</groupId><artifactId>demo</artifactId><version>1</version></project>`,
	}, true)
	failScript := "@echo off\r\necho dependency tree exploded 1>&2\r\nexit /b 1\r\n"
	if runtime.GOOS != "windows" {
		failScript = "#!/bin/sh\necho dependency tree exploded >&2\nexit 1\n"
	}
	csc2MavenWrapper(t, failSession.Project.RealPath, failScript)
	if _, err := failService.JavaDependencyTree(string(failSession.ID), "."); err == nil || !strings.Contains(err.Error(), "dependency tree exploded") {
		t.Fatalf("failed tree = %v", err)
	}

	// Wrapper writes a valid tree to the output file argument.
	okService, okSession, _ := csc2Project(t, map[string]string{
		"pom.xml": `<project><groupId>com.acme</groupId><artifactId>demo</artifactId><version>1</version></project>`,
	}, true)
	okScript := `@echo off
:loop
if "%~1"=="" goto end
set "arg=%~1"
if "%arg%"=="-DoutputFile" call :write "%~2"
shift
goto loop
:write
> "%~1" echo com.acme:demo:jar:1.0
>> "%~1" echo +- org.example:lib:jar:2.0:compile
exit /b 0
:end
exit /b 0
`
	if runtime.GOOS != "windows" {
		okScript = `#!/bin/sh
for arg in "$@"; do
  case "$arg" in
    -DoutputFile=*)
      out="${arg#-DoutputFile=}"
      printf 'com.acme:demo:jar:1.0\n+- org.example:lib:jar:2.0:compile\n' > "$out"
      ;;
  esac
done
exit 0
`
	}
	csc2MavenWrapper(t, okSession.Project.RealPath, okScript)
	nodes, err := okService.JavaDependencyTree(string(okSession.ID), ".")
	if err != nil {
		t.Fatalf("dependency tree: %v", err)
	}
	if len(nodes) != 2 || nodes[0].ArtifactID != "demo" || nodes[1].ArtifactID != "lib" || nodes[1].Depth != 1 {
		t.Fatalf("nodes = %+v", nodes)
	}
}

func TestCsc2JavaServerAndPluginTestOptions(t *testing.T) {
	service, session, root := csc2Project(t, map[string]string{
		"build.xml":                   `<project name="billing" default="test"><target name="test"/></project>`,
		".project":                    `<projectDescription><name>billing</name><natures><nature>org.eclipse.jdt.core.javanature</nature></natures></projectDescription>`,
		".classpath":                  `<classpath><classpathentry kind="src" path="src"/><classpathentry kind="src" path="test"/><classpathentry kind="output" path="bin"/></classpath>`,
		"src/com/acme/Calc.java":      "package com.acme; class Calc {}",
		"test/com/acme/CalcTest.java": "package com.acme; class CalcTest {}",
	}, true)

	if _, err := service.javaServerTestOptions(session, root, []byte("{not json")); err == nil || !strings.Contains(err.Error(), "invalid test options") {
		t.Fatalf("bad json = %v", err)
	}
	emptyModule := t.TempDir()
	if _, err := service.javaServerTestOptions(session, emptyModule, nil); err == nil || !strings.Contains(err.Error(), "no Java source") {
		t.Fatalf("no source = %v", err)
	}
	// Without a language server provider the command explains why it is needed.
	noLSPModule := t.TempDir()
	csc2Write(t, noLSPModule, "build.xml", `<project name="x" default="test"><target name="test"/></project>`)
	csc2Write(t, noLSPModule, ".project", `<projectDescription><name>x</name><natures><nature>org.eclipse.jdt.core.javanature</nature></natures></projectDescription>`)
	csc2Write(t, noLSPModule, ".classpath", `<classpath><classpathentry kind="src" path="test"/><classpathentry kind="output" path="bin"/></classpath>`)
	csc2Write(t, noLSPModule, "test/A.java", "class A {}\n")
	if _, err := service.javaServerTestOptions(session, noLSPModule, nil); err == nil || !strings.Contains(err.Error(), "Java language server resolves") {
		t.Fatalf("no lsp = %v", err)
	}

	// With the fake LSP ready and answering build/classpath/javaExec, options are complete.
	config := jcovStartFakeJavaLSP(t, service, session)
	jcovWriteLSPConfig(t, config, map[string]any{
		java.CommandBuildWorkspace:   map[string]any{"result": 1},
		java.CommandResolveClasspath: map[string]any{"result": [][]string{{}, {"/cp/a.jar"}}},
		java.CommandResolveJavaExec:  map[string]any{"result": "/jdk/bin/java"},
	})
	service.toolsRoot = t.TempDir()
	raw, err := service.javaServerTestOptions(session, root, []byte(`{"packages":["test/com/acme/CalcTest.java"]}`))
	if err != nil {
		t.Fatalf("server test options: %v", err)
	}
	var options java.TestOptions
	if err := json.Unmarshal(raw, &options); err != nil {
		t.Fatal(err)
	}
	if options.JavaExec != "/jdk/bin/java" || len(options.ClassPaths) != 1 || options.Launcher != java.JUnitLauncherJar(service.toolsRoot) {
		t.Fatalf("options = %+v", options)
	}

	// Plugin tests need the PDE project JVM; invalid JSON and missing JDK are rejected cleanly.
	if _, err := service.javaPluginTestOptions(session, []byte("{not json")); err == nil || !strings.Contains(err.Error(), "invalid test options") {
		t.Fatalf("plugin bad json = %v", err)
	}
	if _, err := service.javaPluginTestOptions(session, nil); err == nil || !strings.Contains(err.Error(), "Select JDK") {
		t.Fatalf("plugin without jdk = %v", err)
	}
	if err := service.SetJavaJDK(string(session.ID), jcovJDK(t, "1.8.0_999")); err != nil {
		t.Fatal(err)
	}
	pluginRaw, err := service.javaPluginTestOptions(session, []byte(`{"packages":["a"]}`))
	if err != nil {
		t.Fatalf("plugin options: %v", err)
	}
	var pluginOptions java.TestOptions
	if err := json.Unmarshal(pluginRaw, &pluginOptions); err != nil {
		t.Fatal(err)
	}
	if pluginOptions.PluginTest == nil || pluginOptions.PluginTest.Major != 8 {
		t.Fatalf("plugin options = %+v", pluginOptions)
	}
}

func TestCsc2JavaJVMServiceGuards(t *testing.T) {
	service, session, _ := csc2Project(t, map[string]string{"readme.txt": "x"}, false)
	id := string(session.ID)

	if _, err := service.JavaJVMs("missing"); err == nil {
		t.Fatal("JavaJVMs missing session")
	}
	if _, err := service.JavaJVMSample("missing", 1); err == nil {
		t.Fatal("JavaJVMSample missing session")
	}
	if _, err := service.JavaStartJFR("missing", 1); err == nil {
		t.Fatal("JavaStartJFR missing session")
	}
	if err := service.JavaStopJFR("missing", 1, "adomnia-1"); err == nil {
		t.Fatal("JavaStopJFR missing session")
	}
	if _, err := service.JavaJVMs(id); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted JVM list = %v", err)
	}
	if _, err := service.JavaJVMSample(id, 1); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted JVM sample = %v", err)
	}
	if _, err := service.JavaStartJFR(id, 1); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted start = %v", err)
	}
	if err := service.JavaStopJFR(id, 1, "adomnia-1"); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted stop = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if err := service.SetJavaJDK(id, jcovJDK(t, "1.8.0_999")); err != nil {
		t.Fatal(err)
	}
	emptyPath := t.TempDir()
	t.Setenv("PATH", emptyPath)
	if _, err := service.JavaJVMs(id); err == nil {
		t.Fatal("jcmd must be reported missing")
	}
	if _, err := service.JavaJVMSample(id, 0); err == nil || !strings.Contains(err.Error(), "invalid process id") {
		t.Fatalf("zero pid sample = %v", err)
	}
	if _, err := service.JavaJVMSample(id, 123); err == nil {
		t.Fatal("jstat must be reported missing")
	}
	if _, err := service.JavaStartJFR(id, 0); err == nil || !strings.Contains(err.Error(), "invalid process id") {
		t.Fatalf("zero pid start = %v", err)
	}
	if _, err := service.JavaStartJFR(id, 123); err == nil {
		t.Fatal("jcmd missing on start")
	}
	if err := service.JavaStopJFR(id, 123, "bad name"); err == nil || !strings.Contains(err.Error(), "invalid recording") {
		t.Fatalf("bad recording = %v", err)
	}
	if err := service.JavaStopJFR(id, 123, "adomnia-1"); err == nil {
		t.Fatal("jcmd missing on stop")
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestCsc2JavaPomSpringAndDirectLaunch(t *testing.T) {
	repo := t.TempDir()
	t.Setenv("MAVEN_OPTS", "-Dmaven.repo.local="+repo)
	root := t.TempDir()
	csc2Write(t, root, "pom.xml", `<project><groupId>com.acme</groupId><artifactId>demo</artifactId><version>1</version>
<dependencies><dependency><groupId>org.lib</groupId><artifactId>lib</artifactId><version>2.0</version></dependency></dependencies></project>`)
	csc2Write(t, root, "build.gradle", "dependencies {\n  implementation 'org.lib:lib:2.0'\n}\n")
	csc2Write(t, root, "src/main/java/com/acme/App.java", "package com.acme;\npublic class App { public static void main(String[] args) {} }\n")
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}

	if _, err := service.PomDependencies("missing", "<project/>"); err == nil {
		t.Fatal("PomDependencies missing session")
	}
	pomDeps, err := service.PomDependencies(id, "\ufeff<project><groupId>g</groupId><artifactId>a</artifactId><version>1</version><dependencies><dependency><groupId>org.lib</groupId><artifactId>lib</artifactId><version>2.0</version></dependency></dependencies></project>")
	if err != nil || len(pomDeps) != 1 || pomDeps[0].ArtifactID != "lib" {
		t.Fatalf("pom deps = %+v, %v", pomDeps, err)
	}
	gradleDeps, err := service.PomDependencies(id, "dependencies {\n  implementation 'org.lib:lib:2.0'\n}\n")
	if err != nil || len(gradleDeps) != 1 || gradleDeps[0].ArtifactID != "lib" {
		t.Fatalf("gradle deps = %+v, %v", gradleDeps, err)
	}

	if _, err := service.PomVersions("missing", map[string]string{"g:a": "1"}); err == nil {
		t.Fatal("PomVersions missing session")
	}
	if _, err := service.PomVersions(id, nil); err == nil || !strings.Contains(err.Error(), "no dependencies") {
		t.Fatalf("empty versions = %v", err)
	}

	if _, err := service.PomManagedVersions("missing", "pom.xml"); err == nil {
		t.Fatal("PomManagedVersions missing session")
	}
	if _, err := service.PomManagedVersions(id, "../outside/pom.xml"); err == nil {
		t.Fatal("PomManagedVersions outside must fail")
	}
	if managed, err := service.PomManagedVersions(id, "pom.xml"); err != nil {
		t.Fatalf("PomManagedVersions: %v", err)
	} else if len(managed) != 0 {
		t.Fatalf("managed = %+v", managed)
	}

	if _, err := service.SpringIndex("missing"); err == nil {
		t.Fatal("SpringIndex missing session")
	}
	if _, err := service.SpringIndex(id); err != nil {
		t.Fatalf("SpringIndex: %v", err)
	}
	if _, err := service.SpringEndpoints(id); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SpringMetadataRefresh("missing", 1); err == nil {
		t.Fatal("SpringMetadataRefresh missing session")
	}
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	if report, err := service.SpringMetadataRefresh(id, 1); err != nil {
		t.Fatalf("SpringMetadataRefresh: %v", err)
	} else if report.Repository == "" {
		t.Fatalf("report = %+v", report)
	}
	if _, err := service.MyBatisIndex("missing"); err == nil {
		t.Fatal("MyBatisIndex missing session")
	}
	if _, err := service.MyBatisIndex(id); err != nil {
		t.Fatal(err)
	}
	if _, err := service.CamelIndex("missing"); err == nil {
		t.Fatal("CamelIndex missing session")
	}
	if _, err := service.CamelIndex(id); err != nil {
		t.Fatal(err)
	}

	// A restored session without any folder fails the folder-based indexes cleanly.
	emptyService := NewService(&memoryStore{}, nil)
	t.Cleanup(emptyService.Shutdown)
	if err := emptyService.restore(); err != nil {
		t.Fatal(err)
	}
	emptyService.workspace.mu.Lock()
	emptyService.workspace.sessions = map[SessionID]Session{"empty-folder": {ID: "empty-folder"}}
	emptyService.workspace.mu.Unlock()
	if _, err := emptyService.SpringIndex("empty-folder"); err == nil || !strings.Contains(err.Error(), "no project folder") {
		t.Fatalf("SpringIndex empty = %v", err)
	}
	if _, err := emptyService.MyBatisIndex("empty-folder"); err == nil || !strings.Contains(err.Error(), "no project folder") {
		t.Fatalf("MyBatisIndex empty = %v", err)
	}
	if _, err := emptyService.CamelIndex("empty-folder"); err == nil || !strings.Contains(err.Error(), "no project folder") {
		t.Fatalf("CamelIndex empty = %v", err)
	}

	// PreviewQuarkusExtension validates the session, extension and content before touching Maven.
	if _, err := service.PreviewQuarkusExtension("missing", "", "x"); err == nil {
		t.Fatal("PreviewQuarkusExtension missing session")
	}
	if _, err := service.PreviewQuarkusExtension(id, "", "bad extension"); err == nil || !strings.Contains(err.Error(), "extension name") {
		t.Fatalf("invalid extension = %v", err)
	}
	if _, err := service.PreviewQuarkusExtension(id, "<project/>", "example"); err == nil || !strings.Contains(err.Error(), "Quarkus pom") {
		t.Fatalf("non-quarkus pom = %v", err)
	}

	// javaDirectLaunch: bad JSON and missing LSP fall back to the build tool.
	if _, ok := service.javaDirectLaunch(session, root, RunRequest{LanguageOptions: []byte("{bad")}, nil); ok {
		t.Fatal("bad language options must not launch directly")
	}
	if _, ok := service.javaDirectLaunch(session, root, RunRequest{LanguageOptions: []byte(`{"mainClass":"com.acme.App"}`)}, nil); ok {
		t.Fatal("without LSP direct launch must fall back")
	}
	fakeService, fakeSession, fakeRoot := csc2Project(t, map[string]string{
		"pom.xml":                         `<project><groupId>com.acme</groupId><artifactId>demo</artifactId><version>1.0</version></project>`,
		"src/main/java/com/acme/App.java": "package com.acme;\npublic class App { public static void main(String[] args) {} }\n",
	}, true)
	config := jcovStartFakeJavaLSP(t, fakeService, fakeSession)
	jcovWriteLSPConfig(t, config, map[string]any{
		java.CommandResolveMainClass: jcovLSPResolveMain("com.acme.App", "demo"),
		java.CommandBuildWorkspace:   map[string]any{"result": 1},
		java.CommandResolveClasspath: map[string]any{"result": [][]string{{}, {"/cp/a.jar"}}},
		java.CommandResolveJavaExec:  map[string]any{"result": "/jdk/bin/java"},
	})
	spec, ok := fakeService.javaDirectLaunch(fakeSession, fakeRoot, RunRequest{
		LanguageOptions: []byte(`{"mainClass":"com.acme.App"}`), ProgramArguments: []string{"one"},
	}, []string{"A=B"})
	if !ok || spec.Executable != "/jdk/bin/java" || !strings.Contains(spec.DisplayCommand, "com.acme.App") {
		t.Fatalf("direct launch = %+v ok=%v", spec, ok)
	}
	// Modular applications stay on the build tool.
	jcovWriteLSPConfig(t, config, map[string]any{
		java.CommandResolveMainClass: jcovLSPResolveMain("com.acme.App", "demo"),
		java.CommandBuildWorkspace:   map[string]any{"result": 1},
		java.CommandResolveClasspath: map[string]any{"result": [][]string{{"/mod"}, {"/cp/a.jar"}}},
		java.CommandResolveJavaExec:  map[string]any{"result": "/jdk/bin/java"},
	})
	if _, ok := fakeService.javaDirectLaunch(fakeSession, fakeRoot, RunRequest{LanguageOptions: []byte(`{"mainClass":"com.acme.App"}`)}, nil); ok {
		t.Fatal("a modular app must stay on the build tool")
	}
}

func TestCsc2JavaLibrariesAndGradleCoverage(t *testing.T) {
	root, repository := t.TempDir(), t.TempDir()
	t.Setenv("MAVEN_OPTS", "-Dmaven.repo.local="+repository)
	t.Setenv("GRADLE_USER_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	// A pom with an unresolved parent gives a warning instead of failing the whole list.
	csc2Write(t, root, "pom.xml", `<project><parent><groupId>missing</groupId><artifactId>parent</artifactId><version>9</version></parent>
<groupId>com.acme</groupId><artifactId>demo</artifactId><version>1</version>
<dependencies><dependency><groupId>org.lib</groupId><artifactId>lib</artifactId><version>2.0</version></dependency></dependencies></project>`)
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.JavaLibraries("missing"); err == nil {
		t.Fatal("JavaLibraries missing session")
	}
	if _, err := service.JavaLibrarySource("missing", "g", "a", "1"); err == nil {
		t.Fatal("JavaLibrarySource missing session")
	}
	if err := service.DownloadJavaLibrarySources("missing", "g", "a", "1"); err == nil {
		t.Fatal("DownloadJavaLibrarySources missing session")
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.JavaLibraries(id); err != nil {
		t.Fatal(err)
	}
	if err := service.DownloadJavaLibrarySources(id, "../bad", "a", "1"); err == nil || !strings.Contains(err.Error(), "invalid library coordinate") {
		t.Fatalf("invalid coordinate = %v", err)
	}
	originalPath := os.Getenv("PATH")
	emptyPath := t.TempDir()
	t.Setenv("PATH", emptyPath)
	if err := service.DownloadJavaLibrarySources(id, "org.lib", "lib", "2.0"); err == nil {
		t.Fatal("download without wrapper must fail")
	}
	t.Setenv("PATH", originalPath)

	// Corrupt sources jar: extraction error is reported.
	corruptRepo := t.TempDir()
	t.Setenv("MAVEN_OPTS", "-Dmaven.repo.local="+corruptRepo)
	corruptJar := java.ArtifactPath(corruptRepo, "org.lib", "lib", "2.0", "sources")
	csc2Write(t, t.TempDir(), filepath.Base(corruptJar), "not a zip")
	// Create the corrupt jar at the exact repository path.
	csc2Write(t, filepath.Dir(corruptJar), filepath.Base(corruptJar), "not a zip")
	corruptService, corruptSession, _ := csc2Project(t, map[string]string{
		"pom.xml": `<project><groupId>com.acme</groupId><artifactId>demo</artifactId><version>1</version></project>`,
	}, true)
	if _, err := corruptService.JavaLibrarySource(string(corruptSession.ID), "org.lib", "lib", "2.0"); err == nil {
		t.Fatal("corrupt sources jar must fail")
	}

	// A Maven project with a failing wrapper: download reports the tool output.
	failScript := "@echo off\r\necho no sources available here\r\nexit /b 1\r\n"
	if runtime.GOOS != "windows" {
		failScript = "#!/bin/sh\necho no sources available here\nexit 1\n"
	}
	failService, failSession, _ := csc2Project(t, map[string]string{
		"pom.xml": `<project><groupId>com.acme</groupId><artifactId>demo</artifactId><version>1</version></project>`,
	}, true)
	csc2MavenWrapper(t, failSession.Project.RealPath, failScript)
	if err := failService.DownloadJavaLibrarySources(string(failSession.ID), "org.lib", "lib", "2.0"); err == nil || !strings.Contains(err.Error(), "publishes no sources") {
		t.Fatalf("failing maven download = %v", err)
	}

	if got := lastLines("abcdef", 3); got != "def" {
		t.Fatalf("lastLines = %q", got)
	}
	if got := lastLines("  abc  ", 10); got != "abc" {
		t.Fatalf("lastLines trim = %q", got)
	}

	// Gradle resolution failures and partial output fall back to static declarations.
	t.Setenv("MAVEN_OPTS", "-Dmaven.repo.local="+t.TempDir())
	t.Setenv("GRADLE_USER_HOME", t.TempDir())
	gradleService, gradleSession, gradleRoot := csc2Project(t, map[string]string{
		"settings.gradle": "rootProject.name = 'demo'\n",
		"build.gradle":    "dependencies {\n  implementation 'org.lib:lib:2.0'\n  implementation 'org.noversion:other'\n}\n",
	}, true)
	csc2GradleWrapper(t, gradleRoot, "echo GRADLE FAILURE 1>&2\r\nexit /b 1")
	result, err := gradleService.JavaLibraries(string(gradleSession.ID))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Libraries) != 1 || result.Libraries[0].Coordinate() != "org.lib:lib:2.0" {
		t.Fatalf("static fallback libraries = %+v", result.Libraries)
	}
	if len(result.Warnings) == 0 {
		t.Fatal("expected warnings from failing gradle and unversioned dependency")
	}
	// Gradle returns no dependencies with exit code 0.
	csc2GradleWrapper(t, gradleRoot, "exit /b 0")
	result, err = gradleService.JavaLibraries(string(gradleSession.ID))
	if err != nil || len(result.Libraries) != 1 {
		t.Fatalf("empty gradle = %+v, %v", result, err)
	}

	// Gradle download errors and ADOMNIA|SOURCE output lines.
	csc2GradleWrapper(t, gradleRoot, "echo GRADLE DOWNLOAD FAIL 1>&2\r\nexit /b 1")
	if err := gradleService.DownloadJavaLibrarySources(string(gradleSession.ID), "org.lib", "lib", "2.0"); err == nil || !strings.Contains(err.Error(), "could not download") {
		t.Fatalf("gradle download failure = %v", err)
	}
	csc2GradleWrapper(t, gradleRoot, "exit /b 0")
	if err := gradleService.DownloadJavaLibrarySources(string(gradleSession.ID), "org.lib", "lib", "2.0"); err == nil || !strings.Contains(err.Error(), "without a sources jar") {
		t.Fatalf("gradle download empty = %v", err)
	}
	jarPath := filepath.Join(t.TempDir(), "lib-2.0-sources.jar")
	csc2Write(t, filepath.Dir(jarPath), filepath.Base(jarPath), "jar")
	csc2GradleWrapper(t, gradleRoot, "echo ADOMNIA^|SOURCE^|"+jarPath+"\r\nexit /b 0")
	if err := gradleService.DownloadJavaLibrarySources(string(gradleSession.ID), "org.lib", "lib", "2.0"); err != nil {
		t.Fatalf("gradle download source line = %v", err)
	}

	// downloadGradleLibrarySources needs a Gradle project.
	mavenService, mavenSession, _ := csc2Project(t, map[string]string{
		"pom.xml": `<project><groupId>com.acme</groupId><artifactId>demo</artifactId><version>1</version></project>`,
	}, true)
	if err := mavenService.downloadGradleLibrarySources(mavenSession, "g", "a", "1"); err == nil || !strings.Contains(err.Error(), "needs a Gradle project") {
		t.Fatalf("no gradle units = %v", err)
	}

	// runGradleTask without a build tool fails before starting anything.
	if _, err := gradleService.runGradleTask(gradleSession, t.TempDir(), []string{"tasks"}, time.Second); err == nil {
		t.Fatal("runGradleTask without build tool must fail")
	}
}

func TestCsc2StaticGradleRefsMissingRoot(t *testing.T) {
	service, session, _ := csc2Project(t, map[string]string{"readme.txt": "x"}, true)
	refs, warnings := staticGradleLibraryRefs(session, []project.Unit{{Name: "broken", Root: filepath.Join(t.TempDir(), "missing")}})
	if len(refs) != 0 {
		t.Fatalf("refs=%v warnings=%v", refs, warnings)
	}
	_ = service
	// markGradleArtifacts with an empty home and no Gradle units is a safe no-op.
	markGradleArtifacts(nil, []string{})
	// writeGradleInitScript creates and removes the temp script.
	script, cleanup, err := writeGradleInitScript("// init\n")
	if err != nil || script == "" {
		t.Fatalf("init script = %q, %v", script, err)
	}
	if _, err := os.Stat(script); err != nil {
		t.Fatal(err)
	}
	cleanup()
	if _, err := os.Stat(script); !os.IsNotExist(err) {
		t.Fatal("init script must be removed")
	}
}
