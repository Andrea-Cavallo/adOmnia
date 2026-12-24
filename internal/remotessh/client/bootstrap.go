package client

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Platform is what the server reported before anything was installed.
type Platform struct {
	OS   string `json:"os"`
	Arch string `json:"arch"` // amd64 or arm64 after normalization
	Home string `json:"home"`
}

const probeScript = `printf 'os=%s\narch=%s\nhome=%s\n' "$(uname -s)" "$(uname -m)" "$HOME"`

// archPattern is the `case` pattern that matches what uname -m prints for one of our architectures.
var archPattern = map[string]string{"amd64": "x86_64|amd64", "arm64": "aarch64|arm64"}

// helperVersionScript extends the platform probe with the version of the helper already installed for
// whatever architecture the server turns out to be. The desktop cannot know the directory in advance —
// it depends on the architecture — so it sends one branch per bundled helper and lets the server pick.
func helperVersionScript(installDirs map[string]string) string {
	var script strings.Builder
	script.WriteString(probeScript + "\ncase \"$(uname -m)\" in\n")
	for _, arch := range slices.Sorted(maps.Keys(installDirs)) {
		if pattern, ok := archPattern[arch]; ok {
			script.WriteString(pattern + `) f="$HOME/` + installDirs[arch] + `/adomnia-remote" ;;` + "\n")
		}
	}
	script.WriteString("*) f='' ;;\nesac\n" +
		`[ -n "$f" ] && [ -x "$f" ] && printf 'version=%s\n' "$("$f" --version 2>/dev/null)" || true`)
	return script.String()
}

// DetectPlatform is also the authentication check: it is the first command that needs a login.
func (t *Transport) DetectPlatform(ctx context.Context, p Profile) (Platform, error) {
	platform, _, err := t.Probe(ctx, p, nil)
	return platform, err
}

// Probe signs in and reports the platform, plus — when installDirs is given — the `--version` line of
// the helper already installed there, or "" if there is none. It is one ssh invocation where asking
// the two questions apart would be two: at 100 ms RTT every invocation pays a full SSH handshake.
func (t *Transport) Probe(ctx context.Context, p Profile, installDirs map[string]string) (Platform, string, error) {
	script := probeScript
	if len(installDirs) > 0 {
		script = helperVersionScript(installDirs)
	}
	out, err := t.run(ctx, p, script, nil)
	if err != nil {
		return Platform{}, "", scriptError(err, out, CodeUnsupportedServer, "The server signed you in but did not run a command. The account may have no shell.")
	}
	platform, err := parsePlatform(string(out.stdout))
	return platform, strings.TrimSpace(fieldOf(string(out.stdout), "version")), err
}

// fieldOf reads one `key=value` line of the probe output.
func fieldOf(output, key string) string {
	for line := range strings.SplitSeq(output, "\n") {
		if name, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok && name == key {
			return value
		}
	}
	return ""
}

// scriptError keeps the errors of ssh and describes a remote script that failed.
func scriptError(err error, out captured, code, message string) error {
	if e, ok := errors.AsType[*Error](err); ok {
		return e
	}
	return &Error{Code: code, Message: message, Detail: lastLines(string(out.stderr), 2)}
}

func parsePlatform(output string) (Platform, error) {
	values := map[string]string{}
	for line := range strings.SplitSeq(output, "\n") {
		if key, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			values[key] = value
		}
	}
	platform := Platform{OS: values["os"], Home: values["home"]}
	if platform.OS != "Linux" {
		return platform, &Error{Code: CodeUnsupportedServer, Message: fmt.Sprintf("Remote SSH supports Linux servers only (this one reports %q).", platform.OS)}
	}
	switch values["arch"] {
	case "x86_64", "amd64":
		platform.Arch = "amd64"
	case "aarch64", "arm64":
		platform.Arch = "arm64"
	default:
		return platform, &Error{Code: CodeUnsupportedServer, Message: fmt.Sprintf("Remote SSH supports 64-bit x86 and ARM servers only (this one reports %q).", values["arch"])}
	}
	if !strings.HasPrefix(platform.Home, "/") {
		return platform, &Error{Code: CodeUnsupportedServer, Message: "The remote user has no usable home directory."}
	}
	return platform, nil
}

// Exit codes of installScript, mapped to distinct errors.
const (
	exitNotWritable = 10
	exitWrite       = 11
	exitDigest      = 12
	exitLink        = 13
	exitNoExec      = 14
	exitRun         = 15
)

// installScript receives the helper on stdin. It writes a hidden temp file in the version
// directory, checks the digest, sets 0700 and hard-links it into place: ln never replaces an
// existing (possibly running) binary, so concurrent installs of the same build are safe and a
// killed transfer leaves only a non-executable .partial file.
func installScript(b Bundle) string {
	return `set -u
d="$HOME/` + b.InstallDir() + `"; f="$d/adomnia-remote"
mkdir -p "$d" 2>/dev/null && chmod 700 "$HOME/.adomnia-server" "$d" || exit ` + fmt.Sprint(exitNotWritable) + `
find "$d" -name '.partial.*' -mmin +30 -exec rm -f {} + 2>/dev/null
t=$(mktemp "$d/.partial.XXXXXX") || exit ` + fmt.Sprint(exitNotWritable) + `
trap 'rm -f "$t"' EXIT
cat > "$t" || exit ` + fmt.Sprint(exitWrite) + `
sum=$( (sha256sum "$t" 2>/dev/null || shasum -a 256 "$t") | cut -d' ' -f1)
[ "$sum" = "` + b.SHA256 + `" ] || { echo "digest mismatch" >&2; exit ` + fmt.Sprint(exitDigest) + `; }
chmod 700 "$t"
ln "$t" "$f" 2>/dev/null || [ -x "$f" ] || exit ` + fmt.Sprint(exitLink) + `
"$f" --version >/dev/null 2>&1; rc=$?
[ $rc -eq 126 ] && exit ` + fmt.Sprint(exitNoExec) + `
[ $rc -eq 0 ] || exit ` + fmt.Sprint(exitRun) + `
echo installed`
}

