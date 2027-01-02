// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const api = vi.hoisted(() => ({
  requestDocumentSymbols: vi.fn(), requestPrepareHierarchy: vi.fn(), requestExpandHierarchy: vi.fn(),
  updateDocumentBuffer: vi.fn(), openExternalDocument: vi.fn(),
}))
const openFunctionExplorer = vi.hoisted(() => vi.fn())
const ai = vi.hoisted(() => ({ complete: vi.fn(), excluded: vi.fn(), lineHistory: vi.fn(), headFile: vi.fn() }))
const runAIAction = vi.hoisted(() => vi.fn())
const showFakeRun = vi.hoisted(() => vi.fn())
// Il runtime Wails interroga il suo server già all'import: qui non c'è.
vi.hoisted(() => { vi.stubGlobal('fetch', () => new Promise(() => {})) })
vi.mock('@/lib/code-studio-lsp-api', () => api)
vi.mock('@/lib/code-studio-api', () => ({
  subscribeGoIDEEvents: vi.fn(() => () => undefined), listGoIDEAIExcludedPaths: ai.excluded, getGoIDEAIPolicy: async () => 'allowed',
  isLocalAIProvider: ({ provider }: { provider: string }) => provider === 'ollama',
}))
vi.mock('@/lib/code-studio-vcs-api', () => ({ getGoIDELineHistory: ai.lineHistory, getGoIDEFileAtRevision: ai.headFile }))
vi.mock('./codeStudioAIActionsRunner', () => ({ runCodeStudioAIAction: runAIAction }))
vi.mock('@monaco-editor/react', () => ({ DiffEditor: () => null }))
vi.mock('./CodeStudioCodeEditor', () => ({ beforeCodeStudioMount: () => undefined, useCodeStudioEditorTheme: () => 'dark' }))
vi.mock('@/lib/aiEngine', () => ({ ensureAIConfigured: async () => undefined }))
vi.mock('../../../bindings/github.com/Andrea-Cavallo/adOmnia/aiengine', () => ({ Complete: ai.complete }))
vi.mock('./fakeRunEditor', () => ({ showFakeRun }))
vi.mock('./codeStudioCodeVision', () => ({ openFunctionExplorer }))

import type { monaco } from '@/lib/monacoSetup'
import type { GoIDESymbolNode } from '@/lib/code-studio-lsp-api'
import { useCodeStudioStore, type GoIDEEditorDocument } from '@/stores/codeStudio'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { useCodeStudioVCSStore } from '@/stores/codeStudioVcs'
import { useIdeLanguageServersStore } from '@/stores/ideLanguageServers'
import { useSettingsStore } from '@/stores/settings'
import { EXPLAIN_CACHE_KEY, writeExplanation } from '@/lib/code-studio/explainCache'
import { explainKey } from '@/lib/code-studio/explainTarget'
import { CodeStudioExplainCard, ExplainCardView, useExplainCardsHidden, type ExplainCardViewProps } from './CodeStudioExplainCard'
import { registerCodeStudioEditor } from './codeStudioEditorRegistry'
import { editorModelUri } from './codeStudioModelUri'
import { useCodeStudioDocumentSymbols } from './codeStudioSymbols'

const noop = () => {}
const cancellable = <T,>(promise: Promise<T>) => Object.assign(promise, { cancel: noop })
const props: ExplainCardViewProps = {
  target: { name: 'PlaceOrder', kind: 'function', line: 30, column: 6, startLine: 30, endLine: 40, body: 'func PlaceOrder() {}' },
  counts: { callers: 3, calls: 5, callerItems: [] },
  explanation: null, status: 'idle', error: null, canExplain: true, explainTitle: 'Sends this function to openai', historyDisabledReason: null,
  onExplain: noop, onRegenerate: noop, onCalls: noop, onClose: noop, onHideAll: noop,
}

