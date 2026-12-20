import { useEffect, useState } from 'react'
import { Archive, CalendarClock, FolderOpen, History, RotateCcw, Trash2 } from 'lucide-react'
import { cn } from '@/lib/utils'
import { pickFile, pickFolder } from '@/lib/fileDialogs'
import { DialogBody, DialogContent, DialogFooter, DialogHeader, DialogOverlay } from '@/components/ui/dialog'
import { BTN, FIELD, LABEL, PRIMARY } from './TextOptionsFields'
import { formatBytes } from './jobStream'

interface Manifest { file: string; engine: string; kind: 'native' | 'logical'; compressed: boolean; connection: string; database: string; serverVersion: string; created: string; size: number; sha256: string }
interface BackupResult { manifest: Manifest; path: string; verified: string; removed?: string[] }
interface RestorePreview { manifest: Manifest; target: string; compatible: boolean; warnings: string[]; overwrites: string }
interface HistoryEntry { time: string; kind: string; trigger: string; connection: string; file?: string; outcome: string; error?: string; size?: number; verified?: string; missed?: number; durationMs: number }
interface Schedule { id?: string; connectionId: string; name: string; every: Every; at: string; weekday: number; day: number; folder: string; kind: Kind; compress: boolean; retention: number; enabled: boolean; lastRun?: string; lastOutcome?: string; nextRun?: string }
type Every = 'hourly' | 'daily' | 'weekly' | 'monthly'
type Kind = 'native' | 'logical'
type Tab = 'backup' | 'schedules' | 'history' | 'restore'

const WEEKDAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday']
const when = (iso?: string) => (iso && !iso.startsWith('0001') ? new Date(iso).toLocaleString() : '—')

/** Native and logical backups of the active connection, schedules, history and a reviewed restore. */
export function BackupDialog({ connection, driver, sqlEngine, call, onClose }: {
  connection: { id: string; name: string; environment: string }
  driver: string
  /** Logical (SQL script) backups exist for the SQL engines only. */
  sqlEngine: boolean
  call: (path: string, body: Record<string, unknown>) => Promise<unknown>
  onClose: () => void
}) {
  const [tab, setTab] = useState<Tab>('backup')
  const [folder, setFolder] = useState('')
  const [kind, setKind] = useState<Kind>(driver === 'sqlserver' || driver === 'oracle' ? 'logical' : 'native')
  const [compress, setCompress] = useState(true)
  const [retention, setRetention] = useState(10)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [done, setDone] = useState<BackupResult | null>(null)
  const nativeOk = !['sqlserver', 'oracle', 'redis', 'elasticsearch', 'cassandra'].includes(driver)
  const options = { folder, kind, compress, retention }

  const guard = async (fn: () => Promise<void>) => {
    setBusy(true); setError('')
    try { await fn() } catch (e) { setError(e instanceof Error ? e.message : String(e)) } finally { setBusy(false) }
  }
  const backup = () => guard(async () => {
    setDone(null)
    setDone(await call('/database/backup/run', { connectionId: connection.id, name: connection.name, ...options }) as BackupResult)
  })

  const tabs: [Tab, string, typeof Archive][] = [['backup', 'Back up', Archive], ['schedules', 'Schedules', CalendarClock], ['history', 'History', History], ['restore', 'Restore', RotateCcw]]
  return (
    <DialogOverlay open onClose={() => { if (!busy) onClose() }} className="z-[270]">
      <DialogContent size="xl">
        <DialogHeader>
          <h3 className="flex items-center gap-2 text-[13px] font-semibold text-text-1"><Archive size={14} className="text-accent" /> Backup & restore · {connection.name}</h3>
        </DialogHeader>
        <div className="flex gap-1 border-b border-border-1 px-4" role="tablist">
          {tabs.map(([id, label, Icon]) => <button key={id} type="button" role="tab" aria-selected={tab === id} onClick={() => { setTab(id); setError('') }}
            className={cn('-mb-px flex items-center gap-1.5 border-b-2 px-2.5 py-2 text-[11.5px]', tab === id ? 'border-accent text-text-1' : 'border-transparent text-text-3 hover:text-text-1')}><Icon size={12} />{label}</button>)}
        </div>
        <DialogBody className="min-h-72 space-y-3">
          {(tab === 'backup' || tab === 'schedules') && <BackupOptions {...{ folder, setFolder, kind, setKind, compress, setCompress, retention, setRetention, nativeOk, sqlEngine }} />}
          {tab === 'backup' && done && <div className="rounded-md border border-success/30 bg-success/8 px-2.5 py-1.5 text-[11.5px] text-success" role="status">
            <p>Backup written: <span className="font-mono">{done.path}</span> ({formatBytes(done.manifest.size)})</p>
            <p className="text-text-2">Verified: {done.verified}{done.removed?.length ? ` · retention removed ${done.removed.length} old backup${done.removed.length === 1 ? '' : 's'}` : ''}</p>
          </div>}
          {tab === 'schedules' && <Schedules connection={connection} options={options} call={call} guard={guard} />}
          {tab === 'history' && <HistoryList call={call} />}
          {tab === 'restore' && <Restore connection={connection} call={call} guard={guard} busy={busy} />}
          {error && <p className="whitespace-pre-wrap rounded-md border border-error/30 bg-error/8 px-2.5 py-1.5 font-mono text-[11px] text-error" role="alert">{error}</p>}
        </DialogBody>
        <DialogFooter>
          <button type="button" className={BTN} onClick={onClose} disabled={busy}>Close</button>
          {tab === 'backup' && <button type="button" className={PRIMARY} disabled={busy || !folder.trim()} onClick={() => void backup()}><Archive size={12} /> {busy ? 'Backing up…' : 'Back up now'}</button>}
        </DialogFooter>
      </DialogContent>
    </DialogOverlay>
  )
}

