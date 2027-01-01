// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Contribution } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/plugins/models'
import type { PluginInstance } from '@/stores/plugins'

const mocks = vi.hoisted(() => ({
  ExecuteAction: vi.fn(),
  getPluginContributions: vi.fn(),
  noop: vi.fn(),
}))

vi.mock('../../../bindings/github.com/Andrea-Cavallo/adOmnia/pluginmanager', () => ({
  ExecuteAction: mocks.ExecuteAction,
}))

vi.mock('@/lib/pluginAssets', () => ({
  getPluginContributions: mocks.getPluginContributions,
}))

vi.mock('@/lib/uiI18n', () => {
  const translate = (key: string) => key
  return { useUiTranslation: () => translate, useNavigationTranslation: () => translate }
})

vi.mock('@/lib/commandPalette', () => ({
  COMMAND_PALETTE_PANELS: [],
  COMMAND_PALETTE_DEEP_LINKS: [],
  fuzzyScore: (query: string, text: string) => {
    const normalized = query.trim().toLowerCase()
    if (!normalized) return 0
    return text.toLowerCase().includes(normalized) ? 1 : null
  },
}))

vi.mock('@/lib/featureRegistry', () => ({ isFeatureVisible: () => true }))
vi.mock('@/lib/entities/dispatch', () => ({ dispatchToPanel: mocks.noop }))
vi.mock('@/lib/entities/router', () => ({ actionsFor: () => [], openEntity: mocks.noop }))
vi.mock('@/lib/entities/paletteItems', () => ({ entityPaletteItems: () => [], symbolPaletteItems: () => [] }))
vi.mock('@/lib/code-studio-lsp-api', () => ({ requestWorkspaceSymbols: mocks.noop }))
vi.mock('@/lib/devsession/paletteCommands', () => ({ devSessionCommands: () => [] }))
vi.mock('@/components/ai/AiStudioIcon', () => ({ AiStudioIcon: () => null }))

vi.mock('@/stores/app', () => ({
  useAppStore: (selector: (state: unknown) => unknown) => selector({ setActiveRail: mocks.noop }),
}))
vi.mock('@/stores/collections', () => ({
  useCollectionsStore: (selector: (state: unknown) => unknown) => selector({ collections: [], activeWorkspaceId: null }),
}))
vi.mock('@/stores/environments', () => ({
  useEnvironmentsStore: (selector: (state: unknown) => unknown) => selector({ environments: [], activeEnvId: null, setActiveEnv: mocks.noop }),
}))
vi.mock('@/stores/tabs', () => ({
  useTabsStore: (selector: (state: unknown) => unknown) => selector({ tabs: [], openTab: mocks.noop, newTab: mocks.noop, openToolTab: mocks.noop }),
}))
vi.mock('@/stores/settings', () => ({
  useSettingsStore: (selector: (state: unknown) => unknown) => selector({ settings: { features: {} } }),
}))
vi.mock('@/stores/codeStudio', () => ({
  useCodeStudioStore: (selector: (state: unknown) => unknown) => selector({ activeSessionId: null }),
}))
vi.mock('@/stores/devcontext', () => {
  const state = { snapshots: {}, errors: {} }
  const store = (selector: (value: unknown) => unknown) => selector(state)
  return {
    useDevContextStore: Object.assign(store, {
      getState: () => ({ ...state, ensure: mocks.noop }),
    }),
  }
})
vi.mock('@/stores/devSession', () => ({
  useDevSessionStore: (selector: (state: unknown) => unknown) => selector({}),
  useLiveCore: mocks.noop,
}))

import { usePluginsStore } from '@/stores/plugins'
import { CommandPalette } from './CommandPalette'

function makeContribution(overrides: Partial<Contribution> = {}): Contribution {
  return {
    pluginId: 'acme',
    pluginName: 'Acme',
    kind: 'command',
    id: 'ping',
    title: 'Ping',
    action: 'ping',
    ...overrides,
  } as Contribution
}

let host: HTMLDivElement
let root: Root
const onClose = vi.fn<() => void>()

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  mocks.ExecuteAction.mockResolvedValue({ success: true })
  mocks.getPluginContributions.mockResolvedValue([])
  usePluginsStore.setState({ plugins: [], selectedPlugin: null })
  onClose.mockClear()
  host = document.body.appendChild(document.createElement('div'))
  root = createRoot(host)
})

afterEach(() => {
  act(() => root.unmount())
  host.remove()
  vi.unstubAllGlobals()
})

async function renderPalette(): Promise<void> {
  await act(async () => {
    root.render(<CommandPalette open onClose={onClose} />)
    await Promise.resolve()
    await Promise.resolve()
  })
}

async function typeQuery(value: string): Promise<void> {
  await act(async () => {
    const input = host.querySelector('input')!
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, value)
    input.dispatchEvent(new Event('input', { bubbles: true }))
    await Promise.resolve()
  })
}

async function click(element: Element): Promise<void> {
  await act(async () => {
    element.dispatchEvent(new MouseEvent('click', { bubbles: true }))
    await Promise.resolve()
  })
}

describe('CommandPalette plugin commands', () => {
  it('shows only actionable commands and executes the selected plugin action', async () => {
    mocks.getPluginContributions.mockResolvedValue([
      makeContribution(),
      makeContribution({ id: 'hidden', title: 'Hidden', action: undefined }),
      makeContribution({ id: 'status', title: 'Ping status', kind: 'statusBar', action: 'status' }),
    ])
    await renderPalette()
    await typeQuery('Ping')

    const matches = [...host.querySelectorAll('button')].filter(button => button.textContent?.includes('Ping'))
    expect(matches).toHaveLength(1)
    expect(matches[0].textContent).toContain('Acme')
    expect(matches[0].textContent).toContain('Plugins')

    await click(matches[0])
    expect(onClose).toHaveBeenCalledTimes(1)
    expect(mocks.ExecuteAction).toHaveBeenCalledExactlyOnceWith('acme', 'ping', {})
  })

  it('reloads plugin commands when the plugin list changes', async () => {
    mocks.getPluginContributions
      .mockResolvedValueOnce([])
      .mockResolvedValueOnce([makeContribution()])
    await renderPalette()
    await typeQuery('Ping')
    expect(host.textContent).toContain('No commands match')

    await act(async () => {
      usePluginsStore.setState({ plugins: [{} as PluginInstance] })
      await Promise.resolve()
      await Promise.resolve()
    })

    expect(mocks.getPluginContributions).toHaveBeenCalledTimes(2)
    expect([...host.querySelectorAll('button')].some(button => button.textContent?.includes('Ping'))).toBe(true)
  })
})