// HelperPath is the absolute remote path of an installed bundle.
func HelperPath(platform Platform, b Bundle) string {
	return platform.Home + "/" + b.InstallDir() + "/adomnia-remote"
}

// InstalledVersion returns the helper's --version line, or "" if it is not installed and runnable.
func (t *Transport) InstalledVersion(ctx context.Context, p Profile, path string) (string, error) {
	out, err := t.run(ctx, p, `f=`+quote(path)+`; [ -x "$f" ] && "$f" --version || true`, nil)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out.stdout)), nil
}

// Install transfers the verified bundle over ssh stdin. No sudo, no download on the server.
func (t *Transport) Install(ctx context.Context, p Profile, b Bundle) error {
	data, err := b.ReadFile()
	if err != nil {
		return &Error{Code: CodeInstall, Message: "Cannot read the bundled helper.", Detail: err.Error()}
	}
	if sum := DigestBytes(data); sum != b.SHA256 {
		return &Error{Code: CodeInstall, Message: "The bundled helper changed after verification; it was not sent."}
	}
	out, err := t.run(ctx, p, installScript(b), data)
	if err == nil {
		return nil
	}
	if e, ok := errors.AsType[*Error](err); ok {
		return e
	}
	detail := lastLines(string(out.stderr), 2)
	switch exitCode(err) {
	case exitNotWritable:
		return &Error{Code: CodeNotWritable, Message: "Cannot create ~/" + b.InstallDir() + " on the server (home not writable?).", Detail: detail}
	case exitWrite:
		if strings.Contains(string(out.stderr), "No space left") {
			return &Error{Code: CodeDiskFull, Message: "The server disk is full; the helper could not be installed.", Detail: detail}
		}
		return &Error{Code: CodeInstall, Message: "Writing the helper on the server failed.", Detail: detail}
	case exitDigest:
		return &Error{Code: CodeInstall, Message: "The helper arrived corrupted (digest mismatch) and was discarded.", Detail: detail}
	case exitNoExec:
		return &Error{Code: CodeNoExec, Message: "The server home is mounted noexec: the helper cannot run from ~/.adomnia-server.", Detail: detail}
	}
	return &Error{Code: CodeInstall, Message: "Installing the helper failed.", Detail: detail}
}

// helperDirName reports whether name is a helper version directory this desktop may remove:
// <version>-<sha12> as a single path component (version: letters, digits, . _ -). Anything else
// under ~/.adomnia-server is never touched.
func helperDirName(name string) bool {
	if strings.HasPrefix(name, ".") {
		return false
	}
	i := strings.LastIndex(name, "-")
	if i <= 0 || len(name)-i != 13 {
		return false
	}
	for _, c := range name[:i] {
		if ('a' > c || c > 'z') && ('A' > c || c > 'Z') && ('0' > c || c > '9') && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	for _, c := range name[i+1:] {
		if ('0' > c || c > '9') && ('a' > c || c > 'f') {
			return false
		}
	}
	return true
}

// ListHelperDirs returns the helper version directory names installed under ~/.adomnia-server.
// Other entries there (e.g. toolchains/) are listed but never match helperDirName, so removal
// never touches them.
func (t *Transport) ListHelperDirs(ctx context.Context, p Profile) ([]string, error) {
	out, err := t.run(ctx, p, `d="$HOME/.adomnia-server"; [ -d "$d" ] || exit 0; for e in "$d"/*; do if [ -d "$e" ] && [ -f "$e/adomnia-remote" ]; then basename "$e"; fi; done`, nil)
	if err != nil {
		return nil, scriptError(err, out, CodePermission, "Cannot list ~/.adomnia-server on the server.")
	}
	var names []string
	for line := range strings.SplitSeq(string(out.stdout), "\n") {
		if name := strings.TrimSpace(line); name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

// RemoveHelperDir deletes one validated version directory under ~/.adomnia-server. It reports false, and
// deletes nothing, when a process runs that helper: another computer may be connected with it.
func (t *Transport) RemoveHelperDir(ctx context.Context, p Profile, name string) (bool, error) {
	if !helperDirName(name) {
		return false, &Error{Code: CodeInstall, Message: "Refusing to remove " + name + ": not a helper version directory."}
	}
	out, err := t.run(ctx, p, `d="$HOME/.adomnia-server/`+name+`"
for exe in /proc/[0-9]*/exe; do if [ "$exe" -ef "$d/adomnia-remote" ]; then echo used; exit 0; fi; done
rm -rf -- "$d"`, nil)
	if err != nil {
		return false, scriptError(err, out, CodePermission, "Cannot remove "+name+" from ~/.adomnia-server on the server.")
	}
	return strings.TrimSpace(string(out.stdout)) != "used", nil
}
