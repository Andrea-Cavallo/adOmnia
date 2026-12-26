import { useEffect, useRef, useState, type ReactNode } from 'react'
import { ScrollText, AlignLeft, ChevronDown, FilePlus2, Play, Save, Square, Terminal, X, Zap, CheckCircle2, AlertCircle, Plus, Gauge, LayoutTemplate, Sparkles } from 'lucide-react'
import { cn } from '@/lib/utils'
import {
  caretPosition, highlightedJson, highlightedSql, jsonValidity,
  type QueryTab,
} from './dbShared'
import { sqlCompletions, type SqlColumnTypes, type SqlCompletion, type SqlCompletionContext, type SqlCompletionItem, type SqlSchema } from './sqlComplete'
import { jsonCompletions, type JsonCompleteContext } from './jsonComplete'
import { activeStop, parseSnippet, renderSnippetText, type ParsedSnippet } from './snippet'
import { splitStatements, statementAt, type DbKind, type QueryInterpretation } from './queryInterpreter'
import { indentQuery, newlineQuery } from './queryEditing'
import { applyChip, suggestChips } from './queryChips'

/** A template to expand in the editor; `token` changes on every request so the same body can be inserted twice. */
export interface SnippetRequest {
  token: number
  body: string
}

/** How a Ctrl+Enter run is scoped on SQL scripts (FIX.md DB-3.2.4). */
export type RunScope = 'selection' | 'statement' | 'all'

interface SnippetSession {
  parsed: ParsedSnippet
  /** Current span of each tab position (index 0 = position 1), kept in step with the user's typing. */
  spans: { start: number; end: number }[]
  current: number
}

interface QueryEditorProps {
  /** Connection the query runs against; picked from `connectionNames`. */
  connectionId: string
  onSelectConnection: (id: string) => void
  /** Open query library panel, null when closed. */
  library: 'Log' | null
  onLibrary: (library: 'Log' | null) => void
  connectionNames?: Record<string, string>
  onMoveTab?: (from: string, to: string) => void
  tabs: QueryTab[]
  activeTabId: string
  query: string
  isMongo: boolean
  isRedis?: boolean
  isElastic?: boolean
  dangerous: boolean
  varsCount: number
  limit: number
  timeoutMs: number
  running: boolean
  /** Aborts the running request: the backend cancels the statement through its context. */
  onStop?: () => void
  focusToken: number
  /** table → columns, drives SQL completion (empty until the schema is loaded). */
  schema: SqlSchema
  onSelectTab: (id: string) => void
  onAddTab: () => void
  onCloseTab: (id: string) => void
  onChangeQuery: (q: string) => void
  onSetLimit: (n: number) => void
  onSetTimeout: (ms: number) => void
  /** analyze: EXPLAIN ANALYZE (runs the query; Postgres/MySQL only). */
  onRun: (explain: boolean, analyze?: boolean) => void
  canAnalyze: boolean
  onFormat: () => void
  onSave: () => void
  /** Driver id for the interpreter and the chips. */
  driver: DbKind
  /** What the query does and how risky it is, from `interpret()`; null while the editor is empty. */
  interpretation: QueryInterpretation | null
  /** Context for Mongo/Redis JSON completion. */
  jsonContext: JsonCompleteContext | null
  /** table → column → type for SQL completion details. */
  columnTypes: SqlColumnTypes
  /** Schemas/keyspaces and built-in functions for SQL completion. */
  completionContext?: SqlCompletionContext
  snippetRequest: SnippetRequest | null
  /** Called once the request has been expanded, so the owner can drop it. */
  onSnippetApplied: () => void
  consoleOpen: boolean
  onToggleConsole: () => void
  /** Settings has a verified AI provider: only then is "Ask AI" offered. */
  aiAvailable: boolean
  aiOpen: boolean
  onToggleAi: () => void
  /** Runs a part of the script: the selection, the statement under the caret or every statement in turn. */
  onRunScript: (scope: RunScope, text: string) => void
}

