import { useEffect, useState } from 'react'
import { AlertCircle, Info, Loader2, Square, X } from 'lucide-react'
import { ideLanguage } from '@/components/ide/languages'
import { cancelLanguageLint, dismissLanguageLintStatus, useLanguageLintStore, type LanguageLintStatus } from './codeStudioLanguageLint'

const NONE: Record<string, LanguageLintStatus> = {}
const BUTTON = 'flex h-6 shrink-0 items-center gap-1.5 rounded border border-border-1 px-2 font-medium text-text-2 hover:bg-surface-3'

const TICK_MS = 1000
const MINUTE = 60

/** How long the command has been running, as 0:07. */
function Elapsed({ since }: { since: number }) {
  const [now, setNow] = useState(since)
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), TICK_MS)
    return () => window.clearInterval(timer)
  }, [])
  const seconds = Math.max(0, Math.trunc((now - since) / TICK_MS))
  return <span aria-label="Elapsed time" aria-live="off" className="shrink-0 tabular-nums text-text-3">{Math.trunc(seconds / MINUTE)}:{String(seconds % MINUTE).padStart(2, '0')}</span>
}

/** What the project linters are doing, above the problems: progress with Stop, or why they could not finish. */
export function CodeStudioLanguageLintStatus({ sessionId }: { sessionId: string }) {
  const statuses = useLanguageLintStore((state) => state.status[sessionId] ?? NONE)
  return Object.entries(statuses).map(([language, status]) => {
    const name = ideLanguage(language)?.name ?? language
    if (status.running) {
      return (
        <div key={language} role="status" className="flex min-h-8 items-center gap-2 border-b border-border-1 px-2 py-1 text-[12px] text-text-2">
          <Loader2 size={12} aria-hidden="true" className="shrink-0 animate-spin text-accent" />
          <span className="min-w-0 flex-1">{status.running === 'lint' ? `Linting the ${name} code…` : `Preparing the ${name} lint fixes…`}</span>
          {!!status.startedAt && <Elapsed key={status.startedAt} since={status.startedAt} />}
          <button type="button" onClick={() => cancelLanguageLint(sessionId, language)} className={BUTTON}><Square size={10} aria-hidden="true" /> Stop</button>
        </div>
      )
    }
    if (!status.error && !status.notice) return null
    return (
      <div key={language} role={status.error ? 'alert' : 'status'} className="flex min-h-8 items-start gap-2 border-b border-border-1 px-2 py-1.5 text-[12px] text-text-2">
        {status.error ? <AlertCircle size={12} aria-hidden="true" className="mt-0.5 shrink-0 text-danger" /> : <Info size={12} aria-hidden="true" className="mt-0.5 shrink-0 text-accent" />}
        <div className="min-w-0 flex-1 whitespace-pre-wrap break-words">
          {status.error && <p>{name} lint: {status.error}</p>}
          {status.notice && <p>{status.notice}</p>}
        </div>
        <button type="button" onClick={() => dismissLanguageLintStatus(sessionId, language)} aria-label={`Dismiss the ${name} lint message`} title="Dismiss" className="shrink-0 rounded p-0.5 text-text-3 hover:bg-surface-3 hover:text-text-1"><X size={12} aria-hidden="true" /></button>
      </div>
    )
  })
}
