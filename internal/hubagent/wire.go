package hubagent

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/adomniacli"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/sdk"
	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

const versionTimeout = 15 * time.Second

//go:embed pi_extension.js
var piExtension string

// wireClaude: --mcp-config takes the JSON itself, so no temporary file is left to clean up. The session
// entry replaces an `adomnia` server of the user's own configuration, its --write included.
func wireClaude(plan *Plan, launch launch) error {
	data, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"adomnia": map[string]any{"command": launch.server[0], "args": launch.server[1:]}}}, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("claude MCP configuration: %w", err)
	}
	plan.Config, plan.Arguments = string(data), []string{"--mcp-config", string(data)}
	return nil
}

func wireCodex(plan *Plan, launch launch) error {
	command := "mcp_servers.adomnia.command=" + tomlString(launch.server[0])
	arguments := "mcp_servers.adomnia.args=" + tomlArray(launch.server[1:])
	plan.Config, plan.Arguments = command+"\n"+arguments, []string{"-c", command, "-c", arguments}
	return nil
}

func wireOpenCode(plan *Plan, launch launch) error {
	config := adomniacli.OpenCodeConfig(launch.server)
	if config == "" {
		return errors.New("OpenCode MCP configuration could not be built")
	}
	plan.Config, plan.Environment["OPENCODE_CONFIG_CONTENT"] = config, config
	// Since v2 the TUI talks to a shared background service, which would keep this session's
	// configuration for every later OpenCode window: a private server ends with the session.
	version, err := sdk.CachedVersion(plan.Executable, openCodeVersion)
	if err != nil {
		return fmt.Errorf("reading the OpenCode version: %w", err)
	}
	if majorVersion(version) >= 2 {
		plan.Arguments = []string{"--standalone"}
	}
	return nil
}

func openCodeVersion(binary string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), versionTimeout)
	defer cancel()
	out, err := procutil.CommandContext(ctx, binary, "--version").Output()
	return strings.TrimSpace(string(out)), err
}

// majorVersion reads 2 from "opencode v2.1.3" or "2.1.3"; 0 when there is no number.
func majorVersion(version string) int {
	fields := strings.Fields(version)
	if len(fields) == 0 {
		return 0
	}
	major, _, _ := strings.Cut(strings.TrimPrefix(fields[len(fields)-1], "v"), ".")
	number, err := strconv.Atoi(major)
	if err != nil {
		return 0
	}
	return number
}

// tomlString prefers a literal string: it needs no escaping of Windows paths.
func tomlString(value string) string {
	if !strings.ContainsAny(value, "'\n\r") {
		return "'" + value + "'"
	}
	return strconv.Quote(value)
}

func tomlArray(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		quoted = append(quoted, tomlString(value))
	}
	return "[" + strings.Join(quoted, ",") + "]"
}

// serverEntry is the {command, args} object most agents share.
func serverEntry(server []string) map[string]any {
	return map[string]any{"command": server[0], "args": server[1:]}
}

// wrapped is the usual {"mcpServers": {"adomnia": …}}; bare leaves the outer key out.
func wrapped(server []string) any { return map[string]any{"mcpServers": bare(server)} }
func bare(server []string) any    { return map[string]any{"adomnia": serverEntry(server)} }

func indented(value any) (string, error) {
	data, err := json.Marshal(value, json.Deterministic(true), jsontext.WithIndent("  "))
	return string(data), err
}

// wireFile hands the configuration over in a file: an npm .cmd shim cannot receive JSON as an argument.
func wireFile(flag, prefix string, shape func([]string) any) func(*Plan, launch) error {
	return func(plan *Plan, launch launch) error {
		config, err := indented(shape(launch.server))
		if err != nil {
			return err
		}
		path, err := sessionFile(launch.folder, ".json", config)
		if err != nil {
			return err
		}
		plan.Config, plan.Arguments = config, append(plan.Arguments, flag, prefix+path)
		return nil
	}
}

// wireVariable is for the CLIs that read an OpenCode configuration from their own variable.
func wireVariable(name string) func(*Plan, launch) error {
	return func(plan *Plan, launch launch) error {
		config := adomniacli.OpenCodeConfig(launch.server)
		if config == "" {
			return errors.New("the MCP configuration could not be built")
		}
		plan.Config, plan.Environment[name] = config, config
		return nil
	}
}

