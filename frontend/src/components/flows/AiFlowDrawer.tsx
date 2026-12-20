import '@/styles/studioNothing.css'
import { Check, Loader2, Sparkles, X } from 'lucide-react'
import { type AiFlowPreview } from '@/lib/aiFlow'
import { cn } from '@/lib/utils'

export function PreviewList({ title, items, tone = 'default' }: { title: string; items: string[]; tone?: 'default' | 'warning' | 'error' }) {
  if (items.length === 0) return null
  return (
    <div>
      <div className="mb-1 text-[10px] font-bold uppercase tracking-[0.12em] text-text-4">{title}</div>
      <div className="space-y-1">
        {items.slice(0, 8).map((item, index) => (
          <div key={`${title}-${index}`} className={cn('rounded-md border px-2 py-1.5 font-mono text-[10px]', tone === 'error' ? 'border-error/25 bg-error/10 text-error' : tone === 'warning' ? 'border-warning/25 bg-warning/10 text-warning' : 'border-border-1 bg-surface-1 text-text-3')}>
            {item}
          </div>
        ))}
      </div>
    </div>
  )
}

export function AiFlowDrawer({
  instructions,
  setInstructions,
  preview,
  loading,
  error,
  onGeneratePreview,
  onApply,
  onClose,
}: {
  instructions: string
  setInstructions: (value: string) => void
  preview: AiFlowPreview | null
  loading: boolean
  error: string
  onGeneratePreview: () => void
  onApply: () => void
  onClose: () => void
}) {
  const examples = [
    'Call A, extract customer.id as customerId, then send it in the JSON body of B. If B times out or returns 500, call D; otherwise finish successfully.',
    'Authenticate, extract access_token, call the profile endpoint with Bearer {{token}}, then branch on profile.active.',
    'Create an order, assert HTTP 201, extract order.id and use it in GET /orders/{{orderId}}. Retry creation twice before the error path.',
  ]
  return (
    <aside className="flex min-h-0 min-w-0 flex-1 flex-col bg-surface-1">
      <div className="flex h-14 items-center gap-3 border-b border-border-1 px-4">
        <span className="grid h-9 w-9 place-items-center rounded bg-surface-2 text-text-2"><Sparkles size={17} /></span>
        <div className="min-w-0 flex-1">
          <div className="text-sm font-semibold text-text-1">AI Flow Generator</div>
          <div className="text-[10px] text-text-4">Preview before adding to the board</div>
        </div>
        <button onClick={onClose} className="grid h-8 w-8 place-items-center rounded text-text-3 hover:bg-surface-2 hover:text-text-1"><X size={15} /></button>
      </div>

      <div className="min-h-0 flex-1 space-y-3 overflow-y-auto p-3">
        <div>
          <div className="mb-1.5 text-[10px] font-bold uppercase tracking-[0.14em] text-text-4">Describe your flow</div>
          <textarea
            value={instructions}
            onChange={(event) => setInstructions(event.target.value)}
            spellCheck={false}
            placeholder="Call A, extract customer.id as customerId, then call B with {{customerId}}. If B times out or returns 500, call D..."
            className="h-44 w-full resize-none rounded border border-border-2 bg-surface-0 p-3 text-xs leading-5 text-text-1 outline-none placeholder:text-text-4 focus:border-accent"
          />
          <div className="mt-2 flex flex-wrap gap-1.5">
            {examples.map((example, index) => (
              <button key={example} type="button" onClick={() => setInstructions(example)} className="rounded-md border border-border-1 bg-surface-0 px-2 py-1 text-left text-[10px] text-text-3 transition-colors hover:border-accent/40 hover:text-text-1">
                {index === 0 ? 'Fallback + data handoff' : index === 1 ? 'Auth + condition' : 'Assertion + retry'}
              </button>
            ))}
          </div>
        </div>

        {error && <div className="rounded border border-error/30 bg-error/10 px-3 py-2 text-[11px] text-error">{error}</div>}

        {preview && (
          <div className="space-y-3 rounded-md border border-border-1 bg-surface-0 p-3">
            <div>
              <div className="text-xs font-bold text-text-1">{preview.summary.name}</div>
              {preview.summary.description && <div className="mt-1 text-[11px] leading-4 text-text-3">{preview.summary.description}</div>}
            </div>
            <div className="grid grid-cols-3 gap-1.5 text-center">
              <div className="rounded bg-surface-2 px-2 py-2"><div className="text-sm font-bold text-text-1">{preview.summary.stepCount}</div><div className="text-[9px] uppercase text-text-4">steps</div></div>
              <div className="rounded bg-surface-2 px-2 py-2"><div className="text-sm font-bold text-text-1">{preview.summary.variables.length}</div><div className="text-[9px] uppercase text-text-4">vars</div></div>
              <div className="rounded bg-surface-2 px-2 py-2"><div className="text-sm font-bold text-text-1">{preview.summary.conditions.length}</div><div className="text-[9px] uppercase text-text-4">checks</div></div>
            </div>
            <PreviewList title="API calls" items={preview.summary.apiCalls} />
            <PreviewList title="Variables" items={preview.summary.variables} />
            <PreviewList title="Data handoffs" items={preview.summary.dataHandoffs} />
            <PreviewList title="Recovery paths" items={preview.summary.recoveryPaths} tone="warning" />
            <PreviewList title="Conditions" items={preview.summary.conditions} />
            <PreviewList title="Assertions" items={preview.summary.assertions} />
            <PreviewList title="Missing data" items={preview.summary.missing} tone="warning" />
            <PreviewList title="Warnings" items={preview.summary.warnings} tone="warning" />
            <PreviewList title="Potentially destructive" items={preview.summary.destructiveOperations} tone="error" />
            <PreviewList title="Sanitized before AI" items={preview.summary.sanitizedContext} />
          </div>
        )}
      </div>

      <div className="flex items-center gap-2 border-t border-border-1 p-3">
        <button onClick={onClose} className="h-9 rounded border border-border-2 px-3 text-xs font-semibold text-text-2 hover:bg-surface-2 hover:text-text-1">Cancel</button>
        {preview && <button onClick={onGeneratePreview} disabled={loading} className="h-9 rounded border border-border-2 px-3 text-xs font-semibold text-text-2 hover:bg-surface-2 hover:text-text-1 disabled:opacity-50">Regenerate</button>}
        <span className="flex-1" />
        {preview ? (
          <button onClick={onApply} className="flex h-9 items-center gap-2 rounded bg-accent px-3 text-xs font-bold text-white hover:bg-accent-hover"><Check size={14} /> Generate Flow</button>
        ) : (
          <button onClick={onGeneratePreview} disabled={loading || !instructions.trim()} className="flex h-9 items-center gap-2 rounded bg-accent px-3 text-xs font-bold text-white hover:bg-accent-hover disabled:opacity-45">
            {loading ? <Loader2 size={14} className="animate-spin" /> : <Sparkles size={14} />} Preview
          </button>
        )}
      </div>
    </aside>
  )
}
