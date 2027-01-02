package java

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type covJavaZipEntry struct {
	name string
	body []byte
}

func covJavaWriteJar(t *testing.T, path string, entries []covJavaZipEntry) {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, item := range entries {
		entry, err := writer.Create(item.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(item.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buffer.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func covJavaLoopbackPlugin(t *testing.T, serverClass, launcherClass []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, item := range []covJavaZipEntry{
		{name: debugServerPackage + "JavaDebugServer.class", body: serverClass},
		{name: debugServerPackage + "JavaDebugServer$1.class", body: serverClass},
		{name: debugServerPackage + "AdvancedLaunchingConnector.class", body: launcherClass},
		{name: "plugin.xml", body: []byte("<plugin/>")},
	} {
		entry, err := writer.Create(item.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(item.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestCovJavaExtractJdiModelReadsOnlyTheNestedModel(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "debug.jar")
	model := []byte{0, 1, 2, 3, 254, 255}
	covJavaWriteJar(t, source, []covJavaZipEntry{{name: "jdimodel.jar", body: model}, {name: "other.txt", body: []byte("ignored")}})
	target := filepath.Join(root, "extracted", "jdimodel.jar")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := extractJdiModel(source, target); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, model) {
		t.Fatalf("model = %v, want %v", got, model)
	}
}

func TestCovJavaExtractJdiModelRejectsInvalidInputs(t *testing.T) {
	t.Run("invalid archive", func(t *testing.T) {
		root := t.TempDir()
		source := filepath.Join(root, "broken.jar")
		if err := os.WriteFile(source, []byte("not a zip"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := extractJdiModel(source, filepath.Join(root, "model.jar")); err == nil {
			t.Fatal("an invalid debug archive must be rejected")
		}
	})
	t.Run("missing model", func(t *testing.T) {
		root := t.TempDir()
		source := filepath.Join(root, "debug.jar")
		covJavaWriteJar(t, source, []covJavaZipEntry{{name: "plugin.xml", body: []byte("<plugin/>")}})
		if err := extractJdiModel(source, filepath.Join(root, "model.jar")); err == nil {
			t.Fatal("a debug archive without jdimodel.jar must be rejected")
		}
	})
	t.Run("target cannot be written", func(t *testing.T) {
		root := t.TempDir()
		source := filepath.Join(root, "debug.jar")
		covJavaWriteJar(t, source, []covJavaZipEntry{{name: "jdimodel.jar", body: []byte("model")}})
		target := filepath.Join(root, "missing", "model.jar")
		if err := extractJdiModel(source, target); err == nil {
			t.Fatal("an unwritable target must be returned to the caller")
		}
	})
}

func TestCovJavaCompileLoopbackValidatesJDTInputsBeforeStartingJava(t *testing.T) {
	tests := []struct {
		name         string
		compiler     bool
		model        bool
		modelContent []byte
	}{
		{name: "neither jar"},
		{name: "compiler only", compiler: true},
		{name: "model only", model: true, modelContent: []byte("model")},
		{name: "invalid model", compiler: true, model: true, modelContent: []byte("not a zip")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			home := t.TempDir()
			plugins := filepath.Join(home, "plugins")
			if err := os.MkdirAll(plugins, 0o755); err != nil {
				t.Fatal(err)
			}
			if test.compiler {
				if err := os.WriteFile(filepath.Join(plugins, "org.eclipse.jdt.core.compiler.batch_1.jar"), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if test.model {
				if err := os.WriteFile(filepath.Join(plugins, "org.eclipse.jdt.debug_1.jar"), test.modelContent, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			// This binary is deliberately absent: every case must fail before process launch.
			if _, err := compileLoopbackClasses(home, filepath.Join(home, "no-java")); err == nil {
				t.Fatal("invalid JDT LS inputs must not reach the Java compiler")
			}
		})
	}
}

func TestCovJavaLoopbackBundleReusesAnExistingRegularFile(t *testing.T) {
	home := t.TempDir()
	bundles := filepath.Join(home, "bundles")
	if err := os.MkdirAll(bundles, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(bundles, loopbackBundleName)
	if err := os.WriteFile(target, []byte("already prepared"), 0o600); err != nil {
		t.Fatal(err)
	}
	previous := compileLoopback
	t.Cleanup(func() { compileLoopback = previous })
	compileLoopback = func(string, string) (loopbackClasses, error) {
		t.Fatal("the compiler must not run for an existing bundle")
		return loopbackClasses{}, nil
	}
	path, err := loopbackDebugBundle(home, "unused")
	if err != nil || path != target {
		t.Fatalf("path = %q, err = %v", path, err)
	}
	content, err := os.ReadFile(target)
	if err != nil || string(content) != "already prepared" {
		t.Fatalf("existing bundle changed: %q, %v", content, err)
	}
}

func TestCovJavaLoopbackBundleReportsFilesystemFailures(t *testing.T) {
	t.Run("missing bundles directory", func(t *testing.T) {
		fakeLoopbackCompiler(t)
		if _, err := loopbackDebugBundle(t.TempDir(), "unused"); err == nil || !strings.Contains(err.Error(), "could not prepare") {
			t.Fatalf("missing parent error = %v", err)
		}
	})
	t.Run("target is a directory", func(t *testing.T) {
		fakeLoopbackCompiler(t)
		home := t.TempDir()
		bundles := filepath.Join(home, "bundles")
		if err := os.MkdirAll(filepath.Join(bundles, loopbackBundleName), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(bundles, debugPluginName), fakeDebugPlugin(t), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := loopbackDebugBundle(home, "unused"); err == nil || !strings.Contains(err.Error(), "could not prepare") {
			t.Fatalf("rename error = %v", err)
		}
		left, err := filepath.Glob(filepath.Join(bundles, ".loopback-*"))
		if err != nil {
			t.Fatal(err)
		}
		if len(left) != 0 {
			t.Fatalf("temporary bundle left behind: %v", left)
		}
	})
}

func TestCovJavaWriteLoopbackPluginValidatesClassReferences(t *testing.T) {
	validServer := append(utf8Constant("java/net/ServerSocket"), utf8Constant("Ljava/net/ServerSocket;")...)
	validLauncher := []byte("(L" + jdiListener + ";)V")
	tests := []struct {
		name     string
		server   []byte
		launcher []byte
		wantErr  string
	}{
		{name: "socket references missing", server: []byte("class"), launcher: validLauncher, wantErr: "socket references instead of 4"},
		{name: "launcher reference missing", server: validServer, launcher: []byte("class"), wantErr: "launcher does not use the JDI listener"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			source := filepath.Join(root, "debug.jar")
			if err := os.WriteFile(source, covJavaLoopbackPlugin(t, test.server, test.launcher), 0o600); err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			err := writeLoopbackPlugin(&output, source, loopbackClasses{serverSocket: []byte("socket"), jdiConnector: []byte("connector")})
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("error = %v, want text %q", err, test.wantErr)
			}
		})
	}
}

func TestCovJavaLoopbackSocketAndSignatureHelpers(t *testing.T) {
	plain := utf8Constant("java/net/ServerSocket")
	descriptor := utf8Constant("Ljava/net/ServerSocket;")
	similar := utf8Constant("java/net/ServerSocketFactory")
	class := append(append(append([]byte{}, plain...), descriptor...), similar...)
	rewritten, count := useLoopbackSocket(class)
	if count != 2 {
		t.Fatalf("rewritten references = %d, want 2", count)
	}
	if bytes.Contains(rewritten, plain) || bytes.Contains(rewritten, descriptor) {
		t.Fatal("the original socket constants must be replaced")
	}
	if !bytes.Contains(rewritten, utf8Constant(debugServerPackage+"LoopbackServerSocket")) ||
		!bytes.Contains(rewritten, utf8Constant("L"+debugServerPackage+"LoopbackServerSocket;")) {
		t.Fatal("both the class and descriptor constants must use the loopback socket")
	}
	if !bytes.Contains(rewritten, similar) {
		t.Fatal("a similarly named socket factory must not be rewritten")
	}
	unchanged, count := useLoopbackSocket([]byte("no constants"))
	if count != 0 || string(unchanged) != "no constants" {
		t.Fatalf("class without socket constants changed: %q, %d", unchanged, count)
	}
	for name, want := range map[string]bool{
		"META-INF/MSFTSIG.SF":     true,
		"META-INF/MSFTSIG.RSA":    true,
		"META-INF/MSFTSIG.DSA":    false,
		"META-INF/MSFTSIG.SF.txt": false,
		"other/MSFTSIG.SF":        false,
		"meta-inf/MSFTSIG.SF":     false,
	} {
		if got := isJarSignature(name); got != want {
			t.Errorf("isJarSignature(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestCovJavaWriteZipEntryRejectsOversizedNames(t *testing.T) {
	writer := zip.NewWriter(&bytes.Buffer{})
	if err := writeZipEntry(writer, strings.Repeat("a", 1<<16), nil); err == nil {
		t.Fatal("an oversized ZIP entry name must be returned as an error")
	}
}
