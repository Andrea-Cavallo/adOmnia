package codestudio

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Plugin host APIs for plugin web views: project listing and file reads inside
// trusted Code Studio projects. Every call is gated by the plugin's
// capabilities, checked against the attached plugin manager; the project trust
// model applies like for every other Code Studio tool.

// maxPluginHostFileBytes caps a single project file read through the plugin host.
const maxPluginHostFileBytes = 1 << 20

// PluginHostProject is one open, trusted Code Studio project as seen by a plugin.
type PluginHostProject struct {
	SessionID string `json:"sessionId"`
	Name      string `json:"name"`
	RootPath  string `json:"rootPath"`
}

// PluginHostProjects lists the open sessions whose project is trusted.
// Requires the plugin's "project.read" capability.
func (s *Service) PluginHostProjects(pluginID string) ([]PluginHostProject, error) {
	if !s.pluginCapability(pluginID, "project.read") {
		return nil, fmt.Errorf("permission denied: project list requires the project.read capability")
	}
	sessions, err := s.ListSessions()
	if err != nil {
		return nil, err
	}
	out := make([]PluginHostProject, 0, len(sessions))
	for _, session := range sessions {
		if session.Project.Authorization != AuthorizationPermitted {
			continue
		}
		out = append(out, PluginHostProject{
			SessionID: string(session.ID),
			Name:      session.Project.Name,
			RootPath:  session.Project.RealPath,
		})
	}
	return out, nil
}

// PluginHostReadFile reads a text file inside a trusted project.
// Requires the "project.read" capability; the path must stay inside the
// project root, symlinks included, and the file within the size cap.
func (s *Service) PluginHostReadFile(pluginID, sessionID, relativePath string) (string, error) {
	if !s.pluginCapability(pluginID, "project.read") {
		return "", fmt.Errorf("permission denied: file read requires the project.read capability")
	}
	session, err := s.session(sessionID)
	if err != nil {
		return "", err
	}
	if session.Project.Authorization != AuthorizationPermitted {
		return "", fmt.Errorf("trust the project before reading files")
	}
	path, err := resolveInsideProjectRoot(session.Project.RealPath, relativePath)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("file unavailable: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular file: %s", relativePath)
	}
	if info.Size() > maxPluginHostFileBytes {
		return "", fmt.Errorf("file exceeds %d bytes: %s", maxPluginHostFileBytes, relativePath)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("failed to read file: %w", err)
	}
	return string(data), nil
}

// pluginCapability checks a capability of an enabled plugin against the
// attached plugin manager.
func (s *Service) pluginCapability(pluginID, capability string) bool {
	s.extensions.mu.Lock()
	manager := s.extensions.manager
	s.extensions.mu.Unlock()
	if manager == nil {
		return false
	}
	return manager.HasCapability(pluginID, capability)
}

// resolveInsideProjectRoot joins relativePath to the project root, refusing
// absolute paths, traversal outside the root and symlink escapes.
func resolveInsideProjectRoot(root, relativePath string) (string, error) {
	clean := strings.ReplaceAll(strings.TrimSpace(relativePath), "\\", "/")
	if clean == "" || strings.HasPrefix(clean, "/") || strings.Contains(clean, ":") {
		return "", fmt.Errorf("path must be relative to the project root: %s", relativePath)
	}
	target := filepath.Clean(filepath.Join(root, filepath.FromSlash(clean)))
	if !pathInsideRoot(root, target) {
		return "", fmt.Errorf("path escapes the project root: %s", relativePath)
	}
	resolved, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", fmt.Errorf("file unavailable: %w", err)
	}
	if !pathInsideRoot(root, resolved) {
		return "", fmt.Errorf("path escapes the project root through a link: %s", relativePath)
	}
	return resolved, nil
}

// pathInsideRoot reports whether target stays inside root after cleaning.
func pathInsideRoot(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