describe('ExplainCardView', () => {
  it('renders static data and hides Explain without AI', () => {
    const html = renderToStaticMarkup(<ExplainCardView {...props} canExplain={false} />)
    expect(html).toContain('PlaceOrder')
    expect(html).toContain('line 30')
    expect(html).toContain('3 callers')
    expect(html).toContain('5 calls')
    expect(html).not.toContain('>Explain<')
    expect(renderToStaticMarkup(<ExplainCardView {...props} />)).toContain('>Explain<')
  })

  it('draws as pills only what can be clicked', () => {
    const view = window.document.createElement('div')
    view.innerHTML = renderToStaticMarkup(<ExplainCardView {...props} />)
    expect([...view.querySelectorAll('.cs-pill')].map(({ tagName, textContent }) => [tagName, textContent])).toEqual([['BUTTON', '3 callers'], ['BUTTON', '5 calls']])
    expect(view.textContent).toContain('function · line 30')
  })

  it('says where the code goes on Regenerate too', () =>
    expect(renderToStaticMarkup(<ExplainCardView {...props} explanation={{ what: 'Adds.', why: null }} />)).toContain('title="Regenerate explanation · Sends this function to openai"'))

  it('omits unavailable counts', () => {
    const html = renderToStaticMarkup(<ExplainCardView {...props} counts={{ callers: null, calls: null, callerItems: [] }} />)
    expect(html).not.toContain('caller')
    expect(html).not.toContain('calls')
  })

  it('says when the reason is unknown', () =>
    expect(renderToStaticMarkup(<ExplainCardView {...props} explanation={{ what: 'Adds.', why: null }} />)).toContain('No comment, caller or commit explains why it exists.'))

  it('shows explanations as plain text', () => {
    const html = renderToStaticMarkup(<ExplainCardView {...props} explanation={{ what: '<img src=x>', why: 'Orders need it.' }} />)
    expect(html).toContain('&lt;img src=x&gt;')
    expect(html).toContain('WHAT IT DOES')
    expect(html).toContain('WHY IT EXISTS')
    expect(html).toContain('Orders need it.')
    expect(html).not.toContain('>Explain<')
  })

  it('scrolls only the explanation: name, data and actions stay in view', () => {
    const view = window.document.createElement('div')
    view.innerHTML = renderToStaticMarkup(<ExplainCardView {...props} onHistory={noop} explanation={{ what: 'Adds.', why: null }} />)
    const text = view.querySelector('.cs-card-text')!
    expect(text.textContent).toContain('Adds.')
    for (const fixed of ['header', 'footer', '.cs-pill']) expect(text.contains(view.querySelector(fixed))).toBe(false)
  })

  it('shows only the actions that have a handler', () => {
    const without = renderToStaticMarkup(<ExplainCardView {...props} />)
    expect(without).not.toContain('>History<')
    expect(without).not.toContain('>Ask<')
    const both = renderToStaticMarkup(<ExplainCardView {...props} onHistory={noop} onAsk={noop} />)
    expect(both).toContain('>History<')
    expect(both).toContain('>Ask<')
    expect(both).not.toContain('disabled')
  })

  it('disables history when there is none', () => {
    const html = renderToStaticMarkup(<ExplainCardView {...props} onHistory={noop} historyDisabledReason="No commits for this function yet" />)
    expect(html).toMatch(/<button[^>]*disabled[^>]*title="No commits for this function yet"|<button[^>]*title="No commits for this function yet"[^>]*disabled/)
  })
})

// Due funzioni separate da righe vuote; il buffer è la fonte sia dei simboli sia delle righe.
const buffer = ['package shop', '', 'func PlaceOrder() {', '\treturn', '}', '', '', 'func Cancel() {', '\treturn', '}', ''].join('\n')
const node = (name: string, startLine: number, endLine: number): GoIDESymbolNode => ({
  name, kind: 12,
  range: { startLine, startColumn: 1, endLine, endColumn: 2 },
  selectionRange: { startLine, startColumn: 6, endLine: startLine, endColumn: 6 + name.length },
})
const symbols = (shift = 0) => [node('PlaceOrder', 3 + shift, 5 + shift), node('Cancel', 8 + shift, 10 + shift)]
const documentWith = (text: string, sessionId = 's') => ({
  document: { id: 'd', sessionId, uri: 'file:///shop/order.go', relativePath: 'order.go', language: 'go', readOnly: false }, buffer: text,
}) as unknown as GoIDEEditorDocument

const EVENTS = ['onDidChangeCursorPosition', 'onDidChangeModel', 'onDidChangeModelContent', 'onDidScrollChange', 'onDidLayoutChange', 'onDidContentSizeChange', 'onDidChangeModelDecorations'] as const

/** Le sole parti dell'editor che la scheda usa; `view` si cambia durante il test. */
function fakeEditor() {
  const listeners = new Map<string, Set<() => void>>(EVENTS.map((name) => [name, new Set()]))
  const view = { line: 4, widths: 200, from: 3, to: 20, scrollLeft: 0, scrollTop: 0, wrapped: false, height: 400, sessionId: 's' }
  const top = (line: number) => (line - 1) * 20
  const domNode = window.document.createElement('div')
  const editor = {
    ...Object.fromEntries(EVENTS.map((name) => [name, (listener: () => void) => {
      listeners.get(name)!.add(listener)
      return { dispose: () => { listeners.get(name)!.delete(listener) } }
    }])),
    getModel: () => ({ uri: { toString: () => editorModelUri(documentWith('', view.sessionId).document) }, getLineCount: () => 20, getLineMaxColumn: () => 20 }),
    getPosition: () => ({ lineNumber: view.line, column: 1 }),
    getLayoutInfo: () => ({ contentWidth: 810, verticalScrollbarWidth: 10, height: view.height, horizontalScrollbarHeight: 0 }),
    getVisibleRanges: () => [{ startLineNumber: 1, endLineNumber: 20 }],
    getWidthOfLine: (line: number) => (line >= view.from && line <= view.to ? view.widths : 50),
    getTopForPosition: (line: number, column: number) => top(line) + (view.wrapped && column > 1 ? 20 : 0),
    getTopForLineNumber: top,
    getScrolledVisiblePosition: () => ({ top: top(view.line) - view.scrollTop, left: 0, height: 20 }),
    getBottomForLineNumber: (line: number) => top(line) + (view.wrapped ? 60 : 20),
    getDomNode: () => domNode,
    getScrollTop: () => view.scrollTop,
    getScrollLeft: () => view.scrollLeft,
    setScrollPosition: vi.fn(),
    focus: vi.fn(),
  }
  const fire = (name: (typeof EVENTS)[number]) => listeners.get(name)!.forEach((listener) => listener())
  return { view, fire, domNode, mock: editor, editor: editor as unknown as monaco.editor.IStandaloneCodeEditor }
}

