package lsp

import (
	"path/filepath"
	"testing"
)

func TestFileURIAndBack(t *testing.T) {
	cases := []struct {
		name, path, uri string
	}{
		{"unix", "/home/user/main.go", "file:///home/user/main.go"},
		{"spaces", "/home/user/my app/main.go", "file:///home/user/my%20app/main.go"},
		{"drive", "C:/work/main.go", "file:///C:/work/main.go"},
		{"wsl unc", "//wsl.localhost/Ubuntu-26.04/home/user/main.go", "file://wsl.localhost/Ubuntu-26.04/home/user/main.go"},
		{"unc share root", "//server/share", "file://server/share"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := FileURI(tc.path)
			if got != tc.uri {
				t.Fatalf("FileURI(%q) = %q, want %q", tc.path, got, tc.uri)
			}
			if back := PathFromFileURI(got); back != filepath.FromSlash(tc.path) {
				t.Fatalf("PathFromFileURI(%q) = %q, want %q", got, back, tc.path)
			}
		})
	}
}

func TestFileURIUNCHasAuthority(t *testing.T) {
	// Monaco rejects a file URI whose path starts with "//" and has no authority (issue #354).
	if got := FileURI("//WSL.localhost/Ubuntu/x.go"); got != "file://wsl.localhost/Ubuntu/x.go" {
		t.Fatalf("got %q", got)
	}
}

func TestPathFromFileURIRejectsOtherSchemes(t *testing.T) {
	for _, uri := range []string{"https://example.com/x", "untitled:Untitled-1", "%zz"} {
		if got := PathFromFileURI(uri); got != "" {
			t.Fatalf("PathFromFileURI(%q) = %q, want empty", uri, got)
		}
	}
}
