package golang

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/remote"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

type WSLTarget struct{ Host, Distro, Directory string }

// Only a WSL share selects the distro. A Windows project with a WSL run
// target still belongs to the Windows language server.
func WSLWorkspace(root string) (WSLTarget, bool) {
	if runtime.GOOS != "windows" {
		return WSLTarget{}, false
	}
	parts := strings.SplitN(filepath.ToSlash(root), "/", 5)
	if len(parts) < 4 || parts[0] != "" || parts[1] != "" || !(strings.EqualFold(parts[2], "wsl.localhost") || strings.EqualFold(parts[2], "wsl$")) {
		return WSLTarget{}, false
	}
	dir, _ := remote.WSLPath(root)
	return WSLTarget{strings.ToLower(parts[2]), parts[3], dir}, true
}

func (w WSLTarget) mapURI(raw string, outbound bool) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" || u.User != nil || !strings.HasPrefix(u.Path, "/") {
		return raw
	}
	if outbound {
		distro, rest, _ := strings.Cut(u.Path[1:], "/")
		if !(strings.EqualFold(u.Host, "wsl.localhost") || strings.EqualFold(u.Host, "wsl$")) || !strings.EqualFold(distro, w.Distro) {
			return raw
		}
		u.Host = ""
		u.Path = "/" + rest
	} else {
		if u.Host != "" || strings.HasPrefix(u.Path, "//") || (len(u.Path) > 2 && u.Path[2] == ':') {
			return raw
		}
		u.Host = w.Host
		u.Path = "/" + w.Distro + u.Path
	}
	u.RawPath = ""
	return u.String()
}

func (w WSLTarget) launcher() string {
	return filepath.Join(os.Getenv("SystemRoot"), "System32", "wsl.exe")
}

// The script is constant. Neither UNC paths nor the distribution name enter shell source.
const wslTools = `export PATH="${GOBIN:-${GOPATH:-$HOME/go}/bin}:/usr/local/go/bin:$PATH"
export GO_TELEMETRY_CHILD=2
command -v go >/dev/null || exit 21
command -v gopls >/dev/null || exit 22
`

func (w WSLTarget) args(script string) []string {
	return []string{"--distribution", w.Distro, "--cd", w.Directory, "--exec", "/bin/sh", "-c", wslTools + script}
}

func (w WSLTarget) Detect() GoplsInfo {
	info := GoplsInfo{Source: "wsl"}
	if err := (remote.Target{Kind: remote.KindWSL, Name: w.Distro}).Validate(); err != nil {
		info.Error = err.Error()
		return info
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := procutil.CommandContext(ctx, w.launcher(), w.args("command -v gopls; exec gopls version")...)
	cmd.WaitDelay = time.Second
	output, err := cmd.Output()
	if err != nil {
		switch {
		case ctx.Err() != nil:
			info.Error = fmt.Sprintf("WSL (%s): timed out checking Linux gopls", w.Distro)
		case cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 21:
			info.Error = fmt.Sprintf("WSL (%s): Linux Go is missing from PATH", w.Distro)
		case cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 22:
			info.Error = fmt.Sprintf("WSL (%s): gopls missing. Run go install %s in this distribution", w.Distro, GoplsModule)
		default:
			info.Error = fmt.Sprintf("WSL (%s): could not run gopls version: %v", w.Distro, err)
		}
		return info
	}
	binary, version, ok := strings.Cut(strings.TrimSpace(string(output)), "\n")
	if !ok || !strings.HasPrefix(binary, "/") {
		info.Error = "Invalid WSL gopls version output"
		return info
	}
	info.Available = true
	info.Binary = binary
	info.Version = strings.TrimSpace(version)
	return info
}

func (w WSLTarget) Spec(info GoplsInfo, settings GoplsSettings) lsp.ServerSpec {
	spec := GoplsServerSpec(info, nil, settings)
	spec.Binary = w.launcher()
	spec.Name = "gopls (WSL: " + w.Distro + ")"
	spec.LauncherDir = filepath.Dir(spec.Binary)
	spec.Environment = nil
	spec.MapURI = w.mapURI
	limit := `${GOMEMLIMIT:-768MiB}`
	if settings.MemoryLimitMiB >= 128 && settings.MemoryLimitMiB <= 65536 {
		limit = fmt.Sprintf("%dMiB", settings.MemoryLimitMiB)
	}
	spec.Arguments = w.args("export GOMEMLIMIT=\"" + limit + "\"; exec gopls")
	return spec
}
