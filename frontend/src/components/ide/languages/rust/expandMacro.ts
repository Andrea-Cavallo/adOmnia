import type { Monaco } from '@/lib/monacoRef'
import { requestExpandMacro } from '@/lib/code-studio-lsp-api'
import { isRemoteSessionId } from '@/lib/code-studio/remoteSession'
import { REMOTE_UNAVAILABLE } from '@/components/code-studio/codeStudioCommands'
import { documentForModel, prepareDocument } from '@/components/code-studio/codeStudioLanguageFeatures'
import { openGeneratedText } from '@/stores/codeStudioGeneratedText'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'

const report = (message: string) => useCodeStudioLspStore.setState({ message })

/** Shows what the macro under the cursor expands to, in a read-only tab; otherwise says why it cannot. */
async function expandMacro(editor: Monaco.editor.ICodeEditor): Promise<void> {
  const model = editor.getModel()
  const position = editor.getPosition()
  const document = model && documentForModel(model)
  if (!document || !position) return
  if (document.generated) return report('This is already an expansion: expand macros from the source file.')
  if (isRemoteSessionId(document.document.sessionId)) return report(REMOTE_UNAVAILABLE)
  try {
    const prepared = await prepareDocument(model)
    if (!prepared) return report('rust-analyzer is not ready for this file yet.')
    const { sessionId, documentId } = prepared
    const { name, expansion } = await requestExpandMacro(sessionId, documentId, position.lineNumber, position.column)
    if (!expansion.trim()) return report(`${name} expands to nothing.`)
    const source = `// ${prepared.document.document.relativePath}:${position.lineNumber}`
    openGeneratedText({ sessionId, name: `Expansion of ${name}`, language: 'rust', content: `${source}\n\n${expansion}` })
  } catch (error) {
    report(error instanceof Error ? error.message : String(error))
  }
}

/** "Expand Macro" in the editor context menu, for Rust files only. */
export function installRustExpandMacro(editor: Monaco.editor.IStandaloneCodeEditor): void {
  editor.addAction({
    id: 'codeStudio.expandMacro', label: 'Expand Macro',
    precondition: "editorLangId == 'rust'", contextMenuGroupId: 'navigation', contextMenuOrder: 9,
    run: (target) => expandMacro(target),
  })
}
