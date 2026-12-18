package main

import (
	"os"
	"path/filepath"

	"github.com/Andrea-Cavallo/adOmnia/internal/adomniacli"
)

// AgentConnectInfo is what Settings → Agents shows: this executable and the MCP config of each client.
type AgentConnectInfo struct {
	Executable string                   `json:"executable"`
	Configs    []adomniacli.AgentConfig `json:"configs"`
}

// AgentConnect returns the `adomnia mcp` configuration for the common agents, pointing at the running
// executable. write adds --write (changes, saves and tool runs).
func (a *App) AgentConnect(write bool) (AgentConnectInfo, error) {
	executable, err := os.Executable()
	if err != nil {
		return AgentConnectInfo{}, err
	}
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	return AgentConnectInfo{Executable: executable, Configs: adomniacli.AgentConfigs(executable, write)}, nil
}
