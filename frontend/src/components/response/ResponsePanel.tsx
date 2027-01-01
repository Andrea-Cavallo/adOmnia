import { useLayoutEffect, useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { ClipboardCheck, Copy, Maximize2, GitBranch, GitCompare, Sparkles, X, ShieldCheck, ShieldAlert, ShieldOff, AlertTriangle, Check, XCircle, FileText, FileCode, FileJson, Search, ChevronUp, ChevronDown } from 'lucide-react'
import type { ResponseData, ContractValidationResult, AssertionResult, ScriptRunResult } from '@/lib/types'
import { cn } from '@/lib/utils'
import { prettyJson } from '@/lib/prettyJson'
import { readSpilledBody } from '@/lib/responseSpill'
import { JsonGraphModal } from '@/components/ui/JsonGraph'
import { validateContract, exportContractReportMarkdown, exportContractReportHtml, exportContractReportJson } from '@/lib/contractValidator'
import { evaluateAssertions } from '@/lib/assertionEngine'
import { DiffModal, DiffPickerModal } from '@/components/response/DiffView'
import { useTabsStore, type ResponseBodyView, type ResponseSection } from '@/stores/tabs'
import { useSettingsStore } from '@/stores/settings'
import { useAppStore } from '@/stores/app'
import { useEnvironmentsStore } from '@/stores/environments'
import { ContextMenu } from '@/components/ui/ContextMenu'
import { bodyContextItems } from '@/components/ui/bodyContextActions'
import { uid } from '@/lib/types'
import { useUiTranslation, type UiMessage } from '@/lib/uiI18n'
import { loadApiPhrase } from '@/lib/apiPhrases'
import { verificationMarkdown } from '@/lib/verificationReport'
import '@/styles/apiNothing.css'

interface ResponsePanelProps {
  tabId: string
  response: ResponseData | null
  loading?: boolean
  oaSpec?: string
  oaPath?: string
  oaMethod?: string
  assertions?: import('@/lib/types').RequestAssertion[]
  /** The request that produced the response, for the "Copy for PR" report. */
  request?: { method: string; url: string }
  /** Layout controls owned by the workspace, rendered in the response header. */
  headerActions?: ReactNode
}

/**
 * The one header row of the response pane. Every response state reuses it so
 * the label, the state chip and the workspace layout controls never drift.
 */
function ResponseHeaderBar({ state, headerActions, children }: {
  state?: 'idle' | 'sending'
  headerActions?: ReactNode
  children?: ReactNode
}) {
  const tr = useUiTranslation()
  return (
    <div data-response-header className="flex h-9 shrink-0 items-center gap-2.5 overflow-hidden border-b border-border-1 bg-surface-1 px-3">
      <span className="api-dot-label">{tr('Response')}</span>
      {state && (
        <span className="inline-flex shrink-0 items-center gap-1.5 text-[10px] font-medium text-text-3">
          <span className={cn('h-1.5 w-1.5 rounded-full', state === 'sending' ? 'bg-accent motion-safe:animate-pulse' : 'bg-text-4')} />
          {state === 'sending' ? tr('Sending…') : tr('Idle')}
        </span>
      )}
      {children}
      {headerActions && <div className="ml-auto flex shrink-0 items-center">{headerActions}</div>}
    </div>
  )
}

function ResponseWaitingState({ loading, headerActions }: { loading: boolean; headerActions?: ReactNode }) {
  const tr = useUiTranslation()
  // Copy changes on every mount of the empty state; already-translated pairs
  // keep their dictionary entry, the rest fall back to the English original.
  const [phrase] = useState(loadApiPhrase)
  if (loading) {
    return (
      <div data-api-response className="flex min-h-0 flex-1 flex-col">
        <ResponseHeaderBar state="sending" headerActions={headerActions} />
        <div className="flex items-center gap-0.5 border-b border-border-1 px-3">
          <span className="h-8 w-14 rounded-t adomnia-skeleton" />
          <span className="h-8 w-16 rounded-t adomnia-skeleton opacity-70" />
          <span className="h-8 w-20 rounded-t adomnia-skeleton opacity-50" />
        </div>
        <div className="flex-1 space-y-2 p-4">
          <div className="h-3 w-[72%] rounded adomnia-skeleton" />
          <div className="h-3 w-[44%] rounded adomnia-skeleton" />
          <div className="h-3 w-[64%] rounded adomnia-skeleton" />
          <div className="h-3 w-[38%] rounded adomnia-skeleton" />
          <div className="mt-5 h-3 w-[58%] rounded adomnia-skeleton opacity-70" />
          <div className="h-3 w-[81%] rounded adomnia-skeleton opacity-70" />
          <div className="h-3 w-[48%] rounded adomnia-skeleton opacity-70" />
        </div>
      </div>
    )
  }

  return (
    <div data-api-response className="flex min-h-0 flex-1 flex-col">
      <ResponseHeaderBar state="idle" headerActions={headerActions} />
      <div className="api-nothing-idle flex min-h-0 flex-1 flex-col items-center justify-center px-6 py-10 text-center">
        <svg aria-hidden="true" viewBox="0 0 104 104" className="api-nothing-glyph mb-6 h-24 w-24">
          {Array.from({length:169},(_,index)=>{
            const x=index%13,y=Math.floor(index/13),radius=Math.hypot(x-6,y-6)
            const ring=Math.abs(radius-5)<0.45
            const arrow=(y===6 && x>=3 && x<=9) || (x>=7 && x<=9 && Math.abs(y-6)===9-x)
            return ring || arrow ? <circle key={index} cx={4+x*8} cy={4+y*8} r={arrow?2.1:1.6} className={arrow?'api-nothing-glyph-core':'api-nothing-glyph-ring'} /> : null
          })}
        </svg>
        <p className="api-nothing-headline text-text-1">{tr(phrase.title as UiMessage)}</p>
        <p className="mt-4 max-w-xs text-xs leading-relaxed text-text-3">{tr(phrase.subtitle as UiMessage)}</p>
        <div className="mt-6 inline-flex items-center gap-2 text-[11px] text-text-3">
          <kbd className="api-nothing-shortcut rounded border border-border-2 bg-surface-1 px-2 py-1 font-mono text-[10px]">Ctrl / Cmd + Enter</kbd><span>{tr('to send')}</span>
        </div>
      </div>
    </div>
  )
}

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1048576) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / 1048576).toFixed(2)} MB`
}

function statusClass(status: number): string {
  if (status >= 500) return 'bg-error/20 text-error'
  if (status >= 300) return 'bg-warning/20 text-warning'
  if (status >= 200 && status < 300) return 'bg-success/20 text-success'
  return 'bg-surface-3 text-text-3'
}

function NetworkTimeline({ response }: { response: ResponseData }) {
  const tr = useUiTranslation()
  const total = Math.max(response.ms, 1)
  const connectMs = Math.min(Math.max(Math.round(total * 0.12), 1), 80)
  const downloadMs = Math.min(Math.max(Math.round((response.size / 1024) * 1.5), 1), Math.max(total - connectMs, 1))
  const waitMs = Math.max(total - connectMs - downloadMs, 1)
  const segments = [
    { label: 'connect', ms: connectMs, className: 'bg-info/70' },
    { label: 'wait', ms: waitMs, className: 'bg-accent/75' },
    { label: 'download', ms: downloadMs, className: 'bg-success/70' },
  ] as const

  return (
    <div className="flex items-center gap-2 border-b border-border-1 bg-surface-1/65 px-3 py-1.5">
      <span className="w-16 shrink-0 text-[9px] font-semibold uppercase tracking-wide text-text-4">{tr('Timeline')}</span>
      <div className="flex h-1.5 min-w-0 flex-1 overflow-hidden rounded-full bg-surface-3">
        {segments.map((segment) => (
          <span
            key={segment.label}
            className={cn('h-full network-timeline-segment', segment.className)}
            style={{ width: `${Math.max((segment.ms / total) * 100, 3)}%` }}
            title={`${segment.label}: ${segment.ms} ms`}
          />
        ))}
      </div>
      <div className="flex shrink-0 items-center gap-2 text-[9px] text-text-4">
        {segments.map((segment) => (
          <span key={segment.label} className="flex items-center gap-1">
            <span className={cn('h-1.5 w-1.5 rounded-full', segment.className)} />
            {tr(segment.label)}
          </span>
        ))}
      </div>
    </div>
  )
}

function responseBytes(response: ResponseData): Uint8Array {
  if (response.bodyBase64) {
    const binary = atob(response.bodyBase64)
    const bytes = new Uint8Array(binary.length)
    for (let i = 0; i < binary.length; i += 1) bytes[i] = binary.charCodeAt(i)
    return bytes
  }
  // Senza base64 il body è testo fedele: la ricodifica UTF-8 corretta, non la mappa a 8 bit.
  return new TextEncoder().encode(response.body)
}

type Token = { type: 'key' | 'string' | 'number' | 'boolean' | 'null' | 'array' | 'object' | 'punct' | 'ws'; value: string }

function tokenizeJSON(text: string): Token[] {
  const tokens: Token[] = []
  const re = /"(?:\\.|[^"\\])*"(?=\s*:)|"(?:\\.|[^"\\])*"|\b(true|false)\b|\bnull\b|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?|[{}[\],:]|(\s+)/g
  let lastIdx = 0
  let m: RegExpExecArray | null
  while ((m = re.exec(text)) !== null) {
    if (m.index > lastIdx) tokens.push({ type: 'ws', value: text.slice(lastIdx, m.index) })
    const val = m[0]
    let type: Token['type'] = 'punct'
    if (val.startsWith('"')) {
      const after = text.slice(m.index + val.length).trimStart()
      type = after.startsWith(':') ? 'key' : 'string'
    } else if (val === 'true' || val === 'false') {
      type = 'boolean'
    } else if (val === 'null') {
      type = 'null'
    } else if (/^-?\d/.test(val)) {
      type = 'number'
    } else if (val === '[' || val === ']') {
      type = 'array'
    } else if (val === '{' || val === '}') {
      type = 'object'
    } else if (/^\s+$/.test(val)) {
      type = 'ws'
    }
    tokens.push({ type, value: val })
    lastIdx = m.index + val.length
  }
  if (lastIdx < text.length) tokens.push({ type: 'ws', value: text.slice(lastIdx) })
  return tokens
}

const TOKEN_COLORS: Record<string, string> = {
  key: 'text-json-key',
  string: 'text-json-string',
  number: 'text-json-number',
  boolean: 'text-json-bool',
  null: 'text-json-null',
  array: 'text-[var(--color-json-array,var(--color-text-3))]',
  object: 'text-[var(--color-json-object,var(--color-text-3))]',
  punct: 'text-text-3',
  ws: '',
}

/** Split `value` into alternating non-match / match segments for a given search term. */
function splitOnMatches(value: string, term: string): Array<{ text: string; match: boolean }> {
  if (!term) return [{ text: value, match: false }]
  const parts: Array<{ text: string; match: boolean }> = []
  const lower = value.toLowerCase()
  const lowerTerm = term.toLowerCase()
  let pos = 0
  let found: number
  while ((found = lower.indexOf(lowerTerm, pos)) !== -1) {
    if (found > pos) parts.push({ text: value.slice(pos, found), match: false })
    parts.push({ text: value.slice(found, found + term.length), match: true })
    pos = found + term.length
  }
  if (pos < value.length) parts.push({ text: value.slice(pos), match: false })
  return parts
}

function JsonHighlight({ text, searchTerm = '' }: { text: string; searchTerm?: string }) {
  const renderTokens = (value: string) => tokenizeJSON(value).map((tok, i) => (
    <span key={i} className={TOKEN_COLORS[tok.type]}>{tok.value}</span>
  ))
  if (!searchTerm) return <>{renderTokens(text)}</>

  const parts = splitOnMatches(text, searchTerm)
  return (
    <>
      {parts.map((part, i) =>
        part.match
          ? <mark key={i} className="bg-warning/40 text-current rounded-[2px]">{renderTokens(part.text)}</mark>
          : <span key={i}>{renderTokens(part.text)}</span>
      )}
    </>
  )
}

function TextHighlight({ text, searchTerm = '' }: { text: string; searchTerm?: string }) {
  if (!searchTerm) return <span className="text-text-1">{text}</span>
  const parts = splitOnMatches(text, searchTerm)
  return (
    <>
      {parts.map((p, i) =>
        p.match
          ? <mark key={i} className="bg-warning/40 text-current rounded-[2px]">{p.text}</mark>
          : <span key={i} className="text-text-1">{p.text}</span>
      )}
    </>
  )
}

function changedLineIndexes(previous: string | null, current: string): Set<number> {
  if (!previous) return new Set()
  const prevLines = previous.split('\n')
  const currentLines = current.split('\n')
  if (prevLines.length > 1600 || currentLines.length > 1600) return new Set()
  const changed = new Set<number>()
  for (let i = 0; i < currentLines.length; i += 1) {
    if (currentLines[i] !== prevLines[i]) changed.add(i)
  }
  return changed
}

function HighlightedResponseBody({
  text,
  searchTerm,
  highlightJson,
  changedLines,
}: {
  text: string
  searchTerm: string
  highlightJson: boolean
  changedLines: Set<number>
}) {
  const lineNumbers = useSettingsStore(s => s.settings.editor.lineNumbers)
  const lines = text.split('\n')
  if (changedLines.size === 0 && (!highlightJson || !lineNumbers || lines.length > 1600)) {
    return highlightJson
      ? <JsonHighlight text={text} searchTerm={searchTerm} />
      : <TextHighlight text={text} searchTerm={searchTerm} />
  }
  return (
    <>
      {lines.map((line, index) => (
        <span
          key={`${index}-${line.slice(0, 12)}`}
          className={cn(
            'response-line block min-h-[1lh] rounded-sm px-1 -mx-1',
            highlightJson && lineNumbers && 'api-numbered',
            changedLines.has(index) && 'response-line-mutated',
          )}
        >
          {highlightJson
            ? <JsonHighlight text={line || ' '} searchTerm={searchTerm} />
            : <TextHighlight text={line || ' '} searchTerm={searchTerm} />
          }
        </span>
      ))}
    </>
  )
}

function formatXmlLike(text: string): string {
  const normalized = text.replace(/>\s*</g, '><').replace(/(>)(<)(\/*)/g, '$1\n$2$3')
  let depth = 0
  return normalized.split('\n').map((line) => {
    const trimmed = line.trim()
    if (!trimmed) return ''
    if (/^<\//.test(trimmed)) depth = Math.max(0, depth - 1)
    const out = `${'  '.repeat(depth)}${trimmed}`
    if (/^<[^!?/][^>]*[^/]?>$/.test(trimmed) && !trimmed.includes('</')) depth += 1
    return out
  }).join('\n')
}

/** Strip the surrounding quotes from a JSON string token (so `"abc"` → `abc`). */
function unquoteJsonValue(raw: string): string {
  const t = raw.trim()
  if (t.length >= 2 && t.startsWith('"') && t.endsWith('"')) {
    try { return JSON.parse(t) as string } catch { return t.slice(1, -1) }
  }
  return t
}

/** Walk back through sibling token spans to find the JSON key a value belongs to. */
function guessKeyFromSpan(el: HTMLElement | null): string {
  let node = el?.previousElementSibling as HTMLElement | null
  let steps = 0
  while (node && steps < 8) {
    if (node.className.includes('json-key')) return unquoteJsonValue(node.textContent ?? '')
    node = node.previousElementSibling as HTMLElement | null
    steps += 1
  }
  return ''
}

/**
 * Small modal to persist a response value into an environment variable — handy
 * for capturing tokens (e.g. a getToken response) straight into `{{access_token}}`.
 */
function SaveEnvVarModal({
  value,
  suggestedKey,
  onClose,
}: {
  value: string
  suggestedKey: string
  onClose: () => void
}) {
  const tr = useUiTranslation()
  const environments = useEnvironmentsStore((s) => s.environments)
  const activeEnvId = useEnvironmentsStore((s) => s.activeEnvId)
  const addEnvironment = useEnvironmentsStore((s) => s.addEnvironment)
  const updateVariables = useEnvironmentsStore((s) => s.updateVariables)
  const setActiveEnv = useEnvironmentsStore((s) => s.setActiveEnv)

  const [name, setName] = useState(suggestedKey)
  const [envId, setEnvId] = useState(activeEnvId ?? environments[0]?.id ?? '__new__')
  const nameRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    const t = setTimeout(() => { nameRef.current?.focus(); nameRef.current?.select() }, 30)
    return () => clearTimeout(t)
  }, [])

  const save = () => {
    const key = name.trim()
    if (!key) return
    let targetId = envId
    if (targetId === '__new__') {
      targetId = addEnvironment('Default').id
    }
    const env = useEnvironmentsStore.getState().environments.find((e) => e.id === targetId)
    const existing = env?.variables ?? []
    const idx = existing.findIndex((v) => v.key === key)
    const next = idx >= 0
      ? existing.map((v, i) => (i === idx ? { ...v, value, enabled: true } : v))
      : [...existing.filter((v) => v.key || v.value), { id: uid(), key, value, enabled: true }]
    updateVariables(targetId, next)
    if (activeEnvId !== targetId) setActiveEnv(targetId)
    onClose()
  }

  return (
    <div className="fixed inset-0 z-[200] flex items-center justify-center bg-black/60" role="presentation" onClick={onClose}>
      <div
        className="w-[440px] max-w-[92vw] rounded-lg border border-border-1 bg-surface-1 shadow-xl"
        role="presentation" onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center gap-2 border-b border-border-1 px-4 py-3">
          <span className="flex-1 text-sm font-semibold text-text-1">{tr('Save as environment variable')}</span>
          <button onClick={onClose} title={tr('Close')} className="text-text-4 hover:text-text-1"><X size={16} /></button>
        </div>
        <div className="flex flex-col gap-3 px-4 py-4">
          <label className="flex flex-col gap-1">
            <span className="text-[10px] uppercase tracking-wider text-text-4">{tr('Variable name')}</span>
            <input
              ref={nameRef}
              value={name}
              onChange={(e) => setName(e.target.value)}
              onKeyDown={(e) => { if (e.key === 'Enter') save(); if (e.key === 'Escape') onClose() }}
              placeholder="access_token"
              spellCheck={false}
              className="h-8 rounded border border-border-2 bg-surface-2 px-2 text-xs text-text-1 placeholder:text-text-4 outline-none focus:border-accent"
            />
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-[10px] uppercase tracking-wider text-text-4">{tr('Environment')}</span>
            <select
              value={envId}
              onChange={(e) => setEnvId(e.target.value)}
              className="h-8 rounded border border-border-2 bg-surface-2 px-2 text-xs text-text-1 outline-none focus:border-accent"
            >
              {environments.map((env) => (
                <option key={env.id} value={env.id}>{env.name}</option>
              ))}
              <option value="__new__">{tr('+ New environment (Default)')}</option>
            </select>
          </label>
          <label className="flex flex-col gap-1">
            <span className="text-[10px] uppercase tracking-wider text-text-4">{tr('Value')}</span>
            <div className="max-h-24 overflow-auto rounded border border-border-2 bg-surface-2 px-2 py-1.5 text-xs font-mono break-all text-text-2">
              {value}
            </div>
          </label>
        </div>
        <div className="flex items-center justify-end gap-2 border-t border-border-1 px-4 py-3">
          <button onClick={onClose} className="rounded px-3 py-1.5 text-xs text-text-3 hover:text-text-1">{tr('Cancel')}</button>
          <button
            onClick={save}
            disabled={!name.trim()}
            className="rounded bg-accent px-3 py-1.5 text-xs font-medium text-white disabled:opacity-40"
          >
            {tr('Save')}
          </button>
        </div>
      </div>
    </div>
  )
}

// DiffModal and DiffPickerModal are imported from DiffView.tsx

function FullscreenBodyModal({
  body,
  contentType,
  onClose,
}: {
  body: string
  contentType: string
  onClose: () => void
}) {
  const tr = useUiTranslation()
  const isJson = contentType.includes('json') || body.trim().match(/^[[{]/) != null
  let display = body
  if (isJson) {
    try { display = prettyJson(body) } catch { /* keep raw */ }
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/80" role="presentation" onClick={onClose}>
      <div className="w-full h-full max-w-[95vw] max-h-[95vh] bg-surface-1 border border-border-1 rounded-lg shadow-xl flex flex-col" role="presentation" onClick={(e) => e.stopPropagation()}>
        <div className="flex items-center gap-2 px-4 py-3 border-b border-border-1">
          <span className="text-sm font-semibold text-text-1 flex-1">{tr('Response Body')}</span>
          <button onClick={() => navigator.clipboard.writeText(body)} className="px-2 py-1 text-xs text-accent hover:text-accent-light">{tr('Copy')}</button>
          <button onClick={onClose} title={tr('Close')} className="text-text-4 hover:text-text-1"><X size={16} /></button>
        </div>
        <div className="flex-1 overflow-auto p-4">
          <pre className="text-xs font-mono whitespace-pre-wrap break-all">
            {isJson ? <JsonHighlight text={display} /> : <span className="text-text-1">{display}</span>}
          </pre>
        </div>
      </div>
    </div>
  )
}

export function ResponsePanel({ tabId, response, loading, oaSpec, oaPath, oaMethod, assertions, request, headerActions }: ResponsePanelProps) {
  const tr = useUiTranslation()
  const initialViewState = useTabsStore.getState().getViewState(tabId)
  const updateViewState = useTabsStore((s) => s.updateViewState)
  const [tab, setTab] = useState<ResponseSection>(initialViewState.responseSection)
  const [view, setView] = useState<ResponseBodyView>(initialViewState.responseBodyView)
  const [beautifiedBody, setBeautifiedBody] = useState<string | null>(null)
  const [showGraph, setShowGraph] = useState(false)
  const [showFullscreen, setShowFullscreen] = useState(false)
  // Ctrl+wheel zoom for the response body — shares the editor font px with the request body.
  const [respFontPx, setRespFontPx] = useState(() => {
    const n = Number(localStorage.getItem('adomnia.editor.bodyFontPx'))
    return n >= 9 && n <= 28 ? n : 14
  })
  const [copiedBody, setCopiedBody] = useState(false)
  const copyBody = () => {
    if (!response) return
    void navigator.clipboard.writeText(response.body).then(() => {
      setCopiedBody(true)
      setTimeout(() => setCopiedBody(false), 1200)
    }).catch(() => undefined)
  }
  // Right-click on a response value → save it into an environment variable.
  const [valueMenu, setValueMenu] = useState<{ x: number; y: number; value: string; copyText: string; suggestedKey: string } | null>(null)
  const [clipboardError, setClipboardError] = useState('')
  const [saveVar, setSaveVar] = useState<{ value: string; suggestedKey: string } | null>(null)
  const [showDiff, setShowDiff] = useState(false)
  const [diffRightBody, setDiffRightBody] = useState('')
  const [diffRightLabel, setDiffRightLabel] = useState('')
  const [showDiffPicker, setShowDiffPicker] = useState(false)
  const [timelineOpen, setTimelineOpen] = useState(false)
  const [responseFlash, setResponseFlash] = useState(false)
  const previousBodyRef = useRef<string | null>(null)
  const previousMetaRef = useRef<{ status: number; ms: number; size: number } | null>(null)

  // Open the value context menu when right-clicking a token (or a text selection)
  // in the Body or Headers views.
  const onBodyContextMenu = (e: React.MouseEvent<HTMLDivElement>) => {
    if (tab !== 'body' && tab !== 'headers') return
    const selection = window.getSelection()?.toString() ?? ''
    const targetEl = e.target as HTMLElement
    const tokenText = targetEl.textContent ?? ''
    const isToken = targetEl.tagName === 'SPAN' && tokenText.length > 0 && tokenText.length <= 2000
    const value = selection || (isToken ? unquoteJsonValue(tokenText) : '')
    e.preventDefault()
    setClipboardError('')
    const suggestedKey = selection ? '' : guessKeyFromSpan(targetEl)
    setValueMenu({ x: e.clientX, y: e.clientY, value, copyText: selection || (isToken ? tokenText : ''), suggestedKey })
  }

  const onBodyKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    if (event.key !== 'ContextMenu' && !(event.shiftKey && event.key === 'F10')) return
    if (tab !== 'body' && tab !== 'headers') return
    const selection = window.getSelection()?.toString() ?? ''
    event.preventDefault()
    setClipboardError('')
    const rect = event.currentTarget.getBoundingClientRect()
    setValueMenu({ x: rect.left + 16, y: rect.top + 16, value: selection, copyText: selection, suggestedKey: '' })
  }

  // ── Find-in-response ──────────────────────────────────────────────────────
  const [searchOpen, setSearchOpen] = useState(false)
  const [searchInput, setSearchInput] = useState('')   // raw typed value
  const [searchQuery, setSearchQuery] = useState('')   // debounced 150 ms
  const [matchIndex, setMatchIndex] = useState(0)
  const searchRef = useRef<HTMLInputElement>(null)
  const bodyRef = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    if (searchOpen) searchRef.current?.focus()
  }, [searchOpen, tab, view])

  useEffect(() => {
    if (bodyRef.current) {
      bodyRef.current.scrollTop =
        useTabsStore.getState().getViewState(tabId).responseScrollTop[tab] ?? 0
    }
  }, [tabId, tab, view])

  // Ctrl/Cmd+wheel zooms the response body font (up = bigger), persisted.
  useEffect(() => {
    const el = bodyRef.current
    if (!el) return
    const onWheel = (e: WheelEvent) => {
      if (!(e.ctrlKey || e.metaKey)) return
      e.preventDefault()
      setRespFontPx((px) => {
        const next = Math.min(28, Math.max(9, px + (e.deltaY < 0 ? 1 : -1)))
        localStorage.setItem('adomnia.editor.bodyFontPx', String(next))
        return next
      })
    }
    el.addEventListener('wheel', onWheel, { passive: false })
    return () => el.removeEventListener('wheel', onWheel)
  }, [])

  // Debounce search input → query so we don't re-render on every keystroke
  useEffect(() => {
    const t = setTimeout(() => { setSearchQuery(searchInput); setMatchIndex(0) }, 150)
    return () => clearTimeout(t)
  }, [searchInput])

  // Reset search state whenever a new response arrives
  useEffect(() => {
    setBeautifiedBody(null)
    setSearchInput('')
    setSearchQuery('')
    setMatchIndex(0)
    setSearchOpen(false)
  }, [response?.body])

  useEffect(() => {
    if (!response || loading) return
    setResponseFlash(true)
    const timer = window.setTimeout(() => setResponseFlash(false), 780)
    return () => window.clearTimeout(timer)
  }, [loading, response])

  // Keyboard: Ctrl/Cmd+F → open find bar; Escape → close
  useEffect(() => {
    const handler = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key === 'f') {
        if (tab === 'body' && bodyRef.current?.contains(e.target as Node)) {
          e.preventDefault()
          setSearchOpen(true)
          searchRef.current?.focus()
        }
      }
      if (e.key === 'Escape' && searchOpen) {
        setSearchOpen(false)
        setSearchInput('')
        setSearchQuery('')
      }
    }
    window.addEventListener('keydown', handler)
    return () => window.removeEventListener('keydown', handler)
  }, [tab, view, searchOpen])

  const autoValidateSchema = useSettingsStore((s) => s.settings.requests.autoValidateSchema ?? true)
  const formatResponseAuto = useSettingsStore((s) => s.settings.editor.formatResponseAuto ?? true)
  const responseMaxRenderSizeKB = useSettingsStore((s) => s.settings.editor.responseMaxRenderSizeKB ?? 2048)

  // Auto-format: when a new structured response arrives, default to the pretty view.
  useEffect(() => {
    if (!response || !formatResponseAuto) return
    const looksStructured =
      response.contentType.includes('json') ||
      response.contentType.includes('xml') ||
      /^\s*[[{<]/.test(response.body)
    if (looksStructured) {
      setView('pretty')
      updateViewState(tabId, { responseBodyView: 'pretty' })
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [response?.body, formatResponseAuto])
  const contractResult = useMemo(() => {
    if (!response || !autoValidateSchema) return null
    return validateContract(oaSpec, oaPath, oaMethod, response)
  }, [response, oaSpec, oaPath, oaMethod, autoValidateSchema])

  const assertionResults = useMemo(() => {
    if (!response) return []
    return evaluateAssertions(assertions, response)
  }, [response, assertions])
  const scriptRuns = response?.scripts?.runs ?? []
  const scriptTests = scriptRuns.flatMap((run) => run.tests)
  const testResultCount = assertionResults.length + scriptTests.length + scriptRuns.filter((run) => run.error).length
  const testPassCount = assertionResults.filter((r) => r.passed).length + scriptTests.filter((r) => r.passed).length
  const allTestsPassed = assertionResults.every((r) => r.passed) && scriptRuns.every((run) => run.passed)

  const [copiedReport, setCopiedReport] = useState(false)
  const copyReport = () => {
    if (!response || !request) return
    void navigator.clipboard.writeText(verificationMarkdown({ ...request, response, assertions: assertionResults })).then(() => {
      setCopiedReport(true)
      setTimeout(() => setCopiedReport(false), 1200)
    }).catch(() => setClipboardError('Could not copy the report to the clipboard.'))
  }

  const displayBody = response ? (beautifiedBody ?? response.body) : ''
  // A restored response can carry only a preview: load the full body from local
  // storage the first time the tab is shown.
  useEffect(() => {
    if (!response?.bodyRef) return
    let cancelled = false
    void readSpilledBody(response).then((body) => {
      if (cancelled || body === null) return
      const current = useTabsStore.getState().tabs.find((candidate) => candidate.id === tabId)?.response
      if (!current || current.bodyRef !== response.bodyRef) return
      useTabsStore.getState().setResponse(tabId, { ...current, body, bodyRef: undefined })
    })
    return () => { cancelled = true }
  }, [tabId, response])
  // Cap heavy syntax highlighting / pretty-printing for very large payloads.
  const bodySizeKB = displayBody.length / 1024
  const tooLargeToRender = bodySizeKB > responseMaxRenderSizeKB
  const isJson = response ? (response.contentType.includes('json') || displayBody.trim().match(/^[[{]/) != null) : false
  // One parse per body: the validation badge, the pretty view and the graph all
  // read the same result instead of re-parsing on every render.
  const parsedBody = useMemo(() => {
    if (!response || !isJson) return undefined
    try { return JSON.parse(displayBody) as unknown } catch { return undefined }
  }, [response, isJson, displayBody])
  const jsonValid = parsedBody !== undefined
  let validationBadge: string | null = null
  if (response && isJson && !tooLargeToRender) {
    validationBadge = jsonValid ? 'valid' : 'invalid'
  }

  // Pretty-printed body used for both display and match counting. The source is
  // already validated by parsedBody, so prettyJson only re-indents it (no second parse).
  const prettyBody = useMemo(() => {
    if (isJson && jsonValid && view === 'pretty' && !tooLargeToRender) {
      try { return prettyJson(displayBody, 2, false) } catch { return displayBody }
    }
    return displayBody
  }, [displayBody, isJson, jsonValid, view, tooLargeToRender])
  const changedLines = useMemo(() => changedLineIndexes(previousBodyRef.current, prettyBody), [prettyBody])
  const previousMeta = previousMetaRef.current
  const statusChanged = previousMeta ? previousMeta.status !== response?.status : false
  const timeChanged = previousMeta ? previousMeta.ms !== response?.ms : false
  const sizeChanged = previousMeta ? previousMeta.size !== response?.size : false

  useEffect(() => {
    if (!response || loading) return
    previousBodyRef.current = prettyBody
    previousMetaRef.current = { status: response.status, ms: response.ms, size: response.size }
  }, [loading, prettyBody, response])

  // Count total matches in the displayed text
  const matchCount = useMemo(() => {
    if (!searchQuery || !searchOpen) return 0
    const term = searchQuery.toLowerCase()
    const body = prettyBody.toLowerCase()
    let count = 0
    let pos = 0
    let idx: number
    while ((idx = body.indexOf(term, pos)) !== -1) { count++; pos = idx + term.length }
    return count
  }, [prettyBody, searchQuery, searchOpen])

  // Scroll the current match into view after each render
  useEffect(() => {
    if (!bodyRef.current || !searchQuery || !matchCount) return
    const marks = bodyRef.current.querySelectorAll<HTMLElement>('mark')
    marks.forEach((m) => { m.style.outline = '' })
    const safeIdx = ((matchIndex % matchCount) + matchCount) % matchCount
    const target = marks[safeIdx]
    if (target) {
      target.style.outline = '2px solid var(--color-accent, #7c3aed)'
      target.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
    }
  }, [matchIndex, matchCount, searchQuery, responseFlash, view, tab])

  if (loading) {
    return <ResponseWaitingState loading headerActions={headerActions} />
  }

  if (!response) {
    return <ResponseWaitingState loading={false} headerActions={headerActions} />
  }

  if (response.error) {
    const { code, message } = response.error
    const hint: Record<string, string> = {
      CONN_ERR:    tr('Make sure the target server is running and the URL is reachable from this machine.'),
      TIMEOUT:     tr('Increase the timeout in request settings or check server responsiveness.'),
      NO_URL:      tr('Enter a URL in the address bar and try again.'),
      INVALID_URL: tr('Check the URL syntax — it must start with http:// or https://'),
      AUTH_ERR:    tr('Check your authentication settings (token, credentials, or OAuth2 config).'),
      SCRIPT_ERR:  tr('Fix the pre-request script and run the request again.'),
      READ_ERR:    tr('The server started responding but the connection dropped before the body was fully received.'),
      PARSE_ERR:   tr('Internal request encoding error. Try refreshing the request and sending again.'),
    }
    const humanCode: Record<string, string> = {
      CONN_ERR:    tr('Connection refused'),
      TIMEOUT:     tr('Request timeout'),
      NO_URL:      tr('No URL'),
      INVALID_URL: tr('Invalid URL'),
      AUTH_ERR:    tr('Auth error'),
      SCRIPT_ERR:  tr('Script error'),
      READ_ERR:    tr('Read error'),
      PARSE_ERR:   tr('Parse error'),
      ERR:         tr('Request error'),
    }
    // Detect connection-refused patterns in raw ERR messages for better display
    const effectiveCode = code === 'ERR' && (
      message.toLowerCase().includes('connection refused') ||
      message.toLowerCase().includes('dial tcp') ||
      message.toLowerCase().includes('no such host') ||
      message.toLowerCase().includes('network unreachable')
    ) ? 'CONN_ERR' : code
    return (
      <div data-api-response className="flex-1 flex flex-col">
        <ResponseHeaderBar headerActions={headerActions}>
          <span className="api-nothing-error-badge">
            {humanCode[effectiveCode] ?? effectiveCode}
          </span>
        </ResponseHeaderBar>
        <div className="flex-1 flex items-center justify-center p-4">
          <div className="api-nothing-error text-center max-w-sm w-full">
            <svg aria-hidden="true" viewBox="0 0 104 104" className="mx-auto mb-5 h-20 w-20">
              {Array.from({ length: 169 }, (_, index) => {
                const x = index % 13 - 6, y = Math.floor(index / 13) - 6
                const ring = Math.abs(Math.hypot(x, y) - 5.5) < .55
                const mark = x === 0 && ((y >= -3 && y <= 0) || y === 3)
                return ring || mark ? <circle key={index} cx={52+x*8} cy={52+y*8} r={mark ? 2.4 : 1.6} className={mark ? 'api-nothing-glyph-core' : 'api-nothing-glyph-ring'} /> : null
              })}
            </svg>
            <p className="api-nothing-headline mb-5">{humanCode[effectiveCode] ?? tr('Request failed')}</p>
            <p className="api-nothing-error-detail">{message}</p>
            {hint[effectiveCode] && (
              <p className="text-xs text-text-3 leading-relaxed mt-4">{hint[effectiveCode]}</p>
            )}
          </div>
        </div>
      </div>
    )
  }

  const graphData: unknown = isJson ? parsedBody : null

  return (
    <>
      <div data-api-response className={cn('flex-1 flex flex-col min-h-0', responseFlash && 'response-arrived')}>
        {/* Status bar with validation badge */}
        <div className="api-result flex h-9 shrink-0 items-center gap-3 overflow-x-auto border-b border-border-1 bg-surface-1 px-3">
          <span className="api-dot-label">{tr('Response')}</span>
          <span className={cn('api-http-status shrink-0 px-2 py-0.5 rounded text-[10px] font-medium', statusClass(response.status), responseFlash && (statusChanged || !previousMeta) && 'status-pulse-once')}>
            {response.status} {response.statusText}
          </span>
          {validationBadge && (
            <span className={cn(
              'px-2 py-0.5 rounded text-[10px] font-medium',
              validationBadge === 'valid' ? 'bg-success/20 text-success' : 'bg-error/20 text-error'
            )}>
              {validationBadge === 'valid' ? `✓ ${tr('valid JSON')}` : `✗ ${tr('invalid JSON')}`}
            </span>
          )}
          <div className="ml-auto flex shrink-0 items-center gap-3 text-[10px] text-text-3">
            <span>
              <span className="text-text-4">{tr('time')} </span>
              <span className={cn('rounded px-1 text-text-2', responseFlash && (timeChanged || !previousMeta) && 'metric-flash')}>{response.ms} ms</span>
            </span>
            <span>
              <span className="text-text-4">{tr('size')} </span>
              <span className={cn('rounded px-1 text-text-2', responseFlash && (sizeChanged || !previousMeta) && 'metric-flash')}>{formatBytes(response.size)}</span>
            </span>
            {request && (
              <button type="button" onClick={copyReport}
                title={tr('Copy a Markdown verification report (status, time, checks) to paste into a pull request')}
                className={cn('flex items-center gap-1 rounded px-1.5 py-0.5 hover:bg-surface-3', copiedReport ? 'text-success' : 'text-text-3 hover:text-text-1')}>
                {copiedReport ? <Check size={11} aria-hidden="true" /> : <ClipboardCheck size={11} aria-hidden="true" />}
                {copiedReport ? tr('Copied') : tr('Copy for PR')}
              </button>
            )}
            {headerActions}
          </div>
        </div>

        {timelineOpen && <NetworkTimeline response={response} />}

        {/* Tabs with action buttons */}
        <div className="api-response-tabs flex items-center gap-0.5 px-3 border-b border-border-1">
          <button
            onClick={() => { setTab('body'); updateViewState(tabId, { responseSection: 'body' }) }}
            className={cn('px-3 py-2 text-xs relative', tab === 'body' ? 'text-text-1' : 'text-text-3 hover:text-text-2')}
          >
            {tr('Body')}
            {tab === 'body' && <span className="absolute bottom-0 left-2 right-2 h-[2px] bg-accent rounded-t" />}
          </button>
          <button
            onClick={() => { setTab('headers'); updateViewState(tabId, { responseSection: 'headers' }) }}
            className={cn('px-3 py-2 text-xs relative', tab === 'headers' ? 'text-text-1' : 'text-text-3 hover:text-text-2')}
          >
            {tr('Headers')}
            <span className="ml-1 px-1 py-0.5 text-[9px] rounded bg-surface-3 text-text-3">
              {Object.keys(response.headers).length}
            </span>
            {tab === 'headers' && <span className="absolute bottom-0 left-2 right-2 h-[2px] bg-accent rounded-t" />}
          </button>

          {contractResult?.hasSpec && (
            <button
              onClick={() => { setTab('contract'); updateViewState(tabId, { responseSection: 'contract' }) }}
              className={cn('px-3 py-2 text-xs relative', tab === 'contract' ? 'text-text-1' : 'text-text-3 hover:text-text-2')}
            >
              {tr('Contract')}
              {contractResult.valid ? (
                <span className="ml-1 px-1 py-0.5 text-[9px] rounded bg-success/20 text-success">
                  <Check size={10} className="inline" /> {tr('pass')}
                </span>
              ) : (
                <span className="ml-1 px-1 py-0.5 text-[9px] rounded bg-error/20 text-error">
                  <XCircle size={10} className="inline" /> {contractResult.errors.length}
                </span>
              )}
              {tab === 'contract' && <span className="absolute bottom-0 left-2 right-2 h-[2px] bg-accent rounded-t" />}
            </button>
          )}

          {!contractResult?.hasSpec && oaSpec && (
            <button
              onClick={() => { setTab('contract'); updateViewState(tabId, { responseSection: 'contract' }) }}
              className={cn('px-3 py-2 text-xs relative', tab === 'contract' ? 'text-text-1' : 'text-text-3 hover:text-text-2')}
            >
              {tr('Contract')}
              <span className="ml-1 px-1 py-0.5 text-[9px] rounded bg-warning/20 text-warning">
                <ShieldOff size={10} className="inline" /> {tr('no spec')}
              </span>
              {tab === 'contract' && <span className="absolute bottom-0 left-2 right-2 h-[2px] bg-accent rounded-t" />}
            </button>
          )}

          <button type="button" aria-expanded={timelineOpen} className="px-3 py-2 text-xs text-text-3 hover:text-text-1 aria-expanded:text-text-1" onClick={() => setTimelineOpen(open => !open)}>
            {tr('Timeline')}
          </button>
          {testResultCount > 0 && (
            <button
              onClick={() => { setTab('assertions'); updateViewState(tabId, { responseSection: 'assertions' }) }}
              className={cn('px-3 py-2 text-xs relative', tab === 'assertions' ? 'text-text-1' : 'text-text-3 hover:text-text-2')}
            >
              {tr('Tests')}
              <span className={cn(
                'ml-1 px-1 py-0.5 text-[9px] rounded',
                allTestsPassed
                  ? 'bg-success/20 text-success'
                  : 'bg-error/20 text-error'
              )}>
                {testPassCount}/{testResultCount}
              </span>
              {tab === 'assertions' && <span className="absolute bottom-0 left-2 right-2 h-[2px] bg-accent rounded-t" />}
            </button>
          )}

          {tab === 'body' && (
            <div className="api-body-tools flex items-center gap-1 ml-auto">
              <button
                onClick={() => {
                  setSearchOpen(!searchOpen)
                  if (searchOpen) {
                    setSearchInput('')
                    setSearchQuery('')
                  }
                }}
                className={cn('p-1 rounded hover:bg-surface-2', searchOpen ? 'text-accent' : 'text-text-4 hover:text-text-2')}
                title={tr('Find in response (Ctrl+F)')}
              >
                <Search size={12} />
              </button>
              {/* Action buttons */}
              <button
                onClick={() => setShowFullscreen(true)}
                className="p-1 text-text-4 hover:text-text-2 rounded hover:bg-surface-2"
                title={tr('Expand')}
              >
                <Maximize2 size={12} />
              </button>
              <button
                onClick={() => setShowGraph(true)}
                disabled={!graphData}
                className="p-1 text-text-4 hover:text-text-2 rounded hover:bg-surface-2 disabled:opacity-40"
                title={tr('Open JSON graph')}
              >
                <GitBranch size={12} />
              </button>
              <button
                onClick={() => setShowDiffPicker(true)}
                className="p-1 text-text-4 hover:text-text-2 rounded hover:bg-surface-2"
                title={tr('Compare with another response')}
              >
                <GitCompare size={12} />
              </button>
              <button
                onClick={() => {
                  if (isJson) {
                    try {
                      setBeautifiedBody(prettyJson(displayBody))
                      setView('pretty')
                      updateViewState(tabId, { responseBodyView: 'pretty' })
                    } catch { /* invalid JSON notice is shown in the body view */ }
                    return
                  }
                  const trimmed = displayBody.trim()
                  if (response.contentType.includes('xml') || response.contentType.includes('html') || trimmed.startsWith('<')) {
                    setBeautifiedBody(formatXmlLike(displayBody))
                    setView('pretty')
                    updateViewState(tabId, { responseBodyView: 'pretty' })
                  }
                }}
                className="p-1 text-text-4 hover:text-text-2 rounded hover:bg-surface-2"
                title={tr('Beautify response body')}
              >
                <Sparkles size={12} />
              </button>

              {/* Beautify/Raw toggle */}
              <span className="text-text-4 text-[9px] mx-1">|</span>
              <button
                onClick={() => { setView('pretty'); updateViewState(tabId, { responseBodyView: 'pretty' }) }}
                className={cn('px-2 py-0.5 text-[10px] rounded', view === 'pretty' ? 'bg-accent text-white' : 'text-text-4')}
              >
                {tr('Beautify')}
              </button>
              <button
                onClick={() => { setView('raw'); updateViewState(tabId, { responseBodyView: 'raw' }) }}
                className={cn('px-2 py-0.5 text-[10px] rounded', view === 'raw' ? 'bg-accent text-white' : 'text-text-4')}
              >
                {tr('Raw')}
              </button>
              <button
                onClick={copyBody}
                className={cn('ml-1 p-1 rounded', copiedBody ? 'text-success' : 'text-text-4 hover:text-text-2')}
                title={copiedBody ? tr('Copied!') : tr('Copy response body')}
              >
                {copiedBody ? <Check size={12} /> : <Copy size={12} />}
              </button>
              {response.contentType.includes('pdf') && (
                <button
                  onClick={() => {
                    const bytes = responseBytes(response)
                    useAppStore.getState().queueFileImport({ kind: 'pdf', name: 'response.pdf', bytes })
                    useAppStore.getState().setActiveRail('pdfeditor')
                  }}
                  className="ml-0.5 p-1 text-text-4 hover:text-accent rounded"
                  title={tr('Open in PDF Editor')}
                >
                  <FileText size={12} />
                </button>
              )}
            </div>
          )}
        </div>

        {/* Find bar — shown only on the Body tab when open */}
        {tab === 'body' && searchOpen && (
          <div className="flex items-center gap-1.5 px-3 py-1.5 border-b border-border-1 bg-surface-2">
            <Search size={11} className="text-text-4 shrink-0" />
            <input
              ref={searchRef}
              value={searchInput}
              onChange={(e) => setSearchInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault()
                  if (e.shiftKey) setMatchIndex((i) => i - 1)
                  else setMatchIndex((i) => i + 1)
                }
                if (e.key === 'Escape') {
                  setSearchOpen(false)
                  setSearchInput('')
                  setSearchQuery('')
                }
              }}
              placeholder={tr('Find in response…')}
              className="flex-1 bg-transparent text-[11px] text-text-1 placeholder:text-text-4 outline-none min-w-0"
              spellCheck={false}
            />
            {searchQuery && (
              <span className={cn(
                'text-[10px] shrink-0 tabular-nums',
                matchCount === 0 ? 'text-error' : 'text-text-3'
              )}>
                {matchCount === 0 ? tr('no matches') : `${((matchIndex % matchCount) + matchCount) % matchCount + 1} / ${matchCount}`}
              </span>
            )}
            <button
              onClick={() => setMatchIndex((i) => i - 1)}
              disabled={matchCount === 0}
              className="p-0.5 rounded text-text-4 hover:text-text-2 disabled:opacity-30 hover:bg-surface-3"
              title={tr('Previous match (Shift+Enter)')}
            >
              <ChevronUp size={12} />
            </button>
            <button
              onClick={() => setMatchIndex((i) => i + 1)}
              disabled={matchCount === 0}
              className="p-0.5 rounded text-text-4 hover:text-text-2 disabled:opacity-30 hover:bg-surface-3"
              title={tr('Next match (Enter)')}
            >
              <ChevronDown size={12} />
            </button>
            <button
              onClick={() => { setSearchOpen(false); setSearchInput(''); setSearchQuery('') }}
              className="p-0.5 rounded text-text-4 hover:text-text-2 hover:bg-surface-3"
              title={tr('Close (Escape)')}
            >
              <X size={12} />
            </button>
          </div>
        )}

        {/* Content */}
        <div
          ref={bodyRef}
          role="tabpanel"
          tabIndex={0}
          aria-label={tr('Response Body')}
          onContextMenu={onBodyContextMenu}
          onKeyDown={onBodyKeyDown}
          onScroll={(e) => {
            const viewState = useTabsStore.getState().getViewState(tabId)
            updateViewState(tabId, {
              responseScrollTop: {
                ...viewState.responseScrollTop,
                [tab]: e.currentTarget.scrollTop,
              },
            })
          }}
          className="flex-1 overflow-auto p-3"
        >
          {tab === 'body' && (
            <>
              {validationBadge === 'invalid' && view === 'pretty' && (
                <div className="mb-2 flex items-center gap-2 rounded border border-warning/20 bg-warning/10 px-3 py-2 text-[11px] text-warning">
                  <AlertTriangle size={12} />
                  <span>{tr('Response is not valid JSON - showing raw body.')}</span>
                </div>
              )}
              {tooLargeToRender ? (
                <>
                  <div className="mb-2 flex items-center gap-2 rounded border border-warning/20 bg-warning/10 px-3 py-2 text-[11px] text-warning">
                    <AlertTriangle size={12} />
                    <span>{tr('Response is {size} KB — syntax highlighting disabled for performance (limit {limit} KB, change it in Settings → Editor).', { size: Math.round(bodySizeKB), limit: responseMaxRenderSizeKB })}</span>
                  </div>
                  <pre className="text-xs font-mono whitespace-pre-wrap break-all text-text-2" style={{ fontSize: respFontPx }}>
                    {prettyBody.slice(0, responseMaxRenderSizeKB * 1024)}
                    {displayBody.length > responseMaxRenderSizeKB * 1024 && `\n${tr('… truncated')}`}
                  </pre>
                </>
              ) : (
                <pre className="api-payload text-xs font-mono whitespace-pre-wrap break-all" style={{ fontSize: respFontPx }}>
                  <HighlightedResponseBody
                    text={prettyBody}
                    searchTerm={searchQuery}
                    highlightJson={isJson && view === 'pretty' && validationBadge === 'valid'}
                    changedLines={responseFlash ? changedLines : new Set()}
                  />
                </pre>
              )}
            </>
          )}
          {tab === 'headers' && (
            <div className="flex flex-col gap-0.5">
              {Object.entries(response.headers).map(([k, v]) => (
                <div key={k} className="flex gap-2 text-xs font-mono">
                  <span className="text-accent-light shrink-0">{k}</span>
                  <span className="text-text-2 break-all">{v}</span>
                </div>
              ))}
            </div>
          )}
          {tab === 'contract' && contractResult && (
            <ContractResultView result={contractResult} />
          )}
          {tab === 'contract' && !contractResult && (
            <NoContractView />
          )}
          {tab === 'assertions' && testResultCount > 0 && (
            <AssertionsView results={assertionResults} scriptRuns={scriptRuns} />
          )}
        </div>
      </div>

      {clipboardError && <div role="status" className="px-3 py-2 text-xs text-error">{clipboardError}</div>}
      {valueMenu && (
        <ContextMenu
          x={valueMenu.x}
          y={valueMenu.y}
          items={[
            ...bodyContextItems(false, !!valueMenu.copyText).map(item => ({ ...item, label: tr(item.label) })),
            ...(valueMenu.value.trim() ? [{ id: 'save', separatorBefore: true, label: tr('Save as environment variable…') }] : []),
          ]}
          onSelect={(id) => {
            if (id === 'save') setSaveVar({ value: valueMenu.value, suggestedKey: valueMenu.suggestedKey })
            else if (id === 'copy' || id === 'copy-body') {
              void navigator.clipboard.writeText(id === 'copy-body' ? response.body : valueMenu.copyText)
                .catch(() => setClipboardError(tr('Clipboard access failed. Use the keyboard shortcut.')))
            } else if (id === 'select-all' && bodyRef.current) {
              const range = document.createRange()
              range.selectNodeContents(bodyRef.current)
              const selection = window.getSelection()
              selection?.removeAllRanges(); selection?.addRange(range)
            }
            setValueMenu(null)
          }}
          onClose={() => setValueMenu(null)}
        />
      )}

      {saveVar && (
        <SaveEnvVarModal
          value={saveVar.value}
          suggestedKey={saveVar.suggestedKey}
          onClose={() => setSaveVar(null)}
        />
      )}

      {showGraph && graphData !== null && (
        <JsonGraphModal
          title={tr('Response Body JSON Graph')}
          json={displayBody}
          onClose={() => setShowGraph(false)}
        />
      )}

      {showFullscreen && (
        <FullscreenBodyModal
          body={response.body}
          contentType={response.contentType}
          onClose={() => setShowFullscreen(false)}
        />
      )}

      {showDiff && (
        <DiffModal
          leftLabel={tr('Current')}
          rightLabel={diffRightLabel}
          leftBody={response.body}
          rightBody={diffRightBody}
          onClose={() => setShowDiff(false)}
        />
      )}

      {showDiffPicker && (
        <DiffPickerModal
          currentTabId={tabId}
          onConfirm={(body, label) => {
            setDiffRightBody(body)
            setDiffRightLabel(label)
            setShowDiffPicker(false)
            setShowDiff(true)
          }}
          onCancel={() => setShowDiffPicker(false)}
        />
      )}
    </>
  )
}

function ContractResultView({ result }: { result: ContractValidationResult }) {
  const tr = useUiTranslation()
  const bodyErrors = result.errors.filter((e) => e.category === 'body')
  const statusErrors = result.errors.filter((e) => e.category === 'status')
  const ctErrors = result.errors.filter((e) => e.category === 'contentType')
  const headerErrors = result.errors.filter((e) => e.category === 'header')

  return (
    <div className="flex flex-col gap-3">
      {/* Summary */}
      <div className="flex items-center gap-3 p-3 rounded-md bg-surface-2 border border-border-1">
        {result.valid ? (
          <>
            <ShieldCheck size={20} className="text-success" />
            <div>
              <p className="text-xs font-medium text-success">{tr('Contract valid')}</p>
              <p className="text-[10px] text-text-4">{tr('Response satisfies all OpenAPI constraints')}</p>
            </div>
          </>
        ) : (
          <>
            <ShieldAlert size={20} className="text-error" />
            <div>
              <p className="text-xs font-medium text-error">{tr('Contract violations found')}</p>
              <p className="text-[10px] text-text-4">
                {result.errors.length} {result.errors.length === 1 ? tr('error') : tr('errors')}
                {result.warnings.length > 0 && `, ${result.warnings.length} ${result.warnings.length === 1 ? tr('warning') : tr('warnings')}`}
              </p>
            </div>
          </>
        )}
      </div>

      {/* Export buttons */}
      <div className="flex items-center gap-1.5">
        <span className="text-[9px] text-text-4 uppercase tracking-wider">{tr('Export')}</span>
        <button
          onClick={() => downloadBlob(exportContractReportMarkdown(result), 'contract-report.md', 'text/markdown')}
          className="flex items-center gap-1 px-2 py-1 text-[10px] rounded bg-surface-2 border border-border-1 text-text-3 hover:text-text-1 hover:border-border-2 transition-colors"
          title={tr('Download Markdown report')}
        >
          <FileText size={10} /> MD
        </button>
        <button
          onClick={() => downloadBlob(exportContractReportHtml(result), 'contract-report.html', 'text/html')}
          className="flex items-center gap-1 px-2 py-1 text-[10px] rounded bg-surface-2 border border-border-1 text-text-3 hover:text-text-1 hover:border-border-2 transition-colors"
          title={tr('Download HTML report')}
        >
          <FileCode size={10} /> HTML
        </button>
        <button
          onClick={() => downloadBlob(exportContractReportJson(result), 'contract-report.json', 'application/json')}
          className="flex items-center gap-1 px-2 py-1 text-[10px] rounded bg-surface-2 border border-border-1 text-text-3 hover:text-text-1 hover:border-border-2 transition-colors"
          title={tr('Download JSON report')}
        >
          <FileJson size={10} /> JSON
        </button>
      </div>
      {statusErrors.length > 0 && (
        <ErrorCategory label={tr('Status Code')} icon={AlertTriangle} errors={statusErrors} />
      )}

      {/* Content-Type Errors */}
      {ctErrors.length > 0 && (
        <ErrorCategory label="Content-Type" icon={AlertTriangle} errors={ctErrors} />
      )}

      {/* Header Errors */}
      {headerErrors.length > 0 && (
        <ErrorCategory label={tr('Headers')} icon={AlertTriangle} errors={headerErrors} />
      )}

      {/* Body Errors */}
      {bodyErrors.length > 0 && (
        <ErrorCategory label={tr('Response Body')} icon={AlertTriangle} errors={bodyErrors} />
      )}

      {/* Warnings */}
      {result.warnings.length > 0 && (
        <div className="flex flex-col gap-1.5">
          <div className="flex items-center gap-1.5">
            <AlertTriangle size={13} className="text-warning" />
            <span className="text-[10px] font-medium text-warning uppercase tracking-wider">{tr('Warnings')}</span>
          </div>
          {result.warnings.map((w, i) => (
            <div key={i} className="flex items-start gap-2 px-3 py-2 rounded bg-warning/5 border border-warning/10">
              <span className="mt-0.5 w-1 h-1 rounded-full bg-warning flex-shrink-0" />
              <span className="text-[11px] text-text-2">{w.message}</span>
            </div>
          ))}
        </div>
      )}

      {/* Empty body */}
      {bodyErrors.length === 0 && statusErrors.length === 0 && ctErrors.length === 0 && headerErrors.length === 0 && result.warnings.length === 0 && result.valid && (
        <div className="flex flex-col items-center justify-center py-8 gap-3">
          <ShieldCheck size={32} className="text-success" />
          <p className="text-xs text-text-3">{tr('All contract checks passed')}</p>
        </div>
      )}
    </div>
  )
}

function ErrorCategory({ label, icon: Icon, errors }: { label: string; icon: React.ElementType; errors: Array<{ message: string; detail?: string }> }) {
  return (
    <div className="flex flex-col gap-1.5">
      <div className="flex items-center gap-1.5">
        <Icon size={13} className="text-error" />
        <span className="text-[10px] font-medium text-error uppercase tracking-wider">{label}</span>
        <span className="text-[9px] text-text-4">({errors.length})</span>
      </div>
      {errors.map((e, i) => (
        <div key={i} className="flex flex-col gap-0.5 px-3 py-2 rounded bg-error/5 border border-error/10">
          <span className="text-[11px] text-error font-mono">{e.message}</span>
          {e.detail && (
            <span className="text-[10px] text-text-4">{e.detail}</span>
          )}
        </div>
      ))}
    </div>
  )
}

function NoContractView() {
  const tr = useUiTranslation()
  return (
    <div className="flex flex-col items-center justify-center py-8 gap-3">
      <ShieldOff size={32} className="text-text-4" />
      <div className="text-center">
        <p className="text-xs text-text-3">{tr('No OpenAPI contract linked')}</p>
        <p className="text-[10px] text-text-4 mt-1 max-w-[280px]">
          {tr('This request was not imported from an OpenAPI spec. To enable contract testing, import a collection from an OpenAPI/Swagger file.')}
        </p>
      </div>
    </div>
  )
}

function downloadBlob(content: string, filename: string, mime: string) {
  const blob = new Blob([content], { type: mime })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
  URL.revokeObjectURL(url)
}

function AssertionsView({ results, scriptRuns }: { results: AssertionResult[]; scriptRuns: ScriptRunResult[] }) {
  const tr = useUiTranslation()
  const scriptTests = scriptRuns.flatMap((run) => run.tests.map((test) => ({ ...test, phase: run.phase })))
  const scriptErrors = scriptRuns.filter((run) => run.error)
  const total = results.length + scriptTests.length + scriptErrors.length
  const passed = results.filter((r) => r.passed).length + scriptTests.filter((r) => r.passed).length

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center gap-3 p-2 rounded-md bg-surface-2 border border-border-1">
        <span className={cn('text-xs font-medium', passed === total ? 'text-success' : 'text-error')}>
          {passed}/{total} {tr('passed')}
        </span>
        {passed === total ? (
          <Check size={14} className="text-success" />
        ) : (
          <X className="text-error" size={14} />
        )}
      </div>
      {scriptRuns.length > 0 && (
        <div className="flex flex-col gap-1">
          {scriptRuns.map((run, idx) => (
            <div key={`${run.phase}-${idx}`} className="flex items-center gap-2 px-3 py-1.5 rounded bg-surface-2 border border-border-1 text-[10px]">
              <span className={cn('font-medium uppercase', run.passed ? 'text-success' : 'text-error')}>{run.phase}</span>
              <span className="text-text-4">{run.durationMs} ms</span>
              {run.logs.length > 0 && <span className="text-text-4 truncate">{tr('logs')}: {run.logs.join(' | ')}</span>}
              {run.error && <span className="text-error truncate">{run.error}</span>}
            </div>
          ))}
        </div>
      )}
      {results.map((r) => (
        <div
          key={r.assertionId}
          className={cn(
            'flex items-start gap-2 px-3 py-2 rounded border text-[11px] font-mono',
            r.passed
              ? 'bg-success/5 border-success/10 text-success'
              : 'bg-error/5 border-error/10 text-error'
          )}
        >
          {r.passed ? <Check size={12} className="mt-0.5 flex-shrink-0" /> : <X size={12} className="mt-0.5 flex-shrink-0" />}
          <div className="flex flex-col gap-0.5 min-w-0">
            <span className="text-text-2">{r.label}</span>
            <span className="text-[10px] text-text-4">
              {tr('actual')}: {r.actual} {r.passed ? '' : `| ${tr('expected')}: ${r.expected}`}
            </span>
          </div>
        </div>
      ))}
      {scriptTests.map((r, i) => (
        <div
          key={`${r.phase}-${r.name}-${i}`}
          className={cn(
            'flex items-start gap-2 px-3 py-2 rounded border text-[11px] font-mono',
            r.passed
              ? 'bg-success/5 border-success/10 text-success'
              : 'bg-error/5 border-error/10 text-error'
          )}
        >
          {r.passed ? <Check size={12} className="mt-0.5 flex-shrink-0" /> : <X size={12} className="mt-0.5 flex-shrink-0" />}
          <div className="flex flex-col gap-0.5 min-w-0">
            <span className="text-text-2">{r.name}</span>
            <span className="text-[10px] text-text-4">
              {tr('script')}: {r.phase}{r.error ? ` | ${r.error}` : ''}
            </span>
          </div>
        </div>
      ))}
    </div>
  )
}
