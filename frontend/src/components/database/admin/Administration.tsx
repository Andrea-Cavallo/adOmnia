import { useState } from 'react'
import { Activity, RefreshCw, Shield, X } from 'lucide-react'
import { DialogContent, DialogOverlay } from '@/components/ui/dialog'
import { EnvironmentBadge } from '@/components/environment/EnvironmentBadge'
import { confirm } from '@/lib/confirmDialog'
import type { DbConnection, DbResult } from '../dbShared'
import { accessCommand, actions } from './access'
import { reports, sessionCommand } from './catalog'

const field = 'rounded border border-border-2 bg-surface-0 px-2 py-1.5 text-xs text-text-1'
const button = field + ' hover:border-accent disabled:opacity-40'
const access = ['Users', 'Roles', 'Privileges']

export function Administration({ connection, environment, execute, close }: {
  connection: DbConnection; environment: string
  execute: (query: string, confirmed: boolean) => Promise<DbResult>
  close: () => void
}) {
  const { driver, readOnly } = connection
  const queries = reports[driver]!
  const [view, setView] = useState(Object.keys(queries)[0])
  const [result, setResult] = useState<DbResult>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [name, setName] = useState('')
  const [host, setHost] = useState('localhost')
  const [target, setTarget] = useState('')
  const [action, setAction] = useState(actions(driver)[0])
  const privileges = driver === 'redis' ? ['read','write'] : ['SELECT','INSERT','UPDATE','DELETE']
  const [privilege, setPrivilege] = useState(privileges[0])
  const preview = accessCommand(driver, action, name, target, privilege, host)
  const run = async (next: string, change?: string) => {
    if (busy || (change && readOnly)) return
    setBusy(true)
    try {
      if (change && !await confirm({ title: 'Confirm administration command', variant: 'danger', confirmLabel: 'Execute',
        message: [connection.name, environment, driver].join(' · ') + '\n\n' + change })) return
      setError(''); setNotice(''); setResult(undefined); setView(next)
      if (change) {
        const response = await execute(change, true)
        const value = Object.values(response.rows?.[0] ?? {})[0]
        setNotice(value === false || value === 0 ? 'The server did not apply the requested action.' : 'Command completed. Check the refreshed report.')
      }
      setResult(await execute(queries[next], false))
    } catch (e) { setError(String(e)) } finally { setBusy(false) }
  }
  const accessView = access.includes(view)
  return <DialogOverlay open onClose={() => { if (!busy) close() }}>
    <DialogContent size="full" className="h-[85vh] text-xs text-text-2">
      <header className="flex items-center gap-3 border-b border-border-1 p-3">
        <Shield size={16} className="text-accent" /><strong>Administration</strong>
        <span className="truncate">{connection.name} · {driver}</span><EnvironmentBadge name={environment} />
        {readOnly && <span>Read only</span>}
        <button className="ml-auto" disabled={busy} onClick={close} aria-label="Close administration"><X size={15}/></button>
      </header>
      <div className="flex min-h-0 flex-1">
        <nav className="w-44 shrink-0 overflow-auto border-r border-border-1 bg-surface-2 p-2">
          {['Sessions & Processes','Users & Roles'].map((section, i) => {
            const items = Object.keys(queries).filter(k => access.includes(k) === Boolean(i))
            return items.length > 0 && <div key={section}>
              <strong className="my-3 flex items-center gap-1 text-[11px]">{i ? <Shield size={13}/> : <Activity size={13}/>}{section}</strong>
              {items.map(item => <button key={item} disabled={busy} aria-pressed={view === item} className="block w-full rounded px-2 py-2 text-left hover:bg-surface-3 aria-pressed:bg-accent/15 aria-pressed:text-accent" onClick={() => void run(item)}>{item}</button>)}
            </div>
          })}
        </nav>
        <main className="flex min-w-0 flex-1 flex-col gap-3 overflow-auto p-3">
          <div className="flex items-center gap-2"><strong>{view}</strong>
            <button disabled={busy} className={button} onClick={() => void run(view)}><RefreshCw size={12} className="mr-2 inline"/>{busy ? 'Working…' : result ? 'Refresh' : 'Load report'}</button>
            {result && <span>{result.rows?.length ?? 0}{result.limited ? '+' : ''} rows · {result.durationMs} ms</span>}
          </div>
          {driver === 'sqlite' && <p>SQLite has no server sessions or accounts. Locks shows the locking mode. Statistics requires ANALYZE data.</p>}
          {driver === 'duckdb' && <p>DuckDB is an embedded analytical database: no server sessions or accounts. Use SUMMARIZE or EXPLAIN ANALYZE for query insights.</p>}
          {driver === 'redis' && <p>Redis shows clients and their last command. ACL categories apply to existing key patterns. SETUSER may create a user.</p>}
          {view === 'Slow queries' && driver === 'postgres' && <p>Requires pg_stat_statements. Sorted by average execution time.</p>}
          {accessView && <fieldset disabled={busy || readOnly} className="space-y-2 rounded border border-border-2 p-3">
            <legend>Users &amp; Roles</legend>
            <div className="flex flex-wrap gap-2">
              <select aria-label="Action" className={field} value={action} onChange={e => { setAction(e.target.value); setTarget('') }}>{actions(driver).map(a => <option key={a}>{a}</option>)}</select>
              <input aria-label="Principal" placeholder="User or role" className={field} value={name} onChange={e => setName(e.target.value)} />
              {driver === 'mysql' && !['Create role','Rename role'].includes(action) && <input aria-label="Account host" placeholder="Host" className={field} value={host} onChange={e => setHost(e.target.value)} />}
              {['Grant','Revoke'].includes(action) && <select aria-label="Privilege" className={field} value={privilege} onChange={e => setPrivilege(e.target.value)}>{privileges.map(p => <option key={p}>{p}</option>)}</select>}
              {driver !== 'redis' && /Grant|Revoke|Assign|Remove|Rename/.test(action) && <input aria-label="Target" className={field} placeholder={action.startsWith('Rename') ? 'New name' : action.endsWith('role') ? 'Role' : 'schema.table'} value={target} onChange={e => setTarget(e.target.value)} />}
            </div>
            <pre className="whitespace-pre-wrap break-all bg-surface-0 p-2 text-info">{preview || 'Enter names using letters, digits and underscores. Start with a letter or underscore.'}</pre>
            {action === 'Create user' && <p>Creates an account without login access. Configure authentication separately.</p>}
            <button className={button} disabled={!preview} onClick={() => void run(view, preview)}>Review and execute</button>
          </fieldset>}
          {notice && <p role="status">{notice}</p>}
          {error && <p role="alert" className="break-all text-error">{error}</p>}
          <div className="min-h-32 flex-1 overflow-auto rounded border border-border-1">
            {!result ? <pre className="whitespace-pre-wrap p-3 text-text-3">{queries[view]}</pre> :
              <table className="w-full text-left font-mono text-[11px]">
                <thead className="sticky top-0 bg-surface-2"><tr>{view === 'Sessions' && <th className="p-2">Actions</th>}{result.columns?.map(c => <th className="p-2" key={c}>{c}</th>)}</tr></thead>
                <tbody>{result.rows?.map((row,i) => <tr key={i} className="border-t border-border-1 hover:bg-surface-2">
                  {view === 'Sessions' && <td className="whitespace-nowrap p-1">{[true,false].map(cancel => {
                    const cmd = sessionCommand(driver,row,cancel)
                    return cmd && <button key={cmd} title={cmd} disabled={busy || readOnly} className={button + ' mr-1 text-warning'} onClick={() => void run(view,cmd)}>{cancel ? 'Cancel query' : 'Terminate'}</button>
                  })}</td>}
                  {result.columns?.map(c => <td key={c} className="min-w-24 max-w-lg whitespace-pre-wrap break-words p-2">{String(row[c] ?? 'NULL')}</td>)}
                </tr>)}</tbody>
              </table>}
          </div>
        </main>
      </div>
    </DialogContent>
  </DialogOverlay>
}
