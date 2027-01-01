// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Contribution } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/plugins/models'
import type { PluginInstance } from '@/stores/plugins'

const mocks = vi.hoisted(() => ({
  executePluginContribution: vi.fn(),
  getPluginContributions: vi.fn(),
}))

vi.mock('@/lib/pluginAssets', () => ({
  executePluginContribution: mocks.executePluginContribution,
  getPluginContributions: mocks.getPluginContributions,
}))

import { usePluginsStore } from '@/stores/plugins'
import { PluginStatusItems } from './PluginStatusItems'

function makeContribution(overrides: Partial<Contribution> = {}): Contribution {
  return {
    pluginId: 'acme',
    pluginName: 'Acme',
    kind: 'statusBar',
    id: 'item',
    title: 'Item',
    ...overrides,
  } as Contribution
}

let host: HTMLDivElement
let root: Root

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  mocks.executePluginContribution.mockResolvedValue({ success: true })
  mocks.getPluginContributions.mockResolvedValue([])
  usePluginsStore.setState({ plugins: [], selectedPlugin: null })
  host = document.body.appendChild(document.createElement('div'))
  root = createRoot(host)
})

afterEach(() => {
  act(() => root.unmount())
  host.remove()
  vi.unstubAllGlobals()
})

async function renderItems(): Promise<void> {
  await act(async () => {
    root.render(<PluginStatusItems />)
  })
}

describe('PluginStatusItems', () => {
  it('renders only actionable status bar contributions and runs their declared action', async () => {
    mocks.getPluginContributions.mockResolvedValue([
      makeContribution({ id: 'ping', title: 'Ping', tooltip: 'Run ping', action: 'ping' }),
      makeContribution({ id: 'no-action', title: 'No action' }),
      makeContribution({ id: 'command', title: 'Command', kind: 'command', action: 'command' }),
    ])
    await renderItems()

    const buttons = [...host.querySelectorAll('button')]
    expect(buttons).toHaveLength(1)
    expect(buttons[0].textContent).toBe('Ping')
    expect(buttons[0].title).toBe('Run ping')

    await act(async () => {
      buttons[0].click()
      await Promise.resolve()
    })
    expect(mocks.executePluginContribution).toHaveBeenCalledExactlyOnceWith('acme', 'ping')
  })

  it('reloads contributions when the plugin list changes', async () => {
    await renderItems()
    expect(host.querySelector('button')).toBeNull()

    mocks.getPluginContributions.mockResolvedValue([
      makeContribution({ id: 'ping', title: 'Ping', action: 'ping' }),
    ])
    await act(async () => {
      usePluginsStore.setState({ plugins: [{} as PluginInstance] })
      await Promise.resolve()
    })

    expect(host.querySelector('button')?.textContent).toBe('Ping')
    expect(mocks.getPluginContributions).toHaveBeenCalledTimes(2)
  })

  it('renders nothing when the backend returns no contributions', async () => {
    await renderItems()
    expect(host.childNodes).toHaveLength(0)
  })
})
