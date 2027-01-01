import { lineDiff } from './codeStudioLineDiff'

/**
 * Righe di HEAD (1-based) della funzione che nel testo attuale occupa startLine..endLine: Git conosce
 * solo quelle. null se la funzione è nuova, cioè nessuna sua riga esiste in HEAD.
 */
export function headRange(headText: string, currentText: string, startLine: number, endLine: number): { start: number; end: number } | null {
  const hunks = lineDiff(headText, currentText)
  const hunkAt = (line: number) => hunks.find(({ newStart, newEnd }) => newStart <= line && line <= newEnd)
  const toHead = (line: number) => {
    const before = hunks.findLast(({ newEnd }) => newEnd < line)
    return before ? line - before.newEnd + before.oldEnd : line
  }
  // Una parentesi o una riga vuota uguale non prova nulla: servono lettere o cifre.
  const kept = currentText.split(/\r?\n/).slice(startLine - 1, endLine)
    .flatMap((text, index) => (/[\p{L}\p{N}]/u.test(text) && !hunkAt(startLine + index) ? [startLine + index] : []))
  if (kept.length === 0) return null
  const first = kept[0]
  const last = kept[kept.length - 1]
  // Ai bordi modificati si aggiungono al massimo tante righe quante ne ha la funzione attuale: un
  // blocco di differenze può comprendere anche una funzione vicina cancellata.
  return {
    start: Math.max(hunkAt(startLine)?.oldStart ?? toHead(startLine), toHead(first) - (first - startLine)),
    end: Math.min(hunkAt(endLine)?.oldEnd ?? toHead(endLine), toHead(last) + (endLine - last)),
  }
}
