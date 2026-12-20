// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useDevSessionStore } from '@/stores/devSession'
import { CodeStudioWorkspaceBar } from './CodeStudioWorkspaceBar'

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

vi.mock('@/lib/devsession/logInspectorSource', () => ({ streamSessionToLogInspector: vi.fn() }))
vi.mock('@/lib/moduleRouting', () => ({ showModule: vi.fn(), routeToModule: vi.fn() }))

let container: HTMLDivElement
afterEach(() => {
  container?.remove()
  useDevSessionStore.setState({ sessions: {} })
})

describe('CodeStudioWorkspaceBar', () => {
  it('opens an action menu when clicking a service pill and closes on Escape', () => {
    useDevSessionStore.setState({
      sessions: {
        s1: {
          id: 's1',
          goSessionId: 'go1',
          service: 'shipment-legacy',
          projectRoot: '/proj',
          kind: 'run',
          resourceId: 'exec-1',
          title: 'shipment-legacy',
          port: 8081,
          portSource: 'listening',
          state: 'running',
          startedAt: '2026-01-01T00:00:00Z',
        },
      },
    })

    container = document.createElement('div')
    document.body.append(container)
    const root = createRoot(container)
    act(() => root.render(<CodeStudioWorkspaceBar goSessionId="go1" />))

    const pill = container.querySelector<HTMLButtonElement>('button[aria-haspopup="menu"]')!
    expect(pill.textContent).toContain('shipment-legacy')
    expect(pill.textContent).toContain(':8081')

    act(() => pill.click())
    const menu = container.querySelector('[role="menu"]')
    expect(menu).not.toBeNull()
    expect(menu?.textContent).toContain('View service logs')
    expect(menu?.textContent).toContain('Open discovered routes')
    expect(menu?.textContent).toContain('Restart service')

    act(() => {
      document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    })
    expect(container.querySelector('[role="menu"]')).toBeNull()
    act(() => root.unmount())
  })
})