const LINE_HEIGHT = 21
const RISK_BADGE: Record<QueryInterpretation['risk'], { label: string; className: string }> = {
  read: { label: 'Read', className: 'bg-success/15 text-success' },
  write: { label: 'Write', className: 'bg-warning/15 text-warning' },
  destructive: { label: 'Destructive', className: 'bg-error/15 text-error' },
}
const PAD = 12
const KIND_STYLE: Record<SqlCompletionItem['kind'], string> = {
  table: 'text-accent',
  column: 'text-success',
  keyword: 'text-text-3',
  schema: 'text-warning',
  function: 'text-info',
}

function charWidth(el: HTMLElement): number {
  const ctx = document.createElement('canvas').getContext('2d')
  if (!ctx) return 7.5
  ctx.font = getComputedStyle(el).font
  return ctx.measureText('0000000000').width / 10 || 7.5
}

const LIMIT_OPTIONS = [100, 200, 500, 1000, 5000]
const TIMEOUT_OPTIONS = [10000, 30000, 60000, 120000]

function ToolButton({ icon, label, onClick, disabled, active }: { icon: ReactNode; label: string; onClick?: () => void; disabled?: boolean; active?: boolean }) {
  return (
    <button
      onClick={onClick}
      aria-label={label}
      title={label}
      disabled={disabled}
      className={cn(
        'flex h-7 items-center gap-1.5 rounded-md px-2.5 text-[11.5px] font-medium transition-colors disabled:opacity-40',
        active ? 'bg-accent/15 text-accent' : 'text-text-2 hover:bg-surface-2 hover:text-text-1'
      )}
    >
      {icon} <span className="db-action-label">{label}</span>
    </button>
  )
}

