package client

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"path/filepath"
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
		case "userknownhostsfile":
			if fields := strings.Fields(value); len(fields) > 0 && e.KnownHostsFile == "" {
				e.KnownHostsFile = expandHome(fields[0])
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
	if t.KnownHostsFile != "" {
		e.KnownHostsFile = t.KnownHostsFile
	}
	return e, nil
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(path, "~"), "/"))
		}
	}
	return path
}
