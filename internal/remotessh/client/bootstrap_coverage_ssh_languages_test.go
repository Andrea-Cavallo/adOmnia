package client

import (
	"errors"
	"strings"
	"testing"
)

func TestSSHLanguagesHelperVersionScriptCoversEachSupportedArchitecture(t *testing.T) {
	script := helperVersionScript(map[string]string{
		"arm64": ".adomnia-server/arm",
		"amd64": ".adomnia-server/amd",
		"mips":  "ignored",
	})
	amd := strings.Index(script, "x86_64|amd64")
	arm := strings.Index(script, "aarch64|arm64")
	if amd < 0 || arm < 0 || amd > arm {
		t.Fatalf("architecture branches are missing or unsorted: %s", script)
	}
	for _, want := range []string{"$HOME/.adomnia-server/amd/adomnia-remote", "$HOME/.adomnia-server/arm/adomnia-remote", "--version"} {
		if !strings.Contains(script, want) {
			t.Errorf("script does not contain %q: %s", want, script)
		}
	}
	if strings.Contains(script, "ignored") {
		t.Fatalf("unsupported architecture reached the script: %s", script)
	}
}

func TestSSHLanguagesProbeFieldsAndInstallScriptContracts(t *testing.T) {
	output := " os=Linux \nversion=adomnia-remote 1 protocol 1\nhome=/home/dev\n"
	if got := fieldOf(output, "version"); got != "adomnia-remote 1 protocol 1" {
		t.Fatalf("version field = %q", got)
	}
	if got := fieldOf(output, "missing"); got != "" {
		t.Fatalf("missing field = %q", got)
	}

	bundle := Bundle{Version: "1.2.3", SHA256: strings.Repeat("a", 64)}
	script := installScript(bundle)
	for _, want := range []string{"sha256sum", "chmod 700", `ln "$t" "$f"`, "exit 12", "exit 14"} {
		if !strings.Contains(script, want) {
			t.Errorf("install script does not contain %q", want)
		}
	}
	for _, forbidden := range []string{"sudo ", "curl ", "wget "} {
		if strings.Contains(script, forbidden) {
			t.Errorf("install script contains %q", forbidden)
		}
	}
	if got, want := HelperPath(Platform{Home: "/home/dev"}, bundle), "/home/dev/"+bundle.InstallDir()+"/adomnia-remote"; got != want {
		t.Fatalf("HelperPath = %q, want %q", got, want)
	}
}

func TestSSHLanguagesInstallRefusesChangedBytesBeforeStartingSSH(t *testing.T) {
	transport := &Transport{}
	bundle := Bundle{SHA256: strings.Repeat("0", 64)}
	bundle.readFile = func() ([]byte, error) { return nil, errors.New("read failed") }
	var apiErr *Error
	if err := transport.Install(t.Context(), Profile{}, bundle); !errors.As(err, &apiErr) || apiErr.Code != CodeInstall || !strings.Contains(apiErr.Detail, "read failed") {
		t.Fatalf("read failure = %v", err)
	}

	bundle.readFile = func() ([]byte, error) { return []byte("tampered"), nil }
	err := transport.Install(t.Context(), Profile{}, bundle)
	if !errors.As(err, &apiErr) || apiErr.Code != CodeInstall || !strings.Contains(apiErr.Message, "not sent") {
		t.Fatalf("digest mismatch = %v", err)
	}
}

func TestSSHLanguagesRemoveHelperDirRejectsUnsafeNamesBeforeSSH(t *testing.T) {
	transport := &Transport{}
	removed, err := transport.RemoveHelperDir(t.Context(), Profile{}, "../outside")
	var apiErr *Error
	if removed || !errors.As(err, &apiErr) || apiErr.Code != CodeInstall {
		t.Fatalf("unsafe removal = %v, %v", removed, err)
	}
}
