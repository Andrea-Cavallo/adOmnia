import { lazy, Suspense, useState } from 'react'
import { Code2, Maximize2, Minimize2 } from 'lucide-react'
import type { RequestItem, ScriptRunResult } from '@/lib/types'

const Viewer = lazy(() => import('./LoadScriptViewer'))
const phases = [['pre', 'Pre-request'], ['post', 'Post-response'], ['tests', 'Tests']] as const

interface Props {
  scripts: RequestItem['scripts']
  enabled: boolean
  disabled: boolean
  onToggle: (enabled: boolean) => void
  setup: ScriptRunResult | null
}

export function LoadRequestScripts({ scripts, enabled, disabled, onToggle, setup }: Props) {
  const [phase, setPhase] = useState(() => phases.find(([key]) => scripts?.[key]?.trim())?.[0] ?? 'pre')
  const [expanded, setExpanded] = useState(false)
  const code = scripts?.[phase] ?? ''
  const label = phases.find(([key]) => key === phase)?.[1]
  return (
    <section className="ltd-scripts" aria-label="Request scripts">
      <header><Code2 size={16} />Request scripts <small>JavaScript · Read only</small>
        <button type="button" className="ltd-icon" aria-label={expanded ? 'Reduce editor' : 'Expand editor'}
          aria-pressed={expanded} onClick={() => setExpanded(!expanded)}>
          {expanded ? <Minimize2 size={15} /> : <Maximize2 size={15} />}
        </button>
      </header>
      <div className="ltd-phase" role="group" aria-label="Script phase">
        {phases.map(([key, name]) => (
          <button type="button" key={key} aria-label={name} aria-pressed={key === phase} onClick={() => setPhase(key)}>
            {name}{scripts?.[key]?.trim() && <i aria-label="Script present" />}
          </button>
        ))}
      </div>
      {phase === 'pre' && code.trim() && (
        <label className="ltd-script-state">
          <input type="checkbox" checked={enabled} disabled={disabled} onChange={event => onToggle(event.target.checked)} />
          Run once before sending traffic. Variables apply to every request.
        </label>
      )}
      {phase !== 'pre' && code.trim() && <p className="ltd-script-state">Preview only. This load test collects metrics without running response scripts. Use Send to run this script on a response.</p>}
      {code.trim() ? (
        <div className="ltd-code" data-expanded={expanded}>
          <Suspense fallback={<pre>{code}</pre>}><Viewer key={phase} code={code} /></Suspense>
        </div>
      ) : <p className="ltd-script-empty">No {label?.toLowerCase()} script on this request. Add one in API Core before opening the lab.</p>}
      {phase === 'pre' && setup && <div className="ltd-script-state" role="status">
        {setup.passed ? 'Setup passed' : 'Setup failed'} · {setup.durationMs.toFixed(1)} ms
        {setup.logs.length > 0 && <details><summary>Console ({setup.logs.length})</summary><pre>{setup.logs.join('\n')}</pre></details>}
      </div>}
    </section>
  )
}