describe('CodeStudioExplainCard', () => {
  let host: HTMLDivElement
  let root: Root
  let fake: ReturnType<typeof fakeEditor>
  let unregister: () => void
  let project: string
  let projects = 0

  function Harness({ document }: { document: GoIDEEditorDocument }) {
    useCodeStudioDocumentSymbols(document)
    return <CodeStudioExplainCard editor={fake.editor} document={document} />
  }
  const wait = async (ms: number) => {
    await act(async () => { await vi.advanceTimersByTimeAsync(ms) })
    // act disegna alla fine: un altro frame per misurare ciò che è appena comparso.
    await act(async () => { await vi.advanceTimersByTimeAsync(20) })
  }
  const show = async (text = buffer, sessionId = 's') => {
    const document = documentWith(text, sessionId)
    await act(async () => {
      useCodeStudioStore.setState({ documents: [document] })
      root.render(<Harness document={document} />)
    })
  }
  const moveTo = (line: number) => act(async () => { fake.view.line = line; fake.fire('onDidChangeCursorPosition') })
  const card = () => host.querySelector('.cs-card[data-measuring=false]')
  const icon = () => host.querySelector<HTMLButtonElement>('[aria-label="Show explanation card"]')
  const closeButton = () => host.querySelector<HTMLButtonElement>('[aria-label="Close explanation card"]')!

  const button = (label: string) => [...host.querySelectorAll('button')].find((item) => item.textContent === label)
  const regenerateButton = () => host.querySelector<HTMLButtonElement>('[aria-label="Regenerate explanation"]')
  const click = (element: HTMLElement | null | undefined) => act(async () => element!.click())
  const setAI = (values: object) => {
    const { settings } = useSettingsStore.getState()
    useSettingsStore.setState({ settings: { ...settings, ai: { ...settings.ai, ...values } } })
  }
  /** Ogni chiamata all'AI resta in attesa finché il test non la conclude. */
  const pendingAnswer = () => {
    let resolve: (text: string) => void = noop
    let reject: (error: Error) => void = noop
    ai.complete.mockReturnValueOnce(new Promise<string>((done, fail) => { resolve = done; reject = fail }))
    return { resolve: (text: string) => act(async () => resolve(text)), reject: (message: string) => act(async () => reject(new Error(message))) }
  }
  const session = (id: string, realPath: string, authorization = 'tooling-permitted') => ({ id, project: { realPath, authorization } })

  beforeEach(() => {
    localStorage.clear()
    // Una cartella diversa per test: le richieste vivono fuori dalla scheda.
    project = `/shop-${++projects}`
    useCodeStudioStore.setState({ sessions: [session('s', project), session('other', project)] } as never)
    setAI({ enabled: true, provider: 'openai', model: 'm', connectionVerifiedAt: 1, connectionProvider: 'openai', connectionModel: 'm' })
    ai.excluded.mockResolvedValue([])
    ai.lineHistory.mockResolvedValue([])
    ai.headFile.mockResolvedValue('')
    useCodeStudioVCSStore.setState({ status: { s: { available: true, head: 'h1' } } } as never)
    vi.useFakeTimers()
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    // happy-dom non impagina: la scheda è alta cinque righe.
    vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockImplementation(function (this: HTMLElement) { return this.classList.contains('cs-card') ? 100 : this.classList.contains('sticky-widget') ? 46 : 0 })
    host = window.document.body.appendChild(window.document.createElement('div'))
    root = createRoot(host)
    fake = fakeEditor()
    unregister = registerCodeStudioEditor(fake.editor)
    api.requestDocumentSymbols.mockImplementation(() => cancellable(Promise.resolve({ version: 1, symbols: symbols() })))
    api.requestPrepareHierarchy.mockResolvedValue([])
    useCodeStudioLspStore.setState({ symbols: {}, status: { s: { state: 'ready' } } } as never)
  })
  afterEach(() => {
    act(() => root.unmount())
    unregister()
    host.remove()
    vi.useRealTimers()
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
    vi.resetAllMocks()
  })

  it('appears after a pause beside the function at the caret, without taking the focus', async () => {
    await show()
    await wait(300)
    expect(card()).toBeNull()
    await wait(500)
    expect(card()?.textContent).toContain('PlaceOrder')
    expect(host.contains(window.document.activeElement)).toBe(false)
    await moveTo(9)
    await wait(300)
    expect(card()?.textContent).toContain('PlaceOrder')
    await wait(500)
    expect(card()?.textContent).toContain('Cancel')
    await moveTo(7)
    await wait(500)
    expect(card()).toBeNull()
  })

  it('shows a TypeScript constant that holds a function from anywhere on its first line, with its history', async () => {
    const source = ['export const ship = (weight: number) => {', '  return weight * 2', '}', 'export const double = (n: number) => n * 2;', ''].join('\n')
    const constant = (name: string, startLine: number, endLine: number, endColumn: number): GoIDESymbolNode => ({
      name, kind: 14, range: { startLine, startColumn: 14, endLine, endColumn }, selectionRange: { startLine, startColumn: 14, endLine: startLine, endColumn: 14 + name.length },
    })
    api.requestDocumentSymbols.mockImplementation(() => cancellable(Promise.resolve({ version: 1, symbols: [constant('ship', 1, 3, 2), constant('double', 4, 4, 43)] })))
    useIdeLanguageServersStore.setState({ servers: { s: { typescript: { state: 'ready' } } } })
    ai.headFile.mockResolvedValue(source)
    fake.view.line = 1
    const open = (document: GoIDEEditorDocument) => act(async () => {
      useCodeStudioStore.setState({ documents: [document] })
      root.render(<Harness document={document} />)
    })
    const go = documentWith(source)
    await open({ ...go, document: { ...go.document, language: 'typescript' } })
    await wait(1000)
    expect(card()?.textContent).toContain('ship')
    await click(button('History'))
    await historyDialog()
    expect(ai.lineHistory).toHaveBeenCalledWith('s', 'order.go', 1, 3)
    await moveTo(4)
    await wait(1000)
    expect(card()?.textContent).toContain('double')
  })

  it('opens Function Explorer from the counts', async () => {
    api.requestPrepareHierarchy.mockResolvedValue([{ token: 'root' }])
    api.requestExpandHierarchy.mockResolvedValue([{ name: 'main', token: 't' }])
    await show()
    await wait(1000)
    const callers = [...host.querySelectorAll('button')].find((item) => item.textContent === '1 caller')
    act(() => callers!.click())
    expect(openFunctionExplorer).toHaveBeenCalledWith('s', 'd', 3, 6)
  })

  it('shows nothing while the symbols are older than the text', async () => {
    await show()
    await wait(1000)
    api.requestDocumentSymbols.mockReturnValue(cancellable(new Promise(noop)))
    await act(async () => fake.fire('onDidChangeModelContent'))
    expect(card()).toBeNull()
    await show(`// new first line\n${buffer}`)
    await wait(2000)
    expect(card()).toBeNull()
  })

  it('becomes an icon when a visible line leaves no room, and opens on click', async () => {
    fake.view.widths = 600
    await show()
    await wait(1000)
    expect(card()).toBeNull()
    act(() => icon()!.click())
    await wait(50)
    expect(card()?.textContent).toContain('PlaceOrder')
    // Sotto la riga del cursore (60..80 px), mai sopra.
    expect(Number.parseInt((card() as HTMLElement).style.top, 10)).toBeGreaterThanOrEqual(80)
    await moveTo(9)
    await wait(1000)
    expect(card()).toBeNull()
    expect(icon()).not.toBeNull()
  })

  it('ignores long lines it would not overlap, and keeps its place while the caret moves', async () => {
    fake.view.widths = 600
    fake.view.from = fake.view.to = 3
    await show()
    await wait(1000)
    // Sotto la dichiarazione lunga (40..60 px), non un'icona.
    expect((card() as HTMLElement).style.top).toBe('60px')
    fake.view.to = 1
    await moveTo(5)
    await wait(1000)
    expect((card() as HTMLElement).style.top).toBe('60px')
  })

  it.each([false, true])('goes away with its function and comes back with it (forced: %s)', async (forced) => {
    if (forced) fake.view.widths = 600
    await show()
    await wait(1000)
    if (forced) await click(icon())
    await wait(50)
    expect(card()).not.toBeNull()
    const scrollTo = async (top: number) => { fake.view.scrollTop = top; await act(async () => fake.fire('onDidScrollChange')); await wait(50) }
    await scrollTo(1000)
    expect(card()).toBeNull()
    expect(icon()).toBeNull()
    await scrollTo(0)
    expect(card()).not.toBeNull()
  })

  it('stays open when the answer makes it too tall for the free space', async () => {
    fake.view.widths = 600
    fake.view.from = fake.view.to = 11
    ai.complete.mockResolvedValue('WHAT: Places it.\nWHY: UNKNOWN')
    await show()
    await wait(1000)
    await click(button('Explain'))
    vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockReturnValue(350)
    await act(async () => fake.fire('onDidScrollChange'))
    await wait(50)
    expect(card()?.textContent).toContain('Places it.')
  })

  it('counts the horizontal scroll and wrapped lines', async () => {
    fake.view.widths = 600
    fake.view.scrollLeft = 300
    await show()
    await wait(1000)
    expect(card()).not.toBeNull()
    fake.view.wrapped = true
    await act(async () => fake.fire('onDidScrollChange'))
    await wait(50)
    expect(card()).toBeNull()
    expect(icon()).not.toBeNull()
  })

  it('stays closed until the caret leaves the function', async () => {
    await show()
    await wait(1000)
    act(() => closeButton().click())
    expect(card()).toBeNull()
    expect(fake.mock.focus).toHaveBeenCalled()
    // Un altro punto della stessa funzione, anche dopo una modifica: resta chiusa.
    await moveTo(5)
    await act(async () => fake.fire('onDidChangeModelContent'))
    await show(`${buffer}// edited\n`)
    await wait(2000)
    expect(card()).toBeNull()
    await moveTo(7)
    await wait(1000)
    await moveTo(4)
    await wait(1000)
    expect(card()).not.toBeNull()
  })

  it.each([false, true])('keeps the choice (forced: %s) when a line is added above the function', async (forced) => {
    if (forced) fake.view.widths = 600
    await show()
    await wait(1000)
    act(() => (forced ? icon()! : closeButton()).click())
    api.requestDocumentSymbols.mockImplementation(() => cancellable(Promise.resolve({ version: 2, symbols: symbols(1) })))
    await act(async () => { fake.view.line = 5; fake.fire('onDidChangeModelContent'); fake.fire('onDidChangeCursorPosition') })
    await show(`import "fmt"\n${buffer}`)
    await wait(1000)
    expect(card() !== null).toBe(forced)
    // In un'altra funzione e ritorno: la scelta è dimenticata.
    await moveTo(10)
    await wait(1000)
    await moveTo(5)
    await wait(1000)
    expect(card() !== null).toBe(!forced)
  })

  it('starts below the pinned headers when the function begins above the viewport', async () => {
    const pinned = window.document.createElement('div')
    pinned.className = 'sticky-widget'
    fake.domNode.append(pinned)
    fake.view.scrollTop = 50
    await show()
    await wait(1000)
    expect((card() as HTMLElement).style.top).toBe('54px')
  })

  it('forced below a wrapped line, leaves all its rows readable', async () => {
    fake.view.wrapped = true
    await show()
    await wait(1000)
    act(() => icon()!.click())
    await wait(50)
    // La riga 4 occupa 60..120 px.
    expect((card() as HTMLElement).style.top).toBe('128px')
  })

  it('opens beside the caret row when a wrapped line fills the editor', async () => {
    fake.view.wrapped = true
    fake.view.height = 70
    fake.view.scrollTop = 60
    await show()
    await wait(1000)
    act(() => icon()!.click())
    await wait(50)
    // La riga occupa 0..60 px su 70: la scheda va sotto la sola riga visiva del cursore (0..20).
    expect((card() as HTMLElement).style.top).toBe('28px')
  })

  it('stays away in every function after "Don\'t show again"', async () => {
    await show()
    await wait(1000)
    await click(button("Don't show again"))
    expect(card()).toBeNull()
    await moveTo(1)
    await wait(1000)
    await moveTo(3)
    await wait(1000)
    expect(card()).toBeNull()
    expect(icon()).toBeNull()
    useExplainCardsHidden.setState({ hidden: false })
  })

  it('closes with Escape and gives the focus back to the editor', async () => {
    await show()
    await wait(1000)
    act(() => { closeButton().dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })) })
    expect(card()).toBeNull()
    expect(fake.mock.focus).toHaveBeenCalled()
  })

  it('lets the wheel scroll the code under it', async () => {
    await show()
    await wait(1000)
    act(() => { card()!.dispatchEvent(new WheelEvent('wheel', { deltaY: 60, bubbles: true })) })
    expect(fake.mock.setScrollPosition).toHaveBeenCalledWith({ scrollTop: 60, scrollLeft: 0 })
  })

  it('shows only in the active editor', async () => {
    await show()
    await wait(1000)
    const second = fakeEditor()
    let leave = noop
    act(() => { leave = registerCodeStudioEditor(second.editor) })
    expect(card()).toBeNull()
    act(() => { leave() })
  })

  it('moving the caret never calls the AI', async () => {
    await show()
    for (const line of [4, 9, 4]) {
      await moveTo(line)
      await wait(1000)
      expect(button('Explain')).toBeDefined()
    }
    expect(ai.complete).not.toHaveBeenCalled()
  })

  it('explains on click, once', async () => {
    const answer = pendingAnswer()
    await show()
    await wait(1000)
    expect(button('Explain')!.title).toBe('Sends this function to openai')
    const explain = button('Explain')!
    await act(async () => { explain.click(); explain.click() })
    expect(button('Explaining…')!.disabled).toBe(true)
    expect(ai.complete).toHaveBeenCalledTimes(1)
    await answer.resolve('WHAT: Places it.\nWHY: UNKNOWN')
    expect(card()!.textContent).toContain('Places it.')
    expect(button('Explain')).toBeUndefined()
  })

  it('sends the callers even when Explain is clicked before they arrive', async () => {
    let roots = (_items: { token: string }[]) => {}
    api.requestPrepareHierarchy.mockReturnValue(new Promise((resolve) => { roots = resolve }))
    api.requestExpandHierarchy.mockResolvedValue([{ name: 'checkout', token: 't', location: { path: `${project}/api/pay.go`, relativePath: 'api/pay.go', external: false } }])
    ai.complete.mockResolvedValue('WHAT: Places it.\nWHY: UNKNOWN')
    await show()
    await wait(1000)
    await click(button('Explain'))
    expect(ai.complete).not.toHaveBeenCalled()
    await act(async () => roots([{ token: 'root' }]))
    expect(ai.complete.mock.calls[0][1]).toContain('api/pay.go: checkout')
  })

  it('opens Fake Run on this function, only with a working AI and not over SSH', async () => {
    await show()
    await wait(1000)
    await click(button('Fake Run'))
    expect(showFakeRun).toHaveBeenCalledWith(expect.objectContaining({ document: expect.objectContaining({ id: 'd' }) }), expect.objectContaining({ name: 'PlaceOrder', line: 3 }))
    expect(ai.complete).not.toHaveBeenCalled()
    await act(async () => setAI({ enabled: false }))
    expect(button('Fake Run')).toBeUndefined()
    await act(async () => setAI({ enabled: true }))
    fake.view.sessionId = 'ssh~host~1'
    useCodeStudioStore.setState({ sessions: [session('ssh~host~1', project)] } as never)
    useCodeStudioLspStore.setState({ status: { 'ssh~host~1': { state: 'ready' } } } as never)
    await show(buffer, 'ssh~host~1')
    await wait(1000)
    expect(card()?.textContent).toContain('PlaceOrder')
    expect(button('Fake Run')).toBeUndefined()
  })

  it('says when the model is local', async () => {
    setAI({ provider: 'ollama', connectionProvider: 'ollama' })
    await show()
    await wait(1000)
    expect(button('Explain')!.title).toBe('Runs on your local model')
  })

  it('does not show an answer for a body that changed meanwhile', async () => {
    const answer = pendingAnswer()
    await show()
    await wait(1000)
    await click(button('Explain'))
    await act(async () => fake.fire('onDidChangeModelContent'))
    await show(buffer.replace('\treturn', '\tpanic(1)'))
    await wait(1000)
    await answer.resolve('WHAT: Old answer.\nWHY: UNKNOWN')
    expect(button('Explain')).toBeDefined()
    expect(card()!.textContent).not.toContain('Old answer.')
  })

  it('finds the pending request again after leaving the function', async () => {
    const answer = pendingAnswer()
    await show()
    await wait(1000)
    await click(button('Explain'))
    await moveTo(9)
    await wait(1000)
    expect(button('Explain')).toBeDefined()
    await moveTo(4)
    await wait(1000)
    expect(button('Explaining…')).toBeDefined()
    await answer.resolve('WHAT: Places it.\nWHY: UNKNOWN')
    expect(card()!.textContent).toContain('Places it.')
  })

  it('keeps requests inside their session', async () => {
    pendingAnswer()
    useCodeStudioLspStore.setState({ status: { s: { state: 'ready' }, other: { state: 'ready' } } } as never)
    await show()
    await wait(1000)
    await click(button('Explain'))
    // La stessa cartella aperta in un'altra sessione.
    fake.view.sessionId = 'other'
    await show(buffer, 'other')
    await wait(1000)
    expect(button('Explain')).toBeDefined()
    expect(button('Explaining…')).toBeUndefined()
  })

  it('shows an error with a retry', async () => {
    await show()
    await wait(1000)
    ai.excluded.mockResolvedValueOnce(['order.go'])
    await click(button('Explain'))
    expect(card()!.querySelector('[role=alert]')!.textContent).toContain('excluded from AI')
    expect(ai.complete).not.toHaveBeenCalled()
    ai.complete.mockResolvedValue('WHAT: Places it.\nWHY: UNKNOWN')
    await click(button('Try again'))
    expect(card()!.textContent).toContain('Places it.')
    expect(card()!.querySelector('[role=alert]')).toBeNull()
  })

  it('keeps the old explanation while regenerating and when that fails', async () => {
    ai.complete.mockResolvedValueOnce('WHAT: First.\nWHY: UNKNOWN')
    await show()
    await wait(1000)
    await click(button('Explain'))
    const second = pendingAnswer()
    await click(regenerateButton())
    expect(regenerateButton()!.disabled).toBe(true)
    expect(card()!.textContent).toContain('First.')
    await second.reject('provider down')
    expect(card()!.textContent).toContain('First.')
    expect(card()!.textContent).toContain('provider down')
    ai.complete.mockResolvedValueOnce('WHAT: Second.\nWHY: UNKNOWN')
    await click(regenerateButton())
    expect(card()!.textContent).toContain('Second.')
    expect(card()!.textContent).not.toContain('First.')
    // Le regole del progetto si rileggono a ogni richiesta.
    expect(ai.excluded.mock.calls.filter(([, paths]) => paths.includes('order.go'))).toHaveLength(3)
  })

  it('shows a cached explanation without AI', async () => {
    setAI({ enabled: false })
    writeExplanation(explainKey(project, 'order.go', { name: 'PlaceOrder', scope: 'PlaceOrder#0', kind: 'function', line: 3, column: 6, startLine: 3, endLine: 5, body: 'func PlaceOrder() {\n\treturn\n}' }), { what: 'Saved earlier.', why: null })
    await show()
    await wait(1000)
    expect(card()!.textContent).toContain('Saved earlier.')
    expect(regenerateButton()).toBeNull()
  })

  it('shows the answer even when it cannot be stored', async () => {
    ai.complete.mockResolvedValue('WHAT: Places it.\nWHY: UNKNOWN')
    await show()
    await wait(1000)
    const setItem = vi.fn(() => { throw new Error('full') })
    vi.stubGlobal('localStorage', { getItem: () => null, setItem })
    await click(button('Explain'))
    expect(setItem).toHaveBeenCalledWith(EXPLAIN_CACHE_KEY, expect.any(String))
    expect(card()!.textContent).toContain('Places it.')
  })

  it('keeps the keyboard focus in the card when its button goes away', async () => {
    ai.complete.mockResolvedValue('WHAT: Places it.\nWHY: UNKNOWN')
    await show()
    await wait(1000)
    button('Explain')!.focus()
    await click(button('Explain'))
    expect(window.document.activeElement).toBe(card())
  })

  const dialog = () => window.document.querySelector('[role=dialog]')
  const subtitle = () => dialog()!.querySelector('.gs-modal-subtitle')!.textContent
  /** Il modale arriva con un import a parte. */
  const historyDialog = async () => {
    await act(async () => { await vi.dynamicImportSettled() })
    await wait(50)
    return dialog()
  }

  it('opens the history of the lines the function has in HEAD, only on click', async () => {
    ai.headFile.mockResolvedValue(buffer)
    // Due righe non salvate sopra la funzione: in HEAD sta due righe prima.
    api.requestDocumentSymbols.mockImplementation(() => cancellable(Promise.resolve({ version: 1, symbols: symbols(2) })))
    fake.view.line = 6
    await show(`// a\n// b\n${buffer}`)
    await wait(1000)
    expect(ai.headFile).not.toHaveBeenCalled()
    await click(button('History'))
    expect(ai.headFile).toHaveBeenCalledWith('s', 'order.go', 'HEAD')
    expect(await historyDialog()).not.toBeNull()
    expect(ai.lineHistory).toHaveBeenCalledWith('s', 'order.go', 3, 5)
    // Il cursore passa a un'altra funzione, poi fuori da tutte: il modale resta com'è.
    await moveTo(11)
    await wait(1000)
    await moveTo(9)
    await wait(1000)
    expect(card()).toBeNull()
    expect(subtitle()).toContain('order.go:3-5')
    expect(ai.lineHistory).toHaveBeenCalledTimes(1)
  })

  it('gives the focus back to the editor when the history closes', async () => {
    window.document.body.append(fake.domNode)
    fake.domNode.tabIndex = 0
    fake.mock.focus.mockImplementation(() => fake.domNode.focus())
    ai.headFile.mockResolvedValue(buffer)
    await show()
    await wait(1000)
    button('History')!.focus()
    await click(button('History'))
    await historyDialog()
    expect(dialog()!.contains(window.document.activeElement)).toBe(true)
    await click(dialog()!.querySelector<HTMLElement>('[aria-label=Close]'))
    await wait(50)
    expect(dialog()).toBeNull()
    expect(window.document.activeElement).toBe(fake.domNode)
    fake.domNode.remove()
  })

  it('disables History for a function that is not in HEAD', async () => {
    ai.headFile.mockResolvedValue(buffer.replace('func PlaceOrder', 'func Old'))
    await show()
    await wait(1000)
    button('History')!.focus()
    await click(button('History'))
    expect(button('History')!.disabled).toBe(true)
    expect(button('History')!.title).toBe('No commits for this function yet')
    expect(window.document.activeElement).toBe(card())
    expect(ai.lineHistory).not.toHaveBeenCalled()
    await moveTo(9)
    await wait(1000)
    expect(button('History')!.disabled).toBe(false)
    await moveTo(4)
    await wait(1000)
    await click(button('History'))
    expect(button('History')!.disabled).toBe(true)
    // Un nuovo commit può contenerla.
    await act(async () => useCodeStudioVCSStore.setState({ status: { s: { available: true, head: 'h2' } } } as never))
    expect(button('History')!.disabled).toBe(false)
  })

  it('reports a failed lookup instead of claiming there are no commits', async () => {
    ai.headFile.mockRejectedValue(new Error('connection lost'))
    await show()
    await wait(1000)
    await click(button('History'))
    expect(button('History')!.disabled).toBe(false)
    expect(useCodeStudioLspStore.getState().message).toBe('Git history: connection lost')
  })

  it.each([
    ['without a repository', () => useCodeStudioVCSStore.setState({ status: { s: { available: false } } } as never)],
    ['in an untrusted project', () => useCodeStudioStore.setState({ sessions: [session('s', project, 'read-only')] } as never)],
  ])('hides History %s', async (_case, arrange) => {
    arrange()
    await show()
    await wait(1000)
    expect(button('Explain')).toBeDefined()
    expect(button('History')).toBeUndefined()
  })

  it('keeps the AI off in a folder opened over SSH', async () => {
    useCodeStudioStore.setState({ sessions: [session('ssh~host~1', project)] } as never)
    useCodeStudioLspStore.setState({ status: { 'ssh~host~1': { state: 'ready' } } } as never)
    useCodeStudioVCSStore.setState({ status: { 'ssh~host~1': { available: true, head: 'h1' } } } as never)
    fake.view.sessionId = 'ssh~host~1'
    await show(buffer, 'ssh~host~1')
    await wait(1000)
    expect(card()?.textContent).toContain('PlaceOrder')
    expect(button('History')).toBeTruthy()
    for (const label of ['Explain', 'Ask']) expect(button(label)).toBeUndefined()
    expect(regenerateButton()).toBeNull()
  })

  it('asks the chat about the function of the card', async () => {
    await show()
    await wait(1000)
    await click(button('Ask'))
    expect(runAIAction).toHaveBeenCalledWith(fake.editor, expect.objectContaining({ id: 'explain-code' }), expect.objectContaining({ startLine: 3, endLine: 5, line: 3, column: 6 }))
    expect(ai.complete).not.toHaveBeenCalled()
  })

  /** La lettura di HEAD resta in attesa finché il test non la conclude. */
  const pendingHead = () => {
    let resolve: (text: string) => void = noop
    let reject: (error: Error) => void = noop
    ai.headFile.mockReturnValueOnce(new Promise<string>((done, fail) => { resolve = done; reject = fail }))
    return { resolve: () => act(async () => resolve(buffer)), reject: () => act(async () => reject(new Error('late'))) }
  }

  it('shows that the history is being looked up and ignores more clicks', async () => {
    const head = pendingHead()
    await show()
    await wait(1000)
    const history = button('History')!
    history.focus()
    await act(async () => { history.click(); history.click() })
    expect(ai.headFile).toHaveBeenCalledTimes(1)
    expect(button('Opening…')!.disabled).toBe(true)
    expect(window.document.activeElement).toBe(card())
    await head.resolve()
    expect(await historyDialog()).not.toBeNull()
    expect(button('History')!.disabled).toBe(false)
  })

  it.each([
    ['the caret moved to another function', async () => { await moveTo(9); await wait(1000) }],
    ['the card was closed', async () => { await click(closeButton()) }],
  ])('drops a late answer when %s', async (_case, leave) => {
    useCodeStudioLspStore.setState({ message: null })
    const head = pendingHead()
    await show()
    await wait(1000)
    await click(button('History'))
    await leave()
    fake.mock.focus.mockClear()
    await head.resolve()
    expect(await historyDialog()).toBeNull()
    expect(fake.mock.focus).not.toHaveBeenCalled()
  })

  it('does not open the history over what the user moved to meanwhile', async () => {
    window.document.body.append(fake.domNode)
    fake.domNode.tabIndex = 0
    const elsewhere = window.document.body.appendChild(window.document.createElement('input'))
    await show()
    await wait(1000)
    button('History')!.focus()
    const first = pendingHead()
    await click(button('History'))
    elsewhere.focus()
    fake.mock.focus.mockClear()
    await first.resolve()
    expect(await historyDialog()).toBeNull()
    expect(fake.mock.focus).not.toHaveBeenCalled()
    expect(window.document.activeElement).toBe(elsewhere)
    // Passare dalla scheda all'editor non è andarsene.
    button('History')!.focus()
    const second = pendingHead()
    await click(button('History'))
    fake.domNode.focus()
    await second.resolve()
    expect(await historyDialog()).not.toBeNull()
    elsewhere.remove()
    fake.domNode.remove()
  })

  it('keeps the lookup of the new function when the old one fails late', async () => {
    useCodeStudioLspStore.setState({ message: null })
    const first = pendingHead()
    const second = pendingHead()
    await show()
    await wait(1000)
    await click(button('History'))
    await moveTo(9)
    await wait(1000)
    await click(button('History'))
    await first.reject()
    expect(useCodeStudioLspStore.getState().message).toBeNull()
    expect(button('Opening…')).toBeDefined()
    await second.resolve()
    await historyDialog()
    expect(subtitle()).toContain('order.go:8-10')
  })
})
