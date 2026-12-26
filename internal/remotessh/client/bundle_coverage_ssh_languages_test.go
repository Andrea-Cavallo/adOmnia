package client

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSSHLanguagesHelperManifestRoundTripVerifiesEveryRead(t *testing.T) {
	dir := t.TempDir()
	contents := map[string]string{"amd64": "amd64 helper", "arm64": "arm64 helper"}
	for arch, content := range contents {
		path := filepath.Join(dir, "linux-"+arch, "adomnia-remote")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := WriteManifest(dir, "1.2.3"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ADOMNIA_REMOTE_HELPERS", dir)
	if got := DefaultHelpers().Dir; got != dir {
		t.Fatalf("DefaultHelpers dir = %q", got)
	}

	helpers := Helpers{Dir: dir}
	for arch, content := range contents {
		bundle, err := helpers.For(arch)
		if err != nil {
			t.Fatal(err)
		}
		if bundle.Version != "1.2.3" || bundle.Arch != arch || !strings.HasPrefix(bundle.InstallDir(), ".adomnia-server/1.2.3-") {
			t.Errorf("bundle = %+v", bundle)
		}
		data, err := bundle.ReadFile()
		if err != nil || string(data) != content {
			t.Errorf("ReadFile(%s) = %q, %v", arch, data, err)
		}
		sum, size, err := FileDigest(bundle.Path)
		if err != nil || sum != bundle.SHA256 || size != bundle.Size {
			t.Errorf("FileDigest(%s) = %q, %d, %v; bundle = %+v", arch, sum, size, err, bundle)
		}
	}

	am64Path := filepath.Join(dir, "linux-amd64", "adomnia-remote")
	if err := os.WriteFile(am64Path, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := helpers.For("amd64")
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != CodeInstall {
		t.Fatalf("tampered helper = %v", err)
	}
	if _, err := helpers.For("mips"); !errors.As(err, &apiErr) || apiErr.Code != CodeInstall {
		t.Fatalf("missing architecture = %v", err)
	}
}
