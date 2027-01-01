import { useEffect, useMemo, useState } from 'react'
import type { monaco } from '@/lib/monacoSetup'
import { explainTargetAt, type ExplainTarget } from '@/lib/code-studio/explainTarget'
import type { GoIDEEditorDocument } from '@/stores/codeStudio'
import { editorModelUri } from './codeStudioModelUri'
import { symbolPathAt, useCurrentCodeStudioSymbols } from './codeStudioSymbols'

// Più del ritardo di codeStudioBufferSync: allo scadere il buffer dello store contiene già le modifiche.
const SETTLE_MS = 400

function sameTarget(a: ExplainTarget | null | undefined, b: ExplainTarget | null | undefined): boolean {
  if (!a || !b) return a === b
  return a.name === b.name && a.kind === b.kind && a.line === b.line && a.column === b.column
    && a.startLine === b.startLine && a.endLine === b.endLine && a.body === b.body
}

/**
 * La funzione attorno al cursore, 400 ms dopo l'ultimo spostamento. null: il cursore è fuori da ogni
 * funzione. undefined: non si sa ancora (modifica in corso, simboli più vecchi del testo).
 * Lo stesso oggetto finché la funzione non cambia, così chi lo usa non ripete le richieste.
 */
export function useExplainTarget(editor: monaco.editor.IStandaloneCodeEditor | null, document: GoIDEEditorDocument): ExplainTarget | null | undefined {
  const { buffer } = document
  const uri = editorModelUri(document.document)
  const symbols = useCurrentCodeStudioSymbols(document)
  const [caret, setCaret] = useState<{ uri: string; line: number; column: number } | null>(null)

  useEffect(() => {
    if (!editor) return
    let timer: number | undefined
    const schedule = () => {
      window.clearTimeout(timer)
      timer = window.setTimeout(() => {
        const position = editor.getPosition()
        if (position && editor.getModel()?.uri.toString() === uri) setCaret({ uri, line: position.lineNumber, column: position.column })
      }, SETTLE_MS)
    }
    // Il testo è cambiato: ciò che si sapeva della funzione non vale più, da subito.
    const restart = () => { setCaret(null); schedule() }
    schedule()
    const subscriptions = [editor.onDidChangeCursorPosition(schedule), editor.onDidChangeModelContent(restart), editor.onDidChangeModel(restart)]
    return () => {
      window.clearTimeout(timer)
      subscriptions.forEach((subscription) => subscription.dispose())
    }
  }, [editor, uri])

  const found = useMemo(
    () => symbols && caret?.uri === uri ? explainTargetAt(symbolPathAt(symbols, caret.line, caret.column), buffer.split(/\r?\n/)) : undefined,
    [symbols, caret, uri, buffer],
  )
  const [target, setTarget] = useState(found)
  if (sameTarget(target, found)) return target
  setTarget(found)
  return found
}
