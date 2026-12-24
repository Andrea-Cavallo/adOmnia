/**
 * DiffView.tsx — P2-07 Live Response Diff / Compare Mode
 *
 * Exports:
 *  - computeLineDiff(a, b)       → DiffEntry[]   (proper LCS algorithm)
 *  - DiffModal                   → side-by-side diff with summary + nav
 *  - DiffPickerModal             → tab picker + paste textarea
 */

import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { X, ChevronUp, ChevronDown, EyeOff, Eye, GitCompare, Copy, Download, Maximize2, Minimize2 } from 'lucide-react'
import { useTabsStore } from '@/stores/tabs'
import { useCollectionsStore } from '@/stores/collections'
import { cn } from '@/lib/utils'
import { useUiTranslation } from '@/lib/uiI18n'

// ─── Diff algorithm ───────────────────────────────────────────────────────────

export type DiffEntry =
  | { kind: 'context'; text: string; leftIdx: number; rightIdx: number }
  | { kind: 'removed'; text: string; leftIdx: number }
  | { kind: 'added'; text: string; rightIdx: number }

/**
 * LCS-based line diff. Falls back to naive all-removed / all-added for inputs
 * that would exceed ~4M DP cells (keeps the UI snappy for huge responses).
 */
const MAX_DIFF_LINES = 20_000

export function computeLineDiff(a: string[], b: string[]): DiffEntry[] {
  // Attacker-sized bodies must not allocate an unbounded LCS table or entry list.
  if (a.length > MAX_DIFF_LINES || b.length > MAX_DIFF_LINES) {
    const cap = (lines: string[], kind: 'removed' | 'added', side: 'leftIdx' | 'rightIdx') =>
      lines.slice(0, MAX_DIFF_LINES).map((text, i) => ({ kind, text, [side]: i + 1 }) as DiffEntry)
    return [...cap(a, 'removed', 'leftIdx'), ...cap(b, 'added', 'rightIdx')]
  }
  const n = a.length
  const m = b.length

  if (n * m > 4_000_000) {
    return [
      ...a.map((text, i) => ({ kind: 'removed' as const, text, leftIdx: i + 1 })),
      ...b.map((text, j) => ({ kind: 'added' as const, text, rightIdx: j + 1 })),
    ]
  }

  // Build LCS table
  const dp: number[][] = Array.from({ length: n + 1 }, () => new Array<number>(m + 1).fill(0))
  for (let i = 1; i <= n; i++) {
    for (let j = 1; j <= m; j++) {
      dp[i][j] = a[i - 1] === b[j - 1]
        ? dp[i - 1][j - 1] + 1
        : Math.max(dp[i - 1][j], dp[i][j - 1])
    }
  }

  // Backtrack to build diff entries
  const entries: DiffEntry[] = []
  let i = n, j = m
  while (i > 0 || j > 0) {
    if (i > 0 && j > 0 && a[i - 1] === b[j - 1]) {
      entries.unshift({ kind: 'context', text: a[i - 1], leftIdx: i, rightIdx: j })
      i--; j--
    } else if (j > 0 && (i === 0 || dp[i][j - 1] >= dp[i - 1][j])) {
      entries.unshift({ kind: 'added', text: b[j - 1], rightIdx: j })
      j--
    } else {
      entries.unshift({ kind: 'removed', text: a[i - 1], leftIdx: i })
      i--
    }
  }
  return entries
}

/** Collapse runs of context lines to ±CONTEXT_LINES around diff hunks. */
const CONTEXT_LINES = 3

export function collapseDiff(entries: DiffEntry[]): Array<DiffEntry | { kind: 'ellipsis'; count: number }> {
  // Mark which indices are "near a diff"
  const isDiff = entries.map((e) => e.kind !== 'context')
  const keep = new Set<number>()
  for (let i = 0; i < entries.length; i++) {
    if (isDiff[i]) {
      for (let k = Math.max(0, i - CONTEXT_LINES); k <= Math.min(entries.length - 1, i + CONTEXT_LINES); k++) {
        keep.add(k)
      }
    }
  }

  const result: Array<DiffEntry | { kind: 'ellipsis'; count: number }> = []
  let skipped = 0
  for (let i = 0; i < entries.length; i++) {
    if (keep.has(i)) {
      if (skipped > 0) {
        result.push({ kind: 'ellipsis', count: skipped })
        skipped = 0
      }
      result.push(entries[i])
    } else {
      skipped++
    }
  }
  if (skipped > 0) result.push({ kind: 'ellipsis', count: skipped })
  return result
}

