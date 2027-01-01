package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestIsCLICommand(t *testing.T) {
	cases := map[string]struct {
		args []string
		want bool
	}{
		"desktop":         {[]string{"adomnia.exe"}, false},
		"project folder":  {[]string{"adomnia.exe", `C:\work\api`}, false},
		"mcp":             {[]string{"adomnia.exe", "mcp"}, true},
		"run":             {[]string{"adomnia.exe", "run", "dir"}, true},
		"stress":          {[]string{"adomnia.exe", "stress", "plan.json"}, true},
		"lint":            {[]string{"adomnia.exe", "lint"}, true},
		"openapi":         {[]string{"adomnia.exe", "openapi", "check", "dir"}, true},
		"version":         {[]string{"adomnia.exe", "version"}, true},
		"version flag":    {[]string{"adomnia.exe", "--version"}, true},
		"help":            {[]string{"adomnia.exe", "help"}, true},
		"help flag":       {[]string{"adomnia.exe", "-h"}, true},
		"install command": {[]string{"adomnia.exe", "install-cli"}, true},
		"install in WSL":  {[]string{"adomnia.exe", "install-wsl-cli"}, true},
		"update hand-off": {[]string{"adomnia.exe", "--adomnia-update-helper", "x"}, false},
	}
	for name, tc := range cases {
		if got := isCLICommand(tc.args); got != tc.want {
			t.Errorf("%s: isCLICommand(%v) = %v, want %v", name, tc.args, got, tc.want)
		}
	}
}

// The desktop executable answers version and help itself and routes the rest to
// adomniacli, so the WSL/Git Bash launcher exposes the same commands as cmd/adomnia.
func TestRunCLIVersionAndHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"version"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("version code = %d, stderr %q", code, stderr.String())
	}
	if got := stdout.String(); got != "adOmnia "+Version+"\n" {
		t.Errorf("version output = %q", got)
	}
	stdout.Reset()
	if code := runCLI([]string{"--help"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("help code = %d, stderr %q", code, stderr.String())
	}
	for _, want := range []string{"adomnia run", "adomnia openapi check", "adomnia mcp", "adomnia <folder>", "adomnia <file>", "adomnia install-wsl-cli"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("help output lost %q: %q", want, stdout.String())
		}
	}
}

func TestRunCLIRoutesLint(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runCLI([]string{"lint"}, strings.NewReader(""), &stdout, &stderr); code != 2 {
		t.Fatalf("lint without a target code = %d", code)
	}
	if !strings.Contains(stderr.String(), "usage: adomnia lint") {
		t.Errorf("lint stderr = %q", stderr.String())
	}
}
