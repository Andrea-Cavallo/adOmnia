/**
 * Frontend mirror of the plugin capability model (internal/plugins/capabilities.go).
 * The backend is the enforcement authority for every data-access call; this
 * mirror only gates interactive UI flows (editor edits, dialogs) and renders
 * risk badges. Keep the semantics and the risk table in sync with the Go code.
 */

export type CapabilityRisk = 'low' | 'medium' | 'high' | 'unknown'

export function hasCapability(granted: string[] | undefined, required: string): boolean {
  const wanted = required.trim().toLowerCase()
  if (!wanted) return false
  for (const raw of granted ?? []) {
    const grant = raw.trim().toLowerCase()
    if (grant === '*' || grant === wanted) return true
    // Filesystem subtree grant: "fs.read:/data" covers "fs.read:/data/sub/file".
    if (wanted.startsWith(grant + '/')) return true
    // Host wildcard grant: "net:*.example.com" covers "net:api.example.com".
    if (grant.startsWith('net:*.') && wanted.startsWith('net:')) {
      const suffix = grant.slice('net:*.'.length)
      const host = wanted.slice('net:'.length)
      if (host === suffix || host.endsWith('.' + suffix)) return true
    }
  }
  return false
}

const CAPABILITY_RISKS: Record<string, CapabilityRisk> = {
  'project.read': 'low',
  'editor.read': 'low',
  'vcs.read': 'low',
  storage: 'low',
  notifications: 'low',
  env: 'low',
  'editor.write': 'medium',
  http: 'medium',
  net: 'medium',
  clipboard: 'medium',
  'clipboard.read': 'medium',
  secrets: 'medium',
  'project.write': 'high',
  'fs.read': 'high',
  'fs.write': 'high',
  process: 'high',
  'ide.commands': 'high',
}

export function capabilityRisk(capability: string): CapabilityRisk {
  const cap = capability.trim().toLowerCase()
  const exact = CAPABILITY_RISKS[cap]
  if (exact) return exact
  const scope = cap.includes(':') ? cap.slice(0, cap.indexOf(':')) : cap
  return CAPABILITY_RISKS[scope] ?? 'unknown'
}
