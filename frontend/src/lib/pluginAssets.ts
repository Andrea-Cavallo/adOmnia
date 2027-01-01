import type { Contribution } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/plugins/models'

// Loaded on first use: the plugin bindings and their models stay out of the startup bundle.
const pluginManager = () => import('../../bindings/github.com/Andrea-Cavallo/adOmnia/pluginmanager')

/** Contributions of every enabled, healthy plugin, straight from the backend. */
export async function getPluginContributions(): Promise<Contribution[]> {
  try {
    return await (await pluginManager()).GetContributions()
  } catch {
    return []
  }
}

/** Runs a declared plugin action through the sandboxed runtime. */
export async function executePluginContribution(pluginID: string, action: string) {
  return (await pluginManager()).ExecuteAction(pluginID, action, {})
}

export function decodePluginAsset(base64: string): Uint8Array {
  const binary = atob(base64)
  const bytes = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i)
  return bytes
}

export function decodePluginAssetText(base64: string): string {
  return new TextDecoder().decode(decodePluginAsset(base64))
}

/** Reads a text file of an enabled plugin's package (skin theme, stylesheet, web page). */
export async function readPluginAssetText(pluginID: string, relativePath: string): Promise<string> {
  const encoded = await (await pluginManager()).ReadPluginAsset(pluginID, relativePath)
  return decodePluginAssetText(encoded)
}
