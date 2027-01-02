// @vitest-environment happy-dom
import { act, useEffect } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ThemeProvider } from '@/components/themes/ThemeProvider'
import { useSettingsStore } from '@/stores/settings'
import { useThemesStore, type Theme } from '@/stores/themes'
import { useQuickLook, type QuickLook } from '@/components/themes/useQuickLook'
import { StatusBar } from './StatusBar'

const theme = (id: string, mode: 'dark' | 'light'): Theme => ({
  id, name: id, author: '', version: '1', description: '', colors: { 'surface-0': mode === 'dark' ? '#000000' : '#FFFFFF' },
  fonts: { sans: '', mono: '', serif: '' }, spacing: {}, radii: {}, shadows: {}, meta: { mode }, createdAt: '', updatedAt: '',
})
const THEMES = [theme('builtin-dark', 'dark'), theme('builtin-light', 'light'), theme('builtin-anthracite', 'dark'), theme('midnight', 'dark')]

vi.mock('@/lib/themeCatalog', async (load) => ({ ...await load<typeof import('@/lib/themeCatalog')>(), loadAvailableThemes: async () => THEMES }))
vi.mock('@/lib/themes-api', () => ({ getActiveThemeId: async () => '', setActiveThemeId: async () => true }))
vi.mock('@/lib/native-icon-api', () => ({ syncNativeIcon: vi.fn() }))
vi.mock('@/lib/skinStyleLoader', () => ({ loadSkinStyles: async () => undefined }))
vi.mock('@/wailsjs/go/main/App', () => ({ LoadSettings: vi.fn(async () => '{}'), SaveSettings: vi.fn(async () => undefined) }))
vi.mock('./HubStudio', () => ({ HubContext: () => null }))
vi.mock('./ResourceStatus', () => ({ ResourceStatus: () => null }))
vi.mock('./RequestRoutePicker', () => ({ RequestRoutePicker: () => null }))
vi.mock('@/components/plugins/PluginStatusItems', () => ({ PluginStatusItems: () => null }))

let root: Root
/** What another place of the app (the Code Studio View menu) gets from the same hook. */
let shared: ReturnType<typeof useQuickLook>
function Elsewhere() {
  const quickLook = useQuickLook()
  useEffect(() => { shared = quickLook })
  return null
}
let host: HTMLDivElement
const appearance = () => useSettingsStore.getState().settings.appearance
const button = (label: string) => host.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`)!
const pressed = () => ['Dark theme', 'Light theme', 'Anthracite theme'].filter((label) => button(label).getAttribute('aria-pressed') === 'true')
const settle = () => act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)) })
const click = async (label: string) => { act(() => button(label).click()); await settle() }
const toggle = async () => {
  act(() => { window.dispatchEvent(new KeyboardEvent('keydown', { key: 'L', ctrlKey: true, shiftKey: true })) })
  await settle()
}
const start = async (patch: Partial<ReturnType<typeof appearance>>) => {
  useSettingsStore.setState((state) => ({ loaded: true, settings: { ...state.settings, appearance: { ...state.settings.appearance, modeBases: undefined, baseColor: undefined, accentColor: undefined, signalColor: undefined, ...patch } } }))
  await act(async () => { root.render(<ThemeProvider><StatusBar /><Elsewhere /></ThemeProvider>) })
  await settle()
}

describe('StatusBar quick looks', () => {
  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    useThemesStore.setState({ themes: [], activeThemeId: '' })
    host = document.createElement('div')
    root = createRoot(host)
  })
  afterEach(() => { act(() => root.unmount()); vi.unstubAllGlobals() })

  it('switches between Dark, White and Anthracite with exactly one pressed', async () => {
    await start({ themeId: 'builtin-dark', theme: 'dark' })
    expect(pressed()).toEqual(['Dark theme'])
    await click('Light theme')
    expect(pressed()).toEqual(['Light theme'])
    expect(appearance()).toMatchObject({ themeId: 'builtin-light', theme: 'light' })
    await click('Anthracite theme')
    expect(pressed()).toEqual(['Anthracite theme'])
    expect(appearance()).toMatchObject({ themeId: 'builtin-anthracite', theme: 'dark' })
    await click('Dark theme')
    expect(pressed()).toEqual(['Dark theme'])
  })

  it('shows Dark pressed for another dark skin', async () => {
    await start({ themeId: 'midnight', theme: 'dark' })
    expect(pressed()).toEqual(['Dark theme'])
  })

  it('a click gives the default colors of the mode and keeps the base of the mode it leaves', async () => {
    await start({ themeId: 'builtin-dark', theme: 'dark', baseColor: '#0B1020', accentColor: '#FF0000', signalColor: '#00FF00', modeBases: { light: '#FAF7F0' } })
    await click('Light theme')
    expect(appearance().baseColor).toBeUndefined()
    expect(appearance().accentColor).toBeUndefined()
    expect(appearance().signalColor).toBeUndefined()
    expect(appearance().modeBases).toEqual({ dark: '#0B1020', light: undefined })
  })

  it.each<[QuickLook, string]>([['light', 'Light theme'], ['anthracite', 'Anthracite theme'], ['dark', 'Dark theme']])('applying %s elsewhere is the same as the status bar click', async (look, label) => {
    const custom = { themeId: 'midnight', theme: 'dark' as const, baseColor: '#0B1020', accentColor: '#FF0000', signalColor: '#00FF00', modeBases: { light: '#FAF7F0' } }
    await start(custom)
    act(() => shared.applyLook(look))
    await settle()
    const fromMenu = appearance()
    expect(pressed()).toEqual([label])
    expect(shared.look).toBe(look)

    act(() => useSettingsStore.getState().updateAppearance(custom))
    await settle()
    expect(pressed()).toEqual(['Dark theme'])
    await click(label)
    expect(appearance()).toEqual(fromMenu)
  })

  it('Ctrl+Shift+L restores the base color remembered for each mode', async () => {
    await start({ themeId: 'builtin-dark', theme: 'dark', baseColor: '#0B1020', accentColor: '#FF0000', modeBases: { light: '#FAF7F0' } })
    await toggle()
    expect(appearance()).toMatchObject({ themeId: 'builtin-light', theme: 'light', baseColor: '#FAF7F0', accentColor: '#FF0000' })
    await toggle()
    expect(appearance()).toMatchObject({ themeId: 'builtin-dark', theme: 'dark', baseColor: '#0B1020', accentColor: '#FF0000' })
  })
})
