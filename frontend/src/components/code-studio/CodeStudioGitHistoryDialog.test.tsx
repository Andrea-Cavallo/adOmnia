// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

const vcs = vi.hoisted(() => ({ getGoIDEFileHistory: vi.fn(), getGoIDELineHistory: vi.fn(), getGoIDEFileAtRevision: vi.fn() }))
vi.mock('@/lib/code-studio-vcs-api', () => vcs)
vi.mock('@monaco-editor/react', () => ({ DiffEditor: () => null }))
vi.mock('./CodeStudioCodeEditor', () => ({ beforeCodeStudioMount: () => undefined, useCodeStudioEditorTheme: () => 'dark' }))
vi.mock('./codeStudioEditorRegistry', () => ({
  activeCodeStudioEditor: () => ({ getSelection: () => ({ startLineNumber: 2, startColumn: 1, endLineNumber: 5, endColumn: 1 }) }),
}))

import type { GoIDEEditorDocument } from '@/stores/codeStudio'
import { CodeStudioGitHistoryDialog } from './CodeStudioGitHistoryDialog'

const document = { document: { id: 'd', sessionId: 's', relativePath: 'order.go', language: 'go' }, buffer: '', dirty: true } as unknown as GoIDEEditorDocument
let root: Root
let host: HTMLDivElement
const show = (props: { lines?: boolean; range?: { start: number; end: number } }) =>
  act(async () => root.render(<CodeStudioGitHistoryDialog document={document} open onClose={() => undefined} {...props} />))
const subtitle = () => window.document.querySelector('.gs-modal-subtitle')!.textContent

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vcs.getGoIDEFileHistory.mockResolvedValue([])
  vcs.getGoIDELineHistory.mockResolvedValue([])
  host = window.document.body.appendChild(window.document.createElement('div'))
  root = createRoot(host)
})
afterEach(() => {
  act(() => root.unmount())
  host.remove()
  vi.unstubAllGlobals()
  vi.resetAllMocks()
})

it('uses the given lines of HEAD instead of the selection', async () => {
  await show({ lines: true, range: { start: 30, end: 40 } })
  expect(vcs.getGoIDELineHistory).toHaveBeenCalledWith('s', 'order.go', 30, 40)
  expect(subtitle()).toBe('order.go:30-40 · line numbers refer to HEAD')
  // Lo stesso intervallo in un oggetto nuovo non ripete la richiesta; un altro sì.
  await show({ lines: true, range: { start: 30, end: 40 } })
  expect(vcs.getGoIDELineHistory).toHaveBeenCalledTimes(1)
  await show({ lines: true, range: { start: 50, end: 60 } })
  expect(vcs.getGoIDELineHistory).toHaveBeenLastCalledWith('s', 'order.go', 50, 60)
})

it('keeps using the selection or the whole file without given lines', async () => {
  await show({ lines: true })
  expect(vcs.getGoIDELineHistory).toHaveBeenCalledWith('s', 'order.go', 2, 4)
  expect(subtitle()).toBe('order.go:2-4 · line numbers refer to the saved file')
  await show({})
  expect(vcs.getGoIDEFileHistory).toHaveBeenCalledWith('s', 'order.go')
})
