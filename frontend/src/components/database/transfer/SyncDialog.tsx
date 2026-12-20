import { useRef, useState } from 'react'
import { AlertTriangle, ArrowRight, ChevronRight, GitCompareArrows, Play } from 'lucide-react'
import { cn } from '@/lib/utils'
import { DialogBody, DialogContent, DialogFooter, DialogHeader, DialogOverlay } from '@/components/ui/dialog'
import { BTN, FIELD, LABEL, PRIMARY } from './TextOptionsFields'
import { JobError, readJob } from './jobStream'

export interface SyncEndpoint { id: string; name: string; environment: string }

interface RowSample { key: string; changes?: string[] }
interface TablePlan {
  table: string; action: 'create' | 'update' | 'same' | 'skip'; statements: string[]
  inserts: number; updates: number; deletes: number; extra: number; unchanged: number
  updatedSample: RowSample[]; deletedSample: RowSample[]; warnings: string[]; conflict?: string
}
interface Plan { driver: string; tables: TablePlan[]; inserts: number; updates: number; deletes: number; ddl: number; warnings: string[] }
interface TableResult { table: string; inserted: number; updated: number; deleted: number; failed: number; errors: { reason: string }[]; error?: string }
interface Summary { tables: TableResult[]; durationMs: number }
interface Progress { table: string; phase: string; rows: number; index: number; total: number }
type Mode = 'both' | 'structure' | 'data'

const ACTION_STYLE: Record<TablePlan['action'], string> = {
  create: 'bg-accent/15 text-accent', update: 'bg-warning/15 text-warning', same: 'bg-surface-3 text-text-4', skip: 'bg-error/12 text-error',
}

/**
 * One-way sync between two connections of the same engine: compare first (structure,
 * keys, rows), review the plan with what gets overwritten or deleted, confirm, then
 * apply in batches with progress and cancel.
 */
