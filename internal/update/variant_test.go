package update

import "testing"

func TestSelectAsset_KeepsEachLinuxVariantOnItsOwnPackage(t *testing.T) {
	assets := []Asset{
		{Name: "gtk4", OS: LinuxGTK4OS, Arch: "amd64"},
		{Name: "gtk3", OS: "linux", Arch: "amd64"},
		{Name: "win", OS: "windows", Arch: "amd64"},
		{Name: "mac", OS: "darwin", Arch: "universal"},
	}
	cases := []struct{ goos, goarch, want string }{
		{"linux", "amd64", "gtk3"},
		{LinuxGTK4OS, "amd64", "gtk4"},
		{"windows", "amd64", "win"},
		{"darwin", "arm64", "mac"},
		{"linux", "arm64", ""},
	}
	for _, c := range cases {
		if got := selectAsset(assets, c.goos, c.goarch).Name; got != c.want {
			t.Errorf("selectAsset(%s/%s) = %q, want %q", c.goos, c.goarch, got, c.want)
		}
	}
}

func TestSelectAsset_GTK4ClientIgnoresAnOlderManifest(t *testing.T) {
	older := []Asset{{Name: "gtk3", OS: "linux", Arch: "amd64"}}
	if got := selectAsset(older, LinuxGTK4OS, "amd64"); got.Name != "" {
		t.Fatalf("a GTK4 build must not take the GTK3 package, got %q", got.Name)
	}
}
