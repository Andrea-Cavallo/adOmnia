import { beforeEach, describe, expect, it, vi } from 'vitest'

const api = vi.hoisted(() => ({ checkGoIDEDocument: vi.fn(), closeGoIDEDocument: vi.fn() }))
vi.mock('@/lib/code-studio-api', async (original) => ({ ...await original<typeof import('@/lib/code-studio-api')>(), ...api }))

import { useCodeStudioStore } from './codeStudio'
import { librarySourcePath, openGeneratedText } from './codeStudioGeneratedText'

const expansion = (content: string) => openGeneratedText({ sessionId: 's1', name: 'Expansion of two!', language: 'rust', content })
const documents = () => useCodeStudioStore.getState().documents

beforeEach(() => {
  vi.clearAllMocks()
  useCodeStudioStore.setState({ activeSessionId: 's1', documents: [], activeDocumentBySession: {}, closedDocuments: {}, splitBySession: {}, error: null })
})

describe('generated text tabs', () => {
  it('opens a read-only tab in the given language and shows it', () => {
    expansion('n + n\n')
    expect(documents()).toHaveLength(1)
    const [tab] = documents()
    expect(tab.document).toMatchObject({ name: 'Expansion of two!', language: 'rust', readOnly: true, external: true })
    expect(tab).toMatchObject({ buffer: 'n + n\n', generated: true, dirty: false })
    expect(useCodeStudioStore.getState().activeDocumentBySession.s1).toBe(tab.document.id)
  })

  it('refreshes the same tab and keeps a different name or session apart', () => {
    expansion('n + n\n')
    const id = documents()[0].document.id
    useCodeStudioStore.setState({ activeDocumentBySession: { s1: null } })
    expansion('m + m\n')
    expect(documents()).toHaveLength(1)
    expect(documents()[0]).toMatchObject({ buffer: 'm + m\n', savedContent: 'm + m\n', content: 'm + m\n' })
    expect(useCodeStudioStore.getState().activeDocumentBySession.s1).toBe(id)
    openGeneratedText({ sessionId: 's1', name: 'Expansion of vec!', language: 'rust', content: '' })
    openGeneratedText({ sessionId: 's2', name: 'Expansion of two!', language: 'rust', content: '' })
    expect(new Set(documents().map((item) => item.document.id)).size).toBe(3)
  })

  it('is not a library source, so it does not open the library lists', () => {
    expansion('n + n\n')
    const [tab] = documents()
    expect(librarySourcePath(tab)).toBeNull()
    expect(librarySourcePath({ ...tab, generated: undefined })).toBe('Expansion of two!')
    expect(librarySourcePath({ ...tab, generated: undefined, document: { ...tab.document, external: false } })).toBeNull()
    expect(librarySourcePath(undefined)).toBeNull()
  })

  it('never asks the backend about a text that has no file, and cannot be reopened from it', async () => {
    expansion('n + n\n')
    await useCodeStudioStore.getState().checkActiveDocument()
    await useCodeStudioStore.getState().closeDocument(documents()[0].document.id)
    expect(api.checkGoIDEDocument).not.toHaveBeenCalled()
    expect(api.closeGoIDEDocument).not.toHaveBeenCalled()
    expect(documents()).toHaveLength(0)
    expect(useCodeStudioStore.getState().closedDocuments.s1 ?? []).toEqual([])
  })
})