function BackupOptions({ folder, setFolder, kind, setKind, compress, setCompress, retention, setRetention, nativeOk, sqlEngine }: {
  folder: string; setFolder: (v: string) => void; kind: Kind; setKind: (v: Kind) => void; compress: boolean; setCompress: (v: boolean) => void
  retention: number; setRetention: (v: number) => void; nativeOk: boolean; sqlEngine: boolean
}) {
  return <>
    <div className="grid grid-cols-2 gap-1.5" role="radiogroup" aria-label="Backup kind">
      {([['native', 'Full (native)', 'The engine\'s own format: pg_dump, mysqldump, mongodump, SQLite copy. Complete, restored with the native tool.', nativeOk],
        ['logical', 'Logical (SQL script)', 'Structure and data as a portable SQL script, restorable as a script. Slower on large databases.', sqlEngine]] as const).map(([id, label, hint, ok]) =>
        <button key={id} type="button" role="radio" aria-checked={kind === id} disabled={!ok} onClick={() => setKind(id)}
          className={cn('rounded-md border px-2.5 py-2 text-left disabled:opacity-40', kind === id ? 'border-accent/60 bg-accent/10' : 'border-border-2 hover:bg-surface-3')}>
          <span className="block text-[12px] font-semibold text-text-1">{label}</span><span className="block text-[10.5px] text-text-4">{hint}</span>
        </button>)}
    </div>
    <label className={LABEL}>Destination folder
      <span className="flex gap-1.5">
        <input className={cn(FIELD, 'flex-1 font-mono')} value={folder} placeholder="Choose a local folder…" onChange={(e) => setFolder(e.target.value)} />
        <button type="button" className={BTN} onClick={() => void pickFolder('Backup folder').then((p) => p && setFolder(p))}><FolderOpen size={12} /> Browse</button>
      </span>
    </label>
    <div className="flex items-center gap-4 text-[11.5px] text-text-2">
      <label className="flex items-center gap-1.5"><input type="checkbox" checked={compress} onChange={(e) => setCompress(e.target.checked)} /> Compress (gzip)</label>
      <label className="flex items-center gap-1.5">Keep the newest
        <input type="number" min={0} max={999} className={cn(FIELD, 'w-16')} value={retention} onChange={(e) => setRetention(Math.max(0, Number(e.target.value) || 0))} />
        backups (0 = all)</label>
    </div>
    <p className="text-[10.5px] text-text-4">Files are written with owner-only permissions; free space is checked first and every backup is re-read and verified (checksum, archive, integrity).</p>
  </>
}

