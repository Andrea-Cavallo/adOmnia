package hubagent

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/procutil"
)

const listTimeout = 20 * time.Second

// otherServers name the MCP servers a CLI would load besides adOmnia in folder. Claude needs none of
// this: --strict-mcp-config leaves them out.
var otherServers = map[string]func(executable, folder string) ([]string, error){
	"codex": func(executable, folder string) ([]string, error) {
		return listOthers(executable, folder, codexServers, append(slices.Clone(codexWithoutPlugins), "mcp", "list", "--json")...)
	},
	"opencode": func(executable, folder string) ([]string, error) {
		return listOthers(executable, folder, openCodeServers, "debug", "config")
	},
}

// codexWithoutPlugins: a server of a Codex plugin cannot be turned off by name.
var codexWithoutPlugins = []string{"--disable", "plugins", "--disable", "apps"}

var serverName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func listOthers(executable, folder string, parse func([]byte) ([]string, error), arguments ...string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
	defer cancel()
	command := procutil.CommandContext(ctx, executable, arguments...)
	command.Dir = folder
	output, err := command.Output()
	if err != nil {
		return nil, err
	}
	names, err := parse(output)
	if err != nil {
		return nil, err
	}
	names = slices.DeleteFunc(names, func(name string) bool { return name == "adomnia" })
	for _, name := range names {
		if !serverName.MatchString(name) {
			return nil, fmt.Errorf("the MCP server %q cannot be turned off for one session", name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

func codexServers(output []byte) ([]string, error) {
	var servers []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(output, &servers); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(servers))
	for _, server := range servers {
		names = append(names, server.Name)
	}
	return names, nil
}

// openCodeServers reads the resolved configuration: one object in v1, a list of sources since v2, where
// the servers moved under mcp.servers.
func openCodeServers(output []byte) ([]string, error) {
	var config any
	if err := json.Unmarshal(output, &config); err != nil {
		return nil, err
	}
	sources, ok := config.([]any)
	if !ok {
		sources = []any{map[string]any{"info": config}}
	}
	var names []string
	for _, source := range sources {
		entry, _ := source.(map[string]any)
		info, _ := entry["info"].(map[string]any)
		servers, _ := info["mcp"].(map[string]any)
		if nested, ok := servers["servers"].(map[string]any); ok {
			names = slices.AppendSeq(names, maps.Keys(nested))
			continue
		}
		names = slices.AppendSeq(names, maps.Keys(servers))
	}
	return names, nil
}
