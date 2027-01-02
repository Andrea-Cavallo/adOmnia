// @vitest-environment happy-dom
import { act, useEffect } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Theme } from '@/stores/themes'

const mocks = vi.hoisted(() => ({
  loadAvailableThemes: vi.fn(),
  getActiveThemeId: vi.fn(),
  setActiveThemeId: vi.fn(),
  readPluginAssetText: vi.fn(),
  loadSkinStyles: vi.fn(),
  syncNativeIcon: vi.fn(),
  getAppIconForTheme: vi.fn(),
  updateAppearance: vi.fn(),
  save: vi.fn(),
  startAppearanceSync: vi.fn(),
}))

vi.mock('@/lib/appearanceSync', () => ({ startAppearanceSync: mocks.startAppearanceSync }))

vi.mock('@/lib/themeCatalog', () => ({
  loadAvailableThemes: mocks.loadAvailableThemes,
  inferThemeMode: (theme?: Theme | null) => theme?.meta?.mode === 'light' ? 'light' : 'dark',
}))

vi.mock('@/lib/themes-api', () => ({
  getActiveThemeId: mocks.getActiveThemeId,
  setActiveThemeId: mocks.setActiveThemeId,
}))

vi.mock('@/lib/pluginAssets', () => ({
  readPluginAssetText: mocks.readPluginAssetText,
}))

vi.mock('@/lib/skinStyleLoader', () => ({
  loadSkinStyles: mocks.loadSkinStyles,
}))

vi.mock('@/lib/native-icon-api', () => ({
  syncNativeIcon: mocks.syncNativeIcon,
}))

vi.mock('@/lib/brandAssets', () => ({
  getAppIconForTheme: mocks.getAppIconForTheme,
}))

vi.mock('@/stores/settings', async () => {
  const { create } = await import('zustand')
  return { useSettingsStore: create(() => ({})) }
})

import { usePluginsStore } from '@/stores/plugins'
import { useSettingsStore } from '@/stores/settings'
import { useThemesStore } from '@/stores/themes'
import { ThemeProvider, useThemeContext } from './ThemeProvider'

type SettingsState = ReturnType<typeof useSettingsStore.getState>

const initialThemesState = useThemesStore.getState()
const initialPluginsState = usePluginsStore.getState()

function resetSettings(): void {
  useSettingsStore.setState({
    appearancePreview: null,
    loaded: false,
    settings: {
      appearance: {
        themeId: '',
        baseColor: undefined,
        accentColor: undefined,
        jsonColors: {},
      },
    },
    updateAppearance: mocks.updateAppearance,
    save: mocks.save,
  } as unknown as SettingsState, true)
}

function makeTheme(id: string, overrides: Partial<Theme> = {}): Theme {
  return {
    id,
    name: id,
    author: 'test',
    version: '1.0.0',
    description: '',
    colors: { 'surface-0': '#15101F', accent: '#FF00FF' },
    fonts: { sans: 'Test Sans', mono: 'Test Mono', serif: 'Test Serif' },
    spacing: {},
    radii: {},
    shadows: {},
    meta: { mode: 'dark' },
    createdAt: '',
    updatedAt: '',
    ...overrides,
  }
}

function pluginTheme(id: string, skin: string, styles: string): Theme {
  return makeTheme(id, {
    meta: {
      mode: 'dark',
      skin,
      pluginId: 'acme',
      pluginStyles: styles,
      personalOverride: 'false',
    },
  })
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(resolver => {
    resolve = resolver
  })
  return { promise, resolve }
}

let host: HTMLDivElement
let root: Root
let applyTheme: ((theme: Theme) => void) | undefined

function CaptureThemeContext() {
  const context = useThemeContext()
  useEffect(() => {
    applyTheme = context.applyTheme
  }, [context])
  return null
}

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  resetSettings()
  useThemesStore.setState(initialThemesState, true)
  usePluginsStore.setState(initialPluginsState, true)
  mocks.loadAvailableThemes.mockResolvedValue([])
  mocks.getActiveThemeId.mockResolvedValue('')
  mocks.setActiveThemeId.mockResolvedValue(undefined)
  mocks.readPluginAssetText.mockResolvedValue('')
  mocks.loadSkinStyles.mockResolvedValue(undefined)
  mocks.syncNativeIcon.mockResolvedValue(undefined)
  mocks.getAppIconForTheme.mockReturnValue('about:blank')
  applyTheme = undefined
  host = document.body.appendChild(document.createElement('div'))
  root = createRoot(host)
})

