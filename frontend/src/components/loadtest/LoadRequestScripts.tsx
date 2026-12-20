import { lazy, Suspense, useState } from 'react'
import { Code2, Loader2, Maximize2, Minimize2, Play, Save } from 'lucide-react'
import type { RequestItem, ScriptRunResult } from '@/lib/types'

const Viewer = lazy(() => import('./LoadScriptViewer'))
const phases = [['pre', 'Pre-request'], ['post', 'Post-response'], ['tests', 'Tests']] as const
type Phase = typeof phases[number][0]

/** What the lab can do with its own copy of the scripts; absent outside the Performance Lab tab. */
export interface LoadScriptEditing {
  onChange: (scripts: NonNullable<RequestItem['scripts']>) => void
  /** Writes the lab's scripts back to the saved request; undefined when the request is not in a collection. */
  onSave?: () => void
  saved: boolean
  /** Sends the request once with pre, post and tests, as Send does. */
  onRunOnce: () => void
  running: boolean
  runs: ScriptRunResult[] | null
}

interface Props {
  scripts: RequestItem['scripts']
  enabled: boolean
  disabled: boolean
  onToggle: (enabled: boolean) => void
  setup: ScriptRunResult | null
  editing?: LoadScriptEditing
}

export function LoadRequestScripts({ scripts, enabled, disabled, onToggle, setup, editing }: Props) {
  const [phase, setPhase] = useState<Phase>(() => phases.find(([key]) => scripts?.[key]?.trim())?.[0] ?? 'pre')
  const [expanded, setExpanded] = useState(false)
  const code = scripts?.[phase] ?? ''
  const label = phases.find(([key]) => key === phase)?.[1]
  const editable = Boolean(editing) && !disabled
  const change = (value: string) => editing?.onChange({ pre: '', post: '', tests: '', ...scripts, [phase]: value })
  return (
    <section className="ltd-scripts" aria-label="Request scripts">
      <header><Code2 size={16} />Request scripts <small>JavaScript · {editing ? 'Editable in this lab' : 'Read only'}</small>
        {editing && <>
          <button type="button" className="ltd-script-action" disabled={disabled || editing.running} onClick={editing.onRunOnce}
            title="Send the request once and run its pre-request, post-response and tests scripts, as Send does">
            {editing.running ? <Loader2 size={13} className="animate-spin" /> : <Play size={13} />} Run once
          </button>
          {editing.onSave && <button type="button" className="ltd-script-action" disabled={disabled || editing.saved} onClick={editing.onSave}
            title={editing.saved ? 'The saved request already has these scripts' : 'Write these scripts to the saved request in API Core'}>
            <Save size={13} /> {editing.saved ? 'Saved' : 'Save to request'}
          </button>}
        </>}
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
      {phase !== 'pre' && code.trim() && <p className="ltd-script-state">The load test collects metrics without running response scripts. Use Run once to try this script on a real response.</p>}
      {code.trim() || editable ? (
        <div className="ltd-code" data-expanded={expanded}>
          <Suspense fallback={<pre>{code}</pre>}><Viewer key={phase} code={code} onChange={editable ? change : undefined} /></Suspense>
        </div>
      ) : <p className="ltd-script-empty">No {label?.toLowerCase()} script on this request. Add one in API Core before opening the lab.</p>}
      {phase === 'pre' && setup && <ScriptRun run={setup} title={setup.passed ? 'Setup passed' : 'Setup failed'} />}
      {editing?.runs?.map(run => <ScriptRun key={run.phase} run={run} title={`${phases.find(([key]) => key === run.phase)?.[1]} ${run.passed ? 'passed' : 'failed'}`} />)}
    </section>
  )
}

function ScriptRun({ run, title }: { run: ScriptRunResult; title: string }) {
  return (
    <div className="ltd-script-state" role="status">
      {title} · {run.durationMs.toFixed(1)} ms{run.tests.length > 0 && ` · ${run.tests.filter(test => test.passed).length}/${run.tests.length} tests`}
      {run.error && <pre>{run.error}</pre>}
      {run.logs.length > 0 && <details><summary>Console ({run.logs.length})</summary><pre>{run.logs.join('\n')}</pre></details>}
    </div>
  )
}