// ─── Word-level diff ──────────────────────────────────────────────────────────

export type WordToken =
  | { kind: 'same'; text: string }
  | { kind: 'removed'; text: string }
  | { kind: 'added'; text: string }

export function computeWordDiff(a: string, b: string, side: 'left' | 'right'): WordToken[] {
  const ac = [...a]
  const bc = [...b]
  const n = ac.length
  const m = bc.length

  if (n * m > 200_000) {
    return side === 'left'
      ? [{ kind: 'removed', text: a }]
      : [{ kind: 'added', text: b }]
  }

  const dp: number[][] = Array.from({ length: n + 1 }, () => new Array<number>(m + 1).fill(0))
  for (let i = 1; i <= n; i++) {
    for (let j = 1; j <= m; j++) {
      dp[i][j] = ac[i - 1] === bc[j - 1]
        ? dp[i - 1][j - 1] + 1
        : Math.max(dp[i - 1][j], dp[i][j - 1])
    }
  }

  const leftTokens: WordToken[] = []
  const rightTokens: WordToken[] = []
  let i = n, j = m
  while (i > 0 || j > 0) {
    if (i > 0 && j > 0 && ac[i - 1] === bc[j - 1]) {
      leftTokens.unshift({ kind: 'same', text: ac[i - 1] })
      rightTokens.unshift({ kind: 'same', text: bc[j - 1] })
      i--; j--
    } else if (j > 0 && (i === 0 || dp[i][j - 1] >= dp[i - 1][j])) {
      rightTokens.unshift({ kind: 'added', text: bc[j - 1] })
      j--
    } else {
      leftTokens.unshift({ kind: 'removed', text: ac[i - 1] })
      i--
    }
  }
  return side === 'left' ? leftTokens : rightTokens
}

function InlineTokens({ tokens }: { tokens: WordToken[] }) {
  return (
    <>
      {tokens.map((tok, i) => {
        if (tok.kind === 'removed') {
          return <span key={i} className="bg-error/40 rounded-[2px]">{tok.text}</span>
        }
        if (tok.kind === 'added') {
          return <span key={i} className="bg-success/40 rounded-[2px]">{tok.text}</span>
        }
        return <span key={i}>{tok.text}</span>
      })}
    </>
  )
}

// ─── Unified view ─────────────────────────────────────────────────────────────

interface DiffUnifiedViewProps {
  displayEntries: Array<DiffEntry | { kind: 'ellipsis'; count: number }>
  containerRef: React.RefObject<HTMLDivElement | null>
}

function DiffUnifiedView({ displayEntries, containerRef }: DiffUnifiedViewProps) {
  return (
    <div ref={containerRef} className="flex-1 overflow-auto font-mono text-[11px] leading-5">
      {displayEntries.map((entry, idx) => {
        if (entry.kind === 'ellipsis') {
          return (
            <div key={idx} className="bg-surface-1 border-y border-border-1/40 px-3 py-0.5 text-[9px] text-text-4">
              … {entry.count} unchanged line{entry.count !== 1 ? 's' : ''} …
            </div>
          )
        }
        const isRemoved = entry.kind === 'removed'
        const isAdded = entry.kind === 'added'
        const lineNum = entry.kind === 'context'
          ? `${entry.leftIdx}`
          : isRemoved
          ? `${entry.leftIdx}`
          : `${entry.rightIdx}`

        return (
          <div
            key={idx}
            data-diff-row
            className={cn(
              'flex items-start',
              isRemoved ? 'bg-error/10' : isAdded ? 'bg-success/10' : '',
            )}
          >
            <span className="w-10 shrink-0 text-right pr-2 py-0.5 text-text-4 select-none border-r border-border-1/30 text-[9px]">
              {lineNum}
            </span>
            <span className={cn(
              'w-5 shrink-0 text-center py-0.5 select-none text-[10px]',
              isRemoved ? 'text-error' : isAdded ? 'text-success' : 'text-text-4',
            )}>
              {isRemoved ? '−' : isAdded ? '+' : ' '}
            </span>
            <span className={cn(
              'flex-1 px-2 py-0.5 whitespace-pre-wrap break-all',
              isRemoved ? 'text-error' : isAdded ? 'text-success' : 'text-text-2',
            )}>
              {entry.text}
            </span>
          </div>
        )
      })}
    </div>
  )
}

