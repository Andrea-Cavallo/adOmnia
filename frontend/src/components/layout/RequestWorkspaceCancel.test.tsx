// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ execute: vi.fn() }))
// The Wails runtime calls its server when it is imported: there is none here.
vi.hoisted(() => { vi.stubGlobal('fetch', () => new Promise(() => {})) })
vi.mock('@/lib/executeRequest', () => ({ executeRequest: mocks.execute }))
vi.mock('@/components/layout/TabBar', () => ({ TabBar: () => null }))
vi.mock('@/components/composer/Composer', () => ({ Composer: () => null }))
vi.mock('@/components/response/ResponsePanel', () => ({ ResponsePanel: () => null }))
vi.mock('@/components/collections/ApiToolsBar', () => ({ ApiToolsBar: () => null }))
vi.mock('./ActiveRequestBar', () => ({ ActiveRequestBar: ({ onSend, onCancel }: { onSend: () => void; onCancel: () => void }) => <><button onClick={onSend}>Send</button><button onClick={onCancel}>Cancel</button></> }))

import { blankRequest } from '@/lib/types'
import { useTabsStore } from '@/stores/tabs'
import { RequestWorkspace } from './RequestWorkspace'

let root: Root
const click = (label: string) => act(async () => [...document.querySelectorAll('button')].find((item) => item.textContent === label)!.click())
const open = async (name: string) => {
  await act(async () => useTabsStore.getState().openTab({ ...blankRequest('GET', name), url: 'http://localhost:1/' }))
  return useTabsStore.getState().activeTabId!
}

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  mocks.execute.mockReturnValue(new Promise(() => {}))
  useTabsStore.setState({ tabs: [], activeTabId: null })
  root = createRoot(document.body.appendChild(document.createElement('div')))
})
afterEach(() => {
  act(() => root.unmount())
  document.body.replaceChildren()
})

it('Cancel gives up only the request of its tab, and names the tab to who sent it from elsewhere', async () => {
  const cancelled: string[] = []
  document.addEventListener('adomnia:cancel-request', (event) => { cancelled.push((event as CustomEvent<{ tabId: string }>).detail.tabId) })
  const mine = await open('mine')
  await act(async () => root.render(<RequestWorkspace />))
  await click('Send')
  const signal: AbortSignal = mocks.execute.mock.calls[0][2].signal
  const other = await open('sent from elsewhere')
  await click('Cancel')
  expect(signal.aborted).toBe(false)
  expect(cancelled).toEqual([other])
  await act(async () => useTabsStore.setState({ activeTabId: mine }))
  await click('Cancel')
  expect(signal.aborted).toBe(true)
})
