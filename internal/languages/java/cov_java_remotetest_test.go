package java

import (
	"path/filepath"
	"strings"
	"testing"

	idetesting "github.com/Andrea-Cavallo/adOmnia/internal/ide/testing"
)

func covJavaPluginBundle(t *testing.T, root, folder, symbolicName string, sources ...string) {
	t.Helper()
	directory := filepath.Join(root, folder)
	write(t, filepath.Join(directory, ".project"), `<?xml version="1.0"?>
<projectDescription><name>`+symbolicName+`</name><buildSpec/><natures>
  <nature>org.eclipse.pde.PluginNature</nature><nature>org.eclipse.jdt.core.javanature</nature>
</natures></projectDescription>`)
	write(t, filepath.Join(directory, ".classpath"), `<classpath><classpathentry kind="src" path="src"/><classpathentry kind="output" path="bin"/></classpath>`)
	write(t, filepath.Join(directory, "META-INF", "MANIFEST.MF"), "Manifest-Version: 1.0\nBundle-ManifestVersion: 2\nBundle-SymbolicName: "+symbolicName+"\nBundle-Version: 1.0.0\n")
	for _, source := range sources {
		write(t, filepath.Join(directory, "src", filepath.FromSlash(source)), "class Test {}")
	}
}

func TestCovJavaRemoteTestParserIsANoOp(t *testing.T) {
	listener := &remoteTestListener{}
	event, ok := listener.Parse([]byte(msgRunEnd))
	if ok || event.Test != "" || event.Action != "" {
		t.Fatalf("Parse() = %+v, %v, want no event", event, ok)
	}
}

func TestCovJavaPluginTestOfResolvesClassesAndValidatesSelection(t *testing.T) {
	root := t.TempDir()
	covJavaPluginBundle(t, root, "a", "bundle.a", "core/ATest.java", "core/OtherTest.java")
	covJavaPluginBundle(t, root, "b", "bundle.b", "core/BTest.java")
	request := idetesting.Request{Root: root, WorkingDirectory: root}

	target, err := pluginTestOf(request, TestOptions{Packages: []string{"a/src/core/ATest.java"}, Run: "loads"})
	if err != nil {
		t.Fatal(err)
	}
	if target.spec.Bundle != "bundle.a" || target.spec.TestPlugin != "bundle.a" || target.spec.Method != "loads" || target.dir != filepath.Join(root, "a") {
		t.Fatalf("single plugin target = %+v", target)
	}
	if len(target.spec.Classes) != 1 || target.spec.Classes[0] != "core.ATest" {
		t.Fatalf("plugin classes = %+v", target.spec.Classes)
	}

	target, err = pluginTestOf(request, TestOptions{Packages: []string{"a/src/core/ATest.java", "a/src/core/OtherTest.java"}})
	if err != nil || len(target.spec.Classes) != 2 || target.spec.Classes[1] != "core.OtherTest" || target.spec.Method != "" {
		t.Fatalf("same-bundle target = %+v, %v", target, err)
	}
	if _, err := pluginTestOf(request, TestOptions{Packages: []string{"a/src/core/ATest.java", "b/src/core/BTest.java"}}); err == nil || !strings.Contains(err.Error(), "one bundle") {
		t.Fatalf("mixed-bundle error = %v", err)
	}
	if _, err := pluginTestOf(request, TestOptions{Packages: []string{"a/src/core/ATest.java"}, Run: "one,two"}); err == nil || !strings.Contains(err.Error(), "one method") {
		t.Fatalf("multiple-method error = %v", err)
	}
}

func TestCovJavaPluginTestCommandRejectsInputsBeforeOpeningAListener(t *testing.T) {
	root := t.TempDir()
	covJavaPluginBundle(t, root, "a", "bundle.a", "core/ATest.java")
	request := idetesting.Request{Root: root, WorkingDirectory: root}
	options := TestOptions{PluginTest: &PluginTestJVM{Java: "unused", Major: 17}}

	options.Packages = []string{"../outside.java"}
	if _, _, err := pluginTestCommand(request, options); err == nil {
		t.Fatal("an escaping test target must fail before listener creation")
	}
	options.Packages = []string{"a/src/missing.java"}
	if _, _, err := pluginTestCommand(request, options); err == nil {
		t.Fatal("a class outside the bundle sources must fail before listener creation")
	}
}
