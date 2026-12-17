package golang

import (
	"runtime"
	"strings"
	"testing"
)

func TestWSLMapping(t *testing.T) {
	for _, host := range []string{"wsl.localhost", "wsl$"} {
		w := WSLTarget{Host: host, Distro: "Ubuntu-26.04", Directory: "/home/user/my app"}
		local := "file://" + host + "/Ubuntu-26.04/home/user/my%20app/%23a%25.go"
		linux := "file:///home/user/my%20app/%23a%25.go"
		if w.mapURI(local, true) != linux || w.mapURI(linux, false) != local {
			t.Fatal(host, w.mapURI(local, true), w.mapURI(linux, false))
		}
		for _, other := range []string{"file://server/share/main.go", "file://wsl$/Debian/test.go", "file:///C:/test.go", "https://example.test/"} {
			if w.mapURI(other, true) != other || w.mapURI(other, false) != other {
				t.Fatal(other)
			}
		}
	}
}
func TestWSLSelection(t *testing.T) {
	for _, root := range []string{"C:/src", "//server/share", "//wsl.localhost.evil/distro/src", "/home/user"} {
		if _, ok := WSLWorkspace(root); ok {
			t.Fatal(root)
		}
	}
	if runtime.GOOS != "windows" {
		return
	}
	w, ok := WSLWorkspace("//WSL.localhost/Ubuntu-26.04/home/user/space $x")
	if !ok || w.Distro != "Ubuntu-26.04" || w.Directory != "/home/user/space $x" {
		t.Fatal(w)
	}
	spec := w.Spec(GoplsInfo{}, GoplsSettings{MemoryLimitMiB: 512})
	args := spec.Arguments
	if args[1] != w.Distro || args[3] != w.Directory || strings.Contains(args[len(args)-1], "$x") || !strings.Contains(args[len(args)-1], "512MiB") || spec.MapURI == nil || spec.Environment != nil {
		t.Fatal(args)
	}
	invalid, _ := WSLWorkspace("//wsl$/--bad/src")
	if info := invalid.Detect(); info.Available || info.Error == "" {
		t.Fatal(info)
	}
}
