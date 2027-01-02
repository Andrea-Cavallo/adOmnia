// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ applyInEditor: vi.fn(async () => true) }))
vi.mock('./codeStudioWorkspaceEdits', () => ({ applyCodeStudioWorkspaceChange: mocks.applyInEditor }))

const { useCodeStudioLspStore } = await import('@/stores/codeStudioLsp')
const { CodeStudioChangePreviewDialog } = await import('./CodeStudioRefactorDialogs')

const file = (name: string) => ({ uri: name, path: `/${name}`, relativePath: name, originalContent: 'one\n', newContent: 'two\n', edits: [{ range: { startLine: 1, startColumn: 1, endLine: 2, endColumn: 1 }, text: 'two\n' }] })
const change = { label: 'Fix Blood lint problems', files: [file('a.blood'), file('b.blood')] }
const button = (label: string) => [...document.querySelectorAll('button')].find((item) => item.textContent?.trim() === label)

let root: Root
beforeEach(async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.clearAllMocks()
  const host = document.body.appendChild(document.createElement('div'))
  root = createRoot(host)
  await act(async () => root.render(<CodeStudioChangePreviewDialog />))
})
afterEach(async () => {
  await act(async () => root.unmount())
  document.body.replaceChildren()
  useCodeStudioLspStore.setState({ pendingChange: null, pendingChangeApply: null })
})

describe('CodeStudioChangePreviewDialog', () => {
  it('writes a whole change with its own apply, without a partial choice', async () => {
    const apply = vi.fn(async () => undefined)
    await act(async () => useCodeStudioLspStore.setState({ pendingChange: change, pendingChangeApply: { change, apply, notes: ['2 fixes are left out.'] } }))
    expect(document.body.textContent).toContain('2 fixes are left out.')
    expect(document.querySelectorAll('input[type=checkbox]')).toHaveLength(0)
    expect(document.body.textContent).toContain('written to the saved files')
    await act(async () => button('Fix files')!.click())
    expect(apply).toHaveBeenCalledOnce()
    expect(mocks.applyInEditor).not.toHaveBeenCalled()
    expect(useCodeStudioLspStore.getState()).toMatchObject({ pendingChange: null, pendingChangeApply: null })
  })

  it('says when a file changes only its line endings', async () => {
    const endings = { ...change, files: [{ ...file('a.blood'), originalContent: 'one\r\n', newContent: 'one\n', edits: [] }] }
    await act(async () => useCodeStudioLspStore.setState({ pendingChange: endings, pendingChangeApply: { change: endings, apply: async () => undefined, notes: [] } }))
    expect(document.body.textContent).toContain('Line endings change from CRLF to LF.')
  })

  it('writes nothing when it is cancelled', async () => {
    const apply = vi.fn(async () => undefined)
    await act(async () => useCodeStudioLspStore.setState({ pendingChange: change, pendingChangeApply: { change, apply, notes: [] } }))
    await act(async () => button('Cancel')!.click())
    expect(apply).not.toHaveBeenCalled()
    expect(useCodeStudioLspStore.getState()).toMatchObject({ pendingChange: null, pendingChangeApply: null })
  })

  it('never uses the apply of another change', async () => {
    const apply = vi.fn(async () => undefined)
    await act(async () => useCodeStudioLspStore.setState({ pendingChange: { ...change, label: 'Rename' }, pendingChangeApply: { change, apply, notes: [] } }))
    expect(document.querySelectorAll('input[type=checkbox]')).toHaveLength(2)
    await act(async () => button('Apply changes')!.click())
    expect(apply).not.toHaveBeenCalled()
    expect(mocks.applyInEditor).toHaveBeenCalledOnce()
  })
})
