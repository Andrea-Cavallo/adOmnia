package client

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	ideproject "github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/sdk"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/workspace"
)

func validateStdioConfig(config *StdioConfig) error {
	if config == nil {
		return fmt.Errorf("MCP stdio configuration is required")
	}
	config.Transport = TransportStdio
	config.Command = strings.TrimSpace(config.Command)
	config.SessionID = strings.TrimSpace(config.SessionID)
	if config.Command == "" {
		return fmt.Errorf("MCP stdio transport requires a command")
	}
	if config.SessionID == "" {
		return fmt.Errorf("MCP stdio transport requires a Code Studio session ID")
	}
	if strings.ContainsRune(config.Command, '\x00') || strings.ContainsRune(config.WorkingDirectory, '\x00') {
		return fmt.Errorf("MCP stdio command and working directory must not contain NUL")
	}
	for _, argument := range config.Args {
		if strings.ContainsRune(argument, '\x00') {
			return fmt.Errorf("MCP stdio arguments must not contain NUL")
		}
	}
	clean, err := validateStdioEnvironment(config.Env)
	if err != nil {
		return err
	}
	config.Env = clean
	return nil
}

func validateStdioEnvironment(environment StdioEnvironment) (StdioEnvironment, error) {
	for name, value := range environment {
		if strings.ContainsRune(name, '\x00') || strings.ContainsRune(value, '\x00') {
			return nil, fmt.Errorf("MCP stdio environment must not contain NUL")
		}
	}
	clean, err := sdk.ValidateEnvironment(map[string]string(environment))
	if err != nil {
		return nil, fmt.Errorf("invalid MCP stdio environment: %w", err)
	}
	seen := make(map[string]string, len(clean))
	for name := range clean {
		canonical := stdioEnvironmentName(name)
		if previous, exists := seen[canonical]; exists {
			return nil, fmt.Errorf("duplicate MCP stdio environment names %q and %q", previous, name)
		}
		seen[canonical] = name
	}
	return clean, nil
}

func resolveTrustedSession(resolver SessionResolver, sessionID string) (workspace.Session, error) {
	if resolver == nil {
		return workspace.Session{}, fmt.Errorf("explicitly authorize the tools for this project before starting MCP stdio")
	}
	session, err := resolver(sessionID)
	if err != nil {
		return workspace.Session{}, fmt.Errorf("resolve MCP project session: %w", err)
	}
	if string(session.ID) != sessionID {
		return workspace.Session{}, fmt.Errorf("MCP project session does not match the saved request")
	}
	if session.Project.Authorization != workspace.AuthorizationPermitted {
		return workspace.Session{}, fmt.Errorf("explicitly authorize the tools for this project before starting MCP stdio")
	}
	return session, nil
}

func stdioWorkingDirectory(session workspace.Session, config *StdioConfig) (string, error) {
	root := session.Project.RealPath
	if root == "" {
		root = session.Project.RootPath
	}
	if strings.TrimSpace(root) == "" {
		return "", fmt.Errorf("MCP project root is invalid")
	}
	absoluteRoot, err := filepath.Abs(root)
	if err != nil || absoluteRoot == "" {
		return "", fmt.Errorf("MCP project root is invalid")
	}
	resolvedRoot, err := filepath.EvalSymlinks(absoluteRoot)
	if err != nil {
		return "", fmt.Errorf("resolve MCP project root: %w", err)
	}
	candidate := config.WorkingDirectory
	if candidate == "" {
		candidate = absoluteRoot
	} else if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(absoluteRoot, candidate)
	}
	absoluteCandidate, err := filepath.Abs(candidate)
	if err != nil {
		return "", fmt.Errorf("resolve MCP working directory: %w", err)
	}
	if err := ideproject.EnsureWithin(absoluteRoot, absoluteCandidate); err != nil {
		return "", fmt.Errorf("MCP working directory stays inside the trusted project: %w", err)
	}
	resolvedCandidate, err := filepath.EvalSymlinks(absoluteCandidate)
	if err != nil {
		return "", fmt.Errorf("resolve MCP working directory: %w", err)
	}
	if err := ideproject.EnsureWithin(resolvedRoot, resolvedCandidate); err != nil {
		return "", fmt.Errorf("MCP working directory stays inside the trusted project: %w", err)
	}
	info, err := os.Stat(resolvedCandidate)
	if err != nil {
		return "", fmt.Errorf("open MCP working directory: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("MCP working directory is not a folder")
	}
	return resolvedCandidate, nil
}

func stdioEnvironment(overrides StdioEnvironment) []string {
	values := make(map[string]string)
	for _, entry := range os.Environ() {
		name, value, ok := strings.Cut(entry, "=")
		if ok && isInheritedStdioEnvironment(name) {
			values[stdioEnvironmentName(name)] = value
		}
	}
	for name, value := range overrides {
		values[stdioEnvironmentName(name)] = value
	}
	return sdk.EnvironmentList(values)
}

func isInheritedStdioEnvironment(name string) bool {
	switch stdioEnvironmentName(name) {
	case "PATH", "HOME", "USERPROFILE", "HOMEDRIVE", "HOMEPATH",
		"TEMP", "TMP", "TMPDIR", "LANG", "LC_ALL", "LC_CTYPE",
		"SYSTEMROOT", "WINDIR", "COMSPEC", "PATHEXT", "SYSTEMDRIVE",
		"APPDATA", "LOCALAPPDATA", "PROGRAMDATA", "PROGRAMFILES",
		"PROGRAMFILES(X86)", "PROGRAMW6432", "COMMONPROGRAMFILES",
		"COMMONPROGRAMFILES(X86)", "COMMONPROGRAMW6432",
		"PROCESSOR_ARCHITECTURE", "PROCESSOR_ARCHITEW6432", "NUMBER_OF_PROCESSORS",
		"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME",
		"SSL_CERT_FILE", "NODE_EXTRA_CA_CERTS":
		return true
	default:
		return false
	}
}

func stdioEnvironmentName(name string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(name)
	}
	return name
}
