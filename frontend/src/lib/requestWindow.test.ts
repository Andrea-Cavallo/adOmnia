import { describe, expect, it, vi } from 'vitest'
import { detachApiTab, listenForRequestWindows } from './requestWindow'

const { detach, events, tabs } = vi.hoisted(() => ({
  detach: vi.fn(),
  events: new Map<string, (value: unknown) => void>(),
  tabs: {
    tabs: [{ id: 'api', request: { name: 'Alerts', url: '/alerts' } }],
    detachedTabIds: {},
    getViewState: () => ({ panel: 'params' }),
    setDetached: vi.fn(), setActiveTab: vi.fn(), replaceTabSnapshot: vi.fn(),
  },
}))
vi.mock('@/wailsjs/go/main/App', () => ({ DetachRequest: detach }))
vi.mock('@/stores/tabs', () => ({ useTabsStore: { getState: () => tabs } }))
vi.mock('@/stores/environments', () => ({ useEnvironmentsStore: { getState: () => ({ activeEnvId: 'local', setActiveEnv: vi.fn() }) } }))
vi.mock('@/wailsjs/runtime/runtime', () => ({
  EventsOn(name: string, handler: (value: unknown) => void) {
    events.set(name, handler)
    return () => events.delete(name)
  },
}))

describe('detached API requests', () => {
  it('restores edits on native close without mounting the API workspace', async () => {
    const stop = listenForRequestWindows()
    await detachApiTab('api', true)
    expect(tabs.setDetached).toHaveBeenCalledWith('api', true)
    const snapshot = JSON.parse(detach.mock.calls[0][1])
    expect(snapshot).toMatchObject({ compact: true, environmentId: 'local', tab: { id: 'api' } })
    snapshot.tab.request.url = '/alerts/stream'
    events.get('request-window:attached')!({ tabId: 'api', snapshot: JSON.stringify(snapshot) })
    expect(tabs.replaceTabSnapshot).toHaveBeenCalledWith(snapshot.tab, snapshot.viewState)
    expect(tabs.setDetached).toHaveBeenLastCalledWith('api', false)
    expect(tabs.setActiveTab).toHaveBeenCalledWith('api')
    stop()
    expect(events.size).toBe(0)
  })

  it('leaves the tab accessible if native creation fails', async () => {
    detach.mockRejectedValueOnce(new Error('unavailable'))
    await expect(detachApiTab('api', true)).rejects.toThrow('unavailable')
    expect(tabs.setDetached).toHaveBeenLastCalledWith('api', false)
  })
})
