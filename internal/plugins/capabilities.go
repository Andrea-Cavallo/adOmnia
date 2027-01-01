package plugins

import (
	"strings"
)

// Capability model: plugin permissions are capability strings. Flat legacy
// names ("http", "storage", "notifications", "env") keep working; granular
// capabilities add scoped grants:
//
//	project.read / project.write   Code Studio project files
//	editor.read / editor.write     the active editor document
//	vcs.read                       repository status and history
//	net:<host>                     HTTPS fetch to that host ("net:*.example.com" covers subdomains)
//	fs.read:<path> / fs.write:<path>  files under that path (subtree grant)
//	process:<program>              running that program
//	clipboard / clipboard.read     clipboard write / read
//	secrets                        secret storage access
//	ide.commands                   running any IDE action
//
// A grant covers the exact capability, "*" covers everything, an fs grant
// covers its subtree, and a "net:*.host" grant covers that host's subdomains.

// hasCapability reports whether the granted list allows the required capability.
func hasCapability(granted []string, required string) bool {
	required = strings.ToLower(strings.TrimSpace(required))
	if required == "" {
		return false
	}
	for _, grant := range granted {
		grant = strings.ToLower(strings.TrimSpace(grant))
		if grant == "*" || grant == required {
			return true
		}
		// Filesystem subtree grant: "fs.read:/data" covers "fs.read:/data/sub/file".
		if strings.HasPrefix(required, grant+"/") {
			return true
		}
		// Host wildcard grant: "net:*.example.com" covers "net:api.example.com".
		if strings.HasPrefix(grant, "net:*.") && strings.HasPrefix(required, "net:") {
			suffix := strings.TrimPrefix(grant, "net:*.")
			host := strings.TrimPrefix(required, "net:")
			if host == suffix || strings.HasSuffix(host, "."+suffix) {
				return true
			}
		}
	}
	return false
}

// capabilityRisks maps a capability (or its scope prefix before ":") to the
// risk shown to the user at install time: low, medium or high.
var capabilityRisks = map[string]string{
	"project.read":   "low",
	"editor.read":    "low",
	"vcs.read":       "low",
	"storage":        "low",
	"notifications":  "low",
	"env":            "low",
	"editor.write":   "medium",
	"http":           "medium",
	"net":            "medium",
	"clipboard":      "medium",
	"clipboard.read": "medium",
	"secrets":        "medium",
	"project.write":  "high",
	"fs.read":        "high",
	"fs.write":       "high",
	"process":        "high",
	"ide.commands":   "high",
}

// CapabilityRisk returns the risk level of a capability for display: low,
// medium, high, or "unknown" for capabilities the host does not know.
func CapabilityRisk(capability string) string {
	capability = strings.ToLower(strings.TrimSpace(capability))
	if risk, ok := capabilityRisks[capability]; ok {
		return risk
	}
	scope := capability
	if i := strings.IndexByte(scope, ':'); i >= 0 {
		scope = scope[:i]
	}
	if risk, ok := capabilityRisks[scope]; ok {
		return risk
	}
	return "unknown"
}

// HasCapability reports whether an enabled, healthy plugin is granted a
// capability. It is the single enforcement point for host APIs that serve
// plugin web views and contributions.
func (pm *PluginManager) HasCapability(pluginID, capability string) bool {
	inst, err := pm.enabledPluginCopy(pluginID)
	if err != nil {
		return false
	}
	return hasCapability(inst.Manifest.Permissions, capability)
}

// CapabilityRiskFor returns the display risk of a capability. Exposed as a
// binding so the frontend renders the same table the backend enforces.
func (pm *PluginManager) CapabilityRiskFor(capability string) string {
	return CapabilityRisk(capability)
}
