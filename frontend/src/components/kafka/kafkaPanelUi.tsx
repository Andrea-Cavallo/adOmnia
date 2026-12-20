import { useState } from 'react'
import type { ReactNode } from 'react'
import { Plus, Radio, Trash2, type LucideIcon } from 'lucide-react'
import { cn } from '@/lib/utils'

import { inputClass, labelClass, type KVRow } from './kafkaPanelTypes'
export function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="flex min-w-0 flex-col gap-1">
      <span className={labelClass}>{label}</span>
      {children}
    </label>
  )
}

export function Metric({ icon: Icon, label, value, tone = 'default' }: { icon: LucideIcon; label: string; value: string; tone?: 'default' | 'good' | 'warn' | 'bad' }) {
  return (
    <div className="min-w-0 rounded-xl border border-border-1 bg-surface-1 p-4">
      <div className="flex items-center gap-2">
        <Icon size={14} className={cn(tone === 'good' && 'text-success', tone === 'warn' && 'text-warning', tone === 'bad' && 'text-error', tone === 'default' && 'text-text-3')} />
        <span className="text-xs font-medium text-text-3">{label}</span>
      </div>
      <p className="mt-2 truncate text-lg font-medium tabular-nums text-text-1">{value}</p>
    </div>
  )
}

/** Whether the payload is JSON (shown, and formattable) or plain text (sent as is). */
export function jsonPayloadState(value: string): { kind: 'empty' } | { kind: 'json'; value: unknown } | { kind: 'invalid'; error: string } {
  const trimmed = value.trim()
  if (!trimmed) return { kind: 'empty' }
  if (!/^[[{"]/.test(trimmed)) return { kind: 'invalid', error: 'plain text' }
  try { return { kind: 'json', value: JSON.parse(trimmed) as unknown } } catch (err) { return { kind: 'invalid', error: err instanceof Error ? err.message : String(err) } }
}

export function HeadersEditor({ rows, onChange }: { rows: KVRow[]; onChange: (rows: KVRow[]) => void }) {
  // Rows have no identity of their own and are edited in place, so each gets a stable slot id (not its position, not its content).
  const [slots, setSlots] = useState(() => ({ ids: rows.map((_, slot) => slot), next: rows.length }))
  let current = slots
  if (slots.ids.length !== rows.length) {
    current = { ids: rows.map((_, slot) => slots.next + slot), next: slots.next + rows.length }
    setSlots(current)
  }
  return (
    <div className="space-y-1.5">
      {rows.map((row, index) => (
        <div key={current.ids[index]} className="grid grid-cols-[150px_1fr_26px] gap-1.5">
          <input value={row.key} onChange={(event) => onChange(rows.map((r, i) => i === index ? { ...r, key: event.target.value } : r))} className={cn(inputClass, 'h-7 font-mono')} placeholder="header" />
          <input value={row.value} onChange={(event) => onChange(rows.map((r, i) => i === index ? { ...r, value: event.target.value } : r))} className={cn(inputClass, 'h-7 font-mono')} placeholder="value" />
          <button type="button" onClick={() => { setSlots({ ids: current.ids.filter((_, i) => i !== index), next: current.next }); onChange(rows.filter((_, i) => i !== index)) }} title="Remove header" className="grid place-items-center text-text-4 hover:text-error">
            <Trash2 size={13} />
          </button>
        </div>
      ))}
      <button type="button" onClick={() => { setSlots({ ids: [...current.ids, current.next], next: current.next + 1 }); onChange([...rows, { key: '', value: '' }]) }} className="inline-flex items-center gap-1 text-[11px] text-accent hover:text-accent/80">
        <Plus size={12} /> Add header
      </button>
    </div>
  )
}

export function JsonResult({ result }: { result: unknown }) {
  if (!result) {
    return (
      <div className="flex min-h-[220px] flex-col items-center justify-center rounded border border-dashed border-border-2 bg-surface-1/60 text-center">
        <Radio size={22} className="mb-2 text-text-4" />
        <p className="text-xs font-semibold text-text-2">No Kafka response yet</p>
        <p className="mt-1 text-[11px] text-text-4">Run an action to inspect the raw backend output.</p>
      </div>
    )
  }
  return (
    <pre className="max-h-[calc(100vh-190px)] overflow-auto border-b border-border-1 py-4 text-xs font-mono text-text-2 whitespace-pre-wrap">
      {JSON.stringify(result, null, 2)}
    </pre>
  )
}
