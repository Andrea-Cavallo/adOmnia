package main

import (
	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
)

// PluginHostProjects lists the open, trusted Code Studio projects for a plugin
// web view. Requires the plugin's project.read capability.
func (g *GoIDE) PluginHostProjects(pluginID string) ([]codestudio.PluginHostProject, error) {
	return g.service.PluginHostProjects(pluginID)
}

// PluginHostReadFile reads a text file inside a trusted project for a plugin
// web view. Requires the plugin's project.read capability; the path must stay
// inside the project root.
func (g *GoIDE) PluginHostReadFile(pluginID, sessionID, relativePath string) (string, error) {
	return g.service.PluginHostReadFile(pluginID, sessionID, relativePath)
}
