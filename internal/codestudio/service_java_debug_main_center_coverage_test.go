package codestudio

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/languages/java"
)

func TestStartJavaMainValidationAndFallback(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	root := t.TempDir()
	jcovWrite(t, root, "pom.xml", `<project><groupId>com.acme</groupId><artifactId>demo</artifactId><version>1.0</version></project>`)
	jcovWrite(t, root, "src/main/java/com/acme/App.java", "package com.acme;\npublic class App { public static void main(String[] args) {} }\n")
	jcovWriteMavenWrapper(t, root)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	if _, err := service.StartJavaMain("missing", "src/main/java/com/acme/App.java", "com.acme.App"); err == nil {
		t.Fatal("missing session must fail")
	}
	if _, err := service.StartJavaMain(id, "src/main/java/com/acme/App.java", "com.acme.App"); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted main = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartJavaMain(id, "src/main/java/com/acme/App.java", "not a class"); err == nil || !strings.Contains(err.Error(), "is not a Java class name") {
		t.Fatalf("invalid class = %v", err)
	}
	if _, err := service.StartJavaMain(id, "missing.java", "com.acme.App"); err == nil {
		t.Fatal("missing file must fail")
	}
	if _, err := service.StartJavaMain(id, "../outside.java", "com.acme.App"); err == nil {
		t.Fatal("file outside the project must fail")
	}
	// A project without a build file cannot contain a module.
	noModule := NewService(&memoryStore{}, nil)
	t.Cleanup(noModule.Shutdown)
	noModuleRoot := t.TempDir()
	jcovWrite(t, noModuleRoot, "App.java", "class App {}\n")
	noModuleSession, err := noModule.OpenProject(noModuleRoot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := noModule.SetToolAuthorization(string(noModuleSession.ID), true); err != nil {
		t.Fatal(err)
	}
	if _, err := noModule.StartJavaMain(string(noModuleSession.ID), "App.java", "App"); err == nil || !strings.Contains(err.Error(), "no pom.xml or build.gradle contains") {
		t.Fatalf("no module = %v", err)
	}
	// With a wrapper the fallback command starts and exits immediately.
	execution, err := service.StartJavaMain(id, "src/main/java/com/acme/App.java", "com.acme.App")
	if err != nil {
		t.Fatal(err)
	}
	if execution.ID == "" {
		t.Fatalf("execution = %+v", execution)
	}
	_ = service.StopRun(string(execution.ID))
}

func TestLaunchJavaResolvesAndOpensTheDebugAdapter(t *testing.T) {
	service, session, root := jcovJavaDebugProject(t, true)
	config := jcovStartFakeJavaLSP(t, service, session)
	jcovWriteLSPConfig(t, config, map[string]any{
		java.CommandResolveMainClass:  jcovLSPResolveMain("com.acme.App", "demo"),
		java.CommandBuildWorkspace:    map[string]any{"result": 1},
		java.CommandResolveClasspath:  map[string]any{"result": [][]string{{}, {"/cp/a.jar"}}},
		java.CommandResolveJavaExec:   map[string]any{"result": "/jdk/bin/java"},
		java.CommandStartDebugSession: map[string]any{"result": 51234},
	})
	info, err := service.launchJava(session, JavaDebugRequest{
		SessionID: session.ID, MainClass: "com.acme.App",
		ProgramArguments: []string{"one"}, VMArguments: []string{"-Xmx1g"}, Environment: map[string]string{"A": "B"},
	}, root)
	if err != nil {
		t.Fatal(err)
	}
	if info.ID == "" {
		t.Fatalf("debug info = %+v", info)
	}
	service.debug.StopSession(session.ID)

	// Attach stops a started process when attaching fails.
	jcovWriteLSPConfig(t, config, map[string]any{
		java.CommandResolveMainClass:  map[string]any{"result": []any{map[string]any{"mainClass": "a.A", "projectName": "one"}, map[string]any{"mainClass": "b.B", "projectName": "two"}}},
		java.CommandStartDebugSession: map[string]any{"result": 51234},
	})
	if _, err := service.attachJava(session, "127.0.0.1", 5005, root, &Execution{ID: "missing-run"}); err == nil || !strings.Contains(err.Error(), "single Java module") {
		t.Fatalf("attach with started process = %v", err)
	}
}

func TestDebugJavaBuildWrapperPaths(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	root := t.TempDir()
	jcovWrite(t, root, "pom.xml", `<project><groupId>com.acme</groupId><artifactId>demo</artifactId><version>1.0</version></project>`)
	jcovWrite(t, root, "src/main/java/com/acme/App.java", "class App {}\n")
	jcovWriteMavenWrapper(t, root)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}

	// Unsupported Maven goal: DebugArguments fails before launching anything.
	if _, err := service.debugJavaBuild(session, JavaDebugRequest{SessionID: session.ID, BuildArguments: []string{"package"}}, root); err == nil || !strings.Contains(err.Error(), "Maven can debug") {
		t.Fatalf("unsupported Maven goal = %v", err)
	}
	// The wrapper runs and exits without opening the JDWP port: the watcher reports it.
	if _, err := service.debugJavaBuild(session, JavaDebugRequest{SessionID: session.ID, BuildArguments: []string{"test"}}, root); err == nil || !strings.Contains(err.Error(), "ended before the JVM opened the debug port") {
		t.Fatalf("exiting Maven wrapper = %v", err)
	}
	// Gradle path: a wrapper that exits either hits the fixed port check or the watcher.
	gradleRoot := t.TempDir()
	jcovWrite(t, gradleRoot, "build.gradle", "plugins { id 'java' }\n")
	jcovWrite(t, gradleRoot, "src/main/java/App.java", "class App {}\n")
	jcovWriteGradleWrapper(t, gradleRoot)
	gradleSession, err := service.OpenProject(gradleRoot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.debugJavaBuild(gradleSession, JavaDebugRequest{SessionID: gradleSession.ID, BuildArguments: []string{"test"}}, gradleRoot); err == nil || (!strings.Contains(err.Error(), "ended before the JVM opened the debug port") && !strings.Contains(err.Error(), "is busy")) {
		t.Fatalf("exiting Gradle wrapper = %v", err)
	}
}

func TestJavaOsgiControlCenterOperations(t *testing.T) {
	root := t.TempDir()
	target := t.TempDir()
	writeControlCenterBundle(t, filepath.Join(root, "com.acme.core"), "com.acme.core", `Manifest-Version: 1.0
Bundle-SymbolicName: com.acme.core
Bundle-Version: 1.0.0
Bundle-Activator: com.acme.core.Activator
Export-Package: com.acme.core.api;version="1.0.0"
Service-Component: OSGI-INF/core.xml
`, map[string]string{
		"src/com/acme/core/Activator.java": "package com.acme.core;\npublic class Activator {\n\tpublic void start(org.osgi.framework.BundleContext context) {}\n\tpublic void stop(org.osgi.framework.BundleContext context) {}\n}\n",
		"OSGI-INF/core.xml":                `<?xml version="1.0"?><scr:component xmlns:scr="http://www.osgi.org/xmlns/scr/v1.1.0" name="core"><implementation class="com.acme.core.Impl"/><service><provide interface="com.acme.core.api.Service"/></service></scr:component>`,
	})
	writeControlCenterBundle(t, filepath.Join(root, "com.acme.ui"), "com.acme.ui", `Manifest-Version: 1.0
Bundle-SymbolicName: com.acme.ui
Bundle-Version: 1.0.0
Require-Bundle: com.acme.core;bundle-version="[1.0.0,2.0.0)"
Import-Package: com.acme.core.api
`, nil)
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
	if _, err := service.SetJavaOsgiTarget(id, target); err != nil {
		t.Fatal(err)
	}

	if hits, err := service.JavaOsgiSearch(id, "com.acme.core.api", 0); err != nil || len(hits) == 0 {
		t.Fatalf("search = %+v, %v", hits, err)
	}
	if hits, err := service.JavaOsgiSearch(id, "core", 500); err != nil || len(hits) == 0 {
		t.Fatalf("search with large limit = %+v, %v", hits, err)
	}
	if detail, err := service.JavaOsgiBundleDetail(id, "com.acme.core", 1); err != nil || detail.Row.SymbolicName != "com.acme.core" || detail.Impact == nil {
		t.Fatalf("detail = %+v, %v", detail, err)
	}
	if impact, err := service.JavaOsgiImpact(id, "com.acme.core"); err != nil || impact.SymbolicName != "com.acme.core" || len(impact.DirectConsumers) == 0 {
		t.Fatalf("impact = %+v, %v", impact, err)
	}
	if lookup, err := service.JavaOsgiLookupDependency(id, "com.acme.core.api"); err != nil || lookup == nil {
		t.Fatalf("lookup = %+v, %v", lookup, err)
	}
	if byClass, err := service.JavaOsgiImpactForClass(id, "com.acme.core.Activator"); err != nil || byClass.MatchedClass != "com.acme.core.Activator" {
		t.Fatalf("class impact = %+v, %v", byClass, err)
	}
	if graph, err := service.JavaOsgiFocusedGraph(id, "com.acme.core", 1); err != nil || graph == nil {
		t.Fatalf("graph = %+v, %v", graph, err)
	}
	if comparison, err := service.CompareJavaOsgiTarget(id, target); err != nil || comparison == nil || comparison.Common != 0 {
		t.Fatalf("comparison = %+v, %v", comparison, err)
	}
	if _, err := service.CompareJavaOsgiTarget(id, filepath.Join(t.TempDir(), "missing-target")); err == nil {
		t.Fatal("comparison with a missing target must fail")
	}
	if _, err := service.ImportJavaOsgiJars(id, []string{}, true); err == nil || !strings.Contains(err.Error(), "choose at least one JAR") {
		t.Fatalf("empty loose jar import = %v", err)
	}
	looseJar := filepath.Join(t.TempDir(), "loose_1.0.0.jar")
	jcovWriteBundleJar(t, looseJar, "Manifest-Version: 1.0\nBundle-SymbolicName: loose\nBundle-Version: 1.0.0\n")
	if result, err := service.ImportJavaOsgiJars(id, []string{looseJar}, true); err != nil || len(result.Imported) != 1 {
		t.Fatalf("loose jar import = %+v, %v", result, err)
	}
	if _, err := service.ImportJavaOsgiJars("missing", []string{looseJar}, true); err == nil {
		t.Fatal("import jars for missing session must fail")
	}
}
