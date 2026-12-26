package client

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Effective is the resolved OpenSSH configuration for a profile (ssh -G), shown to the user and
// used for identity. Directives come only from the user's own ssh config, never from a project.
type Effective struct {
	HostName       string   `json:"hostName"`
	User           string   `json:"user"`
	Port           int      `json:"port"`
	ProxyJump      string   `json:"proxyJump,omitempty"`
	ProxyCommand   bool     `json:"proxyCommand,omitempty"`
	KnownHostsFile string   `json:"knownHostsFile"`
	IdentityFiles  []string `json:"identityFiles,omitempty"`
}

// ParseSSHG reads `ssh -G` output: one "keyword value" per line, keywords lowercased.
func ParseSSHG(output []byte) Effective {
	var e Effective
	scanner := bufio.NewScanner(bytes.NewReader(output))
	for scanner.Scan() {
		key, value, ok := strings.Cut(strings.TrimSpace(scanner.Text()), " ")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch key {
		case "hostname":
			e.HostName = value
		case "user":
			e.User = value
		case "port":
			e.Port, _ = strconv.Atoi(value)
		case "proxyjump":
			if value != "none" {
				e.ProxyJump = value
			}
		case "proxycommand":
			e.ProxyCommand = value != "none"
		case "userknownhostsfile":
			if e.KnownHostsFile == "" {
				e.KnownHostsFile = expandHome(firstPath(value))
			}
		case "identityfile":
			e.IdentityFiles = append(e.IdentityFiles, expandHome(value))
		}
	}
	return e
}

// Resolve runs `ssh -G` for the profile with the same options a connection would use.
func (t *Transport) Resolve(ctx context.Context, p Profile) (Effective, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	args := append([]string{"-G"}, t.commonArgs(p)...)
	out, err := runCapture(ctx, t.OpenSSH.SSH, nil, append(args, "--", p.Destination())...)
	if err != nil {
		return Effective{}, &Error{Code: CodeInvalidProfile, Message: "OpenSSH could not resolve this host.", Detail: lastLines(string(out.stderr), 2)}
	}
	e := ParseSSHG(out.stdout)
	if runtime.GOOS == "windows" {
		e.KnownHostsFile = windowsPath(e.KnownHostsFile)
	}
	if t.KnownHostsFile != "" {
		e.KnownHostsFile = t.KnownHostsFile
	}
	return e, nil
}

var nextPath = regexp.MustCompile(`\s+(?:/|~|[a-zA-Z]:[\\/])`)

// firstPath returns the first of several paths. ssh -G separates them with spaces and does not
// quote them, so a space inside a path (C:\Users\Mario Rossi) is told apart by what follows it.
func firstPath(value string) string {
	if next := nextPath.FindStringIndex(value); next != nil {
		return value[:next[0]]
	}
	return value
}

var msysDrive = regexp.MustCompile(`^/(?:cygdrive/)?([a-zA-Z])/`)

// windowsPath converts the paths printed by the ssh of Git for Windows, MSYS2 or Cygwin
// (/c/Users/me): Windows would read them as folders of the current drive.
func windowsPath(path string) string {
	drive := msysDrive.FindStringSubmatch(path)
	if drive == nil {
		return path
	}
	return strings.ToUpper(drive[1]) + `:\` + strings.ReplaceAll(path[len(drive[0]):], "/", `\`)
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(path, "~"), "/"))
		}
	}
	return path
}
