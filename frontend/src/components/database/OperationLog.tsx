import { useEffect, useState } from 'react'
import { ScrollText, X } from 'lucide-react'
import { serverUrl, sidecarFetch } from '@/lib/useServerPort'
import type { DbAuditEntry } from './dbShared'

const OUTCOME_LABEL: Record<DbAuditEntry['outcome'], string> = {
  ok: 'OK', refused: 'Refused', 'needs-confirmation': 'Asked', cancelled: 'Cancelled', error: 'Failed',
}

/** Local operation log of one connection, newest first. Statements are stored without literals or secrets. */
export function OperationLog({ port, connectionId, onClose }: { port: number; connectionId: string; onClose: () => void }) {
  const [entries, setEntries] = useState<DbAuditEntry[] | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    let live = true
    sidecarFetch(serverUrl(port, '/database/audit?connectionId=' + encodeURIComponent(connectionId)))
      .then(async (res) => { if (!res.ok) throw new Error((await res.text()).trim() || res.statusText); return res.json() as Promise<DbAuditEntry[]> })
      .then((data) => { if (live) setEntries(data) })
      .catch((e: unknown) => { if (live) setError(e instanceof Error ? e.message : 'Could not read the operation log') })
    return () => { live = false }
  }, [port, connectionId])
  return (
    <aside className="db-query-library" aria-label="Operation log">
      <header><ScrollText size={14} />Operation log<button aria-label="Close operation log" onClick={onClose}><X size={14} /></button></header>
      {error && <p role="alert">{error}</p>}
      {entries?.length === 0 && <p>No operations yet.</p>}
      {entries?.map((e) => (
        <div key={e.time + e.statement} className="db-log-entry" data-outcome={e.outcome} title={e.error}>
          <span>{new Date(e.time).toLocaleString()} · {e.source}{e.write ? ' · write' : ''}{e.irreversible ? ' · irreversible' : ''}{e.confirmed ? ' · confirmed' : ''}</span>
          <strong>{OUTCOME_LABEL[e.outcome]}{e.rowsAffected ? ` · ${e.rowsAffected} affected` : e.rows ? ` · ${e.rows} rows` : ''} · {e.durationMs} ms</strong>
          <code>{e.statement}</code>
        </div>
      ))}
      <p>Stored locally in database-audit.jsonl, without passwords or string values.</p>
    </aside>
  )
}
