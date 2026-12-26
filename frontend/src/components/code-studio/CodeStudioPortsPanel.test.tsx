// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ OpenTunnel: vi.fn(), CloseTunnel: vi.fn(async () => undefined), Tunnels: vi.fn(), confirm: vi.fn() }))
vi.mock('../../../bindings/github.com/Andrea-Cavallo/adOmnia/remotessh', () => mocks)
vi.mock('@/lib/confirmDialog', () => ({ confirm: mocks.confirm }))

import { useCodeStudioStore } from '@/stores/codeStudio'
import { useCodeStudioDebugStore } from '@/stores/codeStudioDebug'
import { useRemoteSSHStore } from '@/stores/codeStudioRemoteSSH'
import { CodeStudioPortsPanel } from './CodeStudioPortsPanel'

const session = 'ssh~c1~s1'
let host: HTMLDivElement
let root: Root

async function render(tunnels: unknown[]): Promise<void> {
  mocks.Tunnels.mockResolvedValue(tunnels)
  await act(async () => { root.render(<CodeStudioPortsPanel sessionId={session} />) })
}

describe('Ports panel', () => {
  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    host = document.body.appendChild(document.createElement('div'))
    root = createRoot(host)
    useRemoteSSHStore.setState({ statuses: { c1: { state: 'ready' } } } as never)
    useCodeStudioStore.setState({
      executions: [{ id: 'r1', sessionId: session, status: 'running' }, { id: 'r2', sessionId: 'ssh~c2~s1', status: 'running' }],
      consoleByRun: { r1: [{ sequence: 1, stream: 'stdout', text: 'listening on http://localhost:3000/\n' }], r2: [{ sequence: 1, stream: 'stdout', text: 'http://localhost:4000/\n' }] },
    } as never)
  })
  afterEach(() => { act(() => root.unmount()); host.remove(); vi.unstubAllGlobals() })

  it('suggests the port printed by a run of this folder, without opening it', async () => {
    await render([])
    expect(host.textContent).toContain('http://localhost:3000/')
    expect(host.textContent).not.toContain('4000')
    expect(mocks.OpenTunnel).not.toHaveBeenCalled()
  })

  it('suggests the port printed by a program being debugged, until it ends', async () => {
    const debugging = (state: string) => useCodeStudioDebugStore.setState({ debuggers: { d1: { info: { sessionId: session, state }, console: [{ id: 0, category: 'input', text: 'http://localhost:9999/' }, { id: 1, category: 'console', text: 'listening on http://127.0.0.1:8080/orders' }] } } } as never)
    debugging('running')
    await render([])
    expect(host.textContent).toContain('http://127.0.0.1:8080/orders')
    expect(host.textContent).not.toContain('9999')
    await act(async () => debugging('terminated'))
    expect(host.textContent).not.toContain('8080')
  })

  it('shows why a tunnel does not answer and closes it', async () => {
    await render([{ sessionId: session, remotePort: 3000, localPort: 3001, error: 'nothing is listening' }, { sessionId: 'ssh~c1~s2', remotePort: 9, localPort: 9009 }])
    expect(host.textContent).toContain('nothing is listening')
    expect(host.textContent).not.toContain('9009')
    expect(host.textContent).not.toContain('A program on the server printed')
    await act(async () => { host.querySelector<HTMLButtonElement>('[aria-label="Stop forwarding port 3000"]')!.click() })
    expect(mocks.CloseTunnel).toHaveBeenCalledWith(session, 3001)
  })
})
