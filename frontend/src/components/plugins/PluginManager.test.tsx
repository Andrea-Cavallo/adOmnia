// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Contribution } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/plugins/models'
import type { PluginInstance, PluginManifest } from '@/stores/plugins'

const mocks = vi.hoisted(() => ({
  getPlugins: vi.fn(),
  enablePlugin: vi.fn(),
  disablePlugin: vi.fn(),
  installPlugin: vi.fn(),
  installPluginDirectory: vi.fn(),
  installPluginPackage: vi.fn(),
  selectPluginDirectory: vi.fn(),
  uninstallPlugin: vi.fn(),
  getPluginContributions: vi.fn(),
}))

vi.mock('@/lib/plugins-api', () => ({
  getPlugins: mocks.getPlugins,
  enablePlugin: mocks.enablePlugin,
  disablePlugin: mocks.disablePlugin,
  installPlugin: mocks.installPlugin,
  installPluginDirectory: mocks.installPluginDirectory,
  installPluginPackage: mocks.installPluginPackage,
  selectPluginDirectory: mocks.selectPluginDirectory,
  uninstallPlugin: mocks.uninstallPlugin,
}))

vi.mock('@/lib/pluginAssets', () => ({
  getPluginContributions: mocks.getPluginContributions,
}))

vi.mock('./PluginSettings', () => ({ PluginSettings: () => null }))
vi.mock('./PluginDevTools', () => ({ PluginDevTools: () => <div>Developer tools</div> }))
vi.mock('./PluginPanel', () => ({ PluginPanel: () => <div>Legacy plugin panel</div> }))
vi.mock('./PluginWebView', () => ({
  PluginWebView: ({ contribution }: { contribution: Contribution }) => (
    <div data-testid="plugin-web-view" data-contribution={contribution.id}>{contribution.title}</div>
  ),
}))

import { usePluginsStore } from '@/stores/plugins'
import { PluginManager } from './PluginManager'

function makePlugin(manifestOverrides: Partial<PluginManifest> = {}, instanceOverrides: Partial<PluginInstance> = {}): PluginInstance {
  const manifest: PluginManifest = {
    id: 'acme',
    name: 'Acme',
    version: '1.0.0',
    author: 'Acme author',
    description: 'Acme tools',
    homepage: '',
    license: 'MIT',
    minAppVersion: '1.0.0',
    runtime: 'none',
    permissions: [],
    hooks: [],
    settings: [],
    entryPoint: '',
    icon: '',
    ui_slots: [],
    actions: [],
    ...manifestOverrides,
  }
  return {
    manifest,
    enabled: true,
    settings: {},
    installDir: '/plugins/acme',
    installedAt: '2026-01-01T00:00:00Z',
    ...instanceOverrides,
  }
}

function makeContribution(overrides: Partial<Contribution> = {}): Contribution {
  return {
    pluginId: 'acme',
    pluginName: 'Acme',
    kind: 'view',
    id: 'view',
    title: 'View',
    location: 'panel',
    web: 'web/index.html',
    ...overrides,
  } as Contribution
}

let host: HTMLDivElement
let root: Root

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  mocks.getPlugins.mockResolvedValue([])
  mocks.getPluginContributions.mockResolvedValue([])
  mocks.enablePlugin.mockResolvedValue(true)
  mocks.disablePlugin.mockResolvedValue(true)
  mocks.uninstallPlugin.mockResolvedValue(true)
  mocks.selectPluginDirectory.mockResolvedValue('')
  usePluginsStore.setState({ plugins: [], selectedPlugin: null, loading: false })
  host = document.body.appendChild(document.createElement('div'))
  root = createRoot(host)
})

afterEach(() => {
  act(() => root.unmount())
  host.remove()
  vi.unstubAllGlobals()
})

async function renderManager(): Promise<void> {
  await act(async () => {
    root.render(<PluginManager />)
    await Promise.resolve()
    await Promise.resolve()
  })
}

async function click(element: Element): Promise<void> {
  await act(async () => {
    element.dispatchEvent(new MouseEvent('click', { bubbles: true }))
    await Promise.resolve()
    await Promise.resolve()
  })
}

function button(label: string): HTMLButtonElement {
  const found = [...host.querySelectorAll('button')].find(item => item.textContent?.trim() === label)
  if (!found) throw new Error(`button not found: ${label}`)
  return found
}

