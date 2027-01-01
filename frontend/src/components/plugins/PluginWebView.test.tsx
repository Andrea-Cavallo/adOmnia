// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Contribution } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/plugins/models'

const fixture = vi.hoisted(() => ({
  readPluginAssetText: vi.fn(),
  ReadPluginAsset: vi.fn(),
  ExecuteAction: vi.fn(),
  NotifyPlugin: vi.fn(),
  PluginStorageGet: vi.fn(),
  PluginStorageSet: vi.fn(),
  PluginStorageDelete: vi.fn(),
  PluginHostProjects: vi.fn(),
  PluginHostReadFile: vi.fn(),
  setLspState: vi.fn(),
  pluginState: {
    plugins: [] as Array<{ manifest: { id: string; permissions: string[] } }>,
  },
  studioState: {
    activeSessionId: 'session-1' as string | null,
    activeDocumentBySession: { 'session-1': 'doc-1' } as Record<string, string | null>,
    documents: [] as unknown[],
  },
  lspState: {
    pendingChange: null as Record<string, unknown> | null,
  },
}))

vi.mock('../../../bindings/github.com/Andrea-Cavallo/adOmnia/pluginmanager', () => ({
  ExecuteAction: fixture.ExecuteAction,
  NotifyPlugin: fixture.NotifyPlugin,
  PluginStorageDelete: fixture.PluginStorageDelete,
  PluginStorageGet: fixture.PluginStorageGet,
  PluginStorageSet: fixture.PluginStorageSet,
  ReadPluginAsset: fixture.ReadPluginAsset,
}))

vi.mock('../../../bindings/github.com/Andrea-Cavallo/adOmnia/goide', () => ({
  PluginHostProjects: fixture.PluginHostProjects,
  PluginHostReadFile: fixture.PluginHostReadFile,
}))

vi.mock('@/lib/pluginAssets', () => ({
  readPluginAssetText: fixture.readPluginAssetText,
}))

vi.mock('@/stores/plugins', () => ({
  usePluginsStore: { getState: () => fixture.pluginState },
}))

vi.mock('@/stores/codeStudio', () => ({
  useCodeStudioStore: { getState: () => fixture.studioState },
}))

vi.mock('@/stores/codeStudioLsp', () => ({
  useCodeStudioLspStore: {
    getState: () => fixture.lspState,
    setState: fixture.setLspState,
  },
}))

vi.mock('@/components/code-studio/codeStudioModelUri', () => ({
  editorModelUri: (document: { id: string; sessionId: string }) => `model:${document.sessionId}:${document.id}`,
}))

import { PluginWebView } from './PluginWebView'
import { PLUGIN_BRIDGE_CHANNEL } from './pluginWebViewBridge'

const contribution = {
  pluginId: 'acme',
  pluginName: 'Acme',
  kind: 'view',
  id: 'dashboard',
  title: 'Dashboard',
  web: 'web/index.html',
  location: 'panel',
} as Contribution

const activeDocument = {
  document: {
    id: 'doc-1',
    sessionId: 'session-1',
    path: '/project/src/a.ts',
    relativePath: 'src/a.ts',
    language: 'typescript',
    uri: 'file:///project/src/a.ts',
  },
  buffer: 'old\ntext',
}

let host: HTMLDivElement
let root: Root

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  fixture.readPluginAssetText.mockResolvedValue('<!DOCTYPE html><html><head></head><body>Hello</body></html>')
  fixture.ReadPluginAsset.mockResolvedValue('encoded-asset')
  fixture.ExecuteAction.mockResolvedValue({ success: true, data: { ok: true } })
  fixture.NotifyPlugin.mockResolvedValue(undefined)
  fixture.PluginStorageGet.mockResolvedValue('stored')
  fixture.PluginStorageSet.mockResolvedValue(undefined)
  fixture.PluginStorageDelete.mockResolvedValue(undefined)
  fixture.PluginHostProjects.mockResolvedValue([])
  fixture.PluginHostReadFile.mockResolvedValue('file content')
  fixture.setLspState.mockImplementation((next: Record<string, unknown>) => {
    Object.assign(fixture.lspState, next)
  })
  fixture.pluginState.plugins = [{ manifest: { id: 'acme', permissions: ['editor.read', 'editor.write'] } }]
  fixture.studioState.activeSessionId = 'session-1'
  fixture.studioState.activeDocumentBySession = { 'session-1': 'doc-1' }
  fixture.studioState.documents = [activeDocument]
  fixture.lspState.pendingChange = null
  host = document.body.appendChild(document.createElement('div'))
  root = createRoot(host)
})