// ─── DiffModal ────────────────────────────────────────────────────────────────

interface DiffModalProps {
  leftLabel: string
  rightLabel: string
  leftBody: string
  rightBody: string
  title?: string
  leftDownloadName?: string
  rightDownloadName?: string
  defaultDiffOnly?: boolean
  onClose: () => void
}

function downloadTextFile(content: string, filename: string, mime = 'text/plain;charset=utf-8') {
  const blob = new Blob([content], { type: mime })
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = filename
  document.body.appendChild(anchor)
  anchor.click()
  anchor.remove()
  URL.revokeObjectURL(url)
}

export function DiffModal({
  leftLabel,
  rightLabel,
  leftBody,
  rightBody,
  title = 'Response Compare',
  leftDownloadName,
  rightDownloadName,
  defaultDiffOnly = true,
  onClose,
}: DiffModalProps) {
  const tr = useUiTranslation()
  const displayTitle = title === 'Response Compare' ? tr('Response Compare') : title
  const [diffOnly, setDiffOnly] = useState(defaultDiffOnly)
  const [diffPos, setDiffPos] = useState(0)
  const [viewMode, setViewMode] = useState<'side-by-side' | 'unified'>('side-by-side')
  const [fullscreen, setFullscreen] = useState(false)
  const containerRef = useRef<HTMLDivElement>(null)

  // Pretty-print JSON if possible
  const prettify = (s: string) => {
    try { return JSON.stringify(JSON.parse(s), null, 2) } catch { return s }
  }
  const leftPretty = useMemo(() => prettify(leftBody), [leftBody])
  const rightPretty = useMemo(() => prettify(rightBody), [rightBody])

  const allEntries = useMemo(
    () => computeLineDiff(leftPretty.split('\n'), rightPretty.split('\n')),
    [leftPretty, rightPretty],
  )

  const displayEntries = useMemo(
    () => (diffOnly ? collapseDiff(allEntries) : allEntries),
    [allEntries, diffOnly],
  )

  const addedCount = useMemo(() => allEntries.filter((e) => e.kind === 'added').length, [allEntries])
  const removedCount = useMemo(() => allEntries.filter((e) => e.kind === 'removed').length, [allEntries])
  const unchangedCount = useMemo(() => allEntries.filter((e) => e.kind === 'context').length, [allEntries])

  // Indices in displayEntries that are diff (not context / ellipsis)
  const diffPositions = useMemo(
    () => displayEntries.reduce<number[]>((acc, e, i) => {
      if (e.kind !== 'context' && e.kind !== 'ellipsis') acc.push(i)
      return acc
    }, []),
    [displayEntries],
  )

  const copyLeft = useCallback(() => {
    navigator.clipboard.writeText(leftPretty).catch(() => undefined)
  }, [leftPretty])

  const copyRight = useCallback(() => {
    navigator.clipboard.writeText(rightPretty).catch(() => undefined)
  }, [rightPretty])

  const scrollToDiff = useCallback((pos: number) => {
    if (!containerRef.current || diffPositions.length === 0) return
    const safePos = ((pos % diffPositions.length) + diffPositions.length) % diffPositions.length
    setDiffPos(safePos)
    const rows = containerRef.current.querySelectorAll<HTMLElement>('[data-diff-row]')
    rows[diffPositions[safePos]]?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
  }, [diffPositions])

  // Keyboard: Escape to close, n/p for next/prev diff
  useEffect(() => {
    const handler = (e: KeyboardEvent) => {
      if (e.key === 'Escape') { onClose(); return }
      if (e.key === 'n' && !e.ctrlKey && !e.metaKey) scrollToDiff(diffPos + 1)
      if (e.key === 'p' && !e.ctrlKey && !e.metaKey) scrollToDiff(diffPos - 1)
    }
    window.addEventListener('keydown', handler)
    return () => window.removeEventListener('keydown', handler)
  }, [onClose, scrollToDiff, diffPos])

  const identical = addedCount === 0 && removedCount === 0

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60" role="presentation" onClick={onClose}>
      <div
        className={cn(
          'bg-surface-0 border border-border-1 shadow-2xl flex flex-col',
          fullscreen
            ? 'h-screen w-screen rounded-none'
            : 'w-[min(96vw,1100px)] h-[min(90vh,760px)] rounded-xl',
        )}
        role="presentation" onClick={(e) => e.stopPropagation()}
      >
        {/* Header */}
        <div className="flex items-center gap-3 px-4 py-3 border-b border-border-1 flex-shrink-0">
          <GitCompare size={14} className="text-accent" />
          <span className="text-sm font-semibold text-text-1 flex-1 truncate">{displayTitle}</span>

          {/* Summary badges */}
          {identical ? (
            <span className="px-2 py-0.5 rounded text-[10px] font-medium bg-success/20 text-success">{tr('Identical')}</span>
          ) : (
            <>
              <span className="px-2 py-0.5 rounded text-[10px] font-mono bg-error/15 text-error">−{removedCount}</span>
              <span className="px-2 py-0.5 rounded text-[10px] font-mono bg-success/15 text-success">+{addedCount}</span>
              <span className="px-2 py-0.5 rounded text-[10px] font-mono bg-surface-3 text-text-3">~{unchangedCount}</span>
            </>
          )}

          <span className="w-px h-4 bg-border-2 mx-1" />

          {/* Side-by-side / Unified toggle */}
          <div className="flex items-center bg-surface-2 rounded p-0.5 text-[10px]">
            <button
              onClick={() => setViewMode('side-by-side')}
              className={cn('px-2 py-0.5 rounded transition-colors',
                viewMode === 'side-by-side' ? 'bg-surface-3 text-text-1' : 'text-text-4 hover:text-text-2')}
            >
              {tr('Side')}
            </button>
            <button
              onClick={() => setViewMode('unified')}
              className={cn('px-2 py-0.5 rounded transition-colors',
                viewMode === 'unified' ? 'bg-surface-3 text-text-1' : 'text-text-4 hover:text-text-2')}
            >
              {tr('Unified')}
            </button>
          </div>

          {/* Diff-only toggle */}
          <button
            onClick={() => setDiffOnly((v) => !v)}
            className={cn(
              'flex items-center gap-1.5 px-2 py-1 rounded text-[10px] transition-colors',
              diffOnly ? 'bg-accent/20 text-accent' : 'text-text-4 hover:text-text-1 hover:bg-surface-2',
            )}
            title={diffOnly ? tr('Show full file') : tr('Show only differences')}
          >
            {diffOnly ? <EyeOff size={11} /> : <Eye size={11} />}
            {diffOnly ? tr('Diff only') : tr('Full file')}
          </button>

          {(leftDownloadName || rightDownloadName) && (
            <>
              {leftDownloadName && (
                <button
                  onClick={() => downloadTextFile(leftPretty, leftDownloadName)}
                  className="flex items-center gap-1.5 px-2 py-1 rounded text-[10px] text-text-4 hover:text-text-1 hover:bg-surface-2"
                  title={tr('Download left side')}
                >
                  <Download size={11} /> {tr('Left')}
                </button>
              )}
              {rightDownloadName && (
                <button
                  onClick={() => downloadTextFile(rightPretty, rightDownloadName)}
                  className="flex items-center gap-1.5 px-2 py-1 rounded text-[10px] text-text-4 hover:text-text-1 hover:bg-surface-2"
                  title={tr('Download right side')}
                >
                  <Download size={11} /> {tr('Right')}
                </button>
              )}
            </>
          )}

          <button
            onClick={() => setFullscreen((value) => !value)}
            className="p-1 rounded text-text-4 hover:text-text-1 hover:bg-surface-2"
            title={fullscreen ? tr('Exit fullscreen') : tr('Fullscreen')}
          >
            {fullscreen ? <Minimize2 size={13} /> : <Maximize2 size={13} />}
          </button>

          {/* Prev / next diff */}
          {!identical && (
            <>
              <button
                onClick={() => scrollToDiff(diffPos - 1)}
                disabled={diffPositions.length === 0}
                className="p-1 rounded text-text-4 hover:text-text-1 hover:bg-surface-2 disabled:opacity-30"
                title={tr('Prev diff (p)')}
              >
                <ChevronUp size={13} />
              </button>
              <button
                onClick={() => scrollToDiff(diffPos + 1)}
                disabled={diffPositions.length === 0}
                className="p-1 rounded text-text-4 hover:text-text-1 hover:bg-surface-2 disabled:opacity-30"
                title={tr('Next diff (n)')}
              >
                <ChevronDown size={13} />
              </button>
            </>
          )}

          <button onClick={onClose} className="p-1 rounded text-text-4 hover:text-text-1 hover:bg-surface-2 ml-1">
            <X size={14} />
          </button>
        </div>

        {/* Column labels */}
        <div className="grid grid-cols-2 border-b border-border-1 bg-surface-1 flex-shrink-0">
          <div className="flex items-center justify-between px-3 py-1.5 border-r border-border-1">
            <span className="text-[10px] font-medium text-text-3 truncate">← {leftLabel}</span>
            <button
              onClick={copyLeft}
              className="p-0.5 rounded text-text-4 hover:text-text-1 hover:bg-surface-2 transition-colors flex-shrink-0 ml-2"
              title={tr('Copy left side')}
            >
              <Copy size={11} />
            </button>
          </div>
          <div className="flex items-center justify-between px-3 py-1.5">
            <span className="text-[10px] font-medium text-text-3 truncate">{rightLabel} →</span>
            <button
              onClick={copyRight}
              className="p-0.5 rounded text-text-4 hover:text-text-1 hover:bg-surface-2 transition-colors flex-shrink-0 ml-2"
              title={tr('Copy right side')}
            >
              <Copy size={11} />
            </button>
          </div>
        </div>

        {/* Diff body */}
        {viewMode === 'unified' ? (
          <DiffUnifiedView displayEntries={displayEntries} containerRef={containerRef} />
        ) : (
          <div ref={containerRef} className="flex-1 overflow-auto font-mono text-[11px] leading-5">
            {identical ? (
              <div className="flex items-center justify-center h-full text-text-3 text-xs gap-2">
                <span className="text-success text-lg">✓</span> {tr('Responses are identical')}
              </div>
            ) : (
              displayEntries.map((entry, idx) => {
                if (entry.kind === 'ellipsis') {
                  return (
                    <div key={idx} className="grid grid-cols-2 bg-surface-1 border-y border-border-1/40">
                      <div className="px-3 py-0.5 text-[9px] text-text-4 col-span-2">
                        … {entry.count} {entry.count === 1 ? tr('unchanged line') : tr('unchanged lines')} …
                      </div>
                    </div>
                  )
                }

                const isRemoved = entry.kind === 'removed'
                const isAdded = entry.kind === 'added'

                const leftNum = entry.kind === 'context' ? entry.leftIdx : (isRemoved ? entry.leftIdx : null)
                const rightNum = entry.kind === 'context' ? entry.rightIdx : (isAdded ? entry.rightIdx : null)
                const leftText = entry.kind !== 'added' ? entry.text : ''
                const rightText = entry.kind !== 'removed' ? entry.text : ''

                const leftTokens = isRemoved ? computeWordDiff(entry.text, '', 'left') : null
                const rightTokens = isAdded ? computeWordDiff('', entry.text, 'right') : null

                return (
                  <div key={idx} data-diff-row className="grid grid-cols-2">
                    {/* Left cell */}
                    <div className={cn(
                      'flex items-start border-r border-border-1/40',
                      isRemoved ? 'bg-error/10' : 'bg-transparent',
                    )}>
                      <span className="w-10 shrink-0 text-right pr-2 py-0.5 text-text-4 select-none border-r border-border-1/30 text-[9px]">
                        {leftNum ?? ''}
                      </span>
                      <span className={cn(
                        'flex-1 px-2 py-0.5 whitespace-pre-wrap break-all',
                        isRemoved ? 'text-error' : 'text-text-2',
                      )}>
                        {isRemoved && <span className="mr-1 text-error/60 select-none">−</span>}
                        {isRemoved && leftTokens
                          ? <InlineTokens tokens={leftTokens} />
                          : leftText}
                      </span>
                    </div>

                    {/* Right cell */}
                    <div className={cn(
                      'flex items-start',
                      isAdded ? 'bg-success/10' : 'bg-transparent',
                    )}>
                      <span className="w-10 shrink-0 text-right pr-2 py-0.5 text-text-4 select-none border-r border-border-1/30 text-[9px]">
                        {rightNum ?? ''}
                      </span>
                      <span className={cn(
                        'flex-1 px-2 py-0.5 whitespace-pre-wrap break-all',
                        isAdded ? 'text-success' : 'text-text-2',
                      )}>
                        {isAdded && <span className="mr-1 text-success/60 select-none">+</span>}
                        {isAdded && rightTokens
                          ? <InlineTokens tokens={rightTokens} />
                          : rightText}
                      </span>
                    </div>
                  </div>
                )
              })
            )}
          </div>
        )}

        {/* Footer hint */}
        {!identical && (
          <div className="flex items-center gap-3 px-4 py-1.5 border-t border-border-1 bg-surface-1 text-[9px] text-text-4 flex-shrink-0">
            <span>{tr('Press')} <kbd className="px-1 bg-surface-3 rounded">n</kbd> {tr('next diff')}</span>
            <span>{tr('Press')} <kbd className="px-1 bg-surface-3 rounded">p</kbd> {tr('prev diff')}</span>
            <span>{tr('Press')} <kbd className="px-1 bg-surface-3 rounded">Esc</kbd> {tr('to close')}</span>
          </div>
        )}
      </div>
    </div>
  )
}

