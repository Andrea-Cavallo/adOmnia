// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ preview: vi.fn(), run: vi.fn(), stop: vi.fn(), authorize: vi.fn(), openLocation: vi.fn(), keepFocus: vi.fn() }))
// Il runtime Wails interroga il suo server già all'import: qui non c'è.
vi.hoisted(() => { vi.stubGlobal('fetch', () => new Promise(() => {})) })
vi.mock('@/lib/code-studio-debug-api', () => ({ previewGoIDEVerification: mocks.preview, runGoIDEVerification: mocks.run, stopGoIDEVerification: mocks.stop }))
vi.mock('@/lib/code-studio-api', () => ({ subscribeGoIDEEvents: vi.fn() }))
vi.mock('./codeStudioAuthorize', () => ({ requestProjectTools: mocks.authorize }))
vi.mock('./fakeRunAsk', () => ({ askWhy: vi.fn() }))
vi.mock('./fakeRunEngine', () => ({ prepareFakeRun: vi.fn(), simulateFakeRun: vi.fn() }))
vi.mock('@/stores/codeStudio', async () => {
  const { create } = await import('zustand')
  return { useCodeStudioStore: create(() => ({ sessions: [], documents: [], openLocation: mocks.openLocation })) }
})

import { useCodeStudioStore } from '@/stores/codeStudio'
import { openFakeRun, useFakeRunStore } from '@/stores/codeStudioFakeRun'
import { PanelVisibleContext } from '@/components/layout/PanelActivity'
import { FakeRunResult } from './FakeRunResult'
import { useFakeRunVerifyStore } from './fakeRunVerify'

const BODY = 'func Quote(o Order) float64 {\n\treturn o.Total\n}'
const trace = { steps: [{ path: 'pricing.go', line: 31, function: 'Quote', note: '', stack: [], variables: [] }], returns: ['11.70'], panic: null, assumptions: [] }
const source = 'package shop\n\nfunc TestVerify() {}'
const result = (changes: object = {}) => ({ outcome: 'matches', values: [], panic: '', error: '', errorPath: '', errorLine: 0, output: '', durationMs: 1, ...changes })
const document = { document: { id: 'd', sessionId: 's', relativePath: 'pricing.go' }, buffer: BODY, savedContent: BODY, dirty: false }

function Shown() {
  const run = useFakeRunStore((state) => state.runs.s)
  return run?.phase === 'done' ? <FakeRunResult run={run} keepFocus={mocks.keepFocus} say={() => {}} onEdit={() => {}} /> : null
}