function Schedules({ connection, options, call, guard }: {
  connection: { id: string; name: string }
  options: { folder: string; kind: Kind; compress: boolean; retention: number }
  call: (path: string, body: Record<string, unknown>) => Promise<unknown>
  guard: (fn: () => Promise<void>) => Promise<void>
}) {
  const [list, setList] = useState<Schedule[]>([])
  const [every, setEvery] = useState<Every>('daily')
  const [at, setAt] = useState('02:00')
  const [weekday, setWeekday] = useState(0)
  const [day, setDay] = useState(1)
  const act = (action: string, schedule?: Partial<Schedule>) => guard(async () => setList(await call('/database/backup/schedules', { action, schedule: schedule ?? {} }) as Schedule[]))
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(() => { void act('list') }, [])
  const mine = list.filter((s) => s.connectionId === connection.id)
  return <>
    <div className="flex flex-wrap items-end gap-2 rounded-md border border-border-1 bg-surface-0 p-2">
      <label className={LABEL}>Every<select className={FIELD} value={every} onChange={(e) => setEvery(e.target.value as Every)}>{(['hourly', 'daily', 'weekly', 'monthly'] as const).map((v) => <option key={v}>{v}</option>)}</select></label>
      {every === 'weekly' && <label className={LABEL}>On<select className={FIELD} value={weekday} onChange={(e) => setWeekday(Number(e.target.value))}>{WEEKDAYS.map((d, i) => <option key={d} value={i}>{d}</option>)}</select></label>}
      {every === 'monthly' && <label className={LABEL}>Day<input type="number" min={1} max={31} className={cn(FIELD, 'w-16')} value={day} onChange={(e) => setDay(Math.min(31, Math.max(1, Number(e.target.value) || 1)))} /></label>}
      <label className={LABEL}>{every === 'hourly' ? 'At minute' : 'At'}<input type="time" className={FIELD} value={at} onChange={(e) => setAt(e.target.value)} /></label>
      <button type="button" className={PRIMARY} disabled={!options.folder.trim()} onClick={() => void act('save', { connectionId: connection.id, name: connection.name, every, at, weekday, day, enabled: true, ...options })}><CalendarClock size={12} /> Add schedule</button>
    </div>
    <p className="text-[10.5px] text-text-4">Schedules run while adOmnia is open. If the app was closed at the scheduled time, the backup runs once at the next start and the history shows how many runs were missed. For unattended backups use the server's own scheduler (cron, SQL Agent).</p>
    <ul className="divide-y divide-border-1 rounded-md border border-border-1 text-[11.5px]">
      {mine.map((s) => <li key={s.id} className="flex items-center gap-2 px-2.5 py-1.5">
        <input type="checkbox" aria-label="Enabled" checked={s.enabled} onChange={(e) => void act('save', { ...s, enabled: e.target.checked })} />
        <span className="text-text-1">{s.every}{s.every === 'weekly' ? ` on ${WEEKDAYS[s.weekday]}` : s.every === 'monthly' ? ` on day ${s.day}` : ''} at {s.every === 'hourly' ? `:${s.at.slice(3)}` : s.at}</span>
        <span className="text-text-4">{s.kind}{s.compress ? ' · gz' : ''} · keep {s.retention || 'all'} · <span className="font-mono">{s.folder}</span></span>
        <span className="ml-auto text-text-3">next {when(s.nextRun)}{s.lastOutcome ? ` · last ${s.lastOutcome}` : ''}</span>
        <button type="button" aria-label="Delete schedule" className="text-text-4 hover:text-error" onClick={() => void act('delete', { id: s.id })}><Trash2 size={12} /></button>
      </li>)}
      {!mine.length && <li className="px-2.5 py-3 text-text-4">No schedules for this connection.</li>}
    </ul>
  </>
}

