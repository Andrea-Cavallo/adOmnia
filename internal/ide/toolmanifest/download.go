package toolmanifest

import (
	"runtime"
	"strings"
)

// Download describes a pinned archive that an installer downloads into directory/extract.
type Download struct {
	Directory string // tools folder of this tool and version
	Archive   string // local file name; ".zip" is unzipped, anything else is a .tar.gz (unless Binary)
	// Binary: the download is the executable itself (no archive); it is kept as extract/<Archive>.
	Binary bool
	URL    string
	SHA256 string
	Report string // install report written after the checksum passed; empty writes none
	// Executables are paths under extract/ made executable on macOS and Linux (zip drops the bit).
	Executables []string
	// Run starts the downloaded script (Binary, .sh or .ps1) with these arguments, after its checksum passed.
	Run []string
}

// Command is the one visible command that downloads the archive, verifies its SHA-256 before
// extracting it, then writes the install report: PowerShell on Windows (tar.exe ships with
// Windows 10 1803+), sh + curl + sha256sum/shasum elsewhere. It never installs anything globally.
func (d Download) Command() (string, []string) { return d.CommandFor(runtime.GOOS) }

// CommandFor is Command for the operating system goos.
func (d Download) CommandFor(goos string) (string, []string) {
	if goos == "windows" {
		return "powershell.exe", []string{"-NoProfile", "-NonInteractive", "-Command", d.powershell()}
	}
	return "sh", []string{"-c", d.posix(goos)}
}

func (d Download) zip() bool { return strings.HasSuffix(strings.ToLower(d.Archive), ".zip") }

func (d Download) powershell() string {
	quote := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "''") + "'" }
	file, extract := "$f=Join-Path $d "+quote(d.Archive)+"; ", "Expand-Archive -Force $f $e; Remove-Item $f; "
	switch {
	case d.Binary:
		file, extract = "New-Item -ItemType Directory -Force -Path $e | Out-Null; $f=Join-Path $e "+quote(d.Archive)+"; ", ""
	case !d.zip():
		extract = "New-Item -ItemType Directory -Force -Path $e | Out-Null; tar -xzf $f -C $e; Remove-Item $f; "
	}
	report, run := "", ""
	if d.Report != "" {
		report = "Set-Content -LiteralPath (Join-Path $d " + quote(ReportFile) + ") -Value " + quote(d.Report)
	}
	if len(d.Run) > 0 {
		// Bypass is scoped to this process: Windows refuses scripts by default.
		run = "; $s=Join-Path $e " + quote(d.Archive) + "; & powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File $s"
		for _, argument := range d.Run {
			run += " " + quote(argument)
		}
		run += "; exit $LASTEXITCODE"
	}
	return "$ErrorActionPreference='Stop'; $d=" + quote(d.Directory) + "; $e=Join-Path $d 'extract'; " + file +
		"Invoke-WebRequest -UseBasicParsing " + quote(d.URL) + " -OutFile $f; " +
		"if ((Get-FileHash $f -Algorithm SHA256).Hash.ToLower() -ne '" + d.SHA256 + "') { Remove-Item $f; throw 'SHA-256 mismatch: the download was discarded' }; " +
		extract +
		report + run
}

func (d Download) posix(goos string) string {
	quote := func(value string) string { return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'" }
	check := "sha256sum -c -"
	if goos == "darwin" {
		check = "shasum -a 256 -c -"
	}
	file := `"$d/` + d.Archive + `"`
	// Everything lands in $x and is moved in place when it is complete: an install that is killed leaves no
	// executable where a tool is looked for.
	extract := `tar -xzf ` + file + ` -C "$x"; rm -f ` + file + "; "
	switch {
	case d.Binary:
		file, extract = `"$x/`+d.Archive+`"`, ""
	case d.zip():
		extract = "unzip -oq " + file + ` -d "$x"; rm -f ` + file + "; "
	}
	var chmod strings.Builder
	for _, executable := range d.Executables {
		chmod.WriteString(`chmod +x "$x/` + executable + `"; `)
	}
	report := ":"
	if d.Report != "" {
		report = "printf '%s' " + quote(d.Report) + ` >"$d/` + ReportFile + `"`
	}
	var run strings.Builder
	if len(d.Run) > 0 {
		run.WriteString(`; sh "$d/extract/` + d.Archive + `"`)
		for _, argument := range d.Run {
			run.WriteString(" " + quote(argument))
		}
	}
	return "set -e; d=" + quote(d.Directory) + `; x="$d/extract.part"; rm -rf "$x"; mkdir -p "$x"; curl -fsSL ` + quote(d.URL) + " -o " + file + "; " +
		"echo '" + d.SHA256 + "  '" + file + " | " + check + "; " +
		extract + chmod.String() + `rm -rf "$d/extract"; mv "$x" "$d/extract"; ` +
		report + run.String()
}
