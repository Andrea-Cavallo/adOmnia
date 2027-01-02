import type { GoIDESymbolNode } from '@/lib/code-studio-lsp-api'
import { isJsCallback, isJsFunctionValue } from './jsFunctionSymbols'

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
// Variabili e campi: solo in JavaScript e TypeScript, e solo se contengono una funzione.
const JS_VALUE = new Map<number, ExplainTarget['kind']>([[7, 'method'], [8, 'method'], [13, 'function'], [14, 'function']])
const JS_LANGUAGES = new Set(['typescript', 'javascript'])

function callableKind(node: GoIDESymbolNode, lines: string[], language: string): ExplainTarget['kind'] | undefined {
  if (!JS_LANGUAGES.has(language)) return CALLABLE.get(node.kind)
  if (isJsCallback(node.name)) return undefined
  const kind = JS_VALUE.get(node.kind)
  if (!kind) return CALLABLE.get(node.kind)
  const { startLine, startColumn } = node.selectionRange
  const declaration = lines.slice(startLine - 1, node.range.endLine).join('\n').slice(startColumn - 1)
  return isJsFunctionValue(node.name, declaration) ? kind : undefined
}

/** La funzione più interna della catena di simboli (dal più esterno al più interno) attorno al cursore. */
export function explainTargetAt(chain: GoIDESymbolNode[], lines: string[], language: string): ExplainTarget | null {
  const node = chain.findLast((item) => callableKind(item, lines, language))
  const kind = node && callableKind(node, lines, language)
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

/** Un passo di scope: il nome con l'ordinale tra i fratelli omonimi. */
export function scopeSegment(siblings: GoIDESymbolNode[], node: GoIDESymbolNode): string {
  return `${node.name}#${siblings.filter((item) => item.name === node.name).indexOf(node)}`
}

/** La funzione, qualunque sia il suo corpo. */
export function functionKey(projectPath: string, relativePath: string, { scope }: Pick<ScopedExplainTarget, 'scope'>): string {
  return [projectPath, relativePath, scope].join('\u0000')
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
  return `${functionKey(projectPath, relativePath, target)}\u0000${hash(target.body)}`
}
