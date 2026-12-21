package codestudio

import (
	"archive/zip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/sdk"
)

// jcovWrite writes a fixture file inside root/rel, creating parent folders.
func jcovWrite(t *testing.T, root, rel, content string) string {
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

// jcovJDK creates a fake JDK home that InspectJDK recognizes (release file + bin/java placeholder).
func jcovJDK(t *testing.T, version string) string {
	t.Helper()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "bin", sdk.ExecutableName("java")), []byte("placeholder"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "release"), []byte("JAVA_VERSION=\""+version+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return home
}

// jcovJDKWithGoProgram compiles a small Go program and installs it as bin/java, so the JDK
// behaves like a real executable for tools that launch it.
func jcovJDKWithGoProgram(t *testing.T, version, program string) string {
	t.Helper()
	home := t.TempDir()
	source := filepath.Join(t.TempDir(), "main.go")
	if err := os.WriteFile(source, []byte(program), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(home, "bin", sdk.ExecutableName("java"))
	if err := os.MkdirAll(filepath.Dir(binary), 0o755); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("go", "build", "-o", binary, source).CombinedOutput(); err != nil {
		t.Fatalf("go build fake java: %v\n%s", err, output)
	}
	if err := os.WriteFile(filepath.Join(home, "release"), []byte("JAVA_VERSION=\""+version+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return home
}

// jcovWriteBundle writes a minimal PDE bundle project.
func jcovWriteBundle(t *testing.T, root, name string, headers ...string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	files := map[string]string{
		".project":             "<projectDescription><name>" + name + "</name></projectDescription>",
		".classpath":           `<classpath><classpathentry kind="src" path="src"/><classpathentry kind="output" path="bin"/></classpath>`,
		"src/A.java":           "class A {}\n",
		"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\nBundle-ManifestVersion: 2\nBundle-SymbolicName: " + name + "\nBundle-Version: 1.0.0\nBundle-RequiredExecutionEnvironment: JavaSE-1.6\n" + strings.Join(headers, "\n") + "\n",
	}
	for rel, content := range files {
		jcovWrite(t, dir, rel, content)
	}
	return dir
}

// jcovWriteBundleJar writes a jar with only a bundle manifest.
func jcovWriteBundleJar(t *testing.T, path, manifest string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	entry, err := archive.Create("META-INF/MANIFEST.MF")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(manifest)); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

// jcovOsgiTarget creates a target platform directory with the Eclipse compiler and framework;
// withConsole adds the Equinox console bundle, needed by the runtime adapter.
func jcovOsgiTarget(t *testing.T, withConsole bool) string {
	t.Helper()
	target := t.TempDir()
	manifest := func(name string) string {
		return "Manifest-Version: 1.0\nBundle-SymbolicName: " + name + "\nBundle-Version: 1.0.0\n"
	}
	jcovWriteBundleJar(t, filepath.Join(target, "plugins", "org.eclipse.jdt.core_3.9.2.jar"), manifest("org.eclipse.jdt.core"))
	jcovWriteBundleJar(t, filepath.Join(target, "plugins", "org.eclipse.osgi_3.9.1.jar"), manifest("org.eclipse.osgi"))
	if withConsole {
		jcovWriteBundleJar(t, filepath.Join(target, "plugins", "org.eclipse.equinox.console_1.0.0.jar"), manifest("org.eclipse.equinox.console"))
	}
	return target
}

// jcovWriteMavenWrapper creates a wrapper that exits immediately, with both the Windows
// script and the Unix script so BuildToolOf resolves it on every platform.
func jcovWriteMavenWrapper(t *testing.T, root string) {
	t.Helper()
	jcovWrite(t, root, "mvnw.cmd", "@echo off\r\nexit /b 0\r\n")
	unix := jcovWrite(t, root, "mvnw", "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(unix, 0o755); err != nil {
		t.Fatal(err)
	}
	jcovWrite(t, root, ".mvn/wrapper/maven-wrapper.properties", "distributionUrl=https://example.invalid/maven.zip\n")
}

// jcovWriteGradleWrapper creates a wrapper that exits immediately, with both platform scripts.
func jcovWriteGradleWrapper(t *testing.T, root string) {
	t.Helper()
	jcovWrite(t, root, "gradlew.bat", "@echo off\r\nexit /b 0\r\n")
	unix := jcovWrite(t, root, "gradlew", "#!/bin/sh\nexit 0\n")
	if err := os.Chmod(unix, 0o755); err != nil {
		t.Fatal(err)
	}
	jcovWrite(t, root, "gradle/wrapper/gradle-wrapper.properties", "distributionUrl=https://example.invalid/gradle.zip\n")
}

// jcovCamelCatalog writes a minimal fake Camel catalog jar for the given version.
func jcovCamelCatalog(t *testing.T, toolsRoot, version string) {
	t.Helper()
	path := filepath.Join(toolsRoot, "camel-catalog", version, "camel-catalog-"+version+".jar")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	entries := map[string]string{
		"org/apache/camel/catalog/components/kafka.json": `{"component":{"scheme":"kafka","title":"Kafka","description":"Kafka component","syntax":"kafka:topic"},"properties":{"topic":{"index":0,"kind":"path","required":true,"type":"string","description":"Topic"},"autoOffsetReset":{"index":1,"kind":"parameter","type":"string","defaultValue":"latest"}}}`,
		"org/apache/camel/catalog/components/http.json":  `{"component":{"scheme":"http","alternativeSchemes":"http,https","title":"HTTP","syntax":"http://httpUri","lenientProperties":true},"properties":{}}`,
	}
	for name, content := range entries {
		writer, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}
