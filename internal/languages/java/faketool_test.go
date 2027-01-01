package java

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/idetest"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/sdk"
)

// The test binary doubles as a fake JDK or Maven tool: with fakeToolEnv set it prints fakeOutputEnv,
// writes fakePomEnv into ./pom.xml when present and exits with fakeExitEnv.
const (
	fakeToolEnv   = "ADOMNIA_JAVA_FAKE_TOOL"
	fakeOutputEnv = "ADOMNIA_JAVA_FAKE_OUTPUT"
	fakePomEnv    = "ADOMNIA_JAVA_FAKE_POM"
	fakeExitEnv   = "ADOMNIA_JAVA_FAKE_EXIT"
	// fakePomSizeEnv writes a pom.xml of that many bytes: Linux caps one environment string at 128 KiB.
	fakePomSizeEnv = "ADOMNIA_JAVA_FAKE_POM_SIZE"
)

func TestMain(m *testing.M) {
	if os.Getenv(fakeToolEnv) == "1" {
		os.Exit(runFakeTool())
	}
	idetest.Main(m)
}

func runFakeTool() int {
	fmt.Print(os.Getenv(fakeOutputEnv))
	if pom := os.Getenv(fakePomEnv); pom != "" {
		if err := os.WriteFile("pom.xml", []byte(pom), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 3
		}
	}
	if size, err := strconv.Atoi(os.Getenv(fakePomSizeEnv)); err == nil && size > 0 {
		if err := os.WriteFile("pom.xml", bytes.Repeat([]byte("x"), size), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 3
		}
	}
	code, err := strconv.Atoi(os.Getenv(fakeExitEnv))
	if err != nil {
		return 0
	}
	return code
}

// installFakeTool copies the test binary into dir under the executable name of tool.
func installFakeTool(t *testing.T, dir, tool string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, sdk.ExecutableName(tool))
	if os.Link(self, target) == nil {
		return
	}
	if err := copyExecutable(self, target); err != nil {
		t.Fatal(err)
	}
}

func copyExecutable(source, target string) (err error) {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }() // read-only handle
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
	}()
	_, err = io.Copy(out, in)
	return err
}

func TestJVMToolsRunTheJDKCommands(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, "bin")
	installFakeTool(t, bin, "jcmd")
	installFakeTool(t, bin, "jstat")
	t.Setenv(fakeToolEnv, "1")
	t.Setenv(fakeExitEnv, "0")

	t.Setenv(fakeOutputEnv, "9020 com.acme.App --port=1\n77 jdk.jcmd/sun.tools.jcmd.JCmd -l\n")
	processes, err := ListJVMs(home)
	if err != nil || len(processes) != 1 || processes[0].MainClass != "com.acme.App" {
		t.Fatalf("processes = %+v err = %v", processes, err)
	}

	t.Setenv(fakeOutputEnv, "Timestamp S0C S1C S0U S1U EC EU OC OU MC MU CCSC CCSU YGC YGCT FGC FGCT CGC CGCT GCT\n"+
		"5.0 1 1 0 1 8 4 20 10 5 4 1 1 3 0.1 1 0.2 0 0 0.3\n")
	sample, err := SampleJVM(home, 9020)
	if err != nil || sample.OldUsedKB != 10 || sample.YoungGCs != 3 {
		t.Fatalf("sample = %+v err = %v", sample, err)
	}
	if _, err := SampleJVM(home, 0); err == nil {
		t.Fatal("an invalid pid must be rejected")
	}

	t.Setenv(fakeOutputEnv, "Started recording 1")
	name, file, err := StartJFR(home, 9020)
	if err != nil || name != "adomnia-9020" || !strings.HasSuffix(file, ".jfr") {
		t.Fatalf("recording = %q %q err = %v", name, file, err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(file)) }) // temporary folder of this recording
	if err := StopJFR(home, 9020, name); err != nil {
		t.Fatal(err)
	}

	t.Setenv(fakeOutputEnv, "Could not attach")
	t.Setenv(fakeExitEnv, "1")
	if _, err := ListJVMs(home); err == nil || !strings.Contains(err.Error(), "Could not attach") {
		t.Fatalf("a failing jcmd must report its output: %v", err)
	}
	if _, _, err := StartJFR(home, 9020); err == nil {
		t.Fatal("a failing JFR.start must be reported")
	}
}

func TestJDKToolExplainsAMissingTool(t *testing.T) {
	previous := lookPath
	lookPath = func(string) (string, error) { return "", errors.New("not found") }
	t.Cleanup(func() { lookPath = previous })
	if _, err := jdkTool(t.TempDir(), "jcmd"); err == nil || !strings.Contains(err.Error(), "JDK") {
		t.Fatalf("err = %v", err)
	}
	lookPath = func(name string) (string, error) { return "/opt/jdk/bin/" + name, nil }
	if got, err := jdkTool(t.TempDir(), "jstat"); err != nil || got != "/opt/jdk/bin/jstat" {
		t.Fatalf("PATH fallback = %q %v", got, err)
	}
}

const quarkusPom = `<project>
  <groupId>com.acme</groupId><artifactId>app</artifactId><version>1</version>
  <dependencies>
    <dependency><groupId>io.quarkus</groupId><artifactId>quarkus-rest</artifactId></dependency>
  </dependencies>
</project>`

func TestPreviewQuarkusExtensionValidatesItsInputs(t *testing.T) {
	ctx := context.Background()
	for _, extension := range []string{"", "a b", "-x", strings.Repeat("a", 257)} {
		if _, err := PreviewQuarkusExtension(ctx, quarkusPom, extension, nil); err == nil {
			t.Errorf("extension %q must be rejected", extension)
		}
	}
	if _, err := PreviewQuarkusExtension(ctx, "<project/>", "rest", nil); err == nil {
		t.Fatal("a pom without Quarkus must be rejected")
	}
	if _, err := PreviewQuarkusExtension(ctx, "io.quarkus <project><dependencies><dependency>", "rest", nil); err == nil {
		t.Fatal("a malformed pom must be rejected")
	}
}

func TestPreviewQuarkusExtensionRunsMavenOnACopy(t *testing.T) {
	bin := t.TempDir()
	installFakeTool(t, bin, "mvn")
	t.Setenv("PATH", bin)
	updated := strings.Replace(quarkusPom, "</dependencies>", "<dependency><groupId>io.quarkus</groupId><artifactId>quarkus-kafka-client</artifactId></dependency></dependencies>", 1)
	env := []string{fakeToolEnv + "=1", fakePomEnv + "=" + updated, fakeExitEnv + "=0"}
	got, err := PreviewQuarkusExtension(context.Background(), quarkusPom, "kafka-client", env)
	if err != nil || got != updated {
		t.Fatalf("preview = %q err = %v", got, err)
	}

	failing := []string{fakeToolEnv + "=1", fakeOutputEnv + "=[ERROR] unknown extension", fakeExitEnv + "=1"}
	if _, err := PreviewQuarkusExtension(context.Background(), quarkusPom, "nope", failing); err == nil || !strings.Contains(err.Error(), "unknown extension") {
		t.Fatalf("a failing Maven must report its output: %v", err)
	}

	broken := []string{fakeToolEnv + "=1", fakePomEnv + "=<project><dependencies><dependency>", fakeExitEnv + "=0"}
	if _, err := PreviewQuarkusExtension(context.Background(), quarkusPom, "rest", broken); err == nil {
		t.Fatal("a broken Maven output must be rejected")
	}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := PreviewQuarkusExtension(cancelled, quarkusPom, "rest", env); err == nil {
		t.Fatal("a cancelled preview must fail")
	}
}
