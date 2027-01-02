package blood

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseToolchains(t *testing.T) {
	list := "  0.0.28\n* 0.0.30 (default)\n  0.1.0\n"
	want := []Toolchain{{Version: "0.0.28"}, {Version: "0.0.30", Active: true, Default: true}, {Version: "0.1.0"}}
	for name, output := range map[string]string{"unix": list, "windows": strings.ReplaceAll(list, "\n", "\r\n")} {
		if got, err := parseToolchains(output); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s = %+v, %v", name, got, err)
		}
	}
	if got, err := parseToolchains("no toolchains installed\n"); err != nil || got == nil || len(got) != 0 {
		t.Errorf("none = %#v, %v", got, err)
	}
	for _, garbage := range []string{"", "\n", "usage: blood", "* 0.0.30\nwarning: odd", "0.0.30", "  0.0.30 (beta)", "  1.2.3; rm -rf x"} {
		if got, err := parseToolchains(garbage); err == nil {
			t.Errorf("%q = %+v, want an error", garbage, got)
		}
	}
}

// scriptedBlood is a blood command that runs body, found on PATH like the real one.
func scriptedBlood(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake command is a shell script")
	}
	binary := filepath.Join(t.TempDir(), "blood")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return binary
}

func TestToolchainsMarksTheVersionOfTheProject(t *testing.T) {
	binary := scriptedBlood(t, `[ "$*" = "toolchain list" ] && printf '  0.0.29\n* 0.0.30 (default)\n'`)
	root := t.TempDir()
	writeProjectFile(t, root, "package.blood", "Package {\n    name: \"shop\"\n    toolchain: \"0.0.29\"\n}\n")
	got, err := Toolchains(t.Context(), binary, root)
	want := []Toolchain{{Version: "0.0.29", Pinned: true}, {Version: "0.0.30", Active: true, Default: true}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("toolchains = %+v, %v", got, err)
	}
}

func TestToolchainsShowsTheErrorOfBlood(t *testing.T) {
	binary := scriptedBlood(t, `echo "blood: toolchain directory '/x' must be a directory, not a symlink"; exit 2`)
	if got, err := Toolchains(t.Context(), binary, t.TempDir()); err == nil || !strings.Contains(err.Error(), "not a symlink") {
		t.Fatalf("toolchains = %+v, %v", got, err)
	}
}

func TestToolchainsCanBeCancelled(t *testing.T) {
	binary := scriptedBlood(t, "sleep 30")
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	started := time.Now()
	if _, err := Toolchains(ctx, binary, t.TempDir()); err == nil {
		t.Fatal("a cancelled command has no list")
	}
	if elapsed := time.Since(started); elapsed > 10*time.Second {
		t.Fatalf("cancelling took %s", elapsed)
	}
}

func TestUsePlanNamesTheManifestItEdits(t *testing.T) {
	root := canon(t, t.TempDir())
	if _, _, err := UsePlan("/bin/blood", root, "0.0.30"); err == nil {
		t.Fatal("without a manifest there is nothing to edit")
	}
	writeProjectFile(t, root, "package.blood", "Package { name: \"shop\" }")
	want := filepath.Join(root, "package.blood")
	plan, manifest, err := UsePlan("/bin/blood", root, "0.0.30")
	if err != nil || manifest != want || !strings.Contains(plan.Note, want) {
		t.Fatalf("plan = %+v, %q, %v", plan, manifest, err)
	}
	if plan.Directory != root || plan.Executable != "/bin/blood" || plan.Command != "blood toolchain use 0.0.30" || strings.Join(plan.Arguments, " ") != "toolchain use 0.0.30" {
		t.Fatalf("plan = %+v", plan)
	}
}

