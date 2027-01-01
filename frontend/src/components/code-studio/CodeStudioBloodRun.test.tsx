// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { CodeStudioBloodRun } from './CodeStudioBloodRun'

const run = (status: string, command = 'blood run', sessionId = 's1') => useCodeStudioStore.setState({
  executions: [{ id: 'r1', sessionId, kind: 'command', status, command, workingDirectory: '/shop', startedAt: '', durationMillis: 0 }] as never,
})

let root: Root
let host: HTMLDivElement
const overlay = () => host.querySelector('[data-testid="blood-overlay"]')

describe('CodeStudioBloodRun', () => {
  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    useCodeStudioStore.setState({ sessions: [], executions: [] })
    host = document.createElement('div')
    root = createRoot(host)
    act(() => root.render(<CodeStudioBloodRun sessionId="s1" />))
  })
  afterEach(() => { act(() => root.unmount()); vi.unstubAllGlobals() })

  it('bleeds while the program runs and is gone after Stop', async () => {
    expect(overlay()).toBeNull()
    act(() => run('running'))
    await vi.waitFor(async () => { await act(async () => undefined); expect(overlay()).not.toBeNull() })
    act(() => run('stopped'))
    expect(overlay()).toBeNull()
  })

  it('ignores other languages and other projects', () => {
    act(() => run('running', 'go run .'))
    expect(overlay()).toBeNull()
    act(() => run('running', 'blood run', 's2'))
    expect(overlay()).toBeNull()
  })
})
