import type { GoIDESymbolNode } from '@/lib/code-studio-lsp-api'

export interface ExplainTarget {
  name: string
  kind: 'function' | 'method' | 'constructor'
  /** Inizio di selectionRange, per le chiamate LSP. */
  line: number
  column: number
  /** Dichiarazione intera. */
  startLine: number
  endLine: number
  body: string
}

/** scope identifica la funzione nel file e resta uguale se le righe si spostano. */
export interface ScopedExplainTarget extends ExplainTarget { scope: string }

// SymbolKind LSP dei simboli che si possono spiegare.
const CALLABLE = new Map<number, ExplainTarget['kind']>([[6, 'method'], [9, 'constructor'], [12, 'function']])

/** La funzione più interna della catena di simboli (dal più esterno al più interno) attorno al cursore. */
export function explainTargetAt(chain: GoIDESymbolNode[], lines: string[]): ExplainTarget | null {
  const node = chain.findLast((item) => CALLABLE.has(item.kind))
  const kind = node && CALLABLE.get(node.kind)
  if (!node || !kind) return null
  const { startLine, endLine } = node.range
  return {
    name: node.name,
    kind,
    line: node.selectionRange.startLine,
    column: node.selectionRange.startColumn,
    startLine,
    endLine,
    body: lines.slice(startLine - 1, endLine).join('\n'),
  }
}

// FNV-1a a 32 bit: basta per accorgersi che il corpo è cambiato.
function hash(text: string): string {
  let value = 0x811c9dc5
  for (let index = 0; index < text.length; index++) {
    value = Math.imul(value ^ text.charCodeAt(index), 0x01000193)
  }
  return (value >>> 0).toString(36)
}

/** Chiave della spiegazione: distingue funzioni identiche nello stesso file e non contiene la riga, così resta valida se la funzione si sposta. */
export function explainKey(projectPath: string, relativePath: string, target: ScopedExplainTarget): string {
  return [projectPath, relativePath, target.scope, hash(target.body)].join('\u0000')
}
