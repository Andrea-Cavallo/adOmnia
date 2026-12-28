package main

import (
	"path/filepath"

	"github.com/Andrea-Cavallo/adOmnia/internal/mcpsetup"
)

// MCPSetup is the guided connection of MCP clients to this adOmnia.
type MCPSetup struct{ *mcpsetup.Setup }

func NewMCPSetup(freshInstall bool) *MCPSetup {
	return &MCPSetup{Setup: mcpsetup.New(currentExecutable, filepath.Join(dataDir(), "mcp-setup"), freshInstall)}
}