export function SyncDialog({ source, targets, tables, defaultSchema, connectionBody, post, onClose }: {
  source: SyncEndpoint
  targets: SyncEndpoint[]
  tables: string[]
  defaultSchema: string
  connectionBody: (id: string) => Promise<Record<string, unknown>>
  post: (path: string, body: Record<string, unknown>, signal: AbortSignal) => Promise<Response>
  onClose: () => void
}) {
  const [targetId, setTargetId] = useState(targets[0]?.id ?? '')
  const [sourceSchema, setSourceSchema] = useState(defaultSchema)
  const [targetSchema, setTargetSchema] = useState(defaultSchema)
  const [scope, setScope] = useState<Set<string>>(() => new Set(tables))
  const [mode, setMode] = useState<Mode>('both')
  const [deleteMissing, setDeleteMissing] = useState(false)
  const [atomic, setAtomic] = useState(true)
  const [plan, setPlan] = useState<Plan | null>(null)
  const [reviewed, setReviewed] = useState(false)
  const [progress, setProgress] = useState<Progress | null>(null)
  const [busy, setBusy] = useState(false)
  const [summary, setSummary] = useState<Summary | null>(null)
  const [error, setError] = useState('')
  const abort = useRef<AbortController | null>(null)
  const target = targets.find((t) => t.id === targetId)

  const reset = () => { setPlan(null); setReviewed(false); setSummary(null) }
  const request = async () => ({
    source: await connectionBody(source.id), target: await connectionBody(targetId),
    sourceSchema, targetSchema, tables: scope.size === tables.length ? [] : [...scope], mode, deleteMissing, atomic,
  })
  const job = async <T,>(path: string, extra: Record<string, unknown>): Promise<T | null> => {
    const controller = new AbortController()
    abort.current = controller
    setBusy(true); setError('')
    try {
      return await readJob<Progress, T>(await post(path, { ...await request(), ...extra }, controller.signal), setProgress)
    } catch (e) {
      setError(controller.signal.aborted ? 'Cancelled. Tables already applied stay applied.' : e instanceof JobError || e instanceof Error ? e.message : String(e))
      return null
    } finally {
      abort.current = null
      setBusy(false); setProgress(null)
    }
  }
  const compare = async () => { reset(); setPlan(await job<Plan>('/database/sync/plan', {})) }
  const run = async () => { setSummary(await job<Summary>('/database/sync/run', { confirm: true })) }
  const toggle = (name: string) => { reset(); setScope((cur) => { const next = new Set(cur); if (next.has(name)) next.delete(name); else next.add(name); return next }) }

  const production = target?.environment === 'Production'
  const changes = plan ? plan.inserts + plan.updates + plan.deletes + plan.ddl : 0

  return (
    <DialogOverlay open onClose={() => { if (!busy) onClose() }} className="z-[270]">
      <DialogContent size="xl">
        <DialogHeader>
          <h3 className="flex items-center gap-2 text-[13px] font-semibold text-text-1"><GitCompareArrows size={14} className="text-accent" /> Database sync</h3>
        </DialogHeader>
        <DialogBody className="space-y-3.5">
          <div className="grid grid-cols-[1fr_auto_1fr] items-end gap-2.5">
            <div className="space-y-1.5">
              <span className={LABEL}>Source</span>
              <p className="flex h-7 items-center rounded-md border border-border-1 bg-surface-0 px-2 text-[11.5px] text-text-1">{source.name} <span className="ml-auto text-[10px] text-text-4">{source.environment}</span></p>
              <input aria-label="Source schema" className={cn(FIELD, 'w-full')} placeholder="Default schema" value={sourceSchema} onChange={(e) => { setSourceSchema(e.target.value); reset() }} />
            </div>
            <ArrowRight size={16} className="mb-10 text-text-4" />
            <div className="space-y-1.5">
              <label className={LABEL}>Target (same engine)
                <select className={FIELD} value={targetId} onChange={(e) => { setTargetId(e.target.value); reset() }}>
                  {targets.map((t) => <option key={t.id} value={t.id}>{t.name} · {t.environment}</option>)}
                </select>
              </label>
              <input aria-label="Target schema" className={cn(FIELD, 'w-full')} placeholder="Default schema" value={targetSchema} onChange={(e) => { setTargetSchema(e.target.value); reset() }} />
            </div>
          </div>
          {!targets.length && <p className="text-[11.5px] text-warning">Add a second connection of the same engine to sync to (a local database works too).</p>}

          <div className="grid grid-cols-[1fr_16rem] gap-3">
            <fieldset className="space-y-1">
              <legend className="flex w-full text-[10.5px] font-medium uppercase tracking-wide text-text-4">Tables · {scope.size}/{tables.length}
                <button type="button" className="ml-auto normal-case text-accent hover:underline" onClick={() => { reset(); setScope(scope.size === tables.length ? new Set() : new Set(tables)) }}>{scope.size === tables.length ? 'None' : 'All'}</button>
              </legend>
              <div className="flex max-h-24 flex-wrap gap-1 overflow-auto">
                {tables.map((t) => <button key={t} type="button" aria-pressed={scope.has(t)} onClick={() => toggle(t)}
                  className={cn('rounded border px-1.5 py-0.5 font-mono text-[10.5px]', scope.has(t) ? 'border-accent/40 bg-accent/10 text-text-1' : 'border-border-2 text-text-4')}>{t}</button>)}
              </div>
            </fieldset>
            <div className="space-y-1.5 text-[11.5px] text-text-2">
              <div className="flex rounded-md border border-border-2 p-0.5" role="radiogroup" aria-label="What to sync">
                {(['both', 'structure', 'data'] as const).map((m) => <button key={m} type="button" role="radio" aria-checked={mode === m} onClick={() => { setMode(m); reset() }}
                  className={cn('flex-1 rounded px-2 py-1 text-[11px] capitalize', mode === m ? 'bg-accent/15 text-accent' : 'text-text-3 hover:text-text-1')}>{m === 'both' ? 'Structure + data' : m}</button>)}
              </div>
              <label className="flex items-center gap-1.5"><input type="checkbox" checked={deleteMissing} onChange={(e) => { setDeleteMissing(e.target.checked); reset() }} /> Delete target rows missing in the source</label>
              <label className="flex items-center gap-1.5" title="Otherwise each batch commits on its own and failed rows are reported"><input type="checkbox" checked={atomic} onChange={(e) => setAtomic(e.target.checked)} /> One transaction per table</label>
            </div>
          </div>

          {progress && <p className="text-[11.5px] text-text-2" role="status">{progress.phase === 'compare' ? 'Comparing' : progress.phase === 'apply' ? 'Applying' : 'Preparing'} <span className="font-mono">{progress.table}</span> ({progress.index}/{progress.total}){progress.rows ? ` · ${progress.rows.toLocaleString()} rows` : ''}</p>}
          {plan && !summary && <PlanView plan={plan} />}
          {summary && <SummaryView summary={summary} />}
          {error && <p className="whitespace-pre-wrap rounded-md border border-error/30 bg-error/8 px-2.5 py-1.5 font-mono text-[11px] text-error" role="alert">{error}</p>}
          {plan && !summary && changes > 0 && (
            <label className={cn('flex items-start gap-2 rounded-md border px-2.5 py-2 text-[11.5px]', production ? 'border-error/40 bg-error/8 text-error' : 'border-warning/40 bg-warning/8 text-warning')}>
              <input type="checkbox" className="mt-0.5" checked={reviewed} onChange={(e) => setReviewed(e.target.checked)} />
              <span>I reviewed the plan: {target?.name}{production ? ' (Production)' : ''} gets {plan.ddl} structure change{plan.ddl === 1 ? '' : 's'}, {plan.inserts.toLocaleString()} new rows, {plan.updates.toLocaleString()} overwritten and {plan.deletes.toLocaleString()} deleted.</span>
            </label>
          )}
        </DialogBody>
        <DialogFooter>
          {busy
            ? <button type="button" className={BTN} onClick={() => abort.current?.abort()}>Cancel</button>
            : <button type="button" className={BTN} onClick={onClose}>{summary ? 'Close' : 'Cancel'}</button>}
          <button type="button" className={BTN} disabled={busy || !targetId || scope.size === 0} onClick={() => void compare()}><GitCompareArrows size={12} /> {plan ? 'Compare again' : 'Compare'}</button>
          <button type="button" className={PRIMARY} disabled={busy || !plan || !!summary || changes === 0 || !reviewed} onClick={() => void run()}><Play size={12} /> Run sync</button>
        </DialogFooter>
      </DialogContent>
    </DialogOverlay>
  )
}

