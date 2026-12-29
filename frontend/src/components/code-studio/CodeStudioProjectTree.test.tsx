// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { GoIDEFileEntry, GoIDESession } from '@/lib/code-studio-api'

const api = vi.hoisted(() => ({ list: vi.fn(), start: vi.fn() }))
vi.mock('@/lib/code-studio-api', async (original) => ({
  ...(await original<object>()),
  listGoIDEDirectory: api.list, startGoIDEDirectoryStream: api.start, isJavaOsgiProject: vi.fn(async () => false),
}))
vi.mock('./CodeStudioExternalLibraries', () => ({ CodeStudioExternalLibraries: () => null }))
vi.mock('./CodeStudioJavaLibraries', () => ({ CodeStudioJavaLibraries: () => null }))
vi.mock('./CodeStudioLanguageLibraries', () => ({ CodeStudioLanguageLibraries: () => null }))
vi.mock('../GitActivity', () => ({ GitActivity: () => null }))

import { resetDirectoryScanState, useCodeStudioStore } from '@/stores/codeStudio'
import { CodeStudioProjectTree } from './CodeStudioProjectTree'

const session = { id: 's1', project: { name: 'demo', rootPath: '/p', realPath: '/p', units: [] } } as unknown as GoIDESession
const make = (relativePath: string, directory = false) => ({ name: relativePath.split('/').pop()!, relativePath, directory, ignored: false, language: 'go' }) as unknown as GoIDEFileEntry
let host: HTMLDivElement
let root: Root

const row = (path: string) => host.querySelector<HTMLElement>(`[role="treeitem"][data-tree-path="${path}"]`)
const names = () => [...host.querySelectorAll('.code-studio-tree-row')].map((item) => (item as HTMLElement).dataset.treePath)
const click = (path: string) => act(async () => { row(path)!.click(); await Promise.resolve() })
const render = (activePath: string | null = null) => act(async () => { root.render(<CodeStudioProjectTree session={session} activePath={activePath} activeExternalPath={null} onCommand={() => undefined} />) })
const settle = () => act(async () => { await new Promise((resolve) => { setTimeout(resolve, 20) }) })

beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
  resetDirectoryScanState()
  api.start.mockReset().mockRejectedValue(new Error('old runtime'))
  api.list.mockReset()
  useCodeStudioStore.setState({ activeSessionId: 's1', sessions: [session], directoryEntries: {}, directoryLoading: {}, directoryFailed: {}, showIgnoredBySession: {} })
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
})
afterEach(() => { act(() => root.unmount()); host.remove() })

function seed(folders: number, files: number) {
  const entries: Record<string, GoIDEFileEntry[]> = { '': Array.from({ length: folders }, (_, index) => make(`d${index}`, true)) }
  for (let index = 0; index < folders; index++) entries[`d${index}`] = Array.from({ length: files }, (_, file) => make(`d${index}/f${file}.go`))
  useCodeStudioStore.setState({ directoryEntries: { s1: entries } })
}

it('keeps the DOM the same size with 1,000 and 10,000 open rows', async () => {
  const mounted: number[] = []
  for (const files of [99, 999]) {
    seed(10, files)
    await render()
    for (let index = 9; index >= 0; index--) if (row(`d${index}`)!.getAttribute('aria-expanded') !== 'true') await click(`d${index}`)
    mounted.push(names().length)
    expect(parseInt(host.querySelector<HTMLElement>('.code-studio-tree-rows')!.style.height, 10)).toBe(10 * (files + 1) * 28)
    await act(async () => { root.render(null) })
  }
  expect(mounted[1]).toBe(mounted[0])
  expect(mounted[1]).toBeLessThan(60)
})

it('reads a folder once however many times it is opened', async () => {
  api.list.mockImplementation(async (_: string, path: string) => path === '' ? [make('src', true), make('go.mod')] : [make('src/a.go'), make('src/b.go')])
  await render()
  await settle()
  for (let cycle = 0; cycle < 10; cycle++) {
    await click('src'); await settle()
    expect(names()).toEqual(['src', 'src/a.go', 'src/b.go', 'go.mod'])
    await click('src')
  }
  expect(api.list.mock.calls.map((call) => call[1])).toEqual(['', 'src'])
})

it('asks once for a folder that cannot be read, and again when the user reopens it', async () => {
  api.list.mockImplementation(async (_: string, path: string) => { if (path) throw new Error('permission denied'); return [make('locked', true), make('a.go')] })
  await render()
  await settle()
  await click('locked'); await settle(); await settle()
  expect(api.list).toHaveBeenCalledTimes(2)
  await click('locked'); await click('locked'); await settle()
  expect(api.list).toHaveBeenCalledTimes(3)
})

it('reads the folders of a deep active file together and shows it', async () => {
  let running = 0
  let most = 0
  const tree: Record<string, GoIDEFileEntry[]> = { '': [make('a', true), make('z.go')], a: [make('a/b', true), make('a/x.go')], 'a/b': [make('a/b/c', true), make('a/b/y.go')], 'a/b/c': [make('a/b/c/deep.go')] }
  api.list.mockImplementation(async (_: string, path: string) => {
    most = Math.max(most, ++running)
    await new Promise((resolve) => { setTimeout(resolve, 5) })
    running--
    return tree[path]
  })
  await render('a/b/c/deep.go')
  await settle(); await settle()
  expect(row('a/b/c/deep.go')?.getAttribute('aria-selected')).toBe('true')
  expect(api.list).toHaveBeenCalledTimes(4)
  expect(most).toBe(4)
  await click('a') // closed on purpose: it stays closed
  expect(names()).toEqual(['a', 'z.go'])
})

it('keeps the focused row mounted while scrolling away and moves the focus with the arrows', async () => {
  seed(1, 1000)
  await render()
  await click('d0')
  act(() => row('d0/f3.go')!.focus())
  const tree = host.querySelector<HTMLElement>('[role="tree"]')!
  act(() => { tree.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true })) })
  expect((document.activeElement as HTMLElement).dataset.treePath).toBe('d0/f4.go')
  const list = host.querySelector<HTMLElement>('.code-studio-tree-rows')!
  vi.spyOn(list, 'getBoundingClientRect').mockImplementation(() => ({ top: -tree.scrollTop }) as DOMRect)
  tree.scrollTop = 20_000
  act(() => { tree.dispatchEvent(new Event('scroll')) })
  expect(row('d0/f720.go')).not.toBeNull()
  expect(row('d0/f20.go')).toBeNull()
  expect((document.activeElement as HTMLElement).dataset.treePath).toBe('d0/f4.go')
  act(() => { tree.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true })) })
  await settle()
  expect((document.activeElement as HTMLElement).dataset.treePath).toBe('d0/f5.go')
  act(() => { tree.dispatchEvent(new KeyboardEvent('keydown', { key: 'End', bubbles: true })) })
  await settle()
  expect((document.activeElement as HTMLElement).dataset.treePath).toBe('d0/f999.go')
})
