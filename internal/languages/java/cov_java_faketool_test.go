package java

import (
	"strconv"
	"strings"
	"testing"
)

func TestCovJavaPreviewQuarkusExtensionTruncatesLongMavenErrors(t *testing.T) {
	bin := t.TempDir()
	installFakeTool(t, bin, "mvn")
	t.Setenv("PATH", bin)
	output := strings.Repeat("x", 2500) + "TAIL-MARKER"
	environment := []string{fakeToolEnv + "=1", fakeOutputEnv + "=" + output, fakeExitEnv + "=1"}
	_, err := PreviewQuarkusExtension(t.Context(), quarkusPom, "rest", environment)
	if err == nil {
		t.Fatal("a failing fake Maven must return an error")
	}
	message := err.Error()
	if !strings.Contains(message, "TAIL-MARKER") {
		t.Fatalf("the error lost the output tail: %q", message)
	}
	if strings.Contains(message, strings.Repeat("x", 2000)) {
		t.Fatal("the Maven error output was not truncated to its tail")
	}
}

func TestCovJavaPreviewQuarkusExtensionRejectsOversizedMavenOutput(t *testing.T) {
	bin := t.TempDir()
	installFakeTool(t, bin, "mvn")
	t.Setenv("PATH", bin)
	environment := []string{
		fakeToolEnv + "=1",
		fakePomSizeEnv + "=" + strconv.Itoa(maxManifestBytes+1),
		fakeExitEnv + "=0",
	}
	if _, err := PreviewQuarkusExtension(t.Context(), quarkusPom, "rest", environment); err == nil || !strings.Contains(err.Error(), "invalid Maven output") {
		t.Fatalf("oversized Maven output error = %v", err)
	}
}
