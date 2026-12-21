import { useRef, useState } from 'react'
import { AlertTriangle, FileUp, FolderOpen, Upload } from 'lucide-react'
import { cn } from '@/lib/utils'
import { pickFile } from '@/lib/fileDialogs'
import { DialogBody, DialogContent, DialogFooter, DialogHeader, DialogOverlay } from '@/components/ui/dialog'
import type { TableInfo } from '../edit/tableEdit'
import { BTN, DEFAULT_TEXT_OPTIONS, FIELD, LABEL, PRIMARY, TextOptionsFields, type TextOptions } from './TextOptionsFields'
import { formatBytes, JobError, readJob } from './jobStream'

interface DataPreview {
  script?: false
  fields: string[]
  sample: Record<string, unknown>[]
  records: number
  estimated: boolean
  size: number
  table?: TableInfo
  mapping: Record<string, string>
  warnings: string[]
}
interface ScriptPreview { script: true; statements: number; first: string[]; size: number; warnings: string[] }
type Preview = DataPreview | ScriptPreview

interface RowFailure { line?: number; index?: number; statement?: string; reason: string }
interface Summary {
  processed?: number; inserted?: number; updated?: number; skipped?: number; failed: number
  statements?: number; executed?: number; rolledBack?: boolean
  stopped?: boolean; errors: RowFailure[]; durationMs: number
}
type Conflict = 'error' | 'skip' | 'update'

const isSQL = (file: string) => /\.sql$/i.test(file)
const isJSON = (file: string) => /\.(json|ndjson|jsonl)$/i.test(file)

/**
 * Imports a CSV/JSON file into a table (preview, field mapping, type conversion, duplicate
 * strategy, batches) or runs a SQL dump/script. Nothing is written before the user has seen
 * the preview and pressed Import; Safe Mode asks once more.
 */
