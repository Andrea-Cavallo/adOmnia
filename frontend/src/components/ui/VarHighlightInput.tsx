import { useCallback, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { cn } from '@/lib/utils'
import { varNameAtIndex } from '@/lib/substVars'
import { isDynamicVar } from '@/lib/headerValues'
import { useSettingsStore } from '@/stores/settings'
import { useKnownUiTranslation } from '@/lib/uiI18n'
import { VarEditPopover, varEditTarget, type VarEditTarget } from '@/components/ui/VarEditPopover'
import { useVarContextMenu } from '@/components/ui/varContextMenu'

interface VarCandidate {
  name: string
  isVault: boolean
}

interface AutocompleteState {
  start: number
  query: string
  items: VarCandidate[]
  index: number
  x: number
  y: number
}

interface VarHighlightInputProps {
  value: string
  onChange: (v: string) => void
  resolvedVars: Record<string, string>
  hasActiveEnv: boolean
  placeholder?: string
  className?: string
  onKeyDown?: (e: React.KeyboardEvent<HTMLInputElement>) => void
  onFocus?: (e: React.FocusEvent<HTMLInputElement>) => void
  onBlur?: (e: React.FocusEvent<HTMLInputElement>) => void
  inputRef?: React.RefObject<HTMLInputElement | null>
}

type Segment = { text: string; type: 'plain' | 'resolved' | 'missing' | 'noenv' }

interface VarTooltip {
  varName: string
  content: string
  type: 'resolved' | 'missing' | 'empty' | 'noenv'
  x: number
  y: number
}

// ─── Canvas-based text measurement ───────────────────────────────────────────

let _ctx: CanvasRenderingContext2D | null = null
function getMeasureCtx(): CanvasRenderingContext2D | null {
  if (!_ctx) {
    try { _ctx = document.createElement('canvas').getContext('2d') } catch { /* not available */ }
  }
  return _ctx
}

/**
 * Returns the character index in `input.value` that sits under the given
 * clientX mouse coordinate, accounting for padding and horizontal scroll.
 */
function charIndexAtX(input: HTMLInputElement, clientX: number): number {
  const ctx = getMeasureCtx()
  if (!ctx) return 0
  const rect = input.getBoundingClientRect()
  const cs = window.getComputedStyle(input)
  ctx.font = `${cs.fontSize} ${cs.fontFamily}`
  const paddingLeft = Number.parseFloat(cs.paddingLeft) || 0
  const relX = clientX - rect.left - paddingLeft + input.scrollLeft
  const text = input.value
  let accumulated = 0
  for (let i = 0; i < text.length; i++) {
    const cw = ctx.measureText(text[i]).width
    if (relX < accumulated + cw / 2) return i
    accumulated += cw
  }
  return text.length
}

/** Pixel X (client coords) of the caret at the given character index. */
function caretXAtIndex(input: HTMLInputElement, charIdx: number): number {
  const ctx = getMeasureCtx()
  const rect = input.getBoundingClientRect()
  const cs = window.getComputedStyle(input)
  const paddingLeft = Number.parseFloat(cs.paddingLeft) || 0
  if (!ctx) return rect.left + paddingLeft
  ctx.font = `${cs.fontSize} ${cs.fontFamily}`
  const width = ctx.measureText(input.value.slice(0, charIdx)).width
  return rect.left + paddingLeft + width - input.scrollLeft
}

/**
 * If the caret sits inside an unterminated `{{…` token, return the token's start
 * index and the partial query typed so far. Otherwise null.
 */
function openVarQueryAt(text: string, caret: number): { start: number; query: string } | null {
  const before = text.slice(0, caret)
  const open = before.lastIndexOf('{{')
  if (open === -1) return null
  const between = before.slice(open + 2)
  if (between.includes('}}') || between.includes('{{')) return null
  return { start: open, query: between.trim() }
}

// ─── Segment parsing ──────────────────────────────────────────────────────────

function parseSegments(
  text: string,
  resolvedVars: Record<string, string>,
  hasActiveEnv: boolean,
): Segment[] {
  const segments: Segment[] = []
  const re = /\{\{([^{}]+)\}\}/g
  let last = 0
  let m: RegExpExecArray | null

  while ((m = re.exec(text)) !== null) {
    if (m.index > last) segments.push({ text: text.slice(last, m.index), type: 'plain' })
    const varName = m[1].trim()
    if (isDynamicVar(varName)) {
      segments.push({ text: m[0], type: 'resolved' })
    } else if (!hasActiveEnv) {
      segments.push({ text: m[0], type: 'noenv' })
    } else if (varName in resolvedVars && resolvedVars[varName] !== '') {
      segments.push({ text: m[0], type: 'resolved' })
    } else {
      segments.push({ text: m[0], type: 'missing' })
    }
    last = m.index + m[0].length
  }

  if (last < text.length) segments.push({ text: text.slice(last), type: 'plain' })
  return segments
}

const TYPE_STYLE: Record<Segment['type'], string> = {
  plain:    'color: inherit',
  resolved: 'color: var(--color-success); background: rgba(106,191,105,0.12); border-radius: 2px',
  missing:  'color: var(--color-error);   background: rgba(239,68,68,0.10);    border-radius: 2px',
  noenv:    'color: var(--color-warning);  background: rgba(234,179,8,0.10);   border-radius: 2px',
}

function escapeHtml(text: string): string {
  return text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
}

function buildHtml(segments: Segment[]): string {
  return segments.map(({ text, type }) => `<span style="${TYPE_STYLE[type]}">${escapeHtml(text)}</span>`).join('')
}

// ─── Tooltip logic ────────────────────────────────────────────────────────────

function resolveVarTooltip(
  text: string,
  resolvedVars: Record<string, string>,
  hasActiveEnv: boolean,
  charIdx: number,
): Omit<VarTooltip, 'x' | 'y'> | null {
  const re = /\{\{([^{}]+)\}\}/g
  let m: RegExpExecArray | null
  while ((m = re.exec(text)) !== null) {
    if (charIdx >= m.index && charIdx <= m.index + m[0].length) {
      const varName = m[1].trim()
      if (isDynamicVar(varName)) return { varName, content: 'Generated on every send', type: 'resolved' }
      if (!hasActiveEnv) {
        return { varName, content: 'No active environment', type: 'noenv' }
      }
      if (varName in resolvedVars) {
        const val = resolvedVars[varName]
        if (val === '') return { varName, content: '(empty value)', type: 'empty' }
        return { varName, content: val, type: 'resolved' }
      }
      return { varName, content: 'Variable not found', type: 'missing' }
    }
  }
  return null
}

// ─── Tooltip styling ──────────────────────────────────────────────────────────

const TOOLTIP_BORDER: Record<VarTooltip['type'], string> = {
  resolved: 'border-success/40 text-success',
  missing:  'border-error/40  text-error',
  empty:    'border-warning/40 text-warning',
  noenv:    'border-warning/40 text-warning',
}

// ─── Component ────────────────────────────────────────────────────────────────

export function VarHighlightInput({
  value,
  onChange,
  resolvedVars,
  hasActiveEnv,
  placeholder,
  className,
  onKeyDown,
  onFocus,
  onBlur,
  inputRef: externalRef,
}: VarHighlightInputProps) {
  const translateKnown = useKnownUiTranslation()
  const internalRef = useRef<HTMLInputElement>(null)
  const ref = externalRef ?? internalRef
  const [tooltip, setTooltip] = useState<VarTooltip | null>(null)
  const [scrollLeft, setScrollLeft] = useState(0)
  const [varEdit, setVarEdit] = useState<VarEditTarget | null>(null)
  const { openVarMenu, varMenuElement } = useVarContextMenu(resolvedVars, setVarEdit)
  const showVaultInAutocomplete = useSettingsStore((s) => s.settings.vault.showVaultInAutocomplete)
  const [autocomplete, setAutocomplete] = useState<AutocompleteState | null>(null)

  // Variable candidates for `{{ }}` autocomplete. Vault-backed variables (value
  // starts with `vault:`) are hidden unless the setting allows them.
  const varCandidates = useMemo<VarCandidate[]>(() => {
    return Object.entries(resolvedVars)
      .map(([name, val]) => ({ name, isVault: String(val).startsWith('vault:') }))
      .filter((c) => showVaultInAutocomplete || !c.isVault)
      .sort((a, b) => a.name.localeCompare(b.name))
  }, [resolvedVars, showVaultInAutocomplete])

  const refreshAutocomplete = useCallback(() => {
    const input = ref.current
    if (!input || varCandidates.length === 0) { setAutocomplete(null); return }
    const caret = input.selectionStart ?? input.value.length
    const open = openVarQueryAt(input.value, caret)
    if (!open) { setAutocomplete(null); return }
    const q = open.query.toLowerCase()
    const items = varCandidates
      .filter((c) => c.name.toLowerCase().includes(q))
      .sort((a, b) => {
        const as = a.name.toLowerCase().startsWith(q) ? 0 : 1
        const bs = b.name.toLowerCase().startsWith(q) ? 0 : 1
        return as - bs || a.name.localeCompare(b.name)
      })
      .slice(0, 8)
    if (items.length === 0) { setAutocomplete(null); return }
    const rect = input.getBoundingClientRect()
    setAutocomplete((prev) => ({
      start: open.start,
      query: open.query,
      items,
      index: prev && prev.start === open.start ? Math.min(prev.index, items.length - 1) : 0,
      x: caretXAtIndex(input, open.start),
      y: rect.bottom,
    }))
  }, [ref, varCandidates])

  const acceptAutocomplete = useCallback((candidate: VarCandidate) => {
    const input = ref.current
    if (!input || !autocomplete) return
    const caret = input.selectionStart ?? input.value.length
    let tail = value.slice(caret)
    if (tail.startsWith('}}')) tail = tail.slice(2)
    const token = `{{${candidate.name}}}`
    const next = value.slice(0, autocomplete.start) + token + tail
    const newCaret = autocomplete.start + token.length
    onChange(next)
    setAutocomplete(null)
    requestAnimationFrame(() => {
      if (ref.current) {
        ref.current.focus()
        ref.current.setSelectionRange(newCaret, newCaret)
      }
    })
  }, [ref, autocomplete, value, onChange])

  const handleKeyDown = useCallback((e: React.KeyboardEvent<HTMLInputElement>) => {
    if (autocomplete && autocomplete.items.length > 0) {
      if (e.key === 'ArrowDown') {
        e.preventDefault()
        setAutocomplete((a) => (a ? { ...a, index: (a.index + 1) % a.items.length } : a))
        return
      }
      if (e.key === 'ArrowUp') {
        e.preventDefault()
        setAutocomplete((a) => (a ? { ...a, index: (a.index - 1 + a.items.length) % a.items.length } : a))
        return
      }
      if (e.key === 'Enter' || e.key === 'Tab') {
        e.preventDefault()
        acceptAutocomplete(autocomplete.items[autocomplete.index])
        return
      }
      if (e.key === 'Escape') {
        e.preventDefault()
        setAutocomplete(null)
        return
      }
    }
    onKeyDown?.(e)
  }, [autocomplete, acceptAutocomplete, onKeyDown])

  const segments  = parseSegments(value, resolvedVars, hasActiveEnv)
  const overlayHtml = buildHtml(segments)
  // The placeholder is shown in the overlay when the field is empty: it is escaped like the segments.
  const overlayMarkup = overlayHtml || `<span style="color:var(--color-text-4)">${escapeHtml(placeholder ?? '')}</span>`

  const handleMouseMove = useCallback(
    (e: React.MouseEvent<HTMLInputElement>) => {
      if (!ref.current) return
      const idx = charIndexAtX(ref.current, e.clientX)
      const tip = resolveVarTooltip(value, resolvedVars, hasActiveEnv, idx)
      if (tip) {
        setTooltip({ ...tip, x: e.clientX, y: e.clientY })
      } else {
        setTooltip(null)
      }
    },
    [ref, value, resolvedVars, hasActiveEnv],
  )

  const syncScroll = useCallback(() => {
    if (!ref.current) return
    setScrollLeft(ref.current.scrollLeft)
  }, [ref])

  // Opens the inline env-value editor for the {{VAR}} under the pointer.
  const openVarEditor = useCallback(
    (e: React.MouseEvent<HTMLInputElement>) => {
      if (!ref.current) return false
      const varName = varNameAtIndex(value, charIndexAtX(ref.current, e.clientX))
      if (!varName) return false
      e.preventDefault()
      setTooltip(null)
      setVarEdit(varEditTarget(varName, e.clientX, e.clientY))
      return true
    },
    [ref, value],
  )

  // Right-click on a {{VAR}}: edit it, copy its value or copy the reference.
  const openVarMenuAt = (e: React.MouseEvent<HTMLInputElement>) => {
    if (!ref.current) return
    const varName = varNameAtIndex(value, charIndexAtX(ref.current, e.clientX))
    if (!varName) return
    e.preventDefault()
    setTooltip(null)
    openVarMenu(varName, e.clientX, e.clientY)
  }

  const SHARED: React.CSSProperties = {
    fontFamily:    'var(--skin-font-mono, var(--font-mono))',
    fontSize:      'var(--api-input-size, 12px)',
    lineHeight:    '1.5',
    padding:       '0 8px',
    letterSpacing: 'normal',
    whiteSpace:    'pre',
    overflow:      'hidden',
    height:        '100%',
    width:         '100%',
  }

  return (
    <div className={cn('relative', className)}>
      {/* Colour-highlight overlay (aria-hidden, pointer-events-none) */}
      <div
        aria-hidden
        className="absolute inset-0 pointer-events-none overflow-hidden"
        style={{ ...SHARED, color: 'var(--color-text-1)' }}
      >
        <div
          className="flex h-full min-w-max items-center"
          style={{ transform: `translateX(${-scrollLeft}px)` }}
          dangerouslySetInnerHTML={{
            // nosemgrep: typescript.react.security.audit.react-dangerouslysetinnerhtml.react-dangerouslysetinnerhtml -- every dynamic part (segments, placeholder) goes through escapeHtml
            __html: overlayMarkup,
          }}
        />
      </div>

      {/* Real input — text is transparent so only the overlay colours show */}
      <input
        ref={ref}
        type="text"
        value={value}
        onChange={(e) => {
          onChange(e.target.value)
          requestAnimationFrame(() => { syncScroll(); refreshAutocomplete() })
        }}
        onKeyDown={handleKeyDown}
        onKeyUp={syncScroll}
        onClick={(e) => {
          if ((e.ctrlKey || e.metaKey) && openVarEditor(e)) return
          syncScroll()
          refreshAutocomplete()
        }}
        onScroll={syncScroll}
        onFocus={onFocus}
        onBlur={(event) => {
          window.setTimeout(() => setAutocomplete(null), 120)
          onBlur?.(event)
        }}
        onContextMenu={openVarMenuAt}
        onMouseMove={handleMouseMove}
        onMouseLeave={() => setTooltip(null)}
        placeholder={placeholder}
        spellCheck={false}
        autoComplete="off"
        className="relative w-full h-full bg-transparent text-transparent caret-text-1 outline-none placeholder:text-text-4"
        style={SHARED}
      />

      {/* Floating tooltip — portaled to document.body to escape any CSS transform ancestor */}
      {tooltip && createPortal(
        <div
          role="tooltip"
          className={cn(
            'fixed z-[9999] px-2.5 py-1.5 rounded border shadow-lg pointer-events-none',
            'bg-surface-2 backdrop-blur-sm',
            TOOLTIP_BORDER[tooltip.type],
          )}
          style={{
            left: Math.min(tooltip.x + 14, window.innerWidth - 320),
            top:  tooltip.y + 20,
            maxWidth: 360,
          }}
        >
          {/* Variable name header */}
          <div className="text-[9px] text-text-4 mb-0.5 leading-none">
            {`{{${tooltip.varName}}}`}
          </div>
          {/* Resolved value / status */}
          <div className={cn(
            'text-[11px] font-mono leading-snug break-all',
            TOOLTIP_BORDER[tooltip.type],
          )}>
            {translateKnown(tooltip.content)}
          </div>
          <div className="mt-1 text-[9px] leading-none text-text-4">{translateKnown('Right-click: edit or copy')}</div>
        </div>,
        document.body,
      )}

      {/* Variable autocomplete dropdown */}
      {autocomplete && createPortal(
        <div
          className="fixed z-[10000] min-w-[180px] max-w-[320px] overflow-hidden rounded-md border border-border-2 bg-surface-1 py-1 shadow-xl"
          style={{
            left: Math.min(autocomplete.x, window.innerWidth - 332),
            top: Math.min(autocomplete.y + 4, window.innerHeight - 200),
          }}
        >
          {autocomplete.items.map((item, i) => (
            <button
              key={item.name}
              // onMouseDown (not click) so it fires before the input's blur closes the menu.
              onMouseDown={(e) => { e.preventDefault(); acceptAutocomplete(item) }}
              onMouseEnter={() => setAutocomplete((a) => (a ? { ...a, index: i } : a))}
              className={cn(
                'flex w-full items-center gap-2 px-2.5 py-1 text-left font-mono text-[11px]',
                i === autocomplete.index ? 'bg-accent/15 text-text-1' : 'text-text-2 hover:bg-surface-2',
              )}
            >
              <span className="min-w-0 flex-1 truncate">{item.name}</span>
              {item.isVault && (
                <span className="shrink-0 rounded bg-warning/15 px-1 text-[8px] font-semibold uppercase tracking-wide text-warning">
                  vault
                </span>
              )}
            </button>
          ))}
        </div>,
        document.body,
      )}

      {varEdit && (
        <VarEditPopover target={varEdit} onClose={() => { setVarEdit(null); ref.current?.focus() }} />
      )}
      {varMenuElement}
    </div>
  )
}