afterEach(() => {
  act(() => root.unmount())
  host.remove()
  resetSettings()
  useThemesStore.setState(initialThemesState, true)
  usePluginsStore.setState(initialPluginsState, true)
  for (const element of document.querySelectorAll('style[data-plugin-skin], link[rel="icon"]')) element.remove()
  for (const attribute of ['data-theme', 'data-skin', 'data-custom-accent', 'data-custom-base']) {
    document.documentElement.removeAttribute(attribute)
  }
  document.documentElement.classList.remove('light', 'dark')
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

function configureSettings(themeId: string, personalColors = true): void {
  const state = useSettingsStore.getState()
  useSettingsStore.setState({
    loaded: true,
    appearancePreview: null,
    settings: {
      ...state.settings,
      appearance: {
        ...state.settings.appearance,
        themeId,
        baseColor: personalColors ? '#FF0000' : undefined,
        accentColor: personalColors ? '#00FF00' : undefined,
      },
    },
    updateAppearance: mocks.updateAppearance,
    save: mocks.save,
  })
}

async function flush(): Promise<void> {
  await act(async () => {
    await Promise.resolve()
    await Promise.resolve()
    await Promise.resolve()
  })
}

async function renderProvider(): Promise<void> {
  await act(async () => {
    root.render(<ThemeProvider><CaptureThemeContext /></ThemeProvider>)
    await Promise.resolve()
  })
  await flush()
}

describe('ThemeProvider look changes', () => {
  it('keeps the latest of two quick changes when the first one resolves last', async () => {
    const catalog = [makeTheme('builtin-dark'), makeTheme('builtin-light', { meta: { mode: 'light' } })]
    const slow = deferred<Theme[]>()
    mocks.loadAvailableThemes.mockReturnValueOnce(slow.promise).mockResolvedValue(catalog)
    configureSettings('builtin-dark', false)
    await renderProvider()
    await act(async () => configureSettings('builtin-light', false))
    await flush()
    expect(useThemesStore.getState().activeThemeId).toBe('builtin-light')
    await act(async () => slow.resolve(catalog))
    await flush()
    expect(useThemesStore.getState().activeThemeId).toBe('builtin-light')
    expect(document.documentElement.getAttribute('data-theme')).toBe('builtin-light')
    expect(mocks.setActiveThemeId).not.toHaveBeenCalledWith('builtin-dark')
  })

  it('stops the sync between windows on unmount', async () => {
    const stop = vi.fn()
    mocks.startAppearanceSync.mockReturnValue(stop)
    await renderProvider()
    await vi.waitFor(() => expect(mocks.startAppearanceSync).toHaveBeenCalledTimes(1))
    act(() => root.unmount())
    expect(stop).toHaveBeenCalledTimes(1)
  })

  it('never starts the sync when unmounted before it has loaded', async () => {
    act(() => root.render(<ThemeProvider>{null}</ThemeProvider>))
    act(() => root.unmount())
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 20)) })
    expect(mocks.startAppearanceSync).not.toHaveBeenCalled()
  })
})

describe('ThemeProvider plugin skins', () => {
  it('loads plugin CSS from the package and keeps skin colors despite personal appearance settings', async () => {
    const theme = pluginTheme('plugin:acme:neon', 'neon', 'skins/neon.css')
    mocks.loadAvailableThemes.mockResolvedValue([theme])
    mocks.getActiveThemeId.mockResolvedValue(theme.id)
    mocks.readPluginAssetText.mockResolvedValue('html[data-skin="neon"] { color-scheme: dark; }')
    configureSettings(theme.id)

    await renderProvider()

    expect(mocks.readPluginAssetText).toHaveBeenCalledWith('acme', 'skins/neon.css')
    expect(document.documentElement.getAttribute('data-theme')).toBe(theme.id)
    expect(document.documentElement.getAttribute('data-skin')).toBe('neon')
    expect(document.documentElement.style.getPropertyValue('--color-surface-0')).toBe('#15101F')
    const styles = document.head.querySelectorAll('style[data-plugin-skin]')
    expect(styles).toHaveLength(1)
    expect(styles[0].getAttribute('data-plugin-skin')).toBe('acme:neon')
    expect(styles[0].textContent).toContain('color-scheme: dark')
  })

  it('still applies personal colors to themes that do not opt out', async () => {
    const theme = makeTheme('ordinary-theme')
    mocks.loadAvailableThemes.mockResolvedValue([theme])
    mocks.getActiveThemeId.mockResolvedValue(theme.id)
    configureSettings(theme.id)

    await renderProvider()

    expect(document.documentElement.style.getPropertyValue('--color-surface-0')).toBe('#ff0000')
  })

  it('ignores late CSS responses after the active plugin skin changes', async () => {
    const builtin = makeTheme('builtin-dark')
    mocks.loadAvailableThemes.mockResolvedValue([builtin])
    mocks.getActiveThemeId.mockResolvedValue(builtin.id)
    configureSettings(builtin.id, false)
    await renderProvider()
    expect(applyTheme).toBeDefined()

    const firstCSS = deferred<string>()
    const secondCSS = deferred<string>()
    mocks.readPluginAssetText.mockImplementation((_pluginId: string, path: string) => {
      return path === 'skins/first.css' ? firstCSS.promise : secondCSS.promise
    })

    await act(async () => {
      applyTheme!(pluginTheme('plugin:acme:first', 'first', 'skins/first.css'))
      await Promise.resolve()
    })
    await act(async () => {
      applyTheme!(pluginTheme('plugin:acme:second', 'second', 'skins/second.css'))
      await Promise.resolve()
    })

    await act(async () => {
      firstCSS.resolve('first late css')
      await Promise.resolve()
    })
    expect(document.head.querySelector('style[data-plugin-skin]')).toBeNull()

    await act(async () => {
      secondCSS.resolve('second active css')
      await Promise.resolve()
    })
    const styles = document.head.querySelectorAll('style[data-plugin-skin]')
    expect(styles).toHaveLength(1)
    expect(styles[0].getAttribute('data-plugin-skin')).toBe('acme:second')
    expect(styles[0].textContent).toBe('second active css')
  })
})