function expandPlugin(): Promise<void> {
  const toggle = host.querySelector<HTMLButtonElement>('button[aria-label="Show details for Acme"]')
  if (!toggle) throw new Error('plugin details toggle not found')
  return click(toggle)
}

describe('PluginManager', () => {
  it('shows the backend error and the empty state when plugins cannot be loaded', async () => {
    mocks.getPlugins.mockRejectedValue(new Error('backend unavailable'))
    await renderManager()

    expect(host.textContent).toContain('backend unavailable')
    expect(host.textContent).toContain('No plugins installed yet.')
  })

  it('enables and disables a plugin, reloading the list after each change', async () => {
    const disabled = makePlugin({}, { enabled: false })
    const enabled = makePlugin({}, { enabled: true })
    mocks.getPlugins
      .mockResolvedValueOnce([disabled])
      .mockResolvedValueOnce([enabled])
      .mockResolvedValueOnce([disabled])
    await renderManager()

    await click(host.querySelector<HTMLButtonElement>('button[aria-label="Enable Acme"]')!)
    expect(mocks.enablePlugin).toHaveBeenCalledExactlyOnceWith('acme')
    expect(mocks.getPlugins).toHaveBeenCalledTimes(2)

    await click(host.querySelector<HTMLButtonElement>('button[aria-label="Disable Acme"]')!)
    expect(mocks.disablePlugin).toHaveBeenCalledExactlyOnceWith('acme')
    expect(mocks.getPlugins).toHaveBeenCalledTimes(3)
  })

  it('opens panel view tabs and closes a dialog view', async () => {
    mocks.getPlugins.mockResolvedValue([makePlugin({ ui_slots: ['panel'] })])
    mocks.getPluginContributions.mockResolvedValue([
      makeContribution({ id: 'first', title: 'First' }),
      makeContribution({ id: 'second', title: 'Second' }),
      makeContribution({ id: 'about', title: 'About', location: 'dialog' }),
    ])
    await renderManager()

    const shortcut = [...host.querySelectorAll('button')].find(item => item.textContent?.includes('Acme') && item.textContent.includes('action'))
    expect(shortcut).toBeDefined()
    await click(shortcut!)
    expect(host.querySelector('[data-testid="plugin-web-view"]')?.getAttribute('data-contribution')).toBe('first')

    await click(button('Second'))
    expect(host.querySelector('[data-testid="plugin-web-view"]')?.getAttribute('data-contribution')).toBe('second')

    await click(button('Back to Plugins'))
    await expandPlugin()
    await click(button('Open Dialog'))
    expect(host.querySelector('[data-testid="plugin-web-view"]')?.getAttribute('data-contribution')).toBe('about')
    expect(host.textContent).toContain('About')

    await click(host.querySelector<HTMLButtonElement>('button[aria-label="Close"]')!)
    expect(host.querySelector('[data-testid="plugin-web-view"]')).toBeNull()
  })

  it('shows the capability risk on each permission badge', async () => {
    mocks.getPlugins.mockResolvedValue([makePlugin({ permissions: ['project.read', 'editor.write', 'project.write'] })])
    await renderManager()
    await expandPlugin()

    const badges = [...host.querySelectorAll<HTMLSpanElement>('span[title]')].filter(item => item.title.includes('risk'))
    expect(badges).toHaveLength(3)
    expect(badges.find(item => item.textContent === 'project.read')?.className).toContain('bg-surface-2')
    expect(badges.find(item => item.textContent === 'editor.write')?.className).toContain('bg-warning/10')
    expect(badges.find(item => item.textContent === 'project.write')?.className).toContain('bg-error/10')
  })

  it('requires confirmation before uninstalling and reloads afterwards', async () => {
    mocks.getPlugins.mockResolvedValue([makePlugin()])
    await renderManager()
    await expandPlugin()

    await click(button('Uninstall'))
    expect(host.textContent).toContain('Confirm removal?')
    expect(mocks.uninstallPlugin).not.toHaveBeenCalled()

    await click(button('Remove'))
    expect(mocks.uninstallPlugin).toHaveBeenCalledExactlyOnceWith('acme')
    expect(mocks.getPlugins).toHaveBeenCalledTimes(2)
    expect(host.textContent).not.toContain('Confirm removal?')
  })
})
