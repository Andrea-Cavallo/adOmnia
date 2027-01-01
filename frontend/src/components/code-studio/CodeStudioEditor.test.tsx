// @vitest-environment happy-dom
import { act, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

vi.hoisted(() => { vi.stubGlobal('fetch', () => new Promise(() => {})) })
vi.mock('@monaco-editor/react', () => ({ DiffEditor: () => null }))
vi.mock('./CodeStudioCodeEditor', () => ({ CodeStudioCodeEditor: () => null, beforeCodeStudioMount: () => undefined, useCodeStudioEditorTheme: () => 'dark' }))
vi.mock('./CodeStudioEditorTabs', () => ({ CodeStudioEditorTabs: ({ actions }: { actions: ReactNode }) => actions }))
vi.mock('./CodeStudioPreviewSplit', () => ({ CodeStudioPreviewSplit: ({ editor }: { editor: ReactNode }) => editor }))
vi.mock('./CodeStudioHtmlView', () => ({ CodeStudioHtmlView: () => null, isHtmlDocument: ({ document }: GoIDEEditorDocument) => document.language === 'html' }))
vi.mock('./CodeStudioMarkdownView', () => ({ CodeStudioMarkdownDocument: () => null, isMarkdownDocument: () => false }))
vi.mock('./CodeStudioSplitPane', () => ({ CodeStudioSplitPane: () => null }))
vi.mock('./CodeStudioBreadcrumb', () => ({ CodeStudioBreadcrumb: () => null }))
vi.mock('./CodeStudioInspectionWidget', () => ({ CodeStudioInspectionWidget: () => null }))
vi.mock('./CodeStudioServerNotice', () => ({ CodeStudioServerNotice: () => null }))
vi.mock('./CodeStudioLivePreview', () => ({ CodeStudioLivePreview: () => null }))
vi.mock('./codeStudioSymbols', () => ({ useCodeStudioDocumentSymbols: () => undefined }))
vi.mock('./codeStudioQuickActions', () => ({ runCodeStudioQuickCommand: vi.fn() }))
vi.mock('./ContextDocs', () => ({
  default: ({ overlay, close }: { overlay: boolean; close: () => void }) => <aside data-overlay={overlay}><button type="button" onClick={close}>Close docs</button></aside>,
}))

import { useCodeStudioStore, type GoIDEEditorDocument } from '@/stores/codeStudio'
import { CodeStudioEditor } from './CodeStudioEditor'

const file = (id: string, language = 'go') => ({
  document: { id, sessionId: 's', path: `/shop/${id}`, relativePath: id, language, readOnly: false }, buffer: '', dirty: false,
}) as unknown as GoIDEEditorDocument
const noop = () => undefined
let root: Root
let host: HTMLDivElement
let width: number

const show = async (active: GoIDEEditorDocument) => {
  await act(async () => root.render(<CodeStudioEditor documents={[active, file('other.go')]} active={active} onCursor={noop} onRequestClose={noop} onRunTarget={noop} />))
  await act(async () => { await vi.dynamicImportSettled() })
}
const docs = () => host.querySelector('aside')
const docsButton = () => host.querySelector<HTMLButtonElement>('[title="Context documentation"]')!
const click = async (element: HTMLElement) => {
  await act(async () => element.click())
  await act(async () => { await vi.dynamicImportSettled() })
}
const split = () => useCodeStudioStore.setState({ splitBySession: { s: { documentId: 'other.go', orientation: 'right' } } } as never)

beforeEach(() => {
  localStorage.clear()
  width = 1200
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.stubGlobal('ResizeObserver', class {
    constructor(private readonly notify: (entries: object[]) => void) {}
    observe() { this.notify([{ contentRect: { width } }]) }
    disconnect() {}
  })
  useCodeStudioStore.setState({ activeSessionId: 's', sessions: [], documents: [], splitBySession: {} } as never)
  host = window.document.body.appendChild(window.document.createElement('div'))
  root = createRoot(host)
})
afterEach(() => {
  act(() => root.unmount())
  host.remove()
  vi.unstubAllGlobals()
})

it.each([
  ['a wide editor', 'false', () => file('order.go')],
  ['a narrow editor', 'true', () => { width = 400; return file('order.go') }],
  ['a wide split', 'true', () => { split(); return file('order.go') }],
  ['an HTML file', 'false', () => file('index.html', 'html')],
])('starts closed, then opens and closes from its button in %s', async (_layout, overlay, arrange) => {
  await show(arrange())
  expect(docs()).toBeNull()
  expect(docsButton().getAttribute('aria-pressed')).toBe('false')
  await click(docsButton())
  expect(docs()!.dataset.overlay).toBe(overlay)
  expect(docsButton().getAttribute('aria-pressed')).toBe('true')
  await click(docsButton())
  expect(docs()).toBeNull()
  await click(docsButton())
  await click(docs()!.querySelector('button')!)
  expect(docs()).toBeNull()
})

it('opens from its button in the compare view', async () => {
  await show({ ...file('order.go'), externalState: { content: 'old' } } as unknown as GoIDEEditorDocument)
  await click([...host.querySelectorAll('button')].find((item) => item.textContent?.includes('Compare'))!)
  await click(docsButton())
  expect(docs()).not.toBeNull()
})

it('reopens the saved choice only where there is room, and the button still opens it elsewhere', async () => {
  localStorage.setItem('adomnia.codeStudio.contextDocs', 'shown')
  await show(file('order.go'))
  expect(docs()).not.toBeNull()
  await act(async () => split())
  expect(docs()).toBeNull()
  await click(docsButton())
  expect(docs()).not.toBeNull()
})
