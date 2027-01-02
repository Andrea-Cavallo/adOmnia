/** Ritrova nel testo di adesso il codice letto da una simulazione. */
import type { GoIDESymbolNode } from '@/lib/code-studio-lsp-api'
import { explainTargetAt, scopeSegment, type ScopedExplainTarget } from './explainTarget'
import type { FakeRunSource } from './fakeRunTypes'

const unix = (text: string): string => (text.includes('\r') ? text.replace(/\r\n/g, '\n') : text)

/** Riga (1-based) in cui text contiene code come righe intere, la più vicina a near; null se non c'è più. */
export function locateCode(text: string, code: string, near: number): number | null {
  const lines = `\n${unix(text)}\n`
  const wanted = `\n${unix(code)}\n`
  let best: number | null = null
  let line = 1
  let counted = 0
  for (let at = lines.indexOf(wanted); at >= 0; at = lines.indexOf(wanted, at + 1)) {
    for (let index = lines.indexOf('\n', counted + 1); index >= 0 && index <= at; index = lines.indexOf('\n', index + 1)) { line++; counted = index }
    if (best === null || Math.abs(line - near) < Math.abs(best - near)) best = line
  }
  return best
}

/** Le righe intere del buffer che contengono code; null se il buffer a quelle righe dice altro. */
export function wholeLines(buffer: string, code: string, startLine: number): string | null {
  const text = unix(code)
  const lines = unix(buffer).split('\n').slice(startLine - 1, startLine - 1 + text.split('\n').length).join('\n')
  return lines.includes(text) ? lines : null
}

/** La stessa funzione dopo modifiche sopra o sotto di lei; null se è cambiata lei. */
export function relocateTarget(target: ScopedExplainTarget, buffer: string): ScopedExplainTarget | null {
  const startLine = locateCode(buffer, target.body, target.startLine)
  if (startLine === null) return null
  const moved = startLine - target.startLine
  return moved === 0 ? target : { ...target, startLine, line: target.line + moved, endLine: target.endLine + moved }
}

function chainOf(level: GoIDESymbolNode[], scope: string): GoIDESymbolNode[] | null {
  for (const node of level) {
    const segment = scopeSegment(level, node)
    if (scope === segment) return [node]
    const rest = scope.startsWith(`${segment}/`) ? chainOf(node.children ?? [], scope.slice(segment.length + 1)) : null
    if (rest) return [node, ...rest]
  }
  return null
}

/** La funzione modificata, ritrovata dal suo posto tra i simboli aggiornati. */
export function targetByScope(symbols: GoIDESymbolNode[], scope: string, buffer: string, language: string): ScopedExplainTarget | null {
  const chain = chainOf(symbols, scope)
  const target = chain && explainTargetAt(chain, unix(buffer).split('\n'), language)
  return target && target.line === chain[chain.length - 1].selectionRange.startLine ? { ...target, scope } : null
}

/** La riga di adesso di una riga letta dalla simulazione; null se quel codice è cambiato. */
export function currentLine(buffer: string, source: FakeRunSource, line: number): number | null {
  const startLine = locateCode(buffer, source.code, source.startLine)
  return startLine === null ? null : startLine + line - source.startLine
}
