import { beforeEach, describe, expect, it, vi } from 'vitest'

const fixture = vi.hoisted(() => ({
  contributions: [] as Array<Record<string, unknown>>,
  assets: {} as Record<string, string>,
  validation: { valid: true, errors: [] as string[] },
}))

vi.mock('../../bindings/github.com/Andrea-Cavallo/adOmnia/pluginmanager', () => ({
  GetContributions: vi.fn(async () => fixture.contributions),
  ReadPluginAsset: vi.fn(async (pluginID: string, path: string) => {
    const key = `${pluginID}/${path}`
    if (!(key in fixture.assets)) throw new Error(`missing asset ${key}`)
    return fixture.assets[key]
  }),
}))

vi.mock('@/lib/themes-api', () => ({
  validateTheme: vi.fn(async () => fixture.validation),
}))

import { loadPluginSkins } from './pluginSkins'
import { decodePluginAssetText } from './pluginAssets'

const themeJSON = JSON.stringify({
  name: 'Miami',
  colors: { 'surface-0': '#15101F', 'text-1': '#FFF3EE' },
  fonts: { sans: 'Inter', mono: 'JetBrains Mono', serif: 'Georgia' },
})

const skinContribution = {
  pluginId: 'acme',
  pluginName: 'Acme',
  kind: 'skin',
  id: 'miami',
  title: 'Miami',
  theme: 'skins/miami.json',
  styles: 'skins/miami.css',
}

beforeEach(() => {
  fixture.contributions = [skinContribution]
  fixture.assets = { 'acme/skins/miami.json': btoa(themeJSON) }
  fixture.validation = { valid: true, errors: [] }
})

describe('plugin skins', () => {
  it('loads a declared skin with a plugin-namespaced id and meta annotations', async () => {
    const themes = await loadPluginSkins()
    expect(themes).toHaveLength(1)
    const theme = themes[0]
    expect(theme.id).toBe('plugin:acme:miami')
    expect(theme.name).toBe('Miami')
    expect(theme.meta?.skin).toBe('miami')
    expect(theme.meta?.pluginId).toBe('acme')
    expect(theme.meta?.pluginStyles).toBe('skins/miami.css')
  })

  it('keeps meta keys declared by the theme JSON (personalOverride)', async () => {
    fixture.assets['acme/skins/miami.json'] = btoa(
      JSON.stringify({ ...JSON.parse(themeJSON), meta: { personalOverride: 'false', mode: 'dark' } }),
    )
    const themes = await loadPluginSkins()
    expect(themes[0].meta?.personalOverride).toBe('false')
    expect(themes[0].meta?.mode).toBe('dark')
    expect(themes[0].meta?.skin).toBe('miami')
  })

  it('skips skins that fail theme validation', async () => {
    fixture.validation = { valid: false, errors: ['missing required color token: accent'] }
    const spy = vi.spyOn(console, 'error').mockImplementation(() => undefined)
    await expect(loadPluginSkins()).resolves.toEqual([])
    expect(spy).toHaveBeenCalled()
    spy.mockRestore()
  })

  it('skips skins whose asset is missing or not JSON', async () => {
    fixture.assets = {}
    const spy = vi.spyOn(console, 'error').mockImplementation(() => undefined)
    await expect(loadPluginSkins()).resolves.toEqual([])
    fixture.assets = { 'acme/skins/miami.json': btoa('{nope') }
    await expect(loadPluginSkins()).resolves.toEqual([])
    spy.mockRestore()
  })

  it('ignores non-skin contributions and returns empty without skins', async () => {
    fixture.contributions = [{ ...skinContribution, kind: 'command' }]
    await expect(loadPluginSkins()).resolves.toEqual([])
    fixture.contributions = []
    await expect(loadPluginSkins()).resolves.toEqual([])
  })

  it('decodes base64 assets as UTF-8 text', () => {
    // Go base64-encodes the UTF-8 bytes; btoa alone would encode Latin-1.
    const utf8Base64 = (text: string) => btoa(String.fromCharCode(...new TextEncoder().encode(text)))
    expect(decodePluginAssetText(utf8Base64('{"a":"à"}'))).toBe('{"a":"à"}')
  })
})
