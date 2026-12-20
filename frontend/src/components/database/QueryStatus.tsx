import { useEffect, useState } from 'react'
import { AlertCircle, CheckCircle2, Loader2 } from 'lucide-react'
import type { DbResult } from './dbShared'

interface QueryStatusProps {
  /** Date.now() when the last run started; 0 before the first run. */
  started: number
  running: boolean
  result: DbResult | null
  error: string
  /** Step label while a script runs ("Statement 2 of 5"), empty otherwise. */
  progress: string
}

/** One-line status under the editor: elapsed time while running, then rows and duration or the error. */
export function QueryStatus({ started, running, result, error, progress }: QueryStatusProps) {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!running) return
    setNow(Date.now())
    const timer = window.setInterval(() => setNow(Date.now()), 100)
    return () => window.clearInterval(timer)
  }, [running])

  if (!started) return null
  let body
  if (running) {
    const rows = result?.rows.length ?? 0
    body = <><Loader2 size={12} className="animate-spin text-accent" /> Running… {((now - started) / 1000).toFixed(1)}s{rows > 0 && ` · ${rows.toLocaleString()} rows so far`}{progress && ` · ${progress}`}</>
  } else if (error) {
    body = <><AlertCircle size={12} className="text-error" /><span className="truncate text-error" title={error}>{error}</span></>
  } else if (result) {
    const count = result.columns.length ? `${result.rows.length.toLocaleString()} rows${result.limited ? ' (limited)' : ''}` : `${result.rowsAffected.toLocaleString()} rows affected`
    body = <><CheckCircle2 size={12} className="text-success" /> {count} · {result.durationMs} ms</>
  } else {
    return null
  }
  return <div role="status" className="db-query-status">{body}</div>
}