export function ImportDialog({ target, tables, initialTable, schema, post, onClose, onImported }: {
  /** Connection, database and environment the import writes to. */
  target: string
  tables: string[]
  initialTable?: string
  schema?: string
  post: (path: string, body: Record<string, unknown>, signal?: AbortSignal) => Promise<Response>
  onClose: () => void
  onImported?: () => void
}) {
  const [file, setFile] = useState('')
  const [table, setTable] = useState(initialTable ?? tables[0] ?? '')
  const [text, setText] = useState<TextOptions>(DEFAULT_TEXT_OPTIONS)
  const [preview, setPreview] = useState<Preview | null>(null)
  const [mapping, setMapping] = useState<Record<string, string>>({})
  const [conflict, setConflict] = useState<Conflict>('error')
  const [batchSize, setBatchSize] = useState(500)
  const [stopOnError, setStopOnError] = useState(false)
  const [transaction, setTransaction] = useState(true)
  const [busy, setBusy] = useState(false)
  const [progress, setProgress] = useState('')
  const [summary, setSummary] = useState<Summary | null>(null)
  const [error, setError] = useState('')
  const [confirmNeeded, setConfirmNeeded] = useState('')
  const abort = useRef<AbortController | null>(null)
  const sql = isSQL(file)

  const source = () => ({ ...text, file, format: sql ? 'sql' : isJSON(file) ? 'json' : 'csv', schema: schema ?? '', table: sql ? '' : table })

  const choose = async () => {
    const picked = await pickFile('Import data', 'Data files', '*.csv;*.tsv;*.txt;*.json;*.ndjson;*.jsonl;*.sql')
    if (picked) { setFile(picked); setPreview(null); setSummary(null) }
  }

  const loadPreview = async () => {
    setBusy(true); setError(''); setSummary(null); setConfirmNeeded('')
    try {
      const res = await post('/database/import/preview', source())
      if (!res.ok) throw new Error((await res.text()).trim() || res.statusText)
      const p = await res.json() as Preview
      setPreview(p)
      if (!p.script) setMapping(p.mapping ?? {})
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally { setBusy(false) }
  }

  const run = async (confirm: boolean) => {
    const controller = new AbortController()
    abort.current = controller
    setBusy(true); setError(''); setSummary(null); setConfirmNeeded(''); setProgress('Starting…')
    try {
      const body = { ...source(), mapping, onConflict: conflict, batchSize, stopOnError, transaction, confirm }
      const done = await readJob<Summary & { done?: number; total?: number }, Summary>(await post('/database/import', body, controller.signal), (p) => {
        setProgress(p.total !== undefined ? `Statement ${p.done} of ${p.total}` : `${(p.processed ?? 0).toLocaleString()} records · ${p.failed} failed`)
      })
      setSummary(done)
      onImported?.()
    } catch (e) {
      if (e instanceof JobError && e.needsConfirm) setConfirmNeeded(e.message)
      else setError(controller.signal.aborted ? 'Import cancelled. Batches already committed stay in the table.' : e instanceof Error ? e.message : String(e))
    } finally {
      abort.current = null
      setBusy(false); setProgress('')
    }
  }

  const data = preview && !preview.script ? preview : null
  const mapped = Object.keys(mapping).length
  const destination = sql ? 'the connected database' : `${schema ? `${schema}.` : ''}${table}`

  return (
    <DialogOverlay open onClose={() => { if (!busy) onClose() }} className="z-[270]">
      <DialogContent size="xl">
        <DialogHeader>
          <h3 className="flex items-center gap-2 text-[13px] font-semibold text-text-1"><Upload size={14} className="text-accent" /> Import data</h3>
        </DialogHeader>
        <DialogBody className="space-y-3.5">
          <div className="grid grid-cols-[1fr_14rem] gap-2.5">
            <label className={LABEL}>File (CSV, JSON, SQL script)
              <span className="flex gap-1.5">
                <input className={cn(FIELD, 'flex-1 font-mono')} value={file} placeholder="Choose a file…" onChange={(e) => { setFile(e.target.value); setPreview(null) }} />
                <button type="button" className={BTN} onClick={() => void choose()} disabled={busy}><FolderOpen size={12} /> Browse</button>
              </span>
            </label>
            {!sql && <label className={LABEL}>Into table
              <select className={FIELD} value={table} onChange={(e) => { setTable(e.target.value); setPreview(null) }}>
                {tables.map((t) => <option key={t} value={t}>{t}</option>)}
              </select>
            </label>}
          </div>
          {!sql && <TextOptionsFields value={text} onChange={(next) => { setText(next); setPreview(null) }} csv={!isJSON(file)} />}

          {preview && <p className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md border border-border-1 bg-surface-0 px-2.5 py-1.5 text-[11.5px] text-text-2" role="status">
            <FileUp size={12} className="text-accent" />
            {preview.script
              ? <span><b>{preview.statements.toLocaleString()}</b> statements</span>
              : <span><b>{preview.estimated ? '≥ ' : ''}{preview.records.toLocaleString()}</b> records · {preview.fields.length} fields</span>}
            <span>{formatBytes(preview.size)}</span>
            <span>→ <span className="font-mono">{destination}</span> on {target}</span>
          </p>}
          {preview && preview.warnings.length > 0 && <ul className="space-y-0.5 rounded-md border border-warning/30 bg-warning/8 px-2.5 py-1.5 text-[11px] text-warning">
            {preview.warnings.map((w) => <li key={w} className="flex gap-1.5"><AlertTriangle size={11} className="mt-0.5 flex-none" />{w}</li>)}
          </ul>}

          {preview?.script && <>
            <pre className="max-h-40 overflow-auto rounded-md border border-border-1 bg-surface-0 p-2 font-mono text-[10.5px] text-text-3">{preview.first.join(';\n\n')}{preview.statements > preview.first.length ? '\n\n…' : ''}</pre>
            <div className="flex gap-4 text-[11.5px] text-text-2">
              <label className="flex items-center gap-1.5"><input type="checkbox" checked={transaction} onChange={(e) => setTransaction(e.target.checked)} /> One transaction (any error rolls back everything)</label>
              {!transaction && <label className="flex items-center gap-1.5"><input type="checkbox" checked={stopOnError} onChange={(e) => setStopOnError(e.target.checked)} /> Stop at the first error</label>}
            </div>
          </>}

          {data?.table && <MappingTable info={data.table} fields={data.fields} sample={data.sample} mapping={mapping} onChange={setMapping} />}
          {data?.table && <div className="grid grid-cols-3 gap-2.5">
            <label className={LABEL}>Duplicates (by primary key)
              <select className={FIELD} value={conflict} onChange={(e) => setConflict(e.target.value as Conflict)}>
                <option value="error">Insert only: a duplicate fails its row</option>
                <option value="skip" disabled={!data.table.primaryKey.length}>Skip rows that already exist</option>
                <option value="update" disabled={!data.table.primaryKey.length}>Update rows that already exist</option>
              </select>
            </label>
            <label className={LABEL}>Batch size
              <input type="number" min={1} max={5000} className={FIELD} value={batchSize} onChange={(e) => setBatchSize(Math.max(1, Math.min(5000, Number(e.target.value) || 500)))} />
            </label>
            <label className="mt-4 flex items-center gap-1.5 text-[11.5px] text-text-2"><input type="checkbox" checked={stopOnError} onChange={(e) => setStopOnError(e.target.checked)} /> Stop at the first failed row</label>
          </div>}

          {progress && <p className="text-[11.5px] text-text-2" role="status">Importing… {progress}</p>}
          {summary && <SummaryView summary={summary} />}
          {confirmNeeded && <p className="rounded-md border border-warning/40 bg-warning/10 px-2.5 py-1.5 text-[11.5px] text-warning" role="alert">{confirmNeeded} Review the preview above, then confirm to write to {destination} on {target}.</p>}
          {error && <p className="whitespace-pre-wrap rounded-md border border-error/30 bg-error/8 px-2.5 py-1.5 font-mono text-[11px] text-error" role="alert">{error}</p>}
        </DialogBody>
        <DialogFooter>
          {progress
            ? <button type="button" className={BTN} onClick={() => abort.current?.abort()}>Cancel import</button>
            : <button type="button" className={BTN} onClick={onClose} disabled={busy}>{summary ? 'Close' : 'Cancel'}</button>}
          {!preview || summary
            ? <button type="button" className={PRIMARY} disabled={busy || !file.trim() || (!sql && !table)} onClick={() => void loadPreview()}>Preview</button>
            : <button type="button" className={PRIMARY} disabled={busy || (!preview.script && mapped === 0)} onClick={() => void run(confirmNeeded !== '')}>
                <Upload size={12} /> {confirmNeeded ? 'Confirm and import' : 'Import'}
              </button>}
        </DialogFooter>
      </DialogContent>
    </DialogOverlay>
  )
}

function MappingTable({ info, fields, sample, mapping, onChange }: {
  info: TableInfo
  fields: string[]
  sample: Record<string, unknown>[]
  mapping: Record<string, string>
  onChange: (next: Record<string, string>) => void
}) {
  const set = (column: string, field: string) => {
    const { [column]: _removed, ...rest } = mapping
    onChange(field ? { ...rest, [column]: field } : rest)
  }
  const show = (v: unknown) => v === null || v === undefined ? '∅' : String(v)
  return (
    <div className="max-h-64 overflow-auto rounded-md border border-border-1">
      <table className="w-full text-[11px]">
        <thead className="sticky top-0 bg-surface-2 text-left text-[10px] uppercase tracking-wide text-text-4">
          <tr><th className="px-2 py-1">Column</th><th className="px-2 py-1">Type</th><th className="px-2 py-1">From field</th><th className="px-2 py-1">Sample</th></tr>
        </thead>
        <tbody>
          {info.columns.map((c) => {
            const field = mapping[c.name] ?? ''
            return (
              <tr key={c.name} className="border-t border-border-1">
                <td className="px-2 py-1 font-mono text-text-1">{c.name}{c.primaryKey && <span className="ml-1 text-accent">PK</span>}{!c.nullable && !c.primaryKey && <span className="ml-1 text-text-4">NOT NULL</span>}</td>
                <td className="px-2 py-1 font-mono text-text-4">{c.type}</td>
                <td className="px-2 py-1">
                  <select aria-label={`Field for ${c.name}`} className={cn(FIELD, 'h-6 w-full', !field && 'text-text-4')} value={field} onChange={(e) => set(c.name, e.target.value)}>
                    <option value="">— skip —</option>
                    {fields.map((f) => <option key={f} value={f}>{f}</option>)}
                  </select>
                </td>
                <td className="max-w-56 truncate px-2 py-1 font-mono text-text-3" title={field ? sample.slice(0, 5).map((r) => show(r[field])).join('\n') : ''}>
                  {field ? sample.slice(0, 3).map((r) => show(r[field])).join(' · ') : ''}
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

function SummaryView({ summary }: { summary: Summary }) {
  const script = summary.statements !== undefined
  const ok = summary.failed === 0
  const parts = script
    ? [`${summary.executed}/${summary.statements} statements executed`, `${summary.failed} failed`]
    : [`${summary.processed} processed`, `${summary.inserted} inserted`, `${summary.updated} updated`, `${summary.skipped} skipped`, `${summary.failed} failed`]
  return (
    <div className={cn('rounded-md border px-2.5 py-1.5 text-[11.5px]', ok ? 'border-success/30 bg-success/8 text-success' : 'border-warning/40 bg-warning/8 text-warning')} role="status">
      <p className="font-medium">{parts.join(' · ')} — {(summary.durationMs / 1000).toFixed(1)} s{summary.rolledBack ? ' · rolled back, nothing was written' : ''}{summary.stopped ? ' · stopped at the first error' : ''}</p>
      {summary.errors.length > 0 && <ul className="mt-1 max-h-32 space-y-0.5 overflow-auto font-mono text-[10.5px] text-text-2">
        {summary.errors.map((e, i) => <li key={i}>{e.line !== undefined ? `line ${e.line}` : `#${e.index}`}: {e.reason}{e.statement ? ` — ${e.statement}` : ''}</li>)}
      </ul>}
    </div>
  )
}
