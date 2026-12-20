import { useRef, useState } from 'react'
import { Check, Download, FolderOpen, Square } from 'lucide-react'
import { cn } from '@/lib/utils'
import { pickSaveFile } from '@/lib/fileDialogs'
import { DialogBody, DialogContent, DialogFooter, DialogHeader, DialogOverlay } from '@/components/ui/dialog'
import { BTN, DEFAULT_TEXT_OPTIONS, FIELD, LABEL, PRIMARY, TextOptionsFields, type TextOptions } from './TextOptionsFields'
import { formatBytes, readJob } from './jobStream'

export type ExportFormat = 'csv' | 'json' | 'sql' | 'xlsx'

/** What is exported: a table (every row, chosen columns) or a read query (every row it returns). */
export interface ExportSource {
  schema?: string
  table?: string
  query?: string
  columns: string[]
}

interface ExportResult { path: string; rows: number; bytes: number; durationMs: number }
interface ExportProgress { rows: number; bytes: number }

const FORMATS: { id: ExportFormat; label: string; hint: string }[] = [
  { id: 'csv', label: 'CSV', hint: 'Delimited text, any spreadsheet' },
  { id: 'json', label: 'JSON', hint: 'Array of objects, exact numbers' },
  { id: 'sql', label: 'SQL', hint: 'INSERT statements for this dialect' },
  { id: 'xlsx', label: 'Excel', hint: '.xlsx, up to 1,048,575 rows' },
]

