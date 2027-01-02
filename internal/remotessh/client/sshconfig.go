package client

import (
	"context"
	"runtime"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/sshcore"
)

// Effective is what OpenSSH resolves for a profile.
type Effective = sshcore.Effective

// Resolve runs `ssh -G` for the profile with the same options a connection would use.
func (t *Transport) Resolve(ctx context.Context, p Profile) (Effective, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	args := append([]string{"-G"}, t.commonArgs(p)...)
	out, err := runCapture(ctx, t.OpenSSH.SSH, nil, append(args, "--", p.Destination())...)
	if err != nil {
		return Effective{}, &Error{Code: CodeInvalidProfile, Message: "OpenSSH could not resolve this host.", Detail: lastLines(string(out.stderr), 2)}
	}
	e := sshcore.ParseSSHG(out.stdout)
	if runtime.GOOS == "windows" {
		e.KnownHostsFile = sshcore.WindowsPath(e.KnownHostsFile)
	}
	if t.KnownHostsFile != "" {
		e.KnownHostsFile = t.KnownHostsFile
	}
	return e, nil
}
