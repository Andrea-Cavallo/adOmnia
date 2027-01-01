package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCommandIsTheHeadlessCLI(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := command([]string{"help"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("help = %d, %q", code, stderr.String())
	}
	for _, want := range []string{"adomnia run", "adomnia stress", "adomnia install-cli"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("help lost %q", want)
		}
	}
}

func TestReplaceLinkFollowsTheLastHelper(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the helper runs on Linux servers")
	}
	link := filepath.Join(t.TempDir(), "bin", commandName)
	for _, target := range []string{"../1/adomnia-remote", "../2/adomnia-remote", "../2/adomnia-remote"} {
		if err := replaceLink(target, link); err != nil {
			t.Fatal(err)
		}
		if got, err := os.Readlink(link); err != nil || got != target {
			t.Fatalf("link = %q, %v, want %q", got, err, target)
		}
	}
	if entries, _ := os.ReadDir(filepath.Dir(link)); len(entries) != 1 {
		t.Fatalf("left behind: %v", entries)
	}
}
