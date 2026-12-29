// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { LargeFilePosition, LargeFileRow } from '@/lib/code-studio/largeFile'
import type { GoIDEEditorDocument } from '@/stores/codeStudio'

const api = vi.hoisted(() => ({ scan: vi.fn(), read: vi.fn() }))
vi.mock('@/lib/code-studio-api', async (original) => ({ ...(await original<object>()), scanGoIDELargeFile: api.scan, readGoIDELargeFile: api.read }))

import { CodeStudioLargeFileView } from './CodeStudioLargeFileView'

const TOTAL = 512 * 2000 + 7
const file = { document: { id: 'd1', sessionId: 's1', relativePath: 'big.log', name: 'big.log', language: 'large-text' } } as unknown as GoIDEEditorDocument
let host: HTMLDivElement
let root: Root
let token = 't1'

const settle = () => act(async () => { await new Promise((resolve) => { setTimeout(resolve, 10) }) })
const lines = () => [...host.querySelectorAll('[data-row]')].map((row) => row.textContent)
const key = (name: string) => act(async () => { host.querySelector('[role=region]')!.dispatchEvent(new KeyboardEvent('keydown', { key: name, bubbles: true })) })

beforeEach(async () => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
  token = 't1'
  // Ogni riga occupa 10 byte; una scansione trova 1000 blocchi.
  api.scan.mockReset().mockImplementation(async (_: string, __: string, from: LargeFilePosition) => {
    const first = from.offset / 10 / 512
    const blocks = Array.from({ length: Math.min(1000, 2000 - first) }, (_item, index) => ({ offset: (first + index + 1) * 5120, line: (first + index + 1) * 512 + 1, continued: false }))
    const done = first + blocks.length === 2000 && blocks.length < 1000
    return { blocks, rows: done ? 7 : 0, done, size: TOTAL * 10, token }
  })
  api.read.mockReset().mockImplementation(async (_: string, __: string, from: LargeFilePosition) => ({
    token, rows: Array.from({ length: Math.min(512, TOTAL - from.line + 1) }, (_item, index): LargeFileRow => ({ text: `text ${from.line + index}`, continued: false })),
  }))
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
  await act(async () => { root.render(<CodeStudioLargeFileView document={file} />) })
  await settle()
})
afterEach(() => { act(() => root.unmount()); host.remove() })

it('shows the start, reads only the blocks on screen and reaches the last line', async () => {
  expect(lines()[0]).toBe('1text 1')
  expect(api.read).toHaveBeenCalledTimes(1)
  await key('End'); await settle()
  expect(lines().slice(-1)[0]).toBe(`${TOTAL}text ${TOTAL}`)
  expect(lines().length).toBeLessThan(60)
  expect(api.read.mock.calls.length).toBeLessThan(5)
  await key('Home'); await settle()
  expect(lines()[0]).toBe('1text 1')
})

it('goes to a line in the middle', async () => {
  const input = host.querySelector('input')!
  input.value = '700001'
  await act(async () => { host.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })) })
  await settle()
  expect(lines()[0]).toBe('700001text 700001')
})

it('stops at a file that changed and starts again on Reload', async () => {
  token = 't2'
  await key('End'); await settle()
  expect(host.querySelector('[role=alert]')?.textContent).toContain('changed on disk')
  await act(async () => { host.querySelector<HTMLButtonElement>('[role=alert] button')!.click() })
  await settle()
  expect(host.querySelector('[role=alert]')).toBeNull()
  expect(lines()[0]).toBe('1text 1')
})
