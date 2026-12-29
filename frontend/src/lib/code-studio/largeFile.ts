import type { GoIDEEditorDocument } from '@/stores/codeStudioTypes'

/** Un file oltre il limite dell'editor: il backend lo classifica così e ne serve le righe a blocchi. */
export const LARGE_TEXT_LANGUAGE = 'large-text'
/** Righe per blocco, come largefile.BlockRows nel backend. */
export const BLOCK_ROWS = 512
/** Blocchi tenuti in memoria: al massimo 1 MiB ciascuno. */
const MAX_CACHED_BLOCKS = 24

export interface LargeFilePosition { offset: number; line: number; continued: boolean }
export interface LargeFileRow { text: string; continued: boolean }
export type LargeFileBlocks = ReadonlyMap<number, readonly LargeFileRow[]>

export function isLargeTextDocument(document: GoIDEEditorDocument | null): boolean {
  return document?.document.language === LARGE_TEXT_LANGUAGE
}

/** Aggiunge un blocco e scarta quelli più lontani da quelli visibili. */
export function cacheBlock(blocks: LargeFileBlocks, index: number, rows: readonly LargeFileRow[]): LargeFileBlocks {
  const near = [...blocks].filter(([key]) => key !== index).sort(([a], [b]) => Math.abs(a - index) - Math.abs(b - index))
  return new Map([[index, rows], ...near.slice(0, MAX_CACHED_BLOCKS - 1)])
}

/** Numero di riga di ogni riga del blocco; null dove continua la precedente. */
export function lineNumbers(start: LargeFilePosition, rows: readonly LargeFileRow[]): (number | null)[] {
  let line = start.continued ? start.line : start.line - 1
  return rows.map((row) => row.continued ? null : ++line)
}

/** Ultimo blocco che comincia prima della riga cercata o al suo inizio. */
export function blockOfLine(starts: readonly LargeFilePosition[], line: number): number {
  let low = 0
  let high = starts.length - 1
  while (low < high) {
    const middle = Math.ceil((low + high) / 2)
    const start = starts[middle]
    if (start.line < line || (start.line === line && !start.continued)) low = middle
    else high = middle - 1
  }
  return low
}

export function formatMegabytes(bytes: number): string {
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`
}
