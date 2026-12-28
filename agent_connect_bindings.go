package main

import "github.com/Andrea-Cavallo/adOmnia/internal/adomniacli"

// AgentConnectInfo is what Settings → Agents shows: this executable and the MCP config of each client.
type AgentConnectInfo struct {
	Executable string                   `json:"executable"`
	Configs    []adomniacli.AgentConfig `json:"configs"`
}

// AgentConnect returns the `adomnia mcp` configuration for the common agents, pointing at the running
// executable. write adds --write (changes, saves and tool runs).
func (a *App) AgentConnect(write bool) (AgentConnectInfo, error) {
	executable, err := currentExecutable()
	if err != nil {
		return AgentConnectInfo{}, err
	}
	return AgentConnectInfo{Executable: executable, Configs: adomniacli.AgentConfigs(executable, write)}, nil
}