function PlanView({ plan }: { plan: Plan }) {
  const [open, setOpen] = useState<string | null>(null)
  return (
    <div className="space-y-1.5">
      {plan.warnings.map((w) => <p key={w} className="flex gap-1.5 text-[11px] text-warning"><AlertTriangle size={11} className="mt-0.5 flex-none" />{w}</p>)}
      <div className="max-h-72 overflow-auto rounded-md border border-border-1">
        <table className="w-full text-[11px]">
          <thead className="sticky top-0 bg-surface-2 text-left text-[10px] uppercase tracking-wide text-text-4">
            <tr><th className="px-2 py-1">Table</th><th className="px-2 py-1">Action</th><th className="px-2 py-1 text-right">DDL</th><th className="px-2 py-1 text-right">New</th><th className="px-2 py-1 text-right">Overwritten</th><th className="px-2 py-1 text-right">Deleted</th><th className="px-2 py-1 text-right">Same</th></tr>
          </thead>
          <tbody>
            {plan.tables.map((t) => {
              const expanded = open === t.table
              const details = t.statements.length + t.warnings.length + t.updatedSample.length + t.deletedSample.length > 0 || !!t.conflict
              return [
                <tr key={t.table} role="row" tabIndex={details ? 0 : undefined} aria-expanded={details ? expanded : undefined} className={cn('border-t border-border-1', details && 'cursor-pointer hover:bg-surface-2')} onClick={() => details && setOpen(expanded ? null : t.table)} onKeyDown={event => {
                  if (!details || (event.key !== 'Enter' && event.key !== ' ')) return
                  event.preventDefault()
                  setOpen(expanded ? null : t.table)
                }}>
                  <td className="px-2 py-1 font-mono text-text-1"><ChevronRight size={11} className={cn('mr-1 inline transition-transform', expanded && 'rotate-90', !details && 'invisible')} />{t.table}</td>
                  <td className="px-2 py-1"><span className={cn('rounded px-1.5 py-0.5 text-[10px] font-medium', ACTION_STYLE[t.action])}>{t.action}</span></td>
                  <td className="px-2 py-1 text-right tabular-nums">{t.statements.length || ''}</td>
                  <td className="px-2 py-1 text-right tabular-nums">{t.inserts || ''}</td>
                  <td className={cn('px-2 py-1 text-right tabular-nums', t.updates > 0 && 'text-warning')}>{t.updates || ''}</td>
                  <td className={cn('px-2 py-1 text-right tabular-nums', t.deletes > 0 && 'text-error')}>{t.deletes || (t.extra ? <span className="text-text-4" title="Kept: delete is off">{t.extra} kept</span> : '')}</td>
                  <td className="px-2 py-1 text-right tabular-nums text-text-4">{t.unchanged || ''}</td>
                </tr>,
                expanded && <tr key={t.table + '/d'} className="bg-surface-0"><td colSpan={7} className="space-y-1 px-3 py-2 text-[10.5px]">
                  {t.conflict && <p className="text-error">{t.conflict}</p>}
                  {t.statements.length > 0 && <pre className="overflow-auto font-mono text-text-2">{t.statements.join(';\n') + ';'}</pre>}
                  {t.warnings.map((w) => <p key={w} className="text-warning">{w}</p>)}
                  {t.updatedSample.map((s) => <p key={'u' + s.key} className="font-mono text-text-2"><span className="text-warning">overwrite</span> {s.key}: {s.changes?.join(' · ')}</p>)}
                  {t.deletedSample.map((s) => <p key={'d' + s.key} className="font-mono text-text-2"><span className="text-error">delete</span> {s.key}</p>)}
                  {t.updates > t.updatedSample.length && <p className="text-text-4">Samples show the first {t.updatedSample.length} of {t.updates} overwritten rows.</p>}
                </td></tr>,
              ]
            })}
          </tbody>
        </table>
      </div>
    </div>
  )
}

function SummaryView({ summary }: { summary: Summary }) {
  const failed = summary.tables.filter((t) => t.error || t.failed > 0)
  const sum = (k: 'inserted' | 'updated' | 'deleted') => summary.tables.reduce((n, t) => n + t[k], 0)
  return (
    <div className={cn('rounded-md border px-2.5 py-1.5 text-[11.5px]', failed.length ? 'border-warning/40 bg-warning/8 text-warning' : 'border-success/30 bg-success/8 text-success')} role="status">
      <p className="font-medium">{summary.tables.length} tables · {sum('inserted')} inserted · {sum('updated')} updated · {sum('deleted')} deleted — {(summary.durationMs / 1000).toFixed(1)} s</p>
      {failed.length > 0 && <ul className="mt-1 max-h-32 space-y-0.5 overflow-auto font-mono text-[10.5px] text-text-2">
        {failed.map((t) => <li key={t.table}><b>{t.table}</b>: {t.error || `${t.failed} rows failed`}{t.errors.slice(0, 5).map((e) => <div key={e.reason} className="pl-3">{e.reason}</div>)}</li>)}
      </ul>}
    </div>
  )
}
