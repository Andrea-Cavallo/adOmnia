import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { useKnownUiTranslation } from '@/lib/uiI18n'
import { useAiStudioStore } from '@/stores/aiStudio'

/**
 * AI stress runner: executes one saved AI request N times with C parallel
 * workers on the Go side and aggregates latency percentiles, token usage and
 * grouped failures. Every execution goes through the same runner as a single
 * run, with the same credential and redaction boundary.
 */
export function AiStressSection() {
  const tr = useKnownUiTranslation()
  const requests = useAiStudioStore((s) => s.requests)
  const status = useAiStudioStore((s) => s.stressStatus)
  const error = useAiStudioStore((s) => s.stressError)
  const startStressRun = useAiStudioStore((s) => s.startStressRun)
  const stopStressRun = useAiStudioStore((s) => s.stopStressRun)
  const clearStress = useAiStudioStore((s) => s.clearStress)

  const [requestId, setRequestId] = useState('')
  const [runs, setRuns] = useState(10)
  const [concurrency, setConcurrency] = useState(2)

  const running = status?.state === 'running'
  const result = status?.result
  const selectedRequest = requests.find((r) => r.id === requestId) ?? null

  return (
    <div className="flex h-full min-h-0 flex-col gap-4 overflow-y-auto p-4">
      <section className="flex flex-wrap items-end gap-3 rounded-md border border-border-1 bg-surface-1 p-4">
        <label className="flex min-w-52 flex-1 flex-col gap-1 text-xs">
          <span className="text-text-2">{tr('AI request')}</span>
          <select
            className="rounded-md border border-border-2 bg-surface-0 px-2 py-1.5 text-sm"
            value={requestId}
            disabled={running}
            onChange={(e) => setRequestId(e.target.value)}
          >
            <option value="">{tr('Choose a saved request…')}</option>
            {requests.map((r) => (
              <option key={r.id} value={r.id}>{r.name || r.id}</option>
            ))}
          </select>
        </label>
        <label className="flex flex-col gap-1 text-xs">
          <span className="text-text-2">{tr('Runs (1-500)')}</span>
          <input
            type="number" min={1} max={500}
            className="w-24 rounded-md border border-border-2 bg-surface-0 px-2 py-1.5 text-sm"
            value={runs}
            disabled={running}
            onChange={(e) => setRuns(Number(e.target.value))}
          />
        </label>
        <label className="flex flex-col gap-1 text-xs">
          <span className="text-text-2">{tr('Concurrency (1-16)')}</span>
          <input
            type="number" min={1} max={16}
            className="w-24 rounded-md border border-border-2 bg-surface-0 px-2 py-1.5 text-sm"
            value={concurrency}
            disabled={running}
            onChange={(e) => setConcurrency(Number(e.target.value))}
          />
        </label>
        <div className="flex items-center gap-2">
          {!running ? (
            <Button
              size="sm"
              disabled={!selectedRequest || runs < 1 || runs > 500 || concurrency < 1 || concurrency > 16 || concurrency > runs}
              onClick={() => selectedRequest && void startStressRun(selectedRequest.id, runs, concurrency)}
            >
              {tr('Start stress test')}
            </Button>
          ) : (
            <Button size="sm" variant="destructive" onClick={() => void stopStressRun()}>{tr('Stop')}</Button>
          )}
          {status && status.state !== 'running' && (
            <Button size="sm" variant="ghost" onClick={clearStress}>{tr('Clear')}</Button>
          )}
        </div>
      </section>

      {requests.length === 0 && (
        <p className="rounded-md border border-dashed border-border-2 p-4 text-xs text-text-3">
          {tr('Save an AI request first: the stress runner executes a saved request.')}
        </p>
      )}

      {error && <p className="rounded-md border border-red-500/40 bg-red-500/10 p-2 text-xs text-danger">{error}</p>}

      {status && (
        <section className="flex flex-col gap-3 rounded-md border border-border-1 bg-surface-1 p-4">
          <div className="flex items-center justify-between text-xs">
            <span className="font-medium">
              {status.state === 'running' ? tr('Running…') : `${tr('Run finished')}: ${status.state}`}
            </span>
            <span className="text-text-3">
              {status.completed}/{status.total} · {status.succeeded} {tr('ok')} · {status.failed} {tr('failed')}
            </span>
          </div>
          <div className="h-2 overflow-hidden rounded-full bg-surface-3" role="progressbar" aria-valuenow={status.completed} aria-valuemin={0} aria-valuemax={status.total}>
            <div
              className="h-full bg-accent transition-all"
              style={{ width: `${status.total > 0 ? Math.round((status.completed / status.total) * 100) : 0}%` }}
            />
          </div>

          {result && (
            <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
              <div>
                <h4 className="mb-1 text-xs font-semibold uppercase tracking-wide text-text-3">{tr('Latency (ms)')}</h4>
                <table className="w-full text-xs">
                  <tbody>
                    {([
                      ['min', result.latencyMs.min],
                      ['mean', result.latencyMs.mean],
                      ['p50', result.latencyMs.p50],
                      ['p90', result.latencyMs.p90],
                      ['p95', result.latencyMs.p95],
                      ['p99', result.latencyMs.p99],
                      ['max', result.latencyMs.max],
                    ] as const).map(([label, value]) => (
                      <tr key={label} className="border-b border-border-1 last:border-0">
                        <td className="py-1 text-text-3">{label}</td>
                        <td className="py-1 text-right font-mono">{value}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
                <p className="mt-1 text-[11px] text-text-3">{tr('Total duration')}: {result.durationMs} ms · {tr('Runs')}: {result.runs}</p>
              </div>
              <div>
                <h4 className="mb-1 text-xs font-semibold uppercase tracking-wide text-text-3">{tr('Tokens')}</h4>
                <table className="w-full text-xs">
                  <tbody>
                    <tr className="border-b border-border-1"><td className="py-1 text-text-3">{tr('Input')}</td><td className="py-1 text-right font-mono">{result.tokens.input}</td></tr>
                    <tr className="border-b border-border-1"><td className="py-1 text-text-3">{tr('Output')}</td><td className="py-1 text-right font-mono">{result.tokens.output}</td></tr>
                    <tr className="border-b border-border-1"><td className="py-1 text-text-3">{tr('Cache read')}</td><td className="py-1 text-right font-mono">{result.tokens.cacheRead}</td></tr>
                    <tr className="border-b border-border-1"><td className="py-1 text-text-3">{tr('Reasoning')}</td><td className="py-1 text-right font-mono">{result.tokens.reasoning}</td></tr>
                    {result.tokens.hasCost && (
                      <tr><td className="py-1 text-text-3">{tr('Cost (provider-reported)')}</td><td className="py-1 text-right font-mono">{result.tokens.cost}</td></tr>
                    )}
                  </tbody>
                </table>
              </div>
              {result.errors.length > 0 && (
                <div className="md:col-span-2">
                  <h4 className="mb-1 text-xs font-semibold uppercase tracking-wide text-text-3">{tr('Errors')}</h4>
                  <ul className="flex flex-col gap-1">
                    {result.errors.map((e, i) => (
                      <li key={i} className="rounded border border-red-500/30 bg-red-500/5 px-2 py-1 text-xs">
                        <span className="mr-2 font-mono text-danger">×{e.count}</span>
                        <span className="text-text-2">{e.message}</span>
                      </li>
                    ))}
                  </ul>
                </div>
              )}
            </div>
          )}
        </section>
      )}
    </div>
  )
}
