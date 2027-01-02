import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({
  excluded: vi.fn(),
  locations: vi.fn(),
  serverReady: vi.fn(async () => true),
  openWithDraft: vi.fn(),
  notify: vi.fn(),
  relativePath: 'main.go',
  sessionId: 's1',
}))

vi.mock('@/lib/monacoRef', () => ({
  monaco: {
    editor: { getModelMarkers: () => [] },
    MarkerSeverity: { Warning: 4 },
  },
}))
vi.mock('@/lib/code-studio-api', () => ({
  getGoIDEAIPolicy: async () => 'allowed',
  listGoIDEAIExcludedPaths: mocks.excluded,
}))
vi.mock('./codeStudioLocationSearch', () => ({ findLocations: mocks.locations }))
vi.mock('@/lib/code-studio-vcs-api', () => ({ getGoIDEFileAtRevision: async () => 'package main\n' }))
vi.mock('@/stores/copilot', () => ({ useCopilotStore: { getState: () => ({ status: { state: 'ready' }, settings: { enabled: true } }) } }))
vi.mock('@/stores/piAgent', () => ({ usePiAgentStore: { getState: () => ({ status: { state: 'idle' } }) } }))
vi.mock('@/stores/milk', () => ({ useMilkStore: { getState: () => ({ status: { state: 'idle' }, settings: { enabled: false } }) } }))
vi.mock('@/stores/claudeCode', () => ({ useClaudeCodeStore: { getState: () => ({ status: { state: 'idle' } }) } }))
vi.mock('@/stores/codeStudioAssistant', () => ({
  isChatPane: () => false,
  useCodeStudioAssistantStore: { getState: () => ({ pane: '', lastProvider: 'copilot', openWithDraft: mocks.openWithDraft }) },
}))
vi.mock('@/stores/codeStudio', () => ({
  useCodeStudioStore: { getState: () => ({ sessions: [{ id: 's1', project: { realPath: '/repo' } }] }) },
}))
vi.mock('@/stores/codeStudioLsp', () => ({
  mergedReports: (diagnostics: unknown) => diagnostics ?? {},
  useCodeStudioLspStore: {
    setState: mocks.notify,
    getState: () => ({ status: { s1: { state: 'ready' } }, diagnostics: { s1: {} }, lint: { s1: { reports: {} } } }),
  },
}))
vi.mock('@/stores/codeStudioTests', () => ({ useCodeStudioTestsStore: { getState: () => ({ runs: {} }) } }))
vi.mock('./codeStudioLanguageFeatures', () => ({
  documentServerReady: mocks.serverReady,
  documentForModel: () => ({ document: { sessionId: mocks.sessionId, relativePath: mocks.relativePath, id: 'd1', language: 'python' } }),
}))
vi.mock('./codeStudioInlineAssistantSession', () => ({ openInlineAssistant: vi.fn() }))
vi.mock('@/lib/code-studio/architectureCache', () => ({ architectureFor: vi.fn(), cachedArchitecture: vi.fn() }))
vi.mock('./codeStudioAILiveContext', () => ({ liveDatabaseSchema: vi.fn(), liveKafkaMetadata: vi.fn() }))

import { CODE_STUDIO_AI_ACTIONS } from './codeStudioAIActions'
import { runCodeStudioAIAction } from './codeStudioAIActionsRunner'

const model = {
  getValue: () => 'package main\n',
  getValueInRange: () => 'package main\n',
  getLinesContent: () => ['package main'],
  getWordAtPosition: () => ({ word: 'Secret' }),
}
const editor = {
  getModel: () => model,
  getSelection: () => null,
  getPosition: () => ({ lineNumber: 1, column: 1 }),
} as never

