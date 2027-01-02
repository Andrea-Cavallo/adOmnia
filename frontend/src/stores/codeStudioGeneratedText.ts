import { toEditorDocument, useCodeStudioStore } from './codeStudio'
import type { GoIDEEditorDocument } from './codeStudioTypes'

export interface GeneratedText {
  sessionId: string
  /** The tab title. The same name in the same session always refreshes the same tab. */
  name: string
  /** Monaco language used to highlight the text. */
  language: string
  content: string
}

/**
 * Shows a text that exists in no file, such as a macro expansion, in a read-only tab. The tab is `external` like a
 * library source, so it stays out of the project, its history and the saved layout. `generated` also keeps it away
 * from the backend and the language server, which do not know it.
 */
export function openGeneratedText({ sessionId, name, language, content }: GeneratedText): void {
  const id = `generated:${sessionId}:${name}`
  const document: GoIDEEditorDocument = {
    ...toEditorDocument({
      document: {
        id, sessionId, name, language, path: name, relativePath: name,
        uri: `adomnia-generated:///${encodeURIComponent(name)}`, version: 1, dirty: false, readOnly: true, external: true,
      },
      content, diskToken: '', modifiedAt: '',
    }),
    generated: true,
  }
  useCodeStudioStore.setState((state) => ({
    documents: state.documents.some((item) => item.document.id === id)
      ? state.documents.map((item) => item.document.id === id ? document : item)
      : [...state.documents, document],
    activeDocumentBySession: { ...state.activeDocumentBySession, [sessionId]: id },
  }))
}

/** The path of an SDK or dependency source, which the library lists reveal; null for project files and generated text. */
export function librarySourcePath(item: GoIDEEditorDocument | null | undefined): string | null {
  return item?.document.external && !item.generated ? item.document.path : null
}
