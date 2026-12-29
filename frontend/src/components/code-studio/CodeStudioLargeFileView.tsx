import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { AlertTriangle, Lock, RotateCcw } from 'lucide-react'
import { readGoIDELargeFile, scanGoIDELargeFile } from '@/lib/code-studio-api'
import { BLOCK_ROWS, blockOfLine, cacheBlock, formatMegabytes, lineNumbers, type LargeFileBlocks, type LargeFilePosition } from '@/lib/code-studio/largeFile'
import type { GoIDEEditorDocument } from '@/stores/codeStudio'

const ROW_PX = 18
const WHEEL_LINES = 3
/** Oltre questa altezza i motori del browser troncano gli elementi: la barra diventa proporzionale. */
const MAX_TRACK_PX = 8_000_000
const FILE_START: LargeFilePosition = { offset: 0, line: 1, continued: false }

interface FileIndex { starts: readonly LargeFilePosition[]; rows: number; done: boolean; size: number; token: string }
const EMPTY_INDEX: FileIndex = { starts: [FILE_START], rows: 0, done: false, size: 0, token: '' }

/** File oltre il limite dell'editor, in sola lettura: si vede subito l'inizio mentre l'indice delle righe cresce. */
export function CodeStudioLargeFileView({ document }: { document: GoIDEEditorDocument }) {
  // Ricaricare riparte da zero: le posizioni valgono per una sola versione del file.
  const [version, setVersion] = useState(0)
  return <LargeFileRows key={`${document.document.id}:${version}`} document={document} onReload={() => setVersion((value) => value + 1)} />
}

