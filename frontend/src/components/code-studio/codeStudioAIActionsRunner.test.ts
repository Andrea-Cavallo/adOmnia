import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({
  excluded: vi.fn(),
  locations: vi.fn(),
  openWithDraft: vi.fn(),
  notify: vi.fn(),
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
vi.mock('@/lib/code-studio-lsp-api', () => ({ requestLocations: mocks.locations }))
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
  documentForModel: () => ({ document: { sessionId: 's1', relativePath: 'main.go', id: 'd1' } }),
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

  it('does not open a draft containing a cross-file reference excluded by aiignore', async () => {
    await runCodeStudioAIAction(editor, CODE_STUDIO_AI_ACTIONS[0])
    expect(mocks.excluded).toHaveBeenCalledWith('s1', ['secret.go'], false)
    expect(mocks.openWithDraft).not.toHaveBeenCalled()
    expect(String(mocks.notify.mock.calls[mocks.notify.mock.calls.length - 1]?.[0]?.message)).toContain('excluded')
  })
})