func TestRunningVersionIgnoresTheChoiceOfTheProject(t *testing.T) {
	binary := scriptedBlood(t, `[ "$*" = "--version" ] && [ "$BLOOD_TOOLCHAIN" = local ] && [ "$BLOOD_TOOLCHAIN_AUTO" = 0 ] && echo 'blood 0.0.30 (#1234abcd, store vintage #00aa11bb)'`)
	t.Setenv("BLOOD_TOOLCHAIN", "0.0.28")
	t.Setenv("BLOOD_TOOLCHAIN_AUTO", "1")
	if got, err := RunningVersion(t.Context(), binary); err != nil || got != "0.0.30" {
		t.Fatalf("version = %q, %v", got, err)
	}
	for _, output := range []string{"", "blood", "0.0.30", "blood 0.0.30-dev", "blood v0.0.30 (x)", "blood 0.0.30 (x)\nblood 0.0.31 (x)"} {
		if got, err := parseVersion(output); err == nil {
			t.Errorf("%q = %q, want an error", output, got)
		}
	}
	if got, err := parseVersion("blood 0.0.30 (store vintage #00aa11bb)\r\n"); err != nil || got != "0.0.30" {
		t.Errorf("version = %q, %v", got, err)
	}
}

func TestWithRunningAddsOnlyAVersionTheListLacks(t *testing.T) {
	listed := []Toolchain{{Version: "0.0.30", Active: true, Default: true}}
	if got := WithRunning(listed, "0.0.30", ""); !slices.Equal(got, listed) {
		t.Errorf("a listed version twice: %+v", got)
	}
	if got := WithRunning(nil, "0.0.30", "0.0.30"); !slices.Equal(got, []Toolchain{{Version: "0.0.30", Active: true, Pinned: true}}) {
		t.Errorf("empty list = %+v", got)
	}
	if got := WithRunning(listed, "", ""); !slices.Equal(got, listed) {
		t.Errorf("unknown version = %+v", got)
	}
}

// The confirmation names this file, so it must be the one `blood toolchain use` edits.
func TestProjectPinFindsTheManifestBloodEdits(t *testing.T) {
	const unit = "apps/shop"
	shop := "Package { name: \"shop\", toolchain: \"0.0.28\" }\n"
	for name, test := range map[string]struct {
		files         map[string]string
		manifest, pin string
	}{
		"standalone package": {map[string]string{unit + "/package.blood": shop}, unit + "/package.blood", "0.0.28"},
		"workspace wins over its member": {map[string]string{unit + "/package.blood": shop,
			"workspace.blood": "// the apps\nWorkspace {\n    members: [\n        \"std\",\n        \"apps/*\", // all\n    ]\n    toolchain: \"0.0.30\"\n}\n"}, "workspace.blood", "0.0.30"},
		"exact member, no pin": {map[string]string{unit + "/package.blood": shop, "workspace.blood": "Workspace { members: [\"./apps/shop\"] }"}, "workspace.blood", ""},
		"recursive members":    {map[string]string{unit + "/package.blood": shop, "workspace.blood": "Workspace { members: [\"**\"] }"}, "workspace.blood", ""},
		"one level is not two": {map[string]string{unit + "/package.blood": shop, "workspace.blood": "Workspace { members: [\"*\"] }"}, unit + "/package.blood", "0.0.28"},
		"foreign workspace": {map[string]string{unit + "/package.blood": shop,
			"workspace.blood": "Workspace { members: [\"lib\", // \"apps/shop\"\n] }"}, unit + "/package.blood", "0.0.28"},
		"malformed workspace owns the package": {map[string]string{unit + "/package.blood": shop, "workspace.blood": "Workspace { members: "}, "workspace.blood", ""},
		"source file named workspace":          {map[string]string{unit + "/package.blood": shop, "workspace.blood": "namespace apps\nstruct Workspace { }\n"}, unit + "/package.blood", "0.0.28"},
		"commented pin":                        {map[string]string{unit + "/package.blood": "Package {\n    // toolchain: \"0.0.28\"\n    name: \"a // b\"\n}\n"}, unit + "/package.blood", ""},
	} {
		t.Run(name, func(t *testing.T) {
			root := canon(t, t.TempDir())
			for file, content := range test.files {
				writeProjectFile(t, root, file, content)
			}
			manifest, pin := ProjectPin(filepath.Join(root, filepath.FromSlash(unit)))
			if manifest != filepath.Join(root, filepath.FromSlash(test.manifest)) || pin != test.pin {
				t.Errorf("pin = %q in %s, want %q in %s", pin, manifest, test.pin, test.manifest)
			}
		})
	}
	if manifest, pin := ProjectPin(t.TempDir()); manifest != "" || pin != "" {
		t.Errorf("no manifest = %q %q", manifest, pin)
	}
}
