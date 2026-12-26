package java

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// fakeLoopbackCompiler stands for the compiler of JDT LS, which the fake homes do not have.
func fakeLoopbackCompiler(t *testing.T) {
	t.Helper()
	previous := compileLoopback
	t.Cleanup(func() { compileLoopback = previous })
	compileLoopback = func(string, string) (loopbackClasses, error) {
		return loopbackClasses{[]byte("socket"), []byte("connector")}, nil
	}
}

func TestLoopbackDebugBundleNeedsTheCompiler(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, "bundles", debugPluginName), string(fakeDebugPlugin(t)))
	if path, err := loopbackDebugBundle(home, "java"); err == nil {
		t.Fatalf("without the loopback classes the debugger must not start: %q", path)
	}
}

func TestLoopbackDebugBundleReplacesTheServerSocket(t *testing.T) {
	fakeLoopbackCompiler(t)
	home := t.TempDir()
	bundles := filepath.Join(home, "bundles")
	if err := os.MkdirAll(bundles, 0o755); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(bundles, debugPluginName)
	if err := os.WriteFile(original, fakeDebugPlugin(t), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 { // made once, then reused
		path, err := loopbackDebugBundle(home, "java")
		if err != nil || path == original {
			t.Fatalf("bundle = %q, %v", path, err)
		}
	}
	if debugBundle(home) != original {
		t.Fatal("the copy must not be taken for the downloaded plugin")
	}
	copied, err := zip.OpenReader(filepath.Join(bundles, loopbackBundleName))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = copied.Close() }()
	entries := map[string][]byte{}
	for _, file := range copied.File {
		entries[file.Name] = readZipEntry(file)
	}
	for _, name := range []string{"JavaDebugServer.class", "JavaDebugServer$1.class"} {
		if class := entries[debugServerPackage+name]; bytes.Contains(class, []byte("java/net/ServerSocket")) || bytes.Count(class, []byte("LoopbackServerSocket")) != 2 {
			t.Fatalf("%s = %q", name, class)
		}
	}
	if len(jdiListener) != len(loopbackListener) {
		t.Fatal("the sizes in the class file would no longer be right")
	}
	if launcher := string(entries[debugServerPackage+"AdvancedLaunchingConnector.class"]); launcher != "(L"+loopbackListener+";)V" {
		t.Fatalf("launcher = %q", launcher)
	}
	if len(entries) != 7 || string(entries[debugServerPackage+"LoopbackServerSocket.class"]) != "socket" || string(entries[loopbackListener+".class"]) != "connector" {
		t.Fatalf("entries = %d", len(entries))
	}
}

func TestLoopbackDebugBundleRefusesAnUnknownPlugin(t *testing.T) {
	fakeLoopbackCompiler(t)
	home := t.TempDir()
	write(t, filepath.Join(home, "bundles", debugPluginName), "x")
	if path, err := loopbackDebugBundle(home, "java"); err == nil {
		t.Fatalf("a plugin that cannot be limited must not be used: %q", path)
	}
	if left, _ := filepath.Glob(filepath.Join(home, "bundles", "*loopback*")); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

// TestLoopbackPluginLoads runs only with ADOMNIA_JAVA_DEBUG_HOME, a JDT LS folder with bundles/<the real plugin>.
func TestLoopbackPluginLoads(t *testing.T) {
	home := os.Getenv("ADOMNIA_JAVA_DEBUG_HOME")
	if home == "" {
		t.Skip("set ADOMNIA_JAVA_DEBUG_HOME to a folder with the downloaded debug plugin")
	}
	if _, err := loopbackDebugBundle(home, "java"); err != nil {
		t.Fatal(err)
	}
}

// fakeDebugPlugin is a signed jar whose two server classes name the socket and the type of the field.
func fakeDebugPlugin(t *testing.T) []byte {
	t.Helper()
	class := []byte("\xca\xfe\x01\x00\x15java/net/ServerSocket\x01\x00\x17Ljava/net/ServerSocket;")
	var jar bytes.Buffer
	writer := zip.NewWriter(&jar)
	for name, content := range map[string][]byte{
		debugServerPackage + "JavaDebugServer.class": class, debugServerPackage + "JavaDebugServer$1.class": class, debugServerPackage + "AdvancedLaunchingConnector.class": []byte("(L" + jdiListener + ";)V"),
		"plugin.xml":          []byte("<plugin/>"),
		"META-INF/MSFTSIG.SF": nil, "META-INF/MSFTSIG.RSA": nil, "META-INF/MANIFEST.MF": []byte("Bundle-Version: 1"),
	} {
		if err := writeZipEntry(writer, name, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return jar.Bytes()
}