describe('runCodeStudioAIAction AI exclusions', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.excluded.mockImplementation(async (_sessionId: string, paths: string[]) => paths.filter((path) => path === 'secret.go'))
    mocks.locations.mockResolvedValue([{
      external: false,
      relativePath: 'secret.go',
      range: { startLine: 4 },
      preview: 'password := "do-not-send"',
    }])
  })

  it('refuses a folder opened over SSH before reading any context', async () => {
    mocks.sessionId = 'ssh~host~1'
    await runCodeStudioAIAction(editor, CODE_STUDIO_AI_ACTIONS[0])
    mocks.sessionId = 's1'
    expect(mocks.openWithDraft).not.toHaveBeenCalled()
    expect(mocks.locations).not.toHaveBeenCalled()
    expect(mocks.notify).toHaveBeenLastCalledWith({ message: expect.stringContaining('opened over SSH') })
  })

  it('asks for the references only when the server of the file is ready', async () => {
    mocks.excluded.mockResolvedValue([])
    mocks.serverReady.mockResolvedValueOnce(false)
    await runCodeStudioAIAction(editor, CODE_STUDIO_AI_ACTIONS[0])
    expect(mocks.locations).not.toHaveBeenCalled()
    await runCodeStudioAIAction(editor, CODE_STUDIO_AI_ACTIONS[0])
    expect(mocks.serverReady).toHaveBeenLastCalledWith(expect.objectContaining({ document: expect.objectContaining({ language: 'python' }) }))
    expect(mocks.locations).toHaveBeenCalledTimes(1)
  })

  it('does not open a draft containing a cross-file reference excluded by aiignore', async () => {
    await runCodeStudioAIAction(editor, CODE_STUDIO_AI_ACTIONS[0])
    expect(mocks.excluded).toHaveBeenCalledWith('s1', ['secret.go'], false)
    expect(mocks.openWithDraft).not.toHaveBeenCalled()
    expect(String(mocks.notify.mock.calls[mocks.notify.mock.calls.length - 1]?.[0]?.message)).toContain('excluded')
  })
})

describe('runCodeStudioAIAction on a given function', () => {
  it('puts only the name of a library file in the draft', async () => {
    vi.clearAllMocks()
    mocks.excluded.mockResolvedValue([])
    mocks.locations.mockResolvedValue([])
    mocks.relativePath = '/home/me/go/pkg/mod/lib/add.go'
    try {
      await runCodeStudioAIAction(editor, CODE_STUDIO_AI_ACTIONS[0], { startLine: 1, endLine: 1, line: 1, column: 1 })
    } finally { mocks.relativePath = 'main.go' }
    const prompt = String(mocks.openWithDraft.mock.calls[0][1])
    expect(prompt).toContain('add.go')
    expect(prompt).not.toContain('/home/me')
  })

  it('ignores the selection and the caret, and leaves them alone', async () => {
    vi.clearAllMocks()
    mocks.excluded.mockResolvedValue([])
    mocks.locations.mockResolvedValue([])
    const lines = ['def other():', '    return 1', '', 'def place_order():', '    return 2']
    const words: unknown[] = []
    const setSelection = vi.fn()
    const selected = {
      getModel: () => ({
        getValue: () => lines.join('\n'), getLinesContent: () => lines, getValueInRange: () => 'SELECTED',
        getWordAtPosition: (position: unknown) => { words.push(position); return { word: 'place_order' } },
      }),
      getSelection: () => ({ isEmpty: () => false, startLineNumber: 1, endLineNumber: 2 }),
      getPosition: () => ({ lineNumber: 1, column: 1 }),
      setSelection,
    } as never
    await runCodeStudioAIAction(selected, CODE_STUDIO_AI_ACTIONS[0], { startLine: 4, endLine: 5, line: 4, column: 5 })
    const prompt = String(mocks.openWithDraft.mock.calls[0][1])
    expect(prompt).toContain('enclosing declaration, main.go, lines 4-5')
    expect(prompt).toContain('```python\ndef place_order():\n    return 2\n```')
    expect(prompt).not.toContain('SELECTED')
    expect(words).toEqual([{ lineNumber: 4, column: 5 }])
    expect(mocks.locations).toHaveBeenCalledWith({ sessionId: 's1', documentId: 'd1', kind: 'plainReferences', line: 4, column: 5 })
    expect(setSelection).not.toHaveBeenCalled()
  })
})
