import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Monaco } from '@/lib/monacoRef'

const mocks = vi.hoisted(() => ({ locations: vi.fn(), prepare: vi.fn() }))
vi.mock('@/lib/monacoRef', () => ({ monaco: {} }))
vi.mock('@/lib/code-studio-lsp-api', async (original) => ({ ...await original<typeof import('@/lib/code-studio-lsp-api')>(), requestLocations: mocks.locations }))
vi.mock('./codeStudioLanguageFeatures', async (original) => ({ cancellable: (await original<typeof import('./codeStudioLanguageFeatures')>()).cancellable, prepareDocument: mocks.prepare }))

import { resolveVisionLens } from './codeStudioCodeVision'

const model = {} as Monaco.editor.ITextModel
const lens = () => ({
  range: { startLineNumber: 3, startColumn: 1, endLineNumber: 3, endColumn: 1 },
  visionSymbol: { name: 'age', line: 3, column: 5, countUsages: true },
})

/** A Monaco token whose cancel() runs the listeners, as Monaco does when the lenses scroll away. */
function cancellation() {
  const listeners: (() => void)[] = []
  const token = {
    isCancellationRequested: false,
    onCancellationRequested: (listener: () => void) => { listeners.push(listener); return { dispose: () => undefined } },
  }
  return { token: token as unknown as Monaco.CancellationToken, cancel: () => { token.isCancellationRequested = true; listeners.forEach((listener) => listener()) } }
}

beforeEach(() => {
  vi.resetAllMocks()
  mocks.prepare.mockResolvedValue({ sessionId: 's1', documentId: 'd1' })
})

describe('usage count lens', () => {
  it('counts plain references, without asking how each one is used', async () => {
    mocks.locations.mockResolvedValue([{}, {}, {}])
    const resolved = await resolveVisionLens(model, lens(), cancellation().token)
    expect(mocks.locations).toHaveBeenCalledWith('s1', 'd1', 'plainReferences', 3, 5)
    expect(resolved.command?.title).toBe('2 usages')
  })

  it('cancels the request when Monaco no longer needs the lens', async () => {
    const cancel = vi.fn()
    let answer: (value: unknown[]) => void = () => undefined
    mocks.locations.mockImplementation(() => Object.assign(new Promise((resolve) => { answer = resolve }), { cancel }))
    const { token, cancel: scrollAway } = cancellation()
    const pending = resolveVisionLens(model, lens(), token)
    await vi.waitFor(() => expect(mocks.locations).toHaveBeenCalled())
    scrollAway()
    expect(cancel).toHaveBeenCalled()
    answer([{}, {}])
    expect((await pending).command?.title).toBe('')
  })

  it('shows no count when the references cannot be found', async () => {
    mocks.locations.mockRejectedValue(new Error('not ready'))
    expect((await resolveVisionLens(model, lens(), cancellation().token)).command?.title).toBe('')
  })
})