function LargeFileRows({ document, onReload }: { document: GoIDEEditorDocument; onReload: () => void }) {
  const { sessionId, relativePath, name } = document.document
  const [index, setIndex] = useState(EMPTY_INDEX)
  const [blocks, setBlocks] = useState<LargeFileBlocks>(() => new Map())
  const [problem, setProblem] = useState<string | null>(null)
  const [changed, setChanged] = useState(false)
  const [top, setTop] = useState(0)
  const [height, setHeight] = useState(600)
  const viewRef = useRef<HTMLDivElement>(null)
  const barRef = useRef<HTMLDivElement>(null)
  const lineRef = useRef<HTMLInputElement>(null)
  const loading = useRef(new Set<number>())

  useEffect(() => {
    let cancelled = false
    const scan = async () => {
      let from = FILE_START
      let token = ''
      for (;;) {
        const part = await scanGoIDELargeFile(sessionId, relativePath, from)
        if (cancelled) return
        if (token && part.token !== token) { setChanged(true); return }
        token = part.token
        setIndex((current) => {
          const starts = [...current.starts, ...part.blocks]
          return { starts, rows: (starts.length - 1) * BLOCK_ROWS + part.rows, done: part.done, size: part.size, token }
        })
        if (part.done) return
        from = part.blocks[part.blocks.length - 1]
      }
    }
    scan().catch((error: unknown) => { if (!cancelled) setProblem(messageOf(error)) })
    return () => { cancelled = true }
  }, [relativePath, sessionId])

  const visible = Math.ceil(height / ROW_PX) + 1
  const maxTop = Math.max(0, index.rows - Math.floor(height / ROW_PX))
  const first = Math.floor(top)
  const firstBlock = Math.floor(first / BLOCK_ROWS)
  const lastBlock = Math.min(Math.floor((first + visible) / BLOCK_ROWS), index.starts.length - 1)

  useEffect(() => {
    if (changed || problem || !index.token) return
    for (let block = firstBlock; block <= lastBlock; block++) {
      if (blocks.has(block) || loading.current.has(block)) continue
      loading.current.add(block)
      readGoIDELargeFile(sessionId, relativePath, index.starts[block]).then((part) => {
        if (part.token === index.token) setBlocks((current) => cacheBlock(current, block, part.rows))
        else setChanged(true)
      }).catch((error: unknown) => setProblem(messageOf(error))).finally(() => loading.current.delete(block))
    }
  }, [blocks, changed, firstBlock, index, lastBlock, problem, relativePath, sessionId])

  useLayoutEffect(() => {
    const view = viewRef.current
    if (!view || typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(() => { if (view.clientHeight) setHeight(view.clientHeight) })
    observer.observe(view)
    return () => observer.disconnect()
  }, [])

  const move = useCallback((next: (current: number) => number) => setTop((current) => Math.min(maxTop, Math.max(0, next(current)))), [maxTop])
  const track = Math.min(MAX_TRACK_PX, index.rows * ROW_PX)
  const barTop = maxTop ? (top / maxTop) * Math.max(0, track - height) : 0
  useLayoutEffect(() => { if (barRef.current) barRef.current.scrollTop = barTop }, [barTop])

  const goToLine = async (value: number) => {
    if (!Number.isInteger(value) || value < 1) return
    const block = blockOfLine(index.starts, value)
    try {
      const rows = blocks.get(block) ?? (await readGoIDELargeFile(sessionId, relativePath, index.starts[block])).rows
      const row = lineNumbers(index.starts[block], rows).indexOf(value)
      // Oltre l'ultima riga si va in fondo.
      move(() => block * BLOCK_ROWS + (row < 0 ? rows.length : row))
      viewRef.current?.focus()
    } catch (error) { setProblem(messageOf(error)) }
  }

  const onKeyDown = (event: React.KeyboardEvent) => {
    const command = event.ctrlKey || event.metaKey
    if (command && event.key.toLowerCase() === 'g') { event.preventDefault(); lineRef.current?.select(); return }
    const page = Math.max(1, visible - 2)
    const steps: Record<string, (current: number) => number> = command || event.altKey
      ? { Home: () => 0, End: () => maxTop }
      : { ArrowUp: (row) => row - 1, ArrowDown: (row) => row + 1, PageUp: (row) => row - page, PageDown: (row) => row + page, Home: () => 0, End: () => maxTop }
    const step = steps[event.key]
    if (!step) return
    event.preventDefault()
    move(step)
  }

  const shown = useMemo(() => {
    const rows: { row: number; line: number | null; text: string }[] = []
    for (let block = firstBlock; block <= lastBlock; block++) {
      const content = blocks.get(block)
      if (!content) continue
      const numbers = lineNumbers(index.starts[block], content)
      content.forEach((item, offset) => {
        const row = block * BLOCK_ROWS + offset
        if (row >= first && row < first + visible) rows.push({ row, line: numbers[offset], text: item.text })
      })
    }
    return rows
  }, [blocks, first, firstBlock, index.starts, lastBlock, visible])
  const lastStart = index.starts[index.starts.length - 1]
  const scanned = index.size ? Math.min(99, Math.floor((lastStart.offset / index.size) * 100)) : 0
  const gutter = `${Math.max(4, String(lastStart.line + BLOCK_ROWS).length) + 2}ch`

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex h-8 shrink-0 items-center gap-3 border-b border-border-1 bg-surface-1 px-3 text-[11.5px] text-text-3">
        <span className="flex min-w-0 items-center gap-1.5 truncate" title="Files over 16 MB open read-only and are read in parts">
          <Lock size={11} aria-hidden="true" /> Large file{index.size > 0 && ` · ${formatMegabytes(index.size)}`} · read-only
        </span>
        <span role="status" className="ml-auto shrink-0 text-text-4">{index.done ? '' : `Indexing lines… ${scanned}%`}</span>
        <form className="flex shrink-0 items-center gap-1.5" onSubmit={(event) => { event.preventDefault(); void goToLine(Number(lineRef.current?.value)) }}>
          <label htmlFor={`large-file-line-${document.document.id}`}>Go to line</label>
          <input ref={lineRef} id={`large-file-line-${document.document.id}`} inputMode="numeric" className="h-5 w-24 rounded border border-border-1 bg-surface-2 px-1.5 font-mono text-[11px] text-text-1 focus:border-accent focus:outline-none" />
        </form>
      </div>
      {(changed || problem) && (
        <div role="alert" className="flex shrink-0 items-center gap-2 border-b border-warning/30 bg-warning/10 px-3 py-1.5 text-[11px] text-warning">
          <AlertTriangle size={12} aria-hidden="true" /> {problem ?? 'This file changed on disk.'}
          <button type="button" onClick={onReload} className="ml-auto flex items-center gap-1 rounded px-1.5 py-0.5 hover:bg-warning/10"><RotateCcw size={10} aria-hidden="true" /> Reload</button>
        </div>
      )}
      <div className="flex min-h-0 flex-1">
        <div
          ref={viewRef} role="region" aria-label={`${name}, read-only`} tabIndex={0} onKeyDown={onKeyDown}
          onWheel={(event) => { if (!event.ctrlKey && event.deltaY) { const rows = event.deltaMode === 0 ? event.deltaY / ROW_PX : event.deltaY * WHEEL_LINES; move((current) => current + rows) } }}
          className="relative min-w-0 flex-1 overflow-x-auto overflow-y-hidden bg-[var(--gs-island)] font-mono text-[12px] text-text-1 focus-visible:outline focus-visible:outline-1 focus-visible:-outline-offset-1 focus-visible:outline-accent"
        >
          <div className="absolute left-0 top-0 min-w-full" style={{ transform: `translateY(${-(top - first) * ROW_PX}px)`, height: visible * ROW_PX }}>
            {shown.map(({ row, line, text }) => (
              <div key={row} data-row={row} className="absolute left-0 flex whitespace-pre" style={{ top: (row - first) * ROW_PX, height: ROW_PX, lineHeight: `${ROW_PX}px` }}>
                <span aria-hidden="true" className="sticky left-0 shrink-0 select-none bg-[var(--gs-island)] pr-3 text-right text-text-4" style={{ width: gutter }}>{line ?? '↳'}</span>
                <span className="pr-4">{text}</span>
              </div>
            ))}
          </div>
        </div>
        <div
          ref={barRef} aria-hidden="true" className="w-3.5 shrink-0 overflow-y-scroll overflow-x-hidden"
          // Lo scorrimento che arriva da qui sopra riporta la stessa posizione: solo quello dell'utente sposta le righe.
          onScroll={(event) => { const at = event.currentTarget.scrollTop; if (Math.abs(at - barTop) > 1 && track > height) move(() => (at / (track - height)) * maxTop) }}
        >
          <div style={{ height: track }} />
        </div>
      </div>
    </div>
  )
}

function messageOf(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}