export function QueryEditor(props: QueryEditorProps) {
  const {
    tabs, activeTabId, query, isMongo, dangerous, varsCount, limit, timeoutMs, running, focusToken, schema,
    onSelectTab, onAddTab, onCloseTab, onChangeQuery, onSetLimit, onSetTimeout, onRun, onFormat, onSave, canAnalyze,
  } = props
  const isJson = isMongo || !!props.isRedis || !!props.isElastic
  const { driver, interpretation, jsonContext, columnTypes, completionContext, snippetRequest, consoleOpen, onToggleConsole, onRunScript } = props

  const tabsRef = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const strip = tabsRef.current
    if (!strip) return
    const reveal = () => {
      const tab = strip.querySelector('[aria-selected="true"]')?.parentElement
      if (!tab) return
      const bounds = strip.getBoundingClientRect()
      const rect = tab.getBoundingClientRect()
      if (rect.left < bounds.left) strip.scrollLeft += rect.left - bounds.left
      else if (rect.right > bounds.right) strip.scrollLeft += rect.right - bounds.right
    }
    reveal()
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(reveal)
    observer.observe(strip)
    return () => observer.disconnect()
  }, [activeTabId, tabs.length])

  const taRef = useRef<HTMLTextAreaElement>(null)
  const escaped = useRef(false)
  const session = useRef<SnippetSession | null>(null)
  const [caret, setCaret] = useState({ line: 1, col: 1 })
  const [runMenu, setRunMenu] = useState(false)
  const [completion, setCompletion] = useState<(SqlCompletion & { caret: number }) | null>(null)
  const [selected, setSelected] = useState(0)
  const lineCount = Math.max(query.split('\n').length, 1)
  const validity = isJson ? jsonValidity(query) : null
  const chips = suggestChips(driver, query, interpretation)

  useEffect(() => {
    taRef.current?.focus()
  }, [focusToken])

  // A tab switch or a new connection ends any snippet in progress: its offsets belong to the old buffer.
  useEffect(() => { session.current = null }, [activeTabId, focusToken])

  const updateCaret = () => {
    const el = taRef.current
    if (el) setCaret(caretPosition(query, el.selectionStart))
  }

  /** Moves the selection to a tab position of the running snippet; ends the snippet past the last one. */
  const goToStop = (position: number) => {
    const s = session.current
    const el = taRef.current
    if (!s || !el) return
    if (position < 1 || position > s.spans.length) { session.current = null; setCompletion(null); return }
    s.current = position
    const span = s.spans[position - 1]
    const stop = activeStop(s.parsed, position)
    requestAnimationFrame(() => {
      el.focus()
      el.setSelectionRange(span.start, span.end)
      updateCaret()
      if (stop?.choices && stop.choices.length > 1) {
        setCompletion({ start: span.start, prefix: '', caret: span.end, items: stop.choices.map((label) => ({ label, kind: 'keyword' as const })) })
        setSelected(0)
      } else {
        setCompletion(null)
      }
    })
  }

  // Expands a console template: the buffer gets the default text, then Tab walks the stops.
  useEffect(() => {
    if (!snippetRequest) return
    const parsed = parseSnippet(snippetRequest.body)
    const text = renderSnippetText(parsed, {})
    const spans = Array.from({ length: parsed.stops }, (_, i) => activeStop(parsed, i + 1) ?? { start: text.length, end: text.length })
    onChangeQuery(text)
    session.current = spans.length ? { parsed, spans, current: 1 } : null
    if (spans.length) goToStop(1)
    else requestAnimationFrame(() => { const el = taRef.current; if (el) { el.focus(); el.setSelectionRange(text.length, text.length) } })
    // Consumed: a remount of the editor (for example back from the Mongo explorer) must not replay it over the user's edits.
    props.onSnippetApplied()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [snippetRequest?.token])

  /** Keeps the snippet spans aligned with an edit; typing outside the active stop ends the snippet. */
  const trackSnippetEdit = (previous: string, next: string, caretAt: number) => {
    const s = session.current
    if (!s) return
    const active = s.spans[s.current - 1]
    const delta = next.length - previous.length
    if (!active || caretAt < active.start || caretAt > active.end + Math.max(delta, 0)) { session.current = null; return }
    const oldEnd = active.end
    s.spans = s.spans.map((span, i) => {
      if (i === s.current - 1) return { start: span.start, end: Math.max(span.start, span.end + delta) }
      return span.start >= oldEnd ? { start: span.start + delta, end: span.end + delta } : span
    })
  }

  const suggest = (value: string, caretAt: number, explicit = false) => {
    const next = isJson
      ? (jsonContext ? jsonCompletions(value, caretAt, jsonContext, explicit) : null)
      : sqlCompletions(value, caretAt, schema, explicit, columnTypes, completionContext)
    setCompletion(next && { ...next, caret: caretAt })
    setSelected(0)
  }

  const accept = (item: SqlCompletionItem) => {
    const el = taRef.current
    if (!completion || !el) return
    const next = query.slice(0, completion.start) + item.label + query.slice(completion.caret)
    const pos = completion.start + item.label.length
    trackSnippetEdit(query, next, pos)
    onChangeQuery(next)
    setCompletion(null)
    requestAnimationFrame(() => { el.selectionStart = el.selectionEnd = pos; el.focus(); updateCaret() })
  }

  const runFromCaret = (all: boolean) => {
    const el = taRef.current
    if (isJson || !el) { onRun(false); return }
    const selection = query.slice(el.selectionStart, el.selectionEnd)
    if (!all && selection.trim()) { onRunScript('selection', selection); return }
    if (splitStatements(query).length < 2) { onRun(false); return }
    if (all) { onRunScript('all', query); return }
    const statement = statementAt(query, el.selectionStart)
    if (statement) onRunScript('statement', statement.text)
    else onRun(false)
  }

  const popupStyle = (() => {
    const el = taRef.current
    if (!completion || !el) return undefined
    const at = caretPosition(query, completion.start)
    const top = PAD + at.line * LINE_HEIGHT - el.scrollTop
    const left = Math.max(4, PAD + (at.col - 1) * charWidth(el) - el.scrollLeft)
    const flip = top + 200 > el.clientHeight && top > 220
    return flip ? { left, bottom: el.clientHeight - top + LINE_HEIGHT + 2 } : { left, top: top + 2 }
  })()

  return (
    <div className="flex min-h-0 flex-col border-b border-border-1 bg-surface-1">
      {/* ── tab bar + primary actions ─────────────────────────────────── */}
      <div className="db-query-bar flex flex-none flex-wrap items-center gap-1 border-b border-border-1 px-2 py-1">
        <div ref={tabsRef} role="tablist" aria-label="Query tabs" className="db-query-tabs flex min-w-0 items-center gap-1 overflow-x-auto">
          {tabs.map((tab) => {
            const isActive = tab.id === activeTabId
            return (
              <div
                key={tab.id}
                draggable={!!props.onMoveTab}
                onDragStart={e => e.dataTransfer.setData('application/x-adomnia-query', tab.id)}
                onDragOver={e => { if (e.dataTransfer.types.includes('application/x-adomnia-query')) e.preventDefault() }}
                onDrop={e => {
                  const from = e.dataTransfer.getData('application/x-adomnia-query')
                  if (from) { e.preventDefault(); e.stopPropagation(); props.onMoveTab?.(from, tab.id) }
                }}
                className={cn(
                  'group flex h-8 max-w-full shrink-0 items-center gap-2 rounded-md border px-3 text-[12px] transition-colors focus-within:ring-2 focus-within:ring-accent',
                  isActive
                    ? 'border-accent/60 bg-accent/10 text-text-1 shadow-[inset_0_-2px_0_var(--color-accent)]'
                    : 'border-transparent text-text-3 hover:bg-surface-2 hover:text-text-2'
                )}
              >
                <button type="button" role="tab" aria-selected={isActive}
                  onKeyDown={e => {
                    if (!e.altKey || !['ArrowLeft', 'ArrowRight'].includes(e.key)) return
                    const target = tabs[tabs.indexOf(tab) + (e.key === 'ArrowLeft' ? -1 : 1)]
                    if (target) { e.preventDefault(); props.onMoveTab?.(tab.id, target.id) }
                  }}
                  title={[tab.connectionId && props.connectionNames?.[tab.connectionId], tab.name, 'Alt + ← / → to reorder'].filter(Boolean).join(' · ')} onClick={() => onSelectTab(tab.id)} className="flex min-w-0 items-center gap-2 outline-none">
                  <Terminal size={12} className={isActive ? 'text-accent' : 'text-text-4'} />
                  <span className="flex min-w-0 max-w-[190px] items-center gap-1">
                    {tab.connectionId && props.connectionNames?.[tab.connectionId] && <span className="db-tab-connection max-w-[55%] truncate text-text-3">{props.connectionNames[tab.connectionId]}</span>}
                    <span className="truncate">{tab.name}</span>
                  </span>
                  {isActive && <span className="h-1.5 w-1.5 rounded-full bg-accent" />}
                </button>
                {tabs.length > 1 && (
                  <button
                    aria-label={`Close ${tab.name}`}
                    onClick={(e) => { e.stopPropagation(); onCloseTab(tab.id) }}
                    className="grid h-4 w-4 shrink-0 place-items-center rounded text-text-4 opacity-0 hover:bg-surface-4 hover:text-text-1 group-hover:opacity-100 group-focus-within:opacity-100"
                  >
                    <X size={11} />
                  </button>
                )}
              </div>
            )
          })}
          <button aria-label="Add query tab" title="Add query tab" onClick={onAddTab} className="grid h-7 w-7 flex-none place-items-center rounded-md text-text-3 hover:bg-surface-2 hover:text-text-1">
            <Plus size={14} />
          </button>
        </div>

        <div className="db-query-actions flex min-w-0 flex-wrap items-center gap-1">
          {props.connectionNames && Object.keys(props.connectionNames).length > 1 && (
            <select
              aria-label="Connection"
              title={props.connectionNames[props.connectionId]}
              value={props.connectionId}
              disabled={running}
              onChange={(e) => props.onSelectConnection(e.target.value)}
              className="h-7 min-w-0 max-w-[160px] truncate rounded-md border border-border-2 bg-surface-1 px-2 text-[11.5px] text-text-2"
            >
              {Object.entries(props.connectionNames).map(([id, name]) => <option key={id} value={id}>{name}</option>)}
            </select>
          )}
          <ToolButton icon={<ScrollText size={13} />} label="Log" active={props.library === 'Log'} onClick={() => props.onLibrary(props.library === 'Log' ? null : 'Log')} />
          <ToolButton icon={<FilePlus2 size={13} />} label="New Query" onClick={onAddTab} />
          <ToolButton icon={<Save size={13} />} label="Save" onClick={onSave} />
          <ToolButton icon={<AlignLeft size={13} />} label="Format" onClick={onFormat} />
          {running && props.onStop && (
            <button
              onClick={props.onStop}
              title="Cancel the running query"
              className="flex h-7 items-center gap-1.5 rounded-md border border-border-2 px-2.5 text-[11.5px] font-semibold text-error transition-colors hover:bg-surface-2"
            >
              <Square size={11} fill="currentColor" /> Stop
            </button>
          )}
          <div className="relative flex">
            <button
              onClick={() => onRun(false)}
              disabled={running}
              className="flex h-7 items-center gap-1.5 rounded-l-md bg-accent pl-3 pr-2.5 text-[11.5px] font-semibold text-white transition-colors hover:bg-accent-hover disabled:opacity-50"
            >
              <Play size={12} fill="currentColor" /> Run
            </button>
            <button
              onClick={() => setRunMenu((v) => !v)}
              disabled={running}
              className="grid h-7 w-6 place-items-center rounded-r-md border-l border-white/20 bg-accent text-white hover:bg-accent-hover disabled:opacity-50"
            >
              <ChevronDown size={13} />
            </button>
            {runMenu && (
              <>
                <div className="fixed inset-0 z-20" role="presentation" onClick={() => setRunMenu(false)} />
                <div className="absolute right-0 top-full z-30 mt-1 w-40 overflow-hidden rounded-md border border-border-2 bg-surface-3 py-1 shadow-xl">
                  <button onClick={() => { onRun(false); setRunMenu(false) }} className="flex w-full items-center gap-2 px-3 py-1.5 text-left text-[11.5px] text-text-2 hover:bg-surface-4 hover:text-text-1">
                    <Play size={12} /> Run query
                  </button>
                  <button onClick={() => { onRun(true); setRunMenu(false) }} disabled={isJson} className="flex w-full items-center gap-2 px-3 py-1.5 text-left text-[11.5px] text-text-2 hover:bg-surface-4 hover:text-text-1 disabled:opacity-40">
                    <Zap size={12} /> Explain plan
                  </button>
                  <button onClick={() => { onRun(true, true); setRunMenu(false) }} disabled={!canAnalyze} title={canAnalyze ? 'Runs the query and measures every plan step' : 'Available for PostgreSQL and MySQL'} className="flex w-full items-center gap-2 px-3 py-1.5 text-left text-[11.5px] text-text-2 hover:bg-surface-4 hover:text-text-1 disabled:opacity-40">
                    <Gauge size={12} /> Explain analyze
                  </button>
                </div>
              </>
            )}
          </div>
        </div>
      </div>

      {/* ── secondary toolbar ─────────────────────────────────────────── */}
      <div className="flex h-9 flex-none items-center gap-1 overflow-x-auto whitespace-nowrap border-b border-border-1 px-2 [&>*]:shrink-0">
        <ToolButton icon={<Zap size={12} />} label="Explain" onClick={() => onRun(true)} disabled={running || isJson} />
        {canAnalyze && <ToolButton icon={<Gauge size={12} />} label="Analyze" onClick={() => onRun(true, true)} disabled={running} />}
        <ToolButton icon={<LayoutTemplate size={12} />} label="Query console" onClick={onToggleConsole} active={consoleOpen} />
        {props.aiAvailable && <ToolButton icon={<Sparkles size={12} />} label="Ask AI" onClick={props.onToggleAi} active={props.aiOpen} />}
        <div className="ml-1 flex h-7 items-center gap-1.5 rounded-md px-2 text-[11px] text-text-3">
          Variables <span className="rounded bg-accent/15 px-1.5 py-px font-semibold text-accent">{varsCount}</span>
        </div>

        <div className="ml-auto flex items-center gap-2">
          <label className="flex items-center gap-1.5 text-[11px] text-text-3">
            Auto Limit
            <select
              value={limit}
              onChange={(e) => onSetLimit(Number(e.target.value))}
              className="h-7 rounded-md border border-border-2 bg-surface-2 pl-2 pr-6 text-[11px] text-text-1 outline-none focus:border-accent/50"
            >
              {LIMIT_OPTIONS.map((n) => <option key={n} value={n}>{n}</option>)}
            </select>
          </label>
          <label className="flex items-center gap-1.5 text-[11px] text-text-3">
            Timeout
            <select
              value={timeoutMs}
              onChange={(e) => onSetTimeout(Number(e.target.value))}
              className="h-7 rounded-md border border-border-2 bg-surface-2 pl-2 pr-6 text-[11px] text-text-1 outline-none focus:border-accent/50"
            >
              {TIMEOUT_OPTIONS.map((ms) => <option key={ms} value={ms}>{ms / 1000}s</option>)}
            </select>
          </label>
        </div>
      </div>

      {/* ── editor ────────────────────────────────────────────────────── */}
      <div className="flex min-h-[200px] flex-1 overflow-hidden bg-surface-0">
        <div
          className="flex-none select-none border-r border-border-1 bg-surface-1 pt-3 text-right"
          style={{ width: 46, fontFamily: 'var(--font-mono, ui-monospace)', fontSize: 12.5, lineHeight: '21px' }}
        >
          {Array.from({ length: lineCount }, (_, i) => (
            <div key={i} className="pr-3 text-text-4">{i + 1}</div>
          ))}
        </div>
        <div className="relative flex-1 overflow-auto">
          <pre
            aria-hidden
            className="pointer-events-none absolute inset-0 overflow-visible whitespace-pre px-3 py-3 font-mono text-[12.5px]"
            style={{ tabSize: 2, lineHeight: '21px' }}
          >
            {isJson ? highlightedJson(query) : highlightedSql(query)}
            {'\n'}
          </pre>
          <textarea
            ref={taRef}
            value={query}
            onChange={(e) => { trackSnippetEdit(query, e.target.value, e.target.selectionStart); onChangeQuery(e.target.value); updateCaret(); suggest(e.target.value, e.target.selectionStart) }}
            onKeyUp={updateCaret}
            onClick={() => { updateCaret(); setCompletion(null); session.current = null }}
            onBlur={() => setCompletion(null)}
            onScroll={() => setCompletion((c) => c && { ...c })}
            spellCheck={false}
            aria-label="Database query editor"
            aria-description="Tab indents. Press Escape, then Tab to leave the editor."
            placeholder={props.isElastic ? 'Enter an Elasticsearch request: {"method":"POST","path":"/index/_search","body":{…}}' : props.isRedis ? 'Enter a Redis JSON command...' : isMongo ? 'Enter a MongoDB JSON operation...' : 'Enter a SQL query...'}
            className="absolute inset-0 h-full w-full resize-none bg-transparent px-3 py-3 font-mono text-[12.5px] text-transparent caret-accent outline-none placeholder:text-text-4"
            style={{ tabSize: 2, lineHeight: '21px' }}
            aria-autocomplete="list"
            aria-expanded={!!completion}
            onKeyDown={(e) => {
              // Esc, then Tab leaves the editor: Tab alone indents, and the keyboard must have a way out.
              const leaving = escaped.current && (e.key === 'Tab' || e.key === 'Shift')
              escaped.current = e.key === 'Escape' || leaving
              if (leaving) return
              if (completion) {
                const n = completion.items.length
                if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
                  e.preventDefault()
                  setSelected((i) => (i + (e.key === 'ArrowDown' ? 1 : n - 1)) % n)
                  return
                }
                if (e.key === 'Enter' || e.key === 'Tab') {
                  if (!e.ctrlKey && !e.metaKey) {
                    e.preventDefault()
                    accept(completion.items[Math.min(selected, n - 1)])
                    return
                  }
                }
                if (e.key === 'Escape') { e.preventDefault(); setCompletion(null); return }
              }
              if (e.key === ' ' && e.ctrlKey) {
                e.preventDefault()
                suggest(query, e.currentTarget.selectionStart, true)
                return
              }
              if (session.current && (e.key === 'Tab' || e.key === 'Escape')) {
                e.preventDefault()
                if (e.key === 'Escape') { session.current = null; setCompletion(null); return }
                goToStop(session.current.current + (e.shiftKey ? -1 : 1))
                return
              }
              if (e.key === 'Tab' || (e.key === 'Enter' && !e.ctrlKey && !e.metaKey && !e.altKey)) {
                e.preventDefault()
                const target = e.currentTarget
                const next = e.key === 'Tab'
                  ? indentQuery(query, target.selectionStart, target.selectionEnd, e.shiftKey)
                  : newlineQuery(query, target.selectionStart, target.selectionEnd)
                onChangeQuery(next.text)
                requestAnimationFrame(() => { target.setSelectionRange(next.start, next.end); setCaret(caretPosition(next.text, next.start)) })
                return
              }
              if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
                e.preventDefault()
                runFromCaret(e.shiftKey)
              }
            }}
          />
          {completion && popupStyle && (
            <div
              role="listbox"
              aria-label="SQL suggestions"
              className="absolute z-20 max-h-[200px] w-64 overflow-y-auto rounded-md border border-border-2 bg-surface-3 py-1 shadow-xl"
              style={popupStyle}
            >
              {completion.items.map((item, i) => (
                <div
                  key={`${item.kind}:${item.label}:${item.detail ?? ''}`}
                  role="option"
                  aria-selected={i === selected}
                  tabIndex={-1}
                  ref={i === selected ? (node) => node?.scrollIntoView({ block: 'nearest' }) : undefined}
                  onMouseDown={(e) => { e.preventDefault(); accept(item) }}
                  onMouseEnter={() => setSelected(i)}
                  className={cn(
                    'flex cursor-pointer items-center gap-2 px-2.5 py-1 font-mono text-[11.5px]',
                    i === selected ? 'bg-accent/15 text-text-1' : 'text-text-2'
                  )}
                >
                  <span className={cn('w-3 flex-none text-center text-[10px] font-bold uppercase', KIND_STYLE[item.kind])}>{item.kind[0]}</span>
                  <span className="min-w-0 flex-1 truncate">{item.label}</span>
                  {item.detail && <span className="flex-none truncate text-[10px] text-text-4">{item.detail}</span>}
                </div>
              ))}
            </div>
          )}
        </div>
      </div>

      {/* ── what the query does ───────────────────────────────────────── */}
      {interpretation && query.trim() && (
        <div aria-live="polite" className="flex min-h-8 flex-none flex-wrap items-center gap-x-2 gap-y-1 border-t border-border-1 px-3 py-1 text-[11px]">
          <span className={cn('flex-none rounded px-1.5 py-px text-[10px] font-semibold', RISK_BADGE[interpretation.risk].className)}>
            {RISK_BADGE[interpretation.risk].label}
          </span>
          <span className="min-w-0 flex-1 truncate text-text-2" title={interpretation.summary}>{interpretation.summary}</span>
          {interpretation.issues.slice(0, 3).map((issue) => (
            <span key={issue} className="flex-none rounded border border-border-2 bg-surface-2 px-1.5 py-px text-[10px] text-text-3">{issue}</span>
          ))}
          {chips.map((chip) => (
            <button
              key={chip.id}
              type="button"
              onClick={() => { onChangeQuery(applyChip(driver, query, chip.id)); taRef.current?.focus() }}
              className="flex-none rounded-full border border-accent/40 bg-accent/10 px-2 py-px text-[10.5px] font-medium text-accent hover:bg-accent/20"
            >
              {chip.label}
            </button>
          ))}
        </div>
      )}

      {/* ── status bar ────────────────────────────────────────────────── */}
      <div className="flex h-7 flex-none items-center gap-2 border-t border-border-1 px-3 text-[11px]">
        {validity ? (
          validity.ok ? (
            <span className="flex items-center gap-1.5 text-success"><CheckCircle2 size={12} /> JSON is valid</span>
          ) : (
            <span className="flex items-center gap-1.5 text-error"><AlertCircle size={12} /> {validity.message}</span>
          )
        ) : dangerous ? (
          <span className="flex items-center gap-1.5 text-error"><AlertCircle size={12} /> Destructive statement</span>
        ) : (
          <span className="flex items-center gap-1.5 text-text-4"><CheckCircle2 size={12} /> Ready</span>
        )}
        <span className="ml-auto text-text-4">Ln {caret.line}, Col {caret.col}</span>
        <span className="rounded border border-border-2 bg-surface-2 px-1.5 py-px text-[10px] font-medium text-text-3">{isJson ? 'JSON' : 'SQL'}</span>
      </div>
    </div>
  )
}
