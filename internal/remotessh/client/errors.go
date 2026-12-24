package client

import (
	"encoding/json/v2"
	"errors"
	"regexp"

	"github.com/Andrea-Cavallo/adOmnia/internal/airedact"
	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/protocol"
)

// guide says in which phase each error happens and what the user can do about it.
var guide = map[string]struct{ phase, action string }{
	CodeNoOpenSSH:         {"Preparation", "Install the OpenSSH client on this computer, then connect again."},
	CodeInvalidProfile:    {"Preparation", "Correct the host, user, port or identity file, or the entry in ~/.ssh/config."},
	CodeDNS:               {"Network", "Check the host name, and that this computer is on the right network or VPN."},
	CodeTimeout:           {"Network", "Check that the server is on, and that the port, VPN and firewall are right."},
	CodeRefused:           {"Network", "Check the port, and that sshd is running on the server."},
	CodeUnreachable:       {"Network", "Check the network or VPN of this computer."},
	CodeHostKeyUnknown:    {"Host verification", "Connect again and compare the fingerprint before you trust it."},
	CodeHostKeyChanged:    {"Host verification", "Ask the server administrator. Only if the change is expected, remove the old key with ssh-keygen -R and connect again."},
	CodeAuth:              {"Sign-in", "Check the user, the key or the password, and connect again."},
	CodeUnsupportedServer: {"Helper setup", "Use a 64-bit Linux server and an account with a shell and a home folder."},
	CodeInstall:           {"Helper setup", "Connect again. If it still fails, save the logs of this connection."},
	CodeNoExec:            {"Helper setup", "Use an account whose home folder can run programs, or ask the administrator to remove noexec."},
	CodeDiskFull:          {"Helper setup", "Free about 100 MB in the home folder of the server, then connect again."},
	CodeNotWritable:       {"Helper setup", "Give the remote user write access to its home folder, then connect again."},
	CodeHandshake:         {"Helper start", "Remove what the shell startup files print for non-interactive logins, then connect again."},
	CodeMissingTool:       {"Server tools", "Install the tool or set its path in the tools of the Remote SSH connection."},
	CodeInvalidTool:       {"Server tools", "Enter the full path of a working executable on the server."},
	CodePermission:        {"Remote files", "Check the owner and mode of the file on the server."},
	CodeConflict:          {"Save", "Compare the two versions, then reload the file or overwrite it."},
	CodeInvalidPort:       {"Ports", "Enter a port between 1 and 65535."},
	CodeDisconnected:      {"Connection", "Reconnect. Unsaved text stays in the editor."},
	CodeSSH:               {"Connection", "Read the logs of this connection, and try the same host with ssh in a terminal."},
}

func (e *Error) guided() *Error {
	if e == nil {
		return nil
	}
	out := *e
	out.Phase, out.Action = guide[e.Code].phase, guide[e.Code].action
	return &out
}

// MarshalError gives the frontend the code, phase and recovery action of an error (nil: not one of ours).
func MarshalError(err error) []byte {
	var failure *Error
	if !errors.As(err, &failure) {
		return nil
	}
	data, err := json.Marshal(failure.guided())
	if err != nil {
		return nil
	}
	return data
}

// remoteFailure is the error of one call as the helper reported it.
func remoteFailure(failure protocol.Failure) error {
	if failure.Code == "service_error" {
		return errors.New(failure.Message)
	}
	return &Error{Code: failure.Code, Message: failure.Message}
}

var logSecrets = []*regexp.Regexp{
	regexp.MustCompile(`(?i)((?:password|passwd|passphrase|secret|token|api[_-]?key)["']?\s*[=:]\s*)[^\s,;]+`),
	regexp.MustCompile(`(?i)(authorization["']?\s*[=:]\s*(?:basic|bearer)?\s*)[^\s,;]+`),
	regexp.MustCompile(`(://[^/\s:@]*:)[^/\s@]+(@)`),
}

// scrub masks secrets in diagnostics before they are kept: logs are shown and can be saved to a file.
func scrub(text string) string {
	text = airedact.Redact(text)
	for i, pattern := range logSecrets {
		replacement := "${1}***"
		if i == len(logSecrets)-1 {
			replacement += "${2}"
		}
		text = pattern.ReplaceAllString(text, replacement)
	}
	return text
}