/** Streams a whole table or query to a file in the backend, with progress and cancel; the console row limit does not apply. */
export function ExportDialog({ source, post, onClose }: {
  source: ExportSource
  post: (path: string, body: Record<string, unknown>, signal: AbortSignal) => Promise<Response>
  onClose: () => void
}) {
  const name = source.table ?? 'query-result'
  const [format, setFormat] = useState<ExportFormat>('csv')
  const [columns, setColumns] = useState<string[]>(source.columns)
  const [text, setText] = useState<TextOptions>(DEFAULT_TEXT_OPTIONS)
  const [sqlTable, setSqlTable] = useState(source.table ?? 'exported')
  const [path, setPath] = useState('')
  const [progress, setProgress] = useState<ExportProgress | null>(null)
  const [result, setResult] = useState<ExportResult | null>(null)
  const [error, setError] = useState('')
  const abort = useRef<AbortController | null>(null)
  const running = progress !== null

  const choosePath = async () => {
    const picked = await pickSaveFile('Export to', `${name}.${format}`)
    if (picked) setPath(picked)
  }
  const withExtension = (p: string) => p.replace(/\.(csv|json|sql|xlsx)$/i, '') + '.' + format

  const run = async () => {
    const controller = new AbortController()
    abort.current = controller
    setError(''); setResult(null); setProgress({ rows: 0, bytes: 0 })
    try {
      const target = withExtension(path)
      const body = {
        ...text, format, path: target, schema: source.schema ?? '', table: source.table ?? '', query: source.query ?? '',
        columns: source.table && columns.length !== source.columns.length ? columns : [], sqlTable,
      }
      setResult(await readJob<ExportProgress, ExportResult>(await post('/database/export', body, controller.signal), setProgress))
    } catch (e) {
      setError(controller.signal.aborted ? 'Export cancelled: no file was written.' : e instanceof Error ? e.message : String(e))
    } finally {
      abort.current = null
      setProgress(null)
    }
  }
  const toggle = (column: string) => setColumns((current) => current.includes(column)
    ? current.filter((c) => c !== column)
    : source.columns.filter((c) => c === column || current.includes(c)))

  return (
    <DialogOverlay open onClose={() => { if (!running) onClose() }} className="z-[270]">
      <DialogContent size="lg">
        <DialogHeader>
          <h3 className="flex items-center gap-2 text-[13px] font-semibold text-text-1"><Download size={14} className="text-accent" /> Export {source.table ? <span className="font-mono">{source.schema ? `${source.schema}.` : ''}{source.table}</span> : 'query result'}</h3>
        </DialogHeader>
        <DialogBody className="space-y-3.5">
          <div className="grid grid-cols-4 gap-1.5" role="radiogroup" aria-label="Format">
            {FORMATS.map((f) => (
              <button key={f.id} type="button" role="radio" aria-checked={format === f.id} disabled={running} onClick={() => setFormat(f.id)}
                className={cn('rounded-md border px-2.5 py-2 text-left transition-colors', format === f.id ? 'border-accent/60 bg-accent/10' : 'border-border-2 hover:bg-surface-3')}>
                <span className="block text-[12px] font-semibold text-text-1">{f.label}</span>
                <span className="block text-[10.5px] text-text-4">{f.hint}</span>
              </button>
            ))}
          </div>
          {source.table ? (
            <fieldset className="space-y-1.5">
              <legend className="flex w-full items-center text-[10.5px] font-medium uppercase tracking-wide text-text-4">
                Columns · {columns.length}/{source.columns.length}
                <button type="button" className="ml-auto normal-case text-accent hover:underline" onClick={() => setColumns(columns.length === source.columns.length ? [] : source.columns)}>
                  {columns.length === source.columns.length ? 'None' : 'All'}
                </button>
              </legend>
              <div className="flex max-h-28 flex-wrap gap-1 overflow-auto">
                {source.columns.map((c) => {
                  const on = columns.includes(c)
                  return <button key={c} type="button" aria-pressed={on} onClick={() => toggle(c)}
                    className={cn('flex items-center gap-1 rounded border px-1.5 py-0.5 font-mono text-[10.5px]', on ? 'border-accent/40 bg-accent/10 text-text-1' : 'border-border-2 text-text-4 line-through')}>
                    {on ? <Check size={10} /> : <Square size={10} />}{c}
                  </button>
                })}
              </div>
            </fieldset>
          ) : (
            <pre className="max-h-20 overflow-auto rounded-md border border-border-1 bg-surface-0 p-2 font-mono text-[10.5px] text-text-3">{source.query}</pre>
          )}
          {format !== 'xlsx' && format !== 'sql' && <TextOptionsFields value={text} onChange={setText} csv={format === 'csv'} nullText />}
          {format === 'xlsx' && <TextOptionsFields value={text} onChange={setText} csv={false} />}
          {format === 'sql' && !source.table && (
            <label className={LABEL}>INSERT into table<input className={FIELD} value={sqlTable} onChange={(e) => setSqlTable(e.target.value)} /></label>
          )}
          <label className={LABEL}>Destination
            <span className="flex gap-1.5">
              <input className={cn(FIELD, 'flex-1 font-mono')} value={path} placeholder="Choose a file…" onChange={(e) => setPath(e.target.value)} />
              <button type="button" className={BTN} onClick={() => void choosePath()} disabled={running}><FolderOpen size={12} /> Browse</button>
            </span>
          </label>
          {progress && <p className="text-[11.5px] text-text-2" role="status">Exporting… {progress.rows.toLocaleString()} rows · {formatBytes(progress.bytes)}</p>}
          {result && <p className="rounded-md border border-success/30 bg-success/8 px-2.5 py-1.5 text-[11.5px] text-success" role="status">
            Exported {result.rows.toLocaleString()} rows ({formatBytes(result.bytes)}) in {(result.durationMs / 1000).toFixed(1)} s to <span className="font-mono">{result.path}</span>
          </p>}
          {error && <p className="whitespace-pre-wrap rounded-md border border-error/30 bg-error/8 px-2.5 py-1.5 font-mono text-[11px] text-error" role="alert">{error}</p>}
        </DialogBody>
        <DialogFooter>
          {running
            ? <button type="button" className={BTN} onClick={() => abort.current?.abort()}>Cancel export</button>
            : <button type="button" className={BTN} onClick={onClose}>{result ? 'Close' : 'Cancel'}</button>}
          <button type="button" className={PRIMARY} disabled={running || !path.trim() || (source.table !== undefined && columns.length === 0)} onClick={() => void run()}>
            <Download size={12} /> Export
          </button>
        </DialogFooter>
      </DialogContent>
    </DialogOverlay>
  )
}
