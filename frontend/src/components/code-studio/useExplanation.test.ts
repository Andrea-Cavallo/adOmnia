// @vitest-environment happy-dom
import { act, createElement } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, expect, it, vi } from 'vitest'

const explainFunction = vi.hoisted(() => vi.fn())
vi.mock('./explainFunction', () => ({ explainFunction }))
vi.mock('./useCallCounts', () => ({ callerItemsOf: async () => [] }))
vi.mock('@/stores/codeStudio', () => ({
  useCodeStudioStore: (select: (state: unknown) => unknown) => select({ sessions: [{ id: 's', project: { realPath: '/shop' } }] }),
}))

import type { ScopedExplainTarget } from '@/lib/code-studio/explainTarget'
import type { GoIDEEditorDocument } from '@/stores/codeStudio'
import { useExplanation } from './useExplanation'

const document = { document: { sessionId: 's', relativePath: 'a.go', language: 'go' }, buffer: '' } as unknown as GoIDEEditorDocument
const target = (name: string): ScopedExplainTarget => ({ name, scope: `${name}#0`, kind: 'function', line: 1, column: 1, startLine: 1, endLine: 1, body: name })

afterEach(() => { vi.unstubAllGlobals() })

it('keeps the 50 newest results and every pending request', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  let current: ReturnType<typeof useExplanation> | undefined
  function Probe({ name }: { name: string }) {
    current = useExplanation(document, target(name))
    return null
  }
  const root = createRoot(window.document.createElement('div'))
  const show = (name: string) => act(async () => root.render(createElement(Probe, { name })))
  const explain = async (name: string) => {
    await show(name)
    await act(async () => current!.explain!())
  }
  explainFunction.mockReturnValueOnce(new Promise(() => {}))
  await explain('pending')
  explainFunction.mockRejectedValue(new Error('down'))
  for (let index = 0; index <= 50; index++) await explain(`f${index}`)

  const statusOf = async (name: string) => { await show(name); return current!.status }
  expect(await statusOf('f0')).toBe('idle')
  expect(await statusOf('f1')).toBe('error')
  expect(await statusOf('f50')).toBe('error')
  expect(await statusOf('pending')).toBe('loading')
  act(() => root.unmount())
})