// ─── DiffPickerModal ──────────────────────────────────────────────────────────

interface DiffPickerModalProps {
  /** The body of the response we're comparing FROM */
  currentTabId: string | null
  onConfirm: (body: string, label: string) => void
  onCancel: () => void
}

const METHOD_COLORS: Record<string, string> = {
  GET: 'text-method-get',
  QUERY: 'text-info',
  POST: 'text-method-post',
  PUT: 'text-method-put',
  PATCH: 'text-method-patch',
  DELETE: 'text-method-delete',
}

export function DiffPickerModal({ currentTabId, onConfirm, onCancel }: DiffPickerModalProps) {
  const tr = useUiTranslation()
  const tabs = useTabsStore((s) => s.tabs)
  const activeWorkspaceId = useCollectionsStore((s) => s.activeWorkspaceId)
  const [pasteText, setPasteText] = useState('')
  const [mode, setMode] = useState<'tabs' | 'paste'>('tabs')
  const textareaRef = useRef<HTMLTextAreaElement>(null)

  const candidateTabs = tabs.filter(
    (t) => (t.workspaceId ?? activeWorkspaceId) === activeWorkspaceId && t.id !== currentTabId && t.response && !t.response.error,
  )

  useEffect(() => {
    const handler = (e: KeyboardEvent) => { if (e.key === 'Escape') onCancel() }
    window.addEventListener('keydown', handler)
    return () => window.removeEventListener('keydown', handler)
  }, [onCancel])

  useEffect(() => {
    if (mode === 'paste') setTimeout(() => textareaRef.current?.focus(), 30)
  }, [mode])

  const submitPaste = () => {
    if (!pasteText.trim()) return
    onConfirm(pasteText.trim(), tr('Pasted text'))
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60" role="presentation" onClick={onCancel}>
      <div
        className="w-[min(90vw,560px)] bg-surface-1 border border-border-1 rounded-xl shadow-2xl flex flex-col"
        role="presentation" onClick={(e) => e.stopPropagation()}
      >
        {/* Header */}
        <div className="flex items-center gap-2 px-4 py-3 border-b border-border-1">
          <GitCompare size={14} className="text-accent" />
          <span className="text-sm font-semibold text-text-1 flex-1">{tr('Compare Response With…')}</span>
          <button onClick={onCancel} title={tr('Close')} className="p-1 rounded text-text-4 hover:text-text-1"><X size={14} /></button>
        </div>

        {/* Mode toggle */}
        <div className="flex border-b border-border-1">
          <button
            onClick={() => setMode('tabs')}
            className={cn(
              'flex-1 py-2 text-xs font-medium transition-colors',
              mode === 'tabs'
                ? 'text-text-1 border-b-2 border-accent'
                : 'text-text-3 hover:text-text-2',
            )}
          >
            {tr('Open Tabs')} ({candidateTabs.length})
          </button>
          <button
            onClick={() => setMode('paste')}
            className={cn(
              'flex-1 py-2 text-xs font-medium transition-colors',
              mode === 'paste'
                ? 'text-text-1 border-b-2 border-accent'
                : 'text-text-3 hover:text-text-2',
            )}
          >
            {tr('Paste Text')}
          </button>
        </div>

        {/* Content */}
        <div className="p-4">
          {mode === 'tabs' && (
            candidateTabs.length === 0 ? (
              <div className="text-center py-6 text-text-3 text-xs">
                <p className="mb-1">{tr('No other tabs with responses found.')}</p>
                <p className="text-text-4">{tr('Send requests in other tabs, then come back to compare.')}</p>
                <button
                  onClick={() => setMode('paste')}
                  className="mt-3 text-accent hover:text-accent/80 underline text-xs"
                >
                  {tr('Paste a response body instead →')}
                </button>
              </div>
            ) : (
              <div className="flex flex-col gap-1 max-h-64 overflow-auto">
                {candidateTabs.map((tab) => {
                  const resp = tab.response!
                  const statusOk = resp.status >= 200 && resp.status < 300
                  return (
                    <button
                      key={tab.id}
                      onClick={() => onConfirm(
                        resp.body,
                        `${tab.request.method} ${tab.request.name || tab.request.url || 'Untitled'} (${resp.status})`,
                      )}
                      className="flex items-center gap-2.5 px-3 py-2 bg-surface-2 hover:bg-surface-3 rounded border border-border-1 hover:border-border-2 transition-colors text-left group"
                    >
                      <span className={cn('text-[9px] font-bold shrink-0 w-14', METHOD_COLORS[tab.request.method] ?? 'text-text-3')}>
                        {tab.request.method}
                      </span>
                      <span className="flex-1 text-xs text-text-1 truncate">
                        {tab.request.name || tab.request.url || tr('Untitled')}
                      </span>
                      <span className={cn(
                        'shrink-0 text-[10px] px-1.5 py-0.5 rounded font-mono',
                        statusOk ? 'bg-success/15 text-success' : 'bg-error/15 text-error',
                      )}>
                        {resp.status}
                      </span>
                      <span className="shrink-0 text-[10px] text-text-4">{resp.ms}ms</span>
                      <span className="shrink-0 text-[10px] text-accent opacity-0 group-hover:opacity-100 transition-opacity">
                        {tr('Compare')} →
                      </span>
                    </button>
                  )
                })}
              </div>
            )
          )}

          {mode === 'paste' && (
            <div className="flex flex-col gap-2">
              <p className="text-[10px] text-text-4">{tr('Paste any response body (JSON, text, XML…)')}</p>
              <textarea
                ref={textareaRef}
                value={pasteText}
                onChange={(e) => setPasteText(e.target.value)}
                placeholder={`{\n  "example": "paste your response here"\n}`}
                rows={8}
                className="w-full px-3 py-2 bg-surface-2 border border-border-2 rounded text-xs font-mono text-text-1 outline-none focus:border-accent resize-none"
                spellCheck={false}
              />
              <div className="flex justify-end gap-2">
                <button
                  onClick={onCancel}
                  className="px-3 py-1.5 rounded text-xs text-text-3 hover:text-text-1 border border-border-2 hover:border-border-1"
                >
                  {tr('Cancel')}
                </button>
                <button
                  onClick={submitPaste}
                  disabled={!pasteText.trim()}
                  className="px-4 py-1.5 rounded text-xs bg-accent text-white font-medium disabled:opacity-40 flex items-center gap-1.5"
                >
                  <GitCompare size={11} /> {tr('Compare')}
                </button>
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