function HistoryList({ call }: { call: (path: string, body: Record<string, unknown>) => Promise<unknown> }) {
  const [items, setItems] = useState<HistoryEntry[] | null>(null)
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(() => { void call('/database/backup/history', {}).then((v) => setItems(v as HistoryEntry[])).catch(() => setItems([])) }, [])
  if (!items) return <p className="text-[11.5px] text-text-3">Loading…</p>
  return <ul className="max-h-80 divide-y divide-border-1 overflow-auto rounded-md border border-border-1 text-[11px]">
    {items.map((e, i) => <li key={i} className="px-2.5 py-1.5">
      <p className="flex gap-2"><span className={e.outcome === 'ok' ? 'text-success' : 'text-error'}>{e.outcome}</span><span className="text-text-1">{e.kind} · {e.connection}</span>
        <span className="text-text-4">{e.trigger}{e.missed ? ` · ${e.missed} missed while closed` : ''}</span><span className="ml-auto text-text-3">{when(e.time)} · {(e.durationMs / 1000).toFixed(1)} s</span></p>
      {e.file && <p className="truncate font-mono text-text-3">{e.file}{e.size ? ` · ${formatBytes(e.size)}` : ''}{e.verified ? ` · ${e.verified}` : ''}</p>}
      {e.error && <p className="font-mono text-error">{e.error}</p>}
    </li>)}
    {!items.length && <li className="px-2.5 py-3 text-text-4">No backups or restores yet.</li>}
  </ul>
}

function Restore({ connection, call, guard, busy }: {
  connection: { id: string; name: string; environment: string }
  call: (path: string, body: Record<string, unknown>) => Promise<unknown>
  guard: (fn: () => Promise<void>) => Promise<void>
  busy: boolean
}) {
  const [file, setFile] = useState('')
  const [preview, setPreview] = useState<RestorePreview | null>(null)
  const [typed, setTyped] = useState('')
  const [restored, setRestored] = useState(false)
  const body = { connectionId: connection.id, file }
  const load = () => guard(async () => { setRestored(false); setPreview(await call('/database/restore/preview', body) as RestorePreview) })
  const restore = () => guard(async () => { await call('/database/restore', { ...body, confirm: true }); setRestored(true) })
  const m = preview?.manifest
  return <>
    <label className={LABEL}>Backup file
      <span className="flex gap-1.5">
        <input className={cn(FIELD, 'flex-1 font-mono')} value={file} placeholder="Choose a backup…" onChange={(e) => { setFile(e.target.value); setPreview(null) }} />
        <button type="button" className={BTN} onClick={() => void pickFile('Backup to restore', 'Backups', '*.db;*.dump;*.sql;*.archive;*.gz').then((p) => { if (p) { setFile(p); setPreview(null) } })}><FolderOpen size={12} /> Browse</button>
        <button type="button" className={BTN} disabled={busy || !file.trim()} onClick={() => void load()}>Check</button>
      </span>
    </label>
    {preview && m && <div className="space-y-1.5 rounded-md border border-border-1 bg-surface-0 p-2.5 text-[11.5px] text-text-2">
      <p><b className="text-text-1">{m.kind === 'native' ? 'Full' : 'Logical'} {m.engine} backup</b> of {m.connection || '—'} ({m.database || '—'}), {when(m.created)}{m.serverVersion ? `, server ${m.serverVersion}` : ''}{m.size ? `, ${formatBytes(m.size)}` : ''}</p>
      <p>Target: <span className="font-mono">{connection.name} → {preview.target}</span> <span className={cn(connection.environment === 'Production' && 'font-semibold text-error')}>({connection.environment})</span></p>
      <p className="text-warning">{preview.overwrites}</p>
      {preview.warnings.map((w) => <p key={w} className="text-warning">{w}</p>)}
      {preview.compatible && !restored && <label className={LABEL}>Type the connection name to confirm
        <input className={FIELD} value={typed} onChange={(e) => setTyped(e.target.value)} placeholder={connection.name} />
      </label>}
      {preview.compatible && !restored && <button type="button" className={cn(PRIMARY, 'bg-error hover:bg-error/90')} disabled={busy || typed !== connection.name} onClick={() => void restore()}><RotateCcw size={12} /> {busy ? 'Restoring…' : 'Restore and overwrite'}</button>}
      {restored && <p className="text-success" role="status">Restore completed. Refresh the schema to see the restored objects.</p>}
    </div>}
  </>
}
