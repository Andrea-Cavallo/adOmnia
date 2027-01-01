import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Contribution } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/plugins/models'

const bindings = vi.hoisted(() => ({
  ExecuteAction: vi.fn(),
  GetContributions: vi.fn(),
  ReadPluginAsset: vi.fn(),
}))

vi.mock('../../bindings/github.com/Andrea-Cavallo/adOmnia/pluginmanager', () => bindings)

import {
  decodePluginAsset,
  decodePluginAssetText,
  executePluginContribution,
  getPluginContributions,
  readPluginAssetText,
} from './pluginAssets'

const contribution = {
  pluginId: 'acme',
  pluginName: 'Acme',
  kind: 'view',
  id: 'dashboard',
  title: 'Dashboard',
  web: 'web/index.html',
} as Contribution

function base64Utf8(text: string): string {
  return btoa(String.fromCharCode(...new TextEncoder().encode(text)))
}

beforeEach(() => {
  vi.resetAllMocks()
})

describe('plugin assets', () => {
  it('returns backend contributions and fails closed when the backend is unavailable', async () => {
    bindings.GetContributions.mockResolvedValueOnce([contribution])
    await expect(getPluginContributions()).resolves.toEqual([contribution])

    bindings.GetContributions.mockRejectedValueOnce(new Error('backend unavailable'))
    await expect(getPluginContributions()).resolves.toEqual([])
  })

  it('executes a declared contribution with an empty argument object', async () => {
    bindings.ExecuteAction.mockResolvedValueOnce({ success: true, data: { ok: true } })
    await expect(executePluginContribution('acme', 'ping')).resolves.toEqual({ success: true, data: { ok: true } })
    expect(bindings.ExecuteAction).toHaveBeenCalledExactlyOnceWith('acme', 'ping', {})

    bindings.ExecuteAction.mockRejectedValueOnce(new Error('action failed'))
    await expect(executePluginContribution('acme', 'ping')).rejects.toThrow('action failed')
  })

  it('decodes arbitrary bytes without changing their values', () => {
    const encoded = btoa(String.fromCharCode(0, 255, 65))
    expect(Array.from(decodePluginAsset(encoded))).toEqual([0, 255, 65])
  })

  it('decodes UTF-8 text instead of treating bytes as Latin-1', () => {
    expect(decodePluginAssetText(base64Utf8('{"name":"Città 🚀"}'))).toBe('{"name":"Città 🚀"}')
  })

  it('reads the requested plugin asset and propagates backend errors', async () => {
    bindings.ReadPluginAsset.mockResolvedValueOnce(base64Utf8('body { color: red; }'))
    await expect(readPluginAssetText('acme', 'web/style.css')).resolves.toBe('body { color: red; }')
    expect(bindings.ReadPluginAsset).toHaveBeenCalledExactlyOnceWith('acme', 'web/style.css')

    bindings.ReadPluginAsset.mockRejectedValueOnce(new Error('missing asset'))
    await expect(readPluginAssetText('acme', 'web/missing.css')).rejects.toThrow('missing asset')
  })
})
