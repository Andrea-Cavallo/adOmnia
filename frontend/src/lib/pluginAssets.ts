import {
  GetContributions,
  ReadPluginAsset,
} from '../../bindings/github.com/Andrea-Cavallo/adOmnia/pluginmanager'
import type { Contribution } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/plugins/models'

/** Contributions of every enabled, healthy plugin, straight from the backend. */
export async function getPluginContributions(): Promise<Contribution[]> {
  try {
    return await GetContributions()
  } catch {
    return []
  }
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
  const encoded = await ReadPluginAsset(pluginID, relativePath)
  return decodePluginAssetText(encoded)
}
