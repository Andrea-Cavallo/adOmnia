import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Monaco } from '@/lib/monacoRef'

const mocks = vi.hoisted(() => ({ prepare: vi.fn(), documentForModel: vi.fn(), expand: vi.fn(), open: vi.fn(), setState: vi.fn() }))
vi.mock('@/components/code-studio/codeStudioLanguageFeatures', () => ({ prepareDocument: mocks.prepare, documentForModel: mocks.documentForModel }))
vi.mock('@/lib/code-studio-lsp-api', () => ({ requestExpandMacro: mocks.expand }))
vi.mock('@/stores/codeStudioGeneratedText', () => ({ openGeneratedText: mocks.open }))
vi.mock('@/stores/codeStudioLsp', () => ({ useCodeStudioLspStore: { setState: mocks.setState } }))

import { installRustExpandMacro } from './expandMacro'

const PREPARED = { sessionId: 's1', documentId: 'd1', document: { document: { relativePath: 'src/lib.rs' } } }

function install() {
  const addAction = vi.fn()
  const editor = { addAction, getModel: () => ({}), getPosition: () => ({ lineNumber: 3, column: 5 }) } as unknown as Monaco.editor.IStandaloneCodeEditor
  installRustExpandMacro(editor)
  const action = addAction.mock.calls[0][0] as Monaco.editor.IActionDescriptor
  return { action, run: () => action.run(editor) }
}
const message = () => mocks.setState.mock.lastCall?.[0]?.message

beforeEach(() => {
  vi.resetAllMocks()
  mocks.documentForModel.mockReturnValue({ document: { sessionId: 's1' } })
  mocks.prepare.mockResolvedValue(PREPARED)
})

describe('Expand Macro', () => {
  it('is in the context menu of Rust files only', () => {
    expect(install().action).toMatchObject({ label: 'Expand Macro', precondition: "editorLangId == 'rust'", contextMenuGroupId: 'navigation' })
  })

  it('opens the expansion in a read-only Rust tab named after the macro', async () => {
    mocks.expand.mockResolvedValue({ name: 'two!', expansion: 'n + n\n' })
    await install().run()
    expect(mocks.expand).toHaveBeenCalledWith('s1', 'd1', 3, 5)
    expect(mocks.open).toHaveBeenCalledWith({ sessionId: 's1', name: 'Expansion of two!', language: 'rust', content: '// src/lib.rs:3\n\nn + n\n' })
    expect(mocks.setState).not.toHaveBeenCalled()
  })

  it('shows the reason and opens no tab when there is no expansion', async () => {
    mocks.expand.mockRejectedValue(new Error('Place the cursor on a macro call.'))
    await install().run()
    expect(message()).toBe('Place the cursor on a macro call.')
    expect(mocks.open).not.toHaveBeenCalled()
  })

  it('says so when a macro expands to nothing', async () => {
    mocks.expand.mockResolvedValue({ name: 'nothing!', expansion: '\n' })
    await install().run()
    expect(message()).toBe('nothing! expands to nothing.')
    expect(mocks.open).not.toHaveBeenCalled()
  })

  it('says the server is not ready, and asks nothing', async () => {
    mocks.prepare.mockResolvedValue(null)
    await install().run()
    expect(message()).toBe('rust-analyzer is not ready for this file yet.')
    expect(mocks.expand).not.toHaveBeenCalled()
  })

  it('explains an expansion tab and a Remote SSH session', async () => {
    mocks.documentForModel.mockReturnValue({ document: { sessionId: 's1' }, generated: true })
    await install().run()
    expect(message()).toBe('This is already an expansion: expand macros from the source file.')
    mocks.documentForModel.mockReturnValue({ document: { sessionId: 'ssh~x~s1' } })
    await install().run()
    expect(message()).toContain('Not available in Remote SSH sessions')
    expect(mocks.prepare).not.toHaveBeenCalled()
  })
})
