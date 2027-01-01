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
// Il runtime Wails interroga il suo server già all'import: qui non c'è.
vi.hoisted(() => { vi.stubGlobal('fetch', () => new Promise(() => {})) })
vi.mock('@/lib/code-studio-lsp-api', () => api)
vi.mock('@/lib/code-studio-api', () => ({ subscribeGoIDEEvents: vi.fn(() => () => undefined) }))
vi.mock('./codeStudioCodeVision', () => ({ openFunctionExplorer }))

import type { monaco } from '@/lib/monacoSetup'
import type { GoIDESymbolNode } from '@/lib/code-studio-lsp-api'
import { useCodeStudioStore, type GoIDEEditorDocument } from '@/stores/codeStudio'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { CodeStudioExplainCard, ExplainCardView, type ExplainCardViewProps } from './CodeStudioExplainCard'
import { registerCodeStudioEditor } from './codeStudioEditorRegistry'
import { editorModelUri } from './codeStudioModelUri'
import { useCodeStudioDocumentSymbols } from './codeStudioSymbols'

const noop = () => {}
const cancellable = <T,>(promise: Promise<T>) => Object.assign(promise, { cancel: noop })
const props: ExplainCardViewProps = {
  target: { name: 'PlaceOrder', kind: 'function', line: 30, column: 6, startLine: 30, endLine: 40, body: 'func PlaceOrder() {}' },
  counts: { callers: 3, calls: 5, callerItems: [] },
  explanation: null, status: 'idle', error: null, canExplain: true, historyDisabledReason: null,
  onExplain: noop, onRegenerate: noop, onCalls: noop, onClose: noop,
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

  it('shows only the actions that have a handler', () => {
    const without = renderToStaticMarkup(<ExplainCardView {...props} />)
    expect(without).not.toContain('>History<')
    expect(without).not.toContain('>Ask<')
    const reason = 'Save the file to see its history'
    const both = renderToStaticMarkup(<ExplainCardView {...props} onHistory={noop} onAsk={noop} historyDisabledReason={reason} />)
    expect(both).toContain(reason)
    expect(both).toContain('>History<')
    expect(both).toContain('>Ask<')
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
const documentWith = (text: string) => ({
  document: { id: 'd', sessionId: 's', uri: 'file:///shop/order.go', relativePath: 'order.go', language: 'go', readOnly: false }, buffer: text,
}) as unknown as GoIDEEditorDocument

const EVENTS = ['onDidChangeCursorPosition', 'onDidChangeModel', 'onDidChangeModelContent', 'onDidScrollChange', 'onDidLayoutChange', 'onDidContentSizeChange', 'onDidChangeModelDecorations'] as const

/** Le sole parti dell'editor che la scheda usa; `view` si cambia durante il test. */
function fakeEditor() {
  const listeners = new Map<string, Set<() => void>>(EVENTS.map((name) => [name, new Set()]))
  const view = { line: 4, widths: 200, scrollLeft: 0, scrollTop: 0, wrapped: false, height: 400 }
  const top = (line: number) => (line - 1) * 20
  const domNode = window.document.createElement('div')
  const editor = {
    ...Object.fromEntries(EVENTS.map((name) => [name, (listener: () => void) => {
      listeners.get(name)!.add(listener)
      return { dispose: () => { listeners.get(name)!.delete(listener) } }
    }])),
    getModel: () => ({ uri: { toString: () => editorModelUri(documentWith('').document) }, getLineCount: () => 11, getLineMaxColumn: () => 20 }),
    getPosition: () => ({ lineNumber: view.line, column: 1 }),
    getLayoutInfo: () => ({ contentWidth: 810, verticalScrollbarWidth: 10, height: view.height, horizontalScrollbarHeight: 0 }),
    getVisibleRanges: () => [{ startLineNumber: 1, endLineNumber: 11 }],
    getWidthOfLine: (line: number) => (line === 7 ? view.widths : 50),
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

  function Harness({ document }: { document: GoIDEEditorDocument }) {
    useCodeStudioDocumentSymbols(document)
    return <CodeStudioExplainCard editor={fake.editor} document={document} />
  }
  const wait = async (ms: number) => {
    await act(async () => { await vi.advanceTimersByTimeAsync(ms) })
    // act disegna alla fine: un altro frame per misurare ciò che è appena comparso.
    await act(async () => { await vi.advanceTimersByTimeAsync(20) })
  }
  const show = async (text = buffer) => {
    const document = documentWith(text)
    useCodeStudioStore.setState({ documents: [document] })
    await act(async () => root.render(<Harness document={document} />))
  }
  const moveTo = (line: number) => act(async () => { fake.view.line = line; fake.fire('onDidChangeCursorPosition') })
  const card = () => host.querySelector('.cs-card[data-measuring=false]')
  const icon = () => host.querySelector<HTMLButtonElement>('[aria-label="Show explanation card"]')
  const closeButton = () => host.querySelector<HTMLButtonElement>('[aria-label="Close explanation card"]')!

  beforeEach(() => {
    vi.useFakeTimers()
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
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
    Object.defineProperty(pinned, 'offsetHeight', { value: 46 })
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
})
