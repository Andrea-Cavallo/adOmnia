// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { CodeStudioBloodRun } from './CodeStudioBloodRun'
import { runLanguageCommand } from './codeStudioLanguageCommands'

const overlayChunk = vi.hoisted(() => ({ loads: 0, drained: () => {} }))
vi.mock('./CodeStudioBloodOverlay', () => {
  overlayChunk.loads += 1
  return {
    CodeStudioBloodOverlay: ({ bleeding, onDrained }: { bleeding: boolean; onDrained: () => void }) => {
      overlayChunk.drained = onDrained
      return <div data-testid="blood-overlay" data-bleeding={bleeding} />
    },
  }
})

const run = (status: string, command = 'blood run', sessionId = 's1') => useCodeStudioStore.setState({
  executions: [{ id: 'r1', sessionId, kind: 'command', status, command, workingDirectory: '/shop', startedAt: '', durationMillis: 0 }] as never,
})

let root: Root
let host: HTMLDivElement
const toggleEffect = () => act(() => { runLanguageCommand('blood.effect', 's1') })
const overlay = () => host.querySelector('[data-testid="blood-overlay"]')
const bleeding = () => overlay()?.getAttribute('data-bleeding')
const drain = () => act(() => overlayChunk.drained())

describe('CodeStudioBloodRun', () => {
  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    useCodeStudioStore.setState({ sessions: [], executions: [] })
    useCodeStudioLspStore.getState().updatePreferences({ bloodEffect: true })
    host = document.createElement('div')
    root = createRoot(host)
    act(() => root.render(<CodeStudioBloodRun sessionId="s1" />))
  })
  afterEach(() => { act(() => root.unmount()); vi.unstubAllGlobals() })

  // First on purpose: no earlier test has loaded the overlay chunk yet.
  it('draws nothing and never loads the overlay while the effect is off', async () => {
    toggleEffect()
    act(() => run('running'))
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 20)) })
    expect(overlay()).toBeNull()
    expect(overlayChunk.loads).toBe(0)
  })

  it('starts and drains when the effect is switched during a run', async () => {
    toggleEffect()
    act(() => run('running'))
    expect(overlay()).toBeNull()
    toggleEffect()
    await vi.waitFor(async () => { await act(async () => undefined); expect(bleeding()).toBe('true') })
    toggleEffect()
    expect(bleeding()).toBe('false')
    drain()
    expect(overlay()).toBeNull()
  })

  it('bleeds while the program runs and is gone after Stop', async () => {
    expect(overlay()).toBeNull()
    act(() => run('running'))
    await vi.waitFor(async () => { await act(async () => undefined); expect(bleeding()).toBe('true') })
    act(() => run('stopped'))
    expect(bleeding()).toBe('false')
    drain()
    expect(overlay()).toBeNull()
  })

  it('ignores other languages and other projects', () => {
    act(() => run('running', 'go run .'))
    expect(overlay()).toBeNull()
    act(() => run('running', 'blood run', 's2'))
    expect(overlay()).toBeNull()
  })
})
