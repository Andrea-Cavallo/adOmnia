import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/lib/wailsStorage', () => ({
  safeStorageGet: vi.fn(async () => ''),
  safeStoragePut: vi.fn(async () => undefined),
}))

vi.mock('@/lib/storeSave', () => ({
  debouncedSave: (_key: string, save: () => Promise<void>) => {
    void save()
  },
}))

import { useTabsStore } from './tabs'

describe('openToolTab', () => {
  beforeEach(() => {
    useTabsStore.setState({ tabs: [], activeTabId: null })
  })

  it('opens a tool tab carrying the tool id and its label', () => {
    useTabsStore.getState().openToolTab('jsonviewer')

    const { tabs, activeTabId } = useTabsStore.getState()
    expect(tabs).toHaveLength(1)
    expect(tabs[0].tool).toBe('jsonviewer')
    expect(tabs[0].request.name).toBe('JSON Studio')
    expect(activeTabId).toBe(tabs[0].id)
  })

  it('refocuses the existing tab instead of stacking duplicates', () => {
    useTabsStore.getState().openToolTab('jsonviewer')
    const firstId = useTabsStore.getState().tabs[0].id

    useTabsStore.getState().openToolTab('apidocs')
    useTabsStore.getState().openToolTab('jsonviewer')

    const { tabs, activeTabId } = useTabsStore.getState()
    expect(tabs.filter((t) => t.tool === 'jsonviewer')).toHaveLength(1)
    expect(tabs).toHaveLength(2)
    expect(activeTabId).toBe(firstId)
  })

  it('leaves request tabs untouched', () => {
    useTabsStore.getState().newTab('POST')
    useTabsStore.getState().openToolTab('apidocs')

    const requestTabs = useTabsStore.getState().tabs.filter((t) => !t.tool)
    expect(requestTabs).toHaveLength(1)
    expect(requestTabs[0].request.method).toBe('POST')
  })
})

describe('openPerformanceTab', () => {
  beforeEach(() => {
    useTabsStore.setState({ tabs: [], activeTabId: null })
  })

  it('refreshes request scripts without replacing the lab headers', async () => {
    const { blankRequest } = await import('@/lib/types')
    const request = blankRequest('GET', 'Orders')
    const { openPerformanceTab } = useTabsStore.getState()
    openPerformanceTab(request)
    const lab = useTabsStore.getState().tabs[0]
    const scripts = { pre: 'setup()', post: 'check()', tests: 'assert()' }
    openPerformanceTab({ ...request, headers: [], scripts })
    const refreshed = useTabsStore.getState().tabs[0]
    expect(refreshed.request.scripts).toEqual(scripts)
    expect(refreshed.request.scripts).not.toBe(scripts)
    expect(refreshed.request.headers).toBe(lab.request.headers)
    openPerformanceTab(request)
    expect(useTabsStore.getState().tabs[0].request.scripts).toEqual(request.scripts)
  })

  it('opens one Performance Lab tab per API, on a copy of the request', async () => {
    const { blankRequest } = await import('@/lib/types')
    const orders = { ...blankRequest('GET', 'Orders'), url: 'https://api.test/orders' }
    const users = { ...blankRequest('POST', 'Users'), url: 'https://api.test/users' }

    useTabsStore.getState().openPerformanceTab(orders, 'col-1')
    useTabsStore.getState().openPerformanceTab(users, 'col-1')
    useTabsStore.getState().openPerformanceTab(orders, 'col-1')

    const { tabs, activeTabId } = useTabsStore.getState()
    expect(tabs.filter((t) => t.tool === 'performance')).toHaveLength(2)
    const lab = tabs.find((t) => t.request.id === orders.id)!
    expect(activeTabId).toBe(lab.id)
    expect(lab.request).not.toBe(orders)
    expect(lab.request.url).toBe(orders.url)
  })
})
