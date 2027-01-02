package sshcore

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

// Effective is the resolved OpenSSH configuration of a host (ssh -G), shown to the user and
// used for identity. Directives come only from the user's own ssh config, never from a project.
type Effective struct {
	HostName       string   `json:"hostName"`
	User           string   `json:"user"`
	Port           int      `json:"port"`
	ProxyJump      string   `json:"proxyJump,omitempty"`
	ProxyCommand   bool     `json:"proxyCommand,omitempty"`
	KnownHostsFile string   `json:"knownHostsFile"`
	IdentityFiles  []string `json:"identityFiles,omitempty"`

	knownHosts     []string // every known_hosts file, the user's first
	hostKeyAlias   string
	identityAgent  string
	identitiesOnly bool
	proxyCommand   string
	proxyPassesFD  bool
}

// ParseSSHG reads `ssh -G` output: one "keyword value" per line, keywords lowercased.
func ParseSSHG(output []byte) Effective {
	var e Effective
	var global []string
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
			if value != "none" {
				e.ProxyCommand, e.proxyCommand = true, value
			}
		case "proxyusefdpass":
			e.proxyPassesFD = value == "yes"
		case "userknownhostsfile":
			for _, file := range splitPaths(value) {
				e.knownHosts = append(e.knownHosts, ExpandHome(file))
			}
			if e.KnownHostsFile == "" && len(e.knownHosts) > 0 {
				e.KnownHostsFile = e.knownHosts[0]
			}
		case "globalknownhostsfile":
			global = splitPaths(value)
		case "identityfile":
			e.IdentityFiles = append(e.IdentityFiles, ExpandHome(value))
		case "identityagent":
			e.identityAgent = value
		case "identitiesonly":
			e.identitiesOnly = value == "yes"
		case "hostkeyalias":
			e.hostKeyAlias = value
		}
	}
	e.knownHosts = append(e.knownHosts, global...)
	return e
}

// configFile replaces the ssh config of the user (tests only).
var configFile string

// resolve asks OpenSSH what its configuration says about the host, so that Include, Match and patterns follow
// its own rules. Without an ssh client only what the target says is known.
func resolve(ctx context.Context, t Target) (Effective, error) {
	if strings.TrimSpace(t.Host) == "" {
		return Effective{}, errors.New("SSH host is required")
	}
	ssh, err := exec.LookPath("ssh")
	if err != nil {
		return literal(t), nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	args := []string{"-G"}
	if configFile != "" {
		args = append(args, "-F", configFile)
	}
	if t.Port != 0 {
		args = append(args, "-p", strconv.Itoa(t.Port))
	}
	if t.User != "" {
		args = append(args, "-l", t.User)
	}
	out, err := procutil.CommandContext(ctx, ssh, append(args, "--", t.Host)...).Output()
	if err != nil {
		if ctx.Err() != nil {
			return Effective{}, ctx.Err()
		}
		detail := ""
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			detail = ": " + strings.TrimSpace(string(exit.Stderr))
		}
		return Effective{}, errors.New("OpenSSH could not resolve " + t.Host + detail)
	}
	e := ParseSSHG(out)
	if runtime.GOOS == "windows" {
		for i, file := range e.knownHosts {
			e.knownHosts[i] = WindowsPath(file)
		}
		e.KnownHostsFile = WindowsPath(e.KnownHostsFile)
	}
	return e, nil
}

func literal(t Target) Effective {
	known := ExpandHome("~/.ssh/known_hosts")
	e := Effective{HostName: t.Host, User: t.User, Port: t.Port, KnownHostsFile: known, knownHosts: []string{known}}
	if e.Port == 0 {
		e.Port = 22
	}
	for _, name := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
		e.IdentityFiles = append(e.IdentityFiles, ExpandHome("~/.ssh/"+name))
	}
	return e
}

// jumpTarget reads the last hop of a ProxyJump list ("[user@]host[:port]" or "ssh://…"); the hops before it
// become the way to reach it.
func jumpTarget(list string) (Target, error) {
	before, hop := "", list
	if head, last, ok := strings.CutLast(list, ","); ok {
		before, hop = head, last
	}
	t := Target{Host: strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(hop), "ssh://"), "/"), jump: before}
	if at := strings.LastIndex(t.Host, "@"); at >= 0 {
		t.User, t.Host = t.Host[:at], t.Host[at+1:]
	}
	if host, port, err := net.SplitHostPort(t.Host); err == nil {
		t.Host = host
		if t.Port, err = strconv.Atoi(port); err != nil {
			return Target{}, errors.New("invalid ProxyJump host " + hop)
		}
	}
	t.Host = strings.Trim(t.Host, "[]")
	if t.Host == "" {
		return Target{}, errors.New("invalid ProxyJump host " + hop)
	}
	return t, nil
}

var nextPath = regexp.MustCompile(`\s+(?:/|~|[a-zA-Z]:[\\/])`)

// splitPaths separates several paths. ssh -G puts spaces between them and does not quote them, so a
// space inside a path (C:\Users\Mario Rossi) is told apart by what follows it.
func splitPaths(value string) []string {
	var paths []string
	for value != "" {
		next := nextPath.FindStringIndex(value)
		if next == nil {
			return append(paths, value)
		}
		paths = append(paths, value[:next[0]])
		value = strings.TrimSpace(value[next[0]:])
	}
	return paths
}

var msysDrive = regexp.MustCompile(`^/(?:cygdrive/)?([a-zA-Z])/`)

// WindowsPath converts the paths printed by the ssh of Git for Windows, MSYS2 or Cygwin
// (/c/Users/me): Windows would read them as folders of the current drive.
func WindowsPath(path string) string {
	drive := msysDrive.FindStringSubmatch(path)
	if drive == nil {
		return path
	}
	return strings.ToUpper(drive[1]) + `:\` + strings.ReplaceAll(path[len(drive[0]):], "/", `\`)
}

// ExpandHome resolves a leading ~ to the home folder of the user.
func ExpandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[min(2, len(path)):])
		}
	}
	return path
}
