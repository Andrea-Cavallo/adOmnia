// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({
  prepare: vi.fn(), simulate: vi.fn(), policy: vi.fn(), openWithDraft: vi.fn(), settings: vi.fn(),
  highlight: vi.fn(), unhighlight: vi.fn(), stepFile: vi.fn(), atCaret: vi.fn(), clearLookup: vi.fn(), trust: vi.fn(),
}))
// Il runtime Wails interroga il suo server già all'import: qui non c'è.
vi.hoisted(() => { vi.stubGlobal('fetch', () => new Promise(() => {})) })
vi.mock('./fakeRunEngine', () => ({ prepareFakeRun: mocks.prepare, simulateFakeRun: mocks.simulate }))
vi.mock('./fakeRunEditor', async () => {
  const { create } = await import('zustand')
  return { useFakeRunLookup: create(() => ({ lookups: {}, focus: null })), openFakeRunAtCaret: mocks.atCaret, clearFakeRunLookup: mocks.clearLookup, openFakeRunStepFile: mocks.stepFile, highlightFakeRunStep: mocks.highlight }
})
vi.mock('./aiPolicyGate', async (original) => ({ ...await original<typeof import('./aiPolicyGate')>(), blockedByPolicy: mocks.policy }))
vi.mock('./codeStudioAIActionsRunner', () => ({ targetAssistant: () => 'claude' }))
vi.mock('@/stores/codeStudioAssistant', () => ({ useCodeStudioAssistantStore: { getState: () => ({ openWithDraft: mocks.openWithDraft }) } }))
vi.mock('./codeStudioAuthorize', () => ({ requestProjectTools: mocks.trust }))
vi.mock('@/lib/moduleRouting', () => ({ openSettingsSection: mocks.settings }))
vi.mock('./codeStudioCommands', () => ({ REMOTE_NO_AI: 'Not available in Remote SSH sessions' }))
vi.mock('@/lib/code-studio-api', () => ({ isLocalAIProvider: ({ provider }: { provider: string }) => provider === 'ollama', listGoIDEAIExcludedPaths: vi.fn(), getGoIDEAIPolicy: vi.fn() }))
vi.mock('@/stores/codeStudio', async () => {
  const { create } = await import('zustand')
  return { useCodeStudioStore: create(() => ({ sessions: [], documents: [] })) }
})

import { FAKE_RUN_CASES_KEY, readCases, saveCase } from '@/lib/code-studio/fakeRunCases'
import type { ScopedExplainTarget } from '@/lib/code-studio/explainTarget'
import type { FakeRunTrace } from '@/lib/code-studio/fakeRunTypes'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { openFakeRun, useFakeRunStore } from '@/stores/codeStudioFakeRun'
import { useSettingsStore } from '@/stores/settings'
import { CodeStudioFakeRunPanel } from './CodeStudioFakeRunPanel'
import { useFakeRunLookup } from './fakeRunEditor'

const BODY = 'func Quote(o Order, token string) (float64, error) {\n\ttax := VAT(o)\n\treturn o.Total + tax, nil\n}'
const target: ScopedExplainTarget = { name: 'Quote', scope: 'Quote#0', kind: 'function', line: 31, column: 6, startLine: 31, endLine: 34, body: BODY }
const trace: FakeRunTrace = {
  steps: [
    { path: 'pricing.go', line: 31, function: 'Quote', note: 'Starts', stack: [{ function: 'Quote', path: 'shop/pricing.go', line: 31 }], variables: [{ name: 'o', value: '{Total: 10}' }] },
    { path: 'tax/vat.go', line: 24, function: 'VAT', note: '<img src=x>', stack: [], variables: [] },
    { path: 'pricing.go', line: 33, function: 'Quote', note: 'Returns', stack: [], variables: [{ name: 'token', value: '"hunter2-abc"' }] },
  ],
  returns: ['11.70', 'nil'], panic: null, assumptions: ['Country is "IT"'],
}
const sources = [{ path: 'pricing.go', name: 'Quote', startLine: 31, code: BODY }]