// wireGoose: --with-extension is one string that Goose splits like a POSIX shell, so backslashes go.
func wireGoose(plan *Plan, launch launch) error {
	words := make([]string, 0, len(launch.server))
	for _, word := range launch.server {
		words = append(words, shellQuote("posix", filepath.ToSlash(word)))
	}
	plan.Config = strings.Join(words, " ")
	plan.Arguments = append(plan.Arguments, "--with-extension", plan.Config)
	return nil
}

// wirePi loads an extension that brings the adOmnia tools into Pi, which has no MCP client.
func wirePi(plan *Plan, launch launch) error {
	server, err := json.Marshal(launch.server)
	if err != nil {
		return err
	}
	plan.Config = "const server = " + string(server) + "\n" + piExtension
	path, err := sessionFile(launch.folder, ".js", plan.Config)
	if err != nil {
		return err
	}
	plan.Arguments = append(plan.Arguments, "--extension", path)
	return nil
}

// sessionFile stores content under a name taken from it: sessions with another project or access never
// share a file, and the same launch reuses its own.
func sessionFile(folder, extension, content string) (string, error) {
	sum := sha256.Sum256([]byte(content))
	path := filepath.Join(folder, "adomnia-"+hex.EncodeToString(sum[:8])+extension)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", fmt.Errorf("the session folder could not be created: %w", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return "", fmt.Errorf("the session configuration could not be written: %w", err)
	}
	return path, nil
}

func jsonSetup(server []string) (string, error) { return indented(wrapped(server)) }

func zcodeSetup(server []string) (string, error) {
	return indented(map[string]any{"mcp": map[string]any{"servers": bare(server)}})
}

func crushSetup(server []string) (string, error) {
	entry := serverEntry(server)
	entry["type"] = "stdio"
	return indented(map[string]any{"mcp": map[string]any{"adomnia": entry}})
}

func tomlSetup(server []string) (string, error) {
	return "[mcp_servers.adomnia]\ncommand = " + tomlString(server[0]) + "\nargs = " + tomlArray(server[1:]) + "\n", nil
}

// setupCommand writes one shell command per line for the user's own terminal.
func setupCommand(words ...string) string {
	quoted := make([]string, 0, len(words))
	for _, word := range words {
		quoted = append(quoted, shellQuote(runtime.GOOS, word))
	}
	return strings.Join(quoted, " ")
}

func vibeSetup(server []string) (string, error) {
	words := []string{"vibe", "mcp", "add", "adomnia", "--transport", "stdio", "--command", server[0]}
	for _, arg := range server[1:] {
		words = append(words, "--arg="+arg)
	}
	return setupCommand(words...), nil
}

func hermesSetup(server []string) (string, error) {
	return setupCommand(append([]string{"hermes", "mcp", "add", "adomnia", "--command", server[0], "--args"}, server[1:]...)...), nil
}

// milkSetup registers the server and assigns it to the primary agent, without which Milk ignores it.
func milkSetup(server []string) (string, error) {
	assign := setupCommand("milk", "config", "mcp", "assign", "adomnia", milkPrimaryAgent())
	if strings.ContainsAny(server[0], " \t") { // `mcp add` splits command= at spaces, quoted or not
		entry, err := indented(map[string]any{"name": "adomnia", "transport": "stdio", "command": server[0], "args": server[1:]})
		if err != nil {
			return "", err
		}
		return "# Add this to \"mcp_servers\" in ~/.milk/config.json, then run the last line.\n" + entry + "\n" + assign, nil
	}
	add := setupCommand("milk", "config", "mcp", "add", "name=adomnia", "transport=stdio", "command="+server[0], "args="+strings.Join(server[1:], ","))
	return add + "\n" + assign, nil
}

// milkPrimaryAgent reads the primary agent's name from Milk's configuration.
func milkPrimaryAgent() string {
	const unknown = "<agent>"
	root := os.Getenv("MILK_CONFIG_ROOT")
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return unknown
		}
		root = filepath.Join(home, ".milk")
	}
	data, err := os.ReadFile(filepath.Join(root, "config.json")) // #nosec G304 G703 -- Milk's own config folder, chosen by the local user
	if err != nil {
		return unknown
	}
	var config struct {
		Agent string `json:"agent"`
	}
	if err := json.Unmarshal(data, &config); err != nil || config.Agent == "" {
		return unknown
	}
	return config.Agent
}
