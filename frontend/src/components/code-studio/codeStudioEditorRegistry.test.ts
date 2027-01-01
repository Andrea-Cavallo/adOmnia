import { describe, expect, it, vi } from 'vitest'
import type { monaco } from '@/lib/monacoSetup'
import { activeCodeStudioEditor, registerCodeStudioEditor, subscribeCodeStudioEditor, runCodeStudioEditorCommand } from './codeStudioEditorRegistry'

function fakeEditor(uri: string) {
  return { getModel: () => ({ uri: { toString: () => uri } }), focus: vi.fn(), trigger: vi.fn() }
}

describe('commands for a document in split editors', () => {
  it('targets the requested document even when another editor has focus', () => {
    const main = fakeEditor('file:///main#session=a')
    const split = fakeEditor('file:///split#session=a')
    const closeMain = registerCodeStudioEditor(main as unknown as monaco.editor.IStandaloneCodeEditor)
    const closeSplit = registerCodeStudioEditor(split as unknown as monaco.editor.IStandaloneCodeEditor)
    try {
      expect(runCodeStudioEditorCommand('edit.gotoLine', 'file:///main#session=a')).toBe(true)
      expect(main.trigger).toHaveBeenCalledWith('code-studio-menu', 'editor.action.gotoLine', null)
      expect(split.trigger).not.toHaveBeenCalled()
      expect(runCodeStudioEditorCommand('edit.gotoLine', 'file:///main#session=b')).toBe(false)
      closeMain()
      expect(runCodeStudioEditorCommand('edit.gotoLine', 'file:///main#session=a')).toBe(false)
    } finally { closeMain(); closeSplit() }
  })
})

it('makes the last used of the remaining editors active when the active one closes', () => {
  const [first, second, third] = ['a', 'b', 'c'].map((name) => fakeEditor(name) as unknown as monaco.editor.IStandaloneCodeEditor)
  const listener = vi.fn()
  const close = [first, second, third].map((editor) => registerCodeStudioEditor(editor))
  const unsubscribe = subscribeCodeStudioEditor(listener)
  registerCodeStudioEditor(first) // Focus.
  registerCodeStudioEditor(third)
  listener.mockClear()
  close[2]()
  expect(activeCodeStudioEditor()).toBe(first)
  expect(listener).toHaveBeenCalledTimes(1)
  close[1]()
  expect(activeCodeStudioEditor()).toBe(first)
  close[0]()
  expect(activeCodeStudioEditor()).toBeNull()
  unsubscribe()
})
