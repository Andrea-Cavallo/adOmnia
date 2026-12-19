// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { expect, it, vi } from 'vitest'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useDevContextStore } from '@/stores/devcontext'
import { EndpointBrowser } from './EndpointBrowser'

it('drops cached endpoints when the last project closes during refresh', async () => {
  const studio = useCodeStudioStore.getState()
  const context = useDevContextStore.getState()
  const el = document.createElement('div')
  const root = createRoot(el)
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  let finish!: () => void
  const pending = new Promise<void>(resolve => { finish = resolve })
  try {
    useCodeStudioStore.setState({ activeWorkspaceId: 'default', sessions: [
      { id: 's', workspaceId: 'default', project: { name: 'shop', rootPath: 'shop' } },
    ] as typeof studio.sessions })
    useDevContextStore.setState({
      snapshots: { s: { entities: [{ id: 'items', kind: 'route', attrs: { method: 'GET', path: '/items' } }] } } as unknown as typeof context.snapshots,
      ensure: async () => {}, rescan: () => pending,
    })
    act(() => root.render(<EndpointBrowser />))
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 350)) })
    const count = () => el.querySelector('button[aria-expanded]')?.textContent
    expect(count()).toContain('1')
    await act(async () => { el.querySelector<HTMLButtonElement>('[aria-label="Refresh endpoints"]')!.click() })
    await act(async () => { useCodeStudioStore.setState({ sessions: [] }) })
    expect(count()).toContain('0')
    await act(async () => { finish() })
    expect(count()).toContain('0')
  } finally {
    act(() => root.unmount())
    useCodeStudioStore.setState(studio)
    useDevContextStore.setState(context)
    vi.unstubAllGlobals()
  }
})