describe('CodeStudioFakeRunPanel', () => {
  let host: HTMLDivElement
  let root: Root
  const state = () => useFakeRunStore.getState().runs.s
  const render = (sessionId = 's', visible = true) => act(async () => root.render(<CodeStudioFakeRunPanel sessionId={sessionId} visible={visible} />))
  const button = (label: string) => [...host.querySelectorAll('button')].find((item) => (item.getAttribute('aria-label') ?? item.textContent) === label)
  const click = (label: string) => act(async () => button(label)!.click())
  const field = (label: string) => [...host.querySelectorAll('label')].find((item) => item.textContent!.startsWith(label))!.nextElementSibling as HTMLTextAreaElement
  const type = (element: HTMLTextAreaElement | HTMLInputElement, text: string) => act(async () => {
    Object.getOwnPropertyDescriptor(Object.getPrototypeOf(element), 'value')!.set!.call(element, text)
    element.dispatchEvent(new Event('input', { bubbles: true }))
  })
  const key = (name: string, from: Element = host.querySelector('.fake-run')!) => act(async () => { from.dispatchEvent(new KeyboardEvent('keydown', { key: name, bubbles: true, cancelable: true })) })
  const primaries = () => [...host.querySelectorAll('.cs-card-primary')].map((item) => item.textContent)
  const setAI = (values: object) => {
    const { settings } = useSettingsStore.getState()
    useSettingsStore.setState({ settings: { ...settings, ai: { ...settings.ai, ...values } } })
  }
  const showDone = async (changes: Partial<FakeRunTrace> = {}, more: object = {}) => {
    useFakeRunStore.setState({ runs: { s: { ...state(), phase: 'done', trace: { ...trace, ...changes }, sources, step: 0, error: null, stale: false, ...more } as never } })
    await render()
  }

  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    localStorage.clear()
    mocks.highlight.mockReturnValue(mocks.unhighlight)
    mocks.policy.mockResolvedValue(null)
    setAI({ enabled: true, provider: 'openai', model: 'm', connectionVerifiedAt: 1, connectionProvider: 'openai', connectionModel: 'm' })
    useCodeStudioStore.setState({ sessions: [{ id: 's', project: { realPath: '/shop', authorization: 'tooling-permitted' } }], activeSessionId: 's', documents: [] } as never)
    useFakeRunLookup.setState({ lookups: {}, focus: null })
    useFakeRunStore.setState({ runs: {} })
    openFakeRun('s', 'd', 'pricing.go', 'go', target)
    host = window.document.body.appendChild(window.document.createElement('div'))
    root = createRoot(host)
  })
  afterEach(() => {
    act(() => root.unmount())
    host.remove()
    vi.unstubAllGlobals()
    vi.resetAllMocks()
  })

  it('without a function says how to choose one, and why the last try found none', async () => {
    useFakeRunStore.setState({ runs: {} })
    await render()
    expect(host.textContent).toContain('Put the caret inside a function')
    await click('Use the function at the caret')
    expect(mocks.atCaret).toHaveBeenCalledWith('s')
    await act(async () => useFakeRunLookup.setState({ lookups: { s: { searching: false, problem: 'The language server is off.' } } }))
    expect(host.textContent).toContain('The language server is off.')
    await act(async () => useFakeRunLookup.setState({ lookups: { s: { searching: true } } }))
    expect(button('Looking for the function…')!.disabled).toBe(true)
  })

  it('in a project that is not trusted says so and offers to trust it', async () => {
    const authorize = (authorization: string) => useCodeStudioStore.setState({ sessions: [{ id: 's', project: { realPath: '/shop', authorization } }] } as never)
    useFakeRunStore.setState({ runs: {} })
    authorize('restricted')
    await render()
    expect(host.textContent).toContain('starts only in a project you trust')
    expect(button('Use the function at the caret')).toBeUndefined()
    await click('Trust this project…')
    expect(mocks.trust).toHaveBeenCalledExactlyOnceWith('s')
    expect(mocks.clearLookup).not.toHaveBeenCalled()
    mocks.trust.mockImplementation(async () => authorize('tooling-permitted'))
    await click('Trust this project…')
    expect(mocks.clearLookup).toHaveBeenCalledWith('s')
    expect(button('Use the function at the caret')).toBeDefined()
  })

  it('keeps the function shown when another one is not found', async () => {
    useFakeRunLookup.setState({ lookups: { s: { searching: false, problem: 'No function here.' } } })
    await render()
    expect(host.querySelector('[role=alert]')!.textContent).toBe('No function here.')
    expect(host.textContent).toContain('Quote')
    await click('Dismiss')
    expect(mocks.clearLookup).toHaveBeenCalledWith('s')
  })

  it.each(['Prepare', 'Run'])('%s takes the old lookup problem away', async (label) => {
    mocks.prepare.mockReturnValue(new Promise(() => {}))
    mocks.simulate.mockReturnValue(new Promise(() => {}))
    await render()
    await click(label)
    expect(mocks.clearLookup).toHaveBeenCalledWith('s')
  })

  it('asks to prepare again when the description is newer than the inputs', async () => {
    mocks.prepare.mockImplementation(async () => ({ target, inputs: [{ name: 'o', type: 'Order', value: 'a' }, { name: 'token', type: 'string', value: 'b' }], http: null, secrets: [] }))
    await render()
    const description = () => host.querySelector<HTMLTextAreaElement>('.fake-run-description')!
    await type(description(), 'Ada orders')
    expect(host.textContent).not.toContain('description changed')
    await click('Prepare')
    await vi.waitFor(() => expect(primaries()).toEqual(['Run']))
    await type(field('o'), 'mine')
    expect(primaries()).toEqual(['Run'])
    await type(description(), 'Bob orders')
    expect(primaries()).toEqual(['Prepare'])
    expect(button('Run')!.disabled).toBe(false)
    expect(host.textContent).toContain('The description changed: prepare the input again, or run with these values')
    await type(description(), ' ')
    expect(primaries()).toEqual(['Run'])
  })

  it('does not run typed values by default when the description was never used', async () => {
    await render()
    await type(field('o'), 'Order{}')
    expect(primaries()).toEqual(['Run'])
    await type(host.querySelector('.fake-run-description')!, 'Ada orders')
    expect(primaries()).toEqual(['Prepare'])
    expect(host.textContent).toContain('do not come from the description')
  })

  it('has no description for a function without inputs', async () => {
    openFakeRun('s', 'd', 'now.go', 'go', { ...target, name: 'Now', scope: 'Now#0', body: 'func Now() {}' })
    await render()
    expect(host.querySelector('.fake-run-description')).toBeNull()
    expect(primaries()).toEqual(['Run'])
  })

  it('does not exist in a remote folder, and says why', async () => {
    await render('ssh~host~1')
    expect(host.textContent).toContain('Remote SSH')
    expect(host.querySelector('button')).toBeNull()
  })

  it('without AI the inputs can be typed but nothing can be sent', async () => {
    setAI({ enabled: false })
    await render()
    expect(button('Prepare')!.disabled).toBe(true)
    expect(button('Run')!.disabled).toBe(true)
    await type(field('o'), 'Order{Total: 10}')
    expect(state().inputs[0].value).toBe('Order{Total: 10}')
    await click('Open AI settings')
    expect(mocks.settings).toHaveBeenCalledWith('ai')
  })

  it('prepares, then runs: one filled button at a time, with the provider beside it', async () => {
    mocks.prepare.mockResolvedValue({ target, inputs: [{ name: 'o', type: 'Order', value: 'Order{Total: 10}' }, { name: 'token', type: 'string', value: '"t"' }], http: null, secrets: [] })
    mocks.simulate.mockResolvedValue({ target, result: { trace, sources, secrets: [] } })
    await render()
    expect(mocks.prepare).not.toHaveBeenCalled()
    expect(primaries()).toEqual(['Prepare'])
    expect(host.textContent).toContain('Sends the code and the inputs to openai')
    await type(host.querySelector('.fake-run-description')!, 'Ada orders')
    button('Prepare')!.focus()
    await click('Prepare')
    await vi.waitFor(() => expect(primaries()).toEqual(['Run']))
    expect(mocks.prepare.mock.calls[0][0].description).toBe('Ada orders')
    expect(field('o').value).toBe('Order{Total: 10}')
    await click('Run')
    await vi.waitFor(() => expect(host.textContent).toContain('11.70, nil'))
    expect(primaries()).toEqual([])
    // Il pulsante premuto non c'è più: le frecce funzionano subito.
    expect(window.document.activeElement).toBe(host.querySelector('.fake-run'))
    expect(mocks.stepFile).toHaveBeenCalledWith('s', trace)
  })

  it('can be cancelled while it waits, with the fields locked', async () => {
    mocks.simulate.mockReturnValue(new Promise(() => {}))
    await render()
    await click('Run')
    expect(host.querySelector('[role=status]')!.textContent).toBe('Simulating…')
    expect(field('o').disabled).toBe(true)
    await click('Cancel')
    expect(primaries()).toEqual(['Prepare'])
  })

  it.each([['Run', 'simulate'], ['Prepare', 'prepare']] as const)('offers to retry a failed %s', async (label, call) => {
    mocks[call].mockRejectedValue(new Error('provider down'))
    await render()
    await click(label)
    await vi.waitFor(() => expect(host.querySelector('[role=alert]')?.textContent).toBe('provider down'))
    expect(primaries()).toEqual(['Retry'])
    await click('Retry')
    await vi.waitFor(() => expect(mocks[call]).toHaveBeenCalledTimes(2))
  })

  it('shows the simulation as plain text, with what it assumed', async () => {
    await showDone()
    for (const text of ['Simulated, not executed', '1/3', 'pricing.go:31', '{Total: 10}', '11.70, nil', 'Country is "IT"']) expect(host.textContent).toContain(text)
    await click('Next step')
    expect(host.querySelector('.fake-run-note')!.textContent).toBe('<img src=x>')
    expect(host.querySelector('img')).toBeNull()
    expect(host.querySelector('[aria-live=polite]')!.textContent).toContain('Step 2 of 3.')
  })

  it('always shows the assumptions, and a panic as the result', async () => {
    await showDone({ assumptions: [], returns: [], panic: 'nil map' })
    expect(host.textContent).toContain('No assumptions reported')
    expect(host.textContent).toContain('panic: nil map')
  })

  it('moves with buttons and arrows, but not from a text field', async () => {
    await showDone()
    const next = button('Next step')!
    next.focus()
    await click('Next step')
    await key('ArrowRight', next)
    expect(state().step).toBe(2)
    // All'ultimo passo il pulsante tiene il focus.
    expect(next.getAttribute('aria-disabled')).toBe('true')
    expect(window.document.activeElement).toBe(next)
    await key('ArrowRight')
    await key('ArrowLeft')
    expect(state().step).toBe(1)
    await click('Save case')
    await key('ArrowLeft', host.querySelector('[aria-label="Case name"]')!)
    expect(state().step).toBe(1)
    await click('Restart')
    expect(state().step).toBe(0)
  })

  it('highlights each step and clears it on step change, edit, hiding and closing', async () => {
    await showDone()
    expect(mocks.highlight).toHaveBeenLastCalledWith('s', trace, 0, false)
    // Il focus era altrove: il risultato non cambia il file aperto.
    expect(mocks.stepFile).not.toHaveBeenCalled()
    button('Next step')!.focus()
    await click('Next step')
    expect(mocks.unhighlight).toHaveBeenCalledTimes(1)
    expect(mocks.highlight).toHaveBeenLastCalledWith('s', trace, 1, true)
    expect(mocks.stepFile).toHaveBeenCalledWith('s', trace)
    await click('Edit input')
    expect(mocks.unhighlight).toHaveBeenCalledTimes(2)
    await click('Back to result')
    await render('s', false)
    expect(mocks.unhighlight).toHaveBeenCalledTimes(3)
    await render()
    await act(async () => root.render(null))
    expect(mocks.unhighlight).toHaveBeenCalledTimes(4)
  })

  it('a stale flag does not move the code again', async () => {
    await showDone()
    await act(async () => useFakeRunStore.setState({ runs: { s: { ...state(), stale: true } as never } }))
    expect(host.textContent).toContain('Code changed since this run')
    expect(mocks.highlight).toHaveBeenCalledTimes(1)
  })

  it('editing the input keeps the result until a value changes', async () => {
    await showDone()
    await click('Edit input')
    expect(primaries()).toEqual(['Run'])
    await click('Back to result')
    expect(host.textContent).toContain('11.70, nil')
    await click('Edit input')
    await type(field('o'), 'Order{}')
    expect(button('Back to result')).toBeUndefined()
    expect(state().trace).toBeNull()
  })

  it('prepares a question without secrets and sends nothing', async () => {
    useFakeRunStore.setState({ runs: { s: { ...state(), inputs: [{ name: 'note', type: 'string', value: '"call hunter2-abc"' }], secrets: ['hunter2-abc'] } as never } })
    await showDone({ steps: [trace.steps[0], trace.steps[1], { ...trace.steps[2], note: 'Uses password: swordfish here' }] }, { step: 2 })
    button('Ask why')!.focus()
    await click('Ask why')
    await vi.waitFor(() => expect(mocks.openWithDraft).toHaveBeenCalled())
    // Il pulsante resta a fuoco mentre prepara la domanda.
    expect(window.document.activeElement).toBe(button('Ask why'))
    const [assistant, draft] = mocks.openWithDraft.mock.calls[0]
    expect(assistant).toBe('claude')
    expect(draft).toContain('step 3 of 3')
    expect(draft).toContain('33| \treturn o.Total + tax, nil')
    expect(draft).not.toContain('hunter2')
    expect(draft).not.toContain('swordfish')
    // Le ipotesi possono nominare funzioni escluse.
    expect(draft).not.toContain('Country')
    expect(mocks.policy.mock.calls.map(([, path]) => path)).toEqual(['pricing.go'])
  })

  it('does not prepare a question about a file the project keeps from the AI', async () => {
    mocks.policy.mockImplementation(async (_session: string, path: string) => (path === 'tax/vat.go' ? 'tax/vat.go is excluded' : null))
    await showDone({}, { step: 1 })
    await click('Ask why')
    await vi.waitFor(() => expect(host.querySelector('[role=alert]')?.textContent).toContain('tax/vat.go is excluded'))
    expect(mocks.openWithDraft).not.toHaveBeenCalled()
  })

  it('keeps the question and the focus right while the policy is read', async () => {
    let allow = (_reason: null) => {}
    mocks.policy.mockReturnValue(new Promise((resolve) => { allow = resolve }))
    await showDone()
    button('Ask why')!.focus()
    await click('Ask why')
    expect(button('Ask why')!.disabled).toBe(false)
    expect(button('Ask why')!.getAttribute('aria-disabled')).toBe('true')
    await click('Ask why')
    expect(mocks.policy).toHaveBeenCalledTimes(1)
    // Intanto si è passati a un altro progetto: la chat che si vede è la sua.
    useCodeStudioStore.setState({ activeSessionId: 'other' })
    await act(async () => allow(null))
    expect(mocks.openWithDraft).not.toHaveBeenCalled()
  })

  const choose = (label: string) => act(async () => [...window.document.querySelectorAll<HTMLElement>('[role=menuitem]')].find((item) => item.querySelector('.truncate')?.textContent === label)!.click())

  it('a loaded case brings its description with its inputs', async () => {
    saveCase(state().functionKey, { id: '1', name: 'Member', description: 'Ada orders', inputs: [{ name: 'o', type: 'Order', value: 'x' }, { name: 'token', type: 'string', value: 'y' }], http: null })
    await render()
    await click('Saved cases (1)')
    await choose('Member')
    expect(primaries()).toEqual(['Run'])
    await type(field('o'), 'z')
    expect(primaries()).toEqual(['Run'])
    await type(host.querySelector('.fake-run-description')!, 'Bob orders')
    expect(primaries()).toEqual(['Prepare'])
    // Con input nuovi il caso non conta più, nemmeno se si torna alla sua descrizione.
    mocks.prepare.mockResolvedValue({ target, inputs: [{ name: 'o', type: 'Order', value: 'bob' }, { name: 'token', type: 'string', value: 'b' }], http: null, secrets: [] })
    await click('Prepare')
    await vi.waitFor(() => expect(primaries()).toEqual(['Run']))
    await type(host.querySelector('.fake-run-description')!, 'Ada orders')
    expect(primaries()).toEqual(['Prepare'])
  })

  it('says how many values of a case no longer match, also from the result', async () => {
    saveCase(state().functionKey, { id: '1', name: 'Old', description: '', inputs: [{ name: 'o', type: 'Order', value: 'x' }, { name: 'token', type: 'int', value: '1' }, { name: 'gone', type: 'int', value: '2' }, { name: 'empty', type: 'int', value: '' }], http: null })
    await showDone()
    await click('Saved cases (1)')
    await choose('Old')
    expect(field('o').value).toBe('x')
    expect(host.textContent).toContain('Loaded "Old". 2 values no longer match the parameters.')
  })

  it('says when a replaced case could not be saved', async () => {
    saveCase(state().functionKey, { id: '1', name: 'Member', description: '', inputs: [], http: null })
    await render()
    await click('Save case')
    await type(host.querySelector('[aria-label="Case name"]')!, 'Member')
    const stored = localStorage.getItem(FAKE_RUN_CASES_KEY)
    vi.stubGlobal('localStorage', { getItem: () => stored, setItem: () => { throw new Error('full') }, removeItem: () => {} })
    await act(async () => host.querySelector('form')!.requestSubmit())
    expect(host.textContent).toContain('Not saved')
    expect(host.querySelector('form')).not.toBeNull()
  })

  it('warns about a secret inside the description too', async () => {
    await render()
    await type(host.querySelector('.fake-run-description')!, 'Ada logs in with password: swordfish then pays')
    await click('Save case')
    expect(host.querySelector('[role=note]')).not.toBeNull()
  })

  it('saves a case, warns first when a value looks like a secret, loads and deletes it', async () => {
    await render()
    await type(field('o'), 'Order{Total: 10}')
    await click('Save case')
    expect(host.querySelector('[role=note]')).toBeNull()
    await click('Save case')
    await type(field('token'), '"hunter2-abc"')
    await click('Save case')
    expect(host.querySelector('[role=note]')!.textContent).toContain('plain text')
    expect(localStorage.getItem(FAKE_RUN_CASES_KEY)).toBeNull()
    await type(host.querySelector('[aria-label="Case name"]')!, 'Member')
    await act(async () => host.querySelector('form')!.requestSubmit())
    const [saved] = readCases(state().functionKey)
    expect(saved).toMatchObject({ name: 'Member', http: null, inputs: [{ value: 'Order{Total: 10}' }, { value: '"hunter2-abc"' }] })
    expect(window.document.activeElement).toBe(button('Save case'))

    await type(field('o'), 'Order{}')
    const menu = (label: string) => act(async () => [...window.document.querySelectorAll<HTMLElement>('[role=menuitem]')].find((item) => item.textContent === label)!.click())
    await click('Saved cases (1)')
    await menu('Member')
    expect(field('o').value).toBe('Order{Total: 10}')
    await click('Saved cases (1)')
    await menu('Delete a saved case')
    await act(async () => window.document.querySelector<HTMLElement>('[data-menu-depth="1"] [role=menuitem]')!.click())
    expect(readCases(state().functionKey)).toEqual([])
    expect(button('Saved cases (1)')).toBeUndefined()
  })

  it('takes the focus once, when it was opened on purpose', async () => {
    useFakeRunLookup.setState({ focus: 's' })
    await render('s', false)
    expect(host.contains(window.document.activeElement)).toBe(false)
    await render()
    expect(window.document.activeElement).toBe(host.querySelector('.fake-run'))
    expect(useFakeRunLookup.getState().focus).toBeNull()
  })
})
