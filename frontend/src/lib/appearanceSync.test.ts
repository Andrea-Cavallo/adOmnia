import { beforeEach, describe, expect, it, vi } from 'vitest'

const runtime = vi.hoisted(() => ({ emit: vi.fn(async () => true), handlers: [] as Array<(event: { data: unknown }) => void> }))
const saveSettings = vi.hoisted(() => vi.fn(async () => undefined))
vi.mock('@wailsio/runtime', () => ({
  Events: { Emit: runtime.emit, On: (_name: string, handler: (event: { data: unknown }) => void) => { runtime.handlers.push(handler); return () => undefined } },
}))
vi.mock('@/wailsjs/go/main/App', () => ({ LoadSettings: vi.fn(async () => '{}'), SaveSettings: saveSettings }))

import { useSettingsStore } from '@/stores/settings'
import { startAppearanceSync } from './appearanceSync'

const appearance = () => useSettingsStore.getState().settings.appearance
const settle = () => new Promise((resolve) => setTimeout(resolve, 5))
const receive = (data: unknown) => runtime.handlers.forEach((handler) => handler({ data }))

describe('appearance sync between windows', () => {
  let stop: () => void
  beforeEach(async () => {
    stop?.()
    runtime.handlers.length = 0
    useSettingsStore.setState({ loaded: false })
    stop = startAppearanceSync()
    await useSettingsStore.getState().load('{}')
    await settle()
    vi.clearAllMocks()
  })

  it('sends one message for the changes of a click, and none for loading or unrelated settings', async () => {
    useSettingsStore.getState().updateAppearance({ density: 'compact' })
    await settle()
    expect(runtime.emit).not.toHaveBeenCalled()
    useSettingsStore.getState().updateAppearance({ themeId: 'builtin-light', theme: 'light' })
    useSettingsStore.getState().updateAppearance({ accentColor: undefined, baseColor: '#FAF7F0' })
    await settle()
    expect(runtime.emit).toHaveBeenCalledTimes(1)
    expect(runtime.emit).toHaveBeenCalledWith('appearance:changed', expect.objectContaining({ look: expect.objectContaining({ themeId: 'builtin-light', theme: 'light', baseColor: '#FAF7F0' }) }))
  })

  it('applies the look of another window without saving or answering, and clears what it dropped', async () => {
    useSettingsStore.getState().updateAppearance({ density: 'compact', accentColor: '#FF0000', baseColor: '#0B1020' })
    await settle()
    vi.clearAllMocks()
    receive({ source: 'another-window', look: { themeId: 'builtin-light', theme: 'light', modeBases: { dark: '#0B1020' } } })
    await settle()
    expect(appearance()).toMatchObject({ themeId: 'builtin-light', theme: 'light', modeBases: { dark: '#0B1020' }, density: 'compact' })
    expect(appearance().accentColor).toBeUndefined()
    expect(appearance().baseColor).toBeUndefined()
    expect(runtime.emit).not.toHaveBeenCalled()
    expect(saveSettings).not.toHaveBeenCalled()
  })

  it('reports a look that could not be sent to the other windows', async () => {
    const report = vi.spyOn(console, 'error').mockImplementation(() => undefined)
    const failure = new Error('runtime closed')
    runtime.emit.mockRejectedValueOnce(failure)
    useSettingsStore.getState().updateAppearance({ themeId: 'builtin-light', theme: 'light' })
    await settle()
    expect(report).toHaveBeenCalledWith(expect.stringContaining('other windows'), failure)
    report.mockRestore()
  })

  it('started after the settings are loaded, stays silent until the look really changes', async () => {
    stop()
    stop = startAppearanceSync()
    useSettingsStore.getState().updateAppearance({ density: 'comfortable' })
    await settle()
    expect(runtime.emit).not.toHaveBeenCalled()
  })

  it('ignores its own message, which reaches every window', async () => {
    useSettingsStore.getState().updateAppearance({ themeId: 'builtin-light', theme: 'light' })
    await settle()
    const own = (runtime.emit.mock.calls as unknown as Array<[string, unknown]>)[0][1]
    useSettingsStore.getState().updateAppearance({ themeId: 'builtin-dark', theme: 'dark' })
    receive(own)
    expect(appearance().themeId).toBe('builtin-dark')
  })
})