describe('Verify for real', () => {
  let host: HTMLDivElement
  let root: Root
  const authorize = (authorization: string) => useCodeStudioStore.setState({ sessions: [{ id: 's', project: { realPath: '/shop', authorization } }] } as never)
  const render = async (changes: object = {}) => {
    useFakeRunStore.setState(({ runs }) => ({ runs: { s: { ...runs.s, phase: 'done', trace, sources: [], step: 0, error: null, stale: false, ...changes } as never } }))
    await act(async () => root.render(<Shown />))
  }
  const button = (label: string) => [...host.querySelectorAll('button')].find((item) => item.textContent === label)
  const click = (label: string) => act(async () => button(label)!.click())
  const dialog = () => window.document.querySelector<HTMLElement>('[role=dialog]')
  const verdict = () => host.querySelector('.fake-run-verdict')
  const verify = async () => {
    await click('Verify for real')
    await act(async () => [...dialog()!.querySelectorAll('button')].find((item) => item.textContent === 'Run')!.click())
  }

  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    mocks.preview.mockResolvedValue({ source, blocked: '', hasTestMain: true })
    mocks.stop.mockResolvedValue(undefined)
    mocks.authorize.mockResolvedValue(undefined)
    useCodeStudioStore.setState({ documents: [document] } as never)
    authorize('tooling-permitted')
    openFakeRun('s', 'd', 'pricing.go', 'go', { name: 'Quote', scope: 'Quote#0', kind: 'function', line: 1, column: 6, startLine: 1, endLine: 3, body: BODY })
    host = window.document.body.appendChild(window.document.createElement('div'))
    root = createRoot(host)
  })
  afterEach(() => {
    act(() => root.unmount())
    host.remove()
    useFakeRunVerifyStore.setState({ verifications: {} })
    useFakeRunStore.setState({ runs: {} })
    vi.unstubAllGlobals()
    vi.resetAllMocks()
  })

  it('exists only for Go functions and HTTP requests, and does nothing by itself', async () => {
    await render({ language: 'python' })
    expect(button('Verify for real')).toBeUndefined()
    await render({ http: { method: 'GET', path: '/', headers: {}, body: '' } })
    expect(button('Verify for real')).toBeDefined()
    await render({ language: 'go', http: null })
    expect(button('Verify for real')).toBeDefined()
    expect(mocks.preview).not.toHaveBeenCalled()
  })

  it('needs an authorized project and offers to permit it', async () => {
    authorize('restricted')
    await render()
    expect(host.textContent).toContain('Permit tools for this project first')
    await click('Verify for real')
    expect(mocks.preview).not.toHaveBeenCalled()
    await click('Permit tools')
    expect(mocks.authorize).toHaveBeenCalledWith('s')
    expect(mocks.keepFocus).toHaveBeenCalledOnce()
    await act(async () => authorize('tooling-permitted'))
    expect(button('Permit tools')).toBeUndefined()
  })

  it('is off for a function outside the project, without asking the backend', async () => {
    authorize('restricted')
    await render({ relativePath: 'C:/go/src/strings/strings.go' })
    expect(host.textContent).toContain('This function is outside the project: only project code can be verified.')
    expect(button('Permit tools')).toBeUndefined()
    await click('Verify for real')
    expect(mocks.preview).not.toHaveBeenCalled()
  })

  it.each([[180, false], [400, true]])('in a panel of %i px the verdict table is open: %s, and its first line always says what differs', async (height, open) => {
    vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(height)
    host.className = 'fake-run'
    mocks.run.mockResolvedValue(result({ outcome: 'different', values: [{ type: 'int', text: '3', expected: '3', matches: true }, { type: 'error', text: 'nil', expected: 'ErrEmpty', matches: false }] }))
    await render()
    await verify()
    expect(verdict()!.querySelector('details')!.open).toBe(open)
    expect(verdict()!.querySelector('summary')!.textContent).toBe('DifferentReturn 2: simulated ErrEmpty, real nil (1 of 2 values)')
  })

  it('a wrong number of results asks for a new simulation, not for other values', async () => {
    mocks.preview.mockResolvedValue({ source: '', blocked: 'Quote returns 2 values, 1 are expected', hasTestMain: false })
    await render()
    await click('Verify for real')
    expect(host.textContent).toContain('Cannot verify: Quote returns 2 values, 1 are expected. Run the simulation again.')
    expect(host.textContent).not.toContain('Change the value')
  })

  it('a dialog left behind does not open again with the panel', async () => {
    await render()
    await click('Verify for real')
    await act(async () => root.render(null))
    await render()
    expect(dialog()).toBeNull()
  })

  it('a test prepared while another section of the app is open is not shown', async () => {
    let prepared!: (value: object) => void
    mocks.preview.mockReturnValue(new Promise((resolve) => { prepared = resolve }))
    await render()
    await act(async () => root.render(<PanelVisibleContext value><Shown /></PanelVisibleContext>))
    await click('Verify for real')
    expect(mocks.preview).toHaveBeenCalledOnce()
    await act(async () => root.render(<PanelVisibleContext value={false}><Shown /></PanelVisibleContext>))
    await act(async () => prepared({ source, blocked: '', hasTestMain: false }))
    expect(dialog()).toBeNull()
    await act(async () => root.render(<PanelVisibleContext value><Shown /></PanelVisibleContext>))
    expect(dialog()).toBeNull()
  })

  it('shows the whole test with the warnings, every time; Escape runs nothing', async () => {
    await render()
    for (let count = 0; count < 2; count++) {
      await click('Verify for real')
      expect(dialog()!.querySelector('pre')!.textContent).toBe(source)
      expect(dialog()!.textContent).toContain('This runs your code. It can touch databases, files or the network.')
      expect(dialog()!.textContent).toContain('This package has a TestMain: it runs too.')
      await act(async () => { window.document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })) })
      expect(dialog()).toBeNull()
    }
    expect(mocks.run).not.toHaveBeenCalled()
  })

  it.each([
    ['parameter "o" has no value', 'Cannot verify: parameter "o" has no value. Change the value with Edit input.'],
    ['parameter "c" is a channel: it cannot be written as a value', 'Cannot verify: parameter "c" is a channel: it cannot be written as a value.'],
  ])('says why it is blocked: %s', async (blocked, shown) => {
    mocks.preview.mockResolvedValue({ source: '', blocked, hasTestMain: false })
    await render()
    await click('Verify for real')
    expect(dialog()).toBeNull()
    const shownButton = button('Verify for real')!
    expect(shownButton.getAttribute('aria-disabled')).toBe('true')
    expect(window.document.getElementById(shownButton.getAttribute('aria-describedby')!)!.textContent).toBe(shown)
  })

  it('can be stopped while it runs, with Stop always in reach', async () => {
    let finish!: (value: object) => void
    mocks.run.mockReturnValue(new Promise((resolve) => { finish = resolve }))
    await render()
    await verify()
    expect(host.textContent).toContain('Running your code…')
    expect(button('Edit input')!.disabled).toBe(true)
    await click('Stop')
    expect(mocks.stop).toHaveBeenCalledWith('s')
    await act(async () => finish(result()))
    expect(verdict()).toBeNull()
    expect(host.textContent).toContain('Stopped. Nothing was compared.')
  })

  const value = { type: 'float64', text: '12.2', expected: '11.7', matches: true, rounded: false }
  it.each([
    ['Matches', { values: [{ ...value, text: '11.7', rounded: true }] }, 'Same within rounding'],
    ['Different', { outcome: 'different', values: [{ ...value, matches: false }] }, '12.2'],
    ['Cannot compare', { outcome: 'not-comparable', values: [{ ...value, matches: null }] }, '12.2'],
    ['Cannot compare', { outcome: 'not-comparable', error: 'stopped after 30s: the function did not return' }, 'Stopped after 30 s'],
    ['Different', { outcome: 'different', panic: 'boom' }, 'panic: boom'],
  ])('shows %s', async (outcome, changes, detail) => {
    mocks.run.mockResolvedValue(result(changes))
    await render()
    await verify()
    expect(verdict()!.querySelector('strong')!.textContent).toBe(outcome)
    expect(verdict()!.textContent).toContain(detail)
  })

  it('opens the line of a compiler error, and the verdict goes when the code changes', async () => {
    mocks.run.mockResolvedValue(result({ outcome: 'not-comparable', error: 'undefined: rate', errorPath: 'tax.go', errorLine: 7 }))
    await render()
    await verify()
    await click('tax.go:7')
    expect(mocks.openLocation).toHaveBeenCalledWith('tax.go', 7)
    await act(async () => useCodeStudioStore.setState({ documents: [{ ...document, buffer: `${BODY}\n// x`, dirty: true }] } as never))
    expect(verdict()).toBeNull()
  })
})
