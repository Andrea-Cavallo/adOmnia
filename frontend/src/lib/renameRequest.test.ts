import { beforeEach, expect, it, vi } from 'vitest'
import { blankRequest } from '@/lib/types'
import { useCollectionsStore } from '@/stores/collections'
import { useTabsStore } from '@/stores/tabs'
import { renameRequest } from './renameRequest'

const { push } = vi.hoisted(() => ({ push: vi.fn(() => Promise.resolve()) }))
vi.mock('@/wailsjs/go/main/App', async (original) => ({
  ...await original<typeof import('@/wailsjs/go/main/App')>(), UpdateDetachedRequestSnapshot: push,
}))

const saved = { ...blankRequest(), id: 'r1', name: 'Old', url: '/saved' }

beforeEach(() => {
  push.mockClear()
  useCollectionsStore.setState({ activeWorkspaceId: 'one', collections: [{ id: 'c1', name: 'API', children: [saved] }] })
  useTabsStore.setState({ tabs: [], activeTabId: null, detachedTabIds: {}, viewStateByTabId: {} })
  useTabsStore.getState().openTab(saved, 'c1')
})

it('renames the tree and every tab of the request, keeping unsaved edits unsaved', () => {
  const tab = useTabsStore.getState().tabs[0]
  useTabsStore.getState().updateRequest(tab.id, { ...tab.request, url: '/draft' })
  useTabsStore.getState().openPerformanceTab(saved, 'c1')

  renameRequest('r1', 'New', 'c1')

  const { tabs } = useTabsStore.getState()
  expect(tabs.map((t) => t.request.name)).toEqual(['New', 'New'])
  expect(tabs[0]).toMatchObject({ dirty: true, request: { url: '/draft' } })
  expect(useCollectionsStore.getState().collections[0].children[0]).toMatchObject({ name: 'New', url: '/saved' })
  expect(push).not.toHaveBeenCalled()
})

it('sends the new name to a detached window', () => {
  const { id } = useTabsStore.getState().tabs[0]
  useTabsStore.getState().setDetached(id, true)
  renameRequest('r1', 'New', 'c1')
  expect(push).toHaveBeenCalledWith(id, expect.stringContaining('"name":"New"'))
})
