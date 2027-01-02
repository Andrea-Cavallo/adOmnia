package toolmanifest

import (
	"runtime"
	"strings"
	"testing"
)

func TestCovToolmanifestDownloadCommands(t *testing.T) {
	zipDownload := Download{
		Directory: "C:/tools/demo 1.0", Archive: "demo.ZIP", URL: "https://example.invalid/demo.zip",
		SHA256: "abc123", Report: "it's ok", Executables: []string{"bin/demo"},
	}
	executable, arguments := zipDownload.Command()
	if runtime.GOOS == "windows" {
		if executable != "powershell.exe" || len(arguments) != 4 || arguments[0] != "-NoProfile" || arguments[2] != "-Command" || !strings.Contains(arguments[3], "Expand-Archive") {
			t.Fatalf("windows command = %q %v", executable, arguments)
		}
	} else {
		if executable != "sh" || len(arguments) != 2 || !strings.Contains(arguments[1], "unzip -oq") {
			t.Fatalf("posix command = %q %v", executable, arguments)
		}
	}

	tarDownload := Download{
		Directory: "C:/tools/demo", Archive: "demo.tar.gz", URL: "https://example.invalid/demo.tar.gz",
		SHA256: "def", Report: "ok",
	}
	if tarDownload.zip() {
		t.Fatal("tar.gz must not be detected as zip")
	}
	ps := tarDownload.powershell()
	if !strings.Contains(ps, "tar -xzf") || !strings.Contains(ps, "Invoke-WebRequest") || !strings.Contains(ps, "SHA-256 mismatch") {
		t.Fatalf("powershell tar script = %s", ps)
	}
	posix := tarDownload.posix(runtime.GOOS)
	if !strings.Contains(posix, "tar -xzf") || !strings.Contains(posix, "sha256sum") && !strings.Contains(posix, "shasum") {
		t.Fatalf("posix tar script = %s", posix)
	}

	binaryDownload := Download{
		Directory: "C:/tools/bin", Archive: "demo.exe", Binary: true, URL: "https://example.invalid/demo.exe",
		SHA256: "ghi", Report: "done",
	}
	ps = binaryDownload.powershell()
	if !strings.Contains(ps, "New-Item -ItemType Directory") || !strings.Contains(ps, "$e 'demo.exe'") && !strings.Contains(ps, "'demo.exe'") {
		t.Fatalf("powershell binary script = %s", ps)
	}
	posix = binaryDownload.posix(runtime.GOOS)
	if !strings.Contains(posix, `"$x/demo.exe"`) || !strings.Contains(posix, `mv "$x" "$d/extract"`) || strings.Contains(posix, "tar -xzf") {
		t.Fatalf("posix binary script = %s", posix)
	}

	// Quoting escapes apostrophes in directories, URLs and reports.
	quoted := Download{Directory: "it's", URL: "https://x/it's", Report: "o'k", Archive: "a.tar.gz", SHA256: "s"}.powershell()
	if !strings.Contains(quoted, "'it''s'") || !strings.Contains(quoted, "o''k") {
		t.Fatalf("powershell quoting = %s", quoted)
	}
	quotedPosix := Download{Directory: "it's", URL: "https://x/it's", Report: "o'k", Archive: "a.zip", SHA256: "s"}.posix(runtime.GOOS)
	if !strings.Contains(quotedPosix, `'it'\''s'`) {
		t.Fatalf("posix quoting = %s", quotedPosix)
	}
}

func TestDownloadRunsTheScriptOnlyAfterTheChecksum(t *testing.T) {
	for goos, test := range map[string]struct{ executable, archive, check, run string }{
		"linux":   {"sh", "install.sh", "sha256sum -c -", `; sh "$d/extract/install.sh" '--root' 'it'\''s here'`},
		"darwin":  {"sh", "install.sh", "shasum -a 256 -c -", `; sh "$d/extract/install.sh" '--root' 'it'\''s here'`},
		"windows": {"powershell.exe", "install.ps1", "SHA-256 mismatch", `-File $s '--root' 'it''s here'; exit $LASTEXITCODE`},
	} {
		download := Download{Directory: "tools", Archive: test.archive, Binary: true, SHA256: "abc", Run: []string{"--root", "it's here"}}
		executable, arguments := download.CommandFor(goos)
		script := arguments[len(arguments)-1]
		check, run := strings.Index(script, test.check), strings.Index(script, test.run)
		if executable != test.executable || check < 0 || run < check || !strings.HasSuffix(script, test.run) {
			t.Errorf("%s = %s %s", goos, executable, script)
		}
		if strings.Contains(script, ReportFile) {
			t.Errorf("%s writes a report nobody asked for: %s", goos, script)
		}
	}
}
