// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

const vcs = vi.hoisted(() => ({ getGoIDEFileHistory: vi.fn(), getGoIDELineHistory: vi.fn(), getGoIDEFileAtRevision: vi.fn() }))
vi.mock('@/lib/code-studio-vcs-api', () => vcs)
const diff = vi.hoisted(() => ({ reveal: vi.fn(), update: () => {} }))
vi.mock('@monaco-editor/react', async () => {
  const { useEffect } = await import('react')
  const editor = { getModifiedEditor: () => ({ revealLineNearTop: diff.reveal }), onDidUpdateDiff: (listener: () => void) => { diff.update = listener } }
  return { DiffEditor: ({ onMount }: { onMount: (value: unknown) => void }) => { useEffect(() => onMount(editor), []); return null } }
})
vi.mock('./CodeStudioCodeEditor', () => ({ beforeCodeStudioMount: () => undefined, useCodeStudioEditorTheme: () => 'dark' }))
vi.mock('./codeStudioEditorRegistry', () => ({
  activeCodeStudioEditor: () => ({ getSelection: () => ({ startLineNumber: 2, startColumn: 1, endLineNumber: 5, endColumn: 1 }) }),
}))

import type { GoIDEEditorDocument } from '@/stores/codeStudio'
import { CodeStudioGitHistoryDialog } from './CodeStudioGitHistoryDialog'

const document = { document: { id: 'd', sessionId: 's', relativePath: 'order.go', language: 'go' }, buffer: '', dirty: true } as unknown as GoIDEEditorDocument
let root: Root
let host: HTMLDivElement
const show = (props: { lines?: boolean; range?: { start: number; end: number }; line?: number }) =>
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

it.each([
  ['the given line', { range: { start: 30, end: 40 }, line: 33 }, 33],
  ['the start of the selection', { lines: true }, 2],
])('opens the comparison at %s, also once the two sides are aligned', async (_case, props, line) => {
  vcs.getGoIDELineHistory.mockResolvedValue([{ fullHash: 'h', hash: 'h', message: 'Add', author: 'a', date: 'd' }])
  vcs.getGoIDEFileAtRevision.mockResolvedValue('package shop')
  await show(props)
  expect(diff.reveal).toHaveBeenCalledExactlyOnceWith(line, 1)
  diff.update()
  expect(diff.reveal).toHaveBeenCalledTimes(2)
})

it('opens the comparison of the whole file at its start', async () => {
  vcs.getGoIDEFileHistory.mockResolvedValue([{ fullHash: 'h', hash: 'h', message: 'Add', author: 'a', date: 'd' }])
  vcs.getGoIDEFileAtRevision.mockResolvedValue('package shop')
  await show({})
  expect(diff.reveal).not.toHaveBeenCalled()
})
