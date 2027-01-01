package java

import (
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

func TestCovJavaValidClassNameBoundaries(t *testing.T) {
	for _, name := range []string{"a.App", "a._B$", "_.$", "a1.B2"} {
		if !ValidClassName(name) {
			t.Errorf("ValidClassName(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"", ".a", "a.", "a..B", "1a.App", "a.1B", "a-b", "a b", strings.Repeat("a", maxClassNameBytes+1)} {
		if ValidClassName(name) {
			t.Errorf("ValidClassName(%q) = true, want false", name)
		}
	}
}

func TestCovJavaMainOptionsValidationBoundaries(t *testing.T) {
	tooMany := MainOptions{MainClass: "a.App", VMOptions: make([]string, maxMainArguments+1)}
	if err := tooMany.validate(); err == nil {
		t.Fatal("more than the maximum VM options must be rejected")
	}
	atLimit := MainOptions{MainClass: "a.App", VMOptions: make([]string, maxMainArguments)}
	for index := range atLimit.VMOptions {
		atLimit.VMOptions[index] = "-D"
	}
	if err := atLimit.validate(); err != nil {
		t.Fatalf("the VM option limit itself must be accepted: %v", err)
	}
	if err := (MainOptions{MainClass: "a.App", VMOptions: []string{"-Dkey=value\x00"}}).validate(); err == nil {
		t.Fatal("a NUL in a VM option must be rejected")
	}
}

func TestCovJavaLegacyLevelRepairRequiresAProject(t *testing.T) {
	diagnostics := []lsp.Diagnostic{{Message: "Compiling for Java version '1.6' is no longer supported. Minimal supported version is '1.8'"}}
	if _, ok := legacyLevelRepair("", diagnostics); ok {
		t.Fatal("a diagnostic without a project URI must not produce a repair")
	}
	if got := projectFolderOf(""); got != "" {
		t.Fatalf("projectFolderOf(empty) = %q", got)
	}
	if got := pathFromFileURI("not a file URI"); got != "" {
		t.Fatalf("invalid file URI path = %q", got)
	}
}
