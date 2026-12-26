// Package client is the desktop side of Remote SSH: system OpenSSH transport, host key
// verification, helper install, connection lifecycle and the RPC client.
package client

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

// OpenSSH describes the system client used for every connection. adOmnia never bundles its own.
type OpenSSH struct {
	SSH     string `json:"ssh"`
	Keygen  string `json:"keygen"`
	Version string `json:"version"`
}

// DetectOpenSSH finds ssh and ssh-keygen on PATH and reads the client version (ssh -V writes to stderr).
func DetectOpenSSH(ctx context.Context) (OpenSSH, error) {
	sshPath, err := exec.LookPath("ssh")
	if err != nil {
		return OpenSSH{}, &Error{Code: CodeNoOpenSSH, Message: "OpenSSH client (ssh) not found on PATH. Install the OpenSSH Client optional feature."}
	}
	keygen, err := exec.LookPath("ssh-keygen")
	if err != nil {
		return OpenSSH{}, &Error{Code: CodeNoOpenSSH, Message: "ssh-keygen not found on PATH next to ssh."}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, _ := runCapture(ctx, sshPath, nil, "-V")
	version := strings.TrimSpace(strings.SplitN(string(out.stderr)+string(out.stdout), "\n", 2)[0])
	if !strings.HasPrefix(version, "OpenSSH") {
		return OpenSSH{}, &Error{Code: CodeNoOpenSSH, Message: "the ssh on PATH is not OpenSSH", Detail: version}
	}
	return OpenSSH{SSH: sshPath, Keygen: keygen, Version: version}, nil
}

type captured struct{ stdout, stderr []byte }

// runCapture runs a hidden child process; a nil env is the one of this process.
func runCapture(ctx context.Context, name string, env []string, args ...string) (captured, error) {
	cmd := procutil.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.Env = env
	cmd.WaitDelay = 3 * time.Second // the ssh of ProxyJump may keep the pipes open
	err := cmd.Run()
	return captured{stdout.Bytes(), stderr.Bytes()}, err
}

// Error codes shown by the UI; each maps to a distinct, actionable message.
const (
	CodeNoOpenSSH         = "openssh_missing"
	CodeInvalidProfile    = "invalid_profile"
	CodeInvalidTool       = "invalid_tool"
	CodeInvalidPort       = "invalid_port"
	CodeHostKeyUnknown    = "host_key_unknown"
	CodeHostKeyChanged    = "host_key_changed"
	CodeDNS               = "dns"
	CodeTimeout           = "timeout"
	CodeRefused           = "connection_refused"
	CodeUnreachable       = "unreachable"
	CodeAuth              = "authentication"
	CodeMissingTool       = protocol.CodeMissingTool
	CodePermission        = protocol.CodePermission
	CodeConflict          = protocol.CodeConflict
	CodeUnsupportedServer = "unsupported_server"
	CodeInstall           = "install_failed"
	CodeNoExec            = "noexec"
	CodeDiskFull          = "disk_full"
	CodeNotWritable       = "not_writable"
	CodeHandshake         = "handshake"
	CodeCancelled         = "cancelled"
	CodeDisconnected      = "disconnected"
	CodeUnsupported       = "unsupported"
	CodeSSH               = "ssh_failed"
)

// Error is returned to the frontend as is: Message is user-facing, Detail is filtered ssh stderr.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Detail  string `json:"detail,omitempty"`
	// Phase and Action come from the guide when the error leaves this package.
	Phase  string `json:"phase,omitempty"`
	Action string `json:"action,omitempty"`
}

func (e *Error) Error() string {
	if e.Detail == "" {
		return e.Message
	}
	return fmt.Sprintf("%s (%s)", e.Message, e.Detail)
}

var changedHost = regexp.MustCompile(`Host key for (\S+) has changed`)

// classifySSH maps OpenSSH's stable diagnostics (exit 255) to distinct errors.
func classifySSH(stderr []byte, target string) *Error {
	text := string(stderr)
	detail := lastLines(text, 3)
	switch {
	case strings.Contains(text, "REMOTE HOST IDENTIFICATION HAS CHANGED"):
		if named := changedHost.FindStringSubmatch(text); named != nil {
			target = named[1] // it may be the bastion
		}
		return &Error{Code: CodeHostKeyChanged, Message: "The host key of " + target + " has changed. The connection was blocked and known_hosts was not modified. Verify the new key with the server administrator."}
	case strings.Contains(text, "Host key verification failed"), strings.Contains(text, "No ED25519 host key is known"), strings.Contains(text, "host key is known for"):
		return &Error{Code: CodeHostKeyUnknown, Message: "The host key of " + target + " is not trusted yet.", Detail: detail}
	case strings.Contains(text, "Could not resolve hostname"):
		return &Error{Code: CodeDNS, Message: "Cannot resolve " + target + ".", Detail: detail}
	case strings.Contains(text, "No route to host"), strings.Contains(text, "etwork is unreachable"):
		return &Error{Code: CodeUnreachable, Message: "There is no network route to " + target + ".", Detail: detail}
	case strings.Contains(text, "timed out"):
		return &Error{Code: CodeTimeout, Message: "Connection to " + target + " timed out.", Detail: detail}
	case strings.Contains(text, "Connection refused"):
		return &Error{Code: CodeRefused, Message: target + " refused the connection (is sshd running on that port?).", Detail: detail}
	case strings.Contains(text, "Permission denied"), strings.Contains(text, "Too many authentication failures"):
		return &Error{Code: CodeAuth, Message: "Authentication to " + target + " failed. The server refused the user, key or password.", Detail: detail}
	}
	return &Error{Code: CodeSSH, Message: "ssh to " + target + " failed.", Detail: detail}
}

func lastLines(text string, n int) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return scrub(strings.TrimSpace(strings.Join(lines, " | ")))
}