afterEach(() => {
  act(() => root.unmount())
  host.remove()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

async function renderView(): Promise<void> {
  await act(async () => {
    root.render(<PluginWebView contribution={contribution} />)
    await Promise.resolve()
  })
}

function iframe(): HTMLIFrameElement {
  const element = host.querySelector('iframe')
  if (!element) throw new Error('plugin iframe not rendered')
  return element
}

async function sendBridge(method: string, params: Record<string, unknown> = {}, requestId = 1) {
  const frame = iframe()
  if (!frame.contentWindow) throw new Error('plugin iframe has no content window')
  const postMessage = vi.spyOn(frame.contentWindow, 'postMessage').mockImplementation(() => undefined)
  postMessage.mockClear()
  await act(async () => {
    window.dispatchEvent(new MessageEvent('message', {
      data: { channel: PLUGIN_BRIDGE_CHANNEL, direction: 'call', requestId, method, params },
      source: frame.contentWindow,
      origin: 'null',
    }))
    await Promise.resolve()
    await Promise.resolve()
  })
  return postMessage
}

describe('PluginWebView', () => {
  it('loads the package page into a sandboxed iframe with CSP and bridge', async () => {
    await renderView()

    expect(fixture.readPluginAssetText).toHaveBeenCalledExactlyOnceWith('acme', 'web/index.html')
    const frame = iframe()
    expect(frame.title).toBe('Dashboard')
    expect(frame.getAttribute('sandbox')).toBe('allow-scripts')
    expect(frame.srcdoc).toContain('Content-Security-Policy')
    expect(frame.srcdoc).toContain("connect-src 'none'")
    expect(frame.srcdoc).toContain('window.adomnia')
  })

  it('shows an error instead of an iframe when the package page cannot be read', async () => {
    fixture.readPluginAssetText.mockRejectedValue(new Error('missing web/index.html'))
    await renderView()

    expect(host.querySelector('iframe')).toBeNull()
    expect(host.textContent).toContain('Could not load the plugin view.')
    expect(host.textContent).toContain('missing web/index.html')
  })

  it('ignores bridge calls that do not come from its own iframe', async () => {
    await renderView()
    const frame = iframe()
    const postMessage = vi.spyOn(frame.contentWindow!, 'postMessage').mockImplementation(() => undefined)

    await act(async () => {
      window.dispatchEvent(new MessageEvent('message', {
        data: { channel: PLUGIN_BRIDGE_CHANNEL, direction: 'call', requestId: 1, method: 'asset', params: { path: 'secret.txt' } },
        source: null,
        origin: 'null',
      }))
      await Promise.resolve()
    })

    expect(fixture.ReadPluginAsset).not.toHaveBeenCalled()
    expect(postMessage).not.toHaveBeenCalled()
  })

  it('routes asset, storage and action calls through the backend with the host plugin identity', async () => {
    await renderView()

    const assetResponse = await sendBridge('asset', { path: 'web/data.json', pluginId: 'other' }, 1)
    expect(fixture.ReadPluginAsset).toHaveBeenCalledExactlyOnceWith('acme', 'web/data.json')
    expect(assetResponse).toHaveBeenCalledWith(expect.objectContaining({ requestId: 1, ok: true, result: 'encoded-asset' }), '*')

    const storageResponse = await sendBridge('storage.set', { key: 'key', value: 'value', pluginId: 'other' }, 2)
    expect(fixture.PluginStorageSet).toHaveBeenCalledExactlyOnceWith('acme', 'key', 'value')
    expect(storageResponse).toHaveBeenCalledWith(expect.objectContaining({ requestId: 2, ok: true }), '*')

    const actionResponse = await sendBridge('action', { action: 'ping', args: { value: 1 } }, 3)
    expect(fixture.ExecuteAction).toHaveBeenCalledExactlyOnceWith('acme', 'ping', { value: 1 })
    expect(actionResponse).toHaveBeenCalledWith(expect.objectContaining({ requestId: 3, ok: true, result: { ok: true } }), '*')
  })

  it('uses the active Code Studio session for project reads', async () => {
    await renderView()
    const response = await sendBridge('project.readFile', { path: 'src/a.ts' }, 4)

    expect(fixture.PluginHostReadFile).toHaveBeenCalledExactlyOnceWith('acme', 'session-1', 'src/a.ts')
    expect(response).toHaveBeenCalledWith(expect.objectContaining({ requestId: 4, ok: true, result: 'file content' }), '*')
  })

  it('turns editor writes into a user-reviewed pending change', async () => {
    await renderView()
    const response = await sendBridge('editor.replaceText', { text: 'new\ntext' }, 5)

    expect(fixture.setLspState).toHaveBeenCalledTimes(1)
    const update = fixture.setLspState.mock.calls[0][0] as {
      pendingChange: {
        label: string
        files: Array<{ path: string; originalContent: string; newContent: string }>
      }
    }
    expect(update.pendingChange.label).toBe('acme: replace editor text')
    expect(update.pendingChange.files[0]).toMatchObject({
      path: '/project/src/a.ts',
      originalContent: 'old\ntext',
      newContent: 'new\ntext',
    })
    expect(response).toHaveBeenCalledWith(expect.objectContaining({ requestId: 5, ok: true, result: { pending: true } }), '*')
  })

  it('refuses editor writes without capability or while another change awaits review', async () => {
    await renderView()
    fixture.pluginState.plugins[0].manifest.permissions = []
    const denied = await sendBridge('editor.replaceText', { text: 'new' }, 6)
    expect(denied).toHaveBeenCalledWith(expect.objectContaining({ ok: false, error: expect.stringContaining('permission denied') }), '*')

    fixture.pluginState.plugins[0].manifest.permissions = ['editor.write']
    fixture.lspState.pendingChange = { label: 'existing review' }
    const busy = await sendBridge('editor.replaceText', { text: 'new' }, 7)
    expect(busy).toHaveBeenCalledWith(expect.objectContaining({ ok: false, error: expect.stringContaining('pending change') }), '*')
    expect(fixture.setLspState).not.toHaveBeenCalled()
  })

  it('does not open a review when the editor text is unchanged', async () => {
    await renderView()
    const response = await sendBridge('editor.replaceText', { text: 'old\ntext' }, 8)

    expect(response).toHaveBeenCalledWith(expect.objectContaining({ ok: true, result: { changed: false } }), '*')
    expect(fixture.setLspState).not.toHaveBeenCalled()
  })

  it('mediates UI requests with host dialogs and answers cancellation', async () => {
    await renderView()
    const confirmResponse = await sendBridge('ui.confirm', { title: 'Apply change?', body: 'Review first' }, 9)
    expect(host.querySelector('[role="dialog"]')?.textContent).toContain('Apply change?')

    const ok = [...host.querySelectorAll('button')].find(button => button.textContent === 'OK')
    expect(ok).toBeDefined()
    await act(async () => {
      ok!.click()
      await Promise.resolve()
    })
    expect(confirmResponse).toHaveBeenCalledWith(expect.objectContaining({ requestId: 9, ok: true, result: true }), '*')
    expect(host.querySelector('[role="dialog"]')).toBeNull()

    const pickResponse = await sendBridge('ui.pick', { title: 'Pick one', items: [{ key: 'a', label: 'A' }] }, 10)
    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
      await Promise.resolve()
    })
    expect(pickResponse).toHaveBeenCalledWith(expect.objectContaining({ requestId: 10, ok: true, result: null }), '*')
  })
})
