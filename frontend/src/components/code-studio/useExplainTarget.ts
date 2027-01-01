import { useEffect, useMemo, useState } from 'react'
import type { monaco } from '@/lib/monacoSetup'
import type { GoIDESymbolNode } from '@/lib/code-studio-lsp-api'
import { explainTargetAt, type ExplainTarget, type ScopedExplainTarget } from '@/lib/code-studio/explainTarget'
import type { GoIDEEditorDocument } from '@/stores/codeStudio'
import { editorModelUri } from './codeStudioModelUri'
import { symbolPathAt, useCurrentCodeStudioSymbols } from './codeStudioSymbols'

// Più del ritardo di codeStudioBufferSync: allo scadere il buffer dello store contiene già le modifiche.
const SETTLE_MS = 400

/** Percorso dei nomi fino alla funzione, con l'ordinale tra i fratelli omonimi. */
function symbolScope(symbols: GoIDESymbolNode[], chain: GoIDESymbolNode[], target: ExplainTarget): string {
  const end = chain.findIndex(({ selectionRange }) => selectionRange.startLine === target.line && selectionRange.startColumn === target.column)
  return chain.slice(0, end + 1).map((node, index) => {
    const siblings = index === 0 ? symbols : chain[index - 1].children ?? []
    return `${node.name}#${siblings.filter((item) => item.name === node.name).indexOf(node)}`
  }).join('/')
}

function scopedTargetAt(symbols: GoIDESymbolNode[], line: number, column: number, buffer: string, language: string): ScopedExplainTarget | null {
  const lines = buffer.split(/\r?\n/)
  const at = (position: number) => {
    const chain = symbolPathAt(symbols, line, position)
    const target = explainTargetAt(chain, lines, language)
    return target && { ...target, scope: symbolScope(symbols, chain, target) }
  }
  const target = at(column)
  if (target?.line === line) return target
  // "export const f = …": il simbolo comincia dal nome, ma tutta la riga è la sua dichiarazione.
  const end = lines[line - 1]?.length ?? 0
  const declared = at(end + 1) ?? at(end) // Senza il punto e virgola finale.
  return declared?.line === line && column <= declared.column ? declared : target
}

function sameTarget(a: ScopedExplainTarget | null | undefined, b: ScopedExplainTarget | null | undefined): boolean {
  if (!a || !b) return a === b
  return a.scope === b.scope && a.name === b.name && a.kind === b.kind && a.line === b.line && a.column === b.column
    && a.startLine === b.startLine && a.endLine === b.endLine && a.body === b.body
}

/**
 * La funzione attorno al cursore, 400 ms dopo l'ultimo spostamento. null: il cursore è fuori da ogni
 * funzione. undefined: non si sa ancora (modifica in corso, simboli più vecchi del testo).
 * Lo stesso oggetto finché la funzione non cambia, così chi lo usa non ripete le richieste.
 */
export function useExplainTarget(editor: monaco.editor.IStandaloneCodeEditor | null, document: GoIDEEditorDocument): ScopedExplainTarget | null | undefined {
  const { buffer } = document
  const { language } = document.document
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
    () => symbols && caret?.uri === uri ? scopedTargetAt(symbols, caret.line, caret.column, buffer, language) : undefined,
    [symbols, caret, uri, buffer, language],
  )
  const [target, setTarget] = useState(found)
  if (sameTarget(target, found)) return target
  setTarget(found)
  return found
}
