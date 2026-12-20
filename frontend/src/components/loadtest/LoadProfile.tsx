import { useEffect, useRef, useState } from 'react'
import { ExecuteHTTP } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/app'
import { useDevSessionStore } from '@/stores/devSession'
import { liveSessions, loopbackPort } from '@/stores/devSessionModel'
import { captureGoIDELiveProfile, loadGoIDEProfile, type GoIDEProfileReport } from '@/lib/code-studio-api'
import { openLocationInCodeStudio } from '@/lib/devsession/navigation'
import type { LiveSession } from '@/lib/devsession-api'
import type { ResolvedHostMapEntry } from '@/lib/requestExecutionContract'

type Evidence = { session: LiveSession; file?: string; report?: GoIDEProfileReport; error?: string }

export function targetSession(url: string, sessions: LiveSession[]) {
  const port = loopbackPort(url)
  if (!port || !/^http:\/\/(localhost|127\.0\.0\.1)(:|\/|$)/i.test(url)) return
  const matching = sessions.filter(s => s.port === port && s.goSessionId && s.state === 'running')
  if (matching.length === 1) return matching[0]
}

export function sameDestination(session: LiveSession, target: LiveSession | undefined, finalUrl: string, hosts: ResolvedHostMapEntry[]) {
  return target?.id === session.id && target.port === session.port &&
    !hosts.some(h => h.enabled && h.host.toLowerCase() === new URL(finalUrl).hostname)
}

/** Esito della sonda per porta: un servizio senza net/http/pprof non offre il profilo, invece di un 404 a ogni run. */
const pprofProbes = new Map<number, Promise<boolean>>()

export function probePprof(port: number, get: (url: string) => Promise<number> = getStatus): Promise<boolean> {
  let probe = pprofProbes.get(port)
  if (!probe) {
    probe = get(`http://127.0.0.1:${port}/debug/pprof/`).then(status => status === 200, () => false)
    pprofProbes.set(port, probe)
    // Solo i sì restano in cache: un servizio riavviato con pprof viene riconosciuto alla prossima apertura del Lab.
    void probe.then(ok => { if (!ok) pprofProbes.delete(port) })
  }
  return probe
}

async function getStatus(url: string): Promise<number> {
  const raw = await ExecuteHTTP(JSON.stringify({ method: 'GET', url, headers: {}, body: '', timeoutMs: 2000, followRedirects: false, skipTlsVerify: false }))
  return (JSON.parse(raw) as { status?: number }).status ?? 0
}

/** La porta del servizio quando espone /debug/pprof/; la sonda è silenziosa. */
function usePprofPort(port: number | undefined): number | undefined {
  const [ready, setReady] = useState<number>()
  useEffect(() => {
    if (!port) return
    let live = true
    void probePprof(port).then(ok => { if (live) setReady(ok ? port : undefined) })
    return () => { live = false }
  }, [port])
  return port !== undefined && ready === port ? port : undefined
}

export function useLoadProfile(url: string) {
  const candidate = useDevSessionStore(state => targetSession(url, liveSessions(state)))
  const session = usePprofPort(candidate?.port) === undefined ? undefined : candidate
  const [selected, select] = useState<string>()
  const enabled = !!session && selected === session.id
  const [evidence, set] = useState<Evidence>()
  const generation = useRef(0)
  function reset() {
    generation.current++
    set(undefined)
  }
  async function capture(target: LiveSession, id: number) {
    try {
      const file = await captureGoIDELiveProfile({
        sessionId: target.goSessionId, url: 'http://127.0.0.1:' + target.port, kind: 'profile', seconds: 5,
      })
      if (id !== generation.current) return
      const report = await loadGoIDEProfile(target.goSessionId, file.relative)
      if (id === generation.current) set({ session: target, file: file.relative, report })
    } catch (error) {
      if (id === generation.current) set({ session: target, error: 'Check /debug/pprof/profile on the local Go service. ' + String(error) })
    }
  }
  function start(finalUrl: string, hosts: ResolvedHostMapEntry[]) {
    if (!session || !enabled) return
    const target = targetSession(finalUrl, liveSessions(useDevSessionStore.getState()))
    if (!target || !sameDestination(session, target, finalUrl, hosts)) {
      set({ session, error: 'Profile skipped because the request destination changed or has a host override.' })
      return
    }
    set({ session })
    void capture(target, generation.current)
  }
  return { session, enabled, toggle: (on: boolean) => select(on ? session?.id : undefined), reset, start, evidence }
}

export function cpuSummary(report: GoIDEProfileReport) {
  const i = report.sampleTypes.findIndex(t => t.name === 'cpu')
  const total = report.totals[i]
  if (!total) return
  const lines = report.lines.filter(l => l.relative && l.line > 0 && l.value[i] > 0)
    .sort((a,b) => b.value[i] - a.value[i]).slice(0, 3)
  const hot = report.topFlat.filter(n => n.flat[i] > 0).sort((a,b) => b.flat[i] - a.flat[i])[0]
  const name = hot?.function.name ?? ''
  const hint = name.startsWith('encoding/json.') ? 'Inspect JSON encoding, decoding and payload size.'
    : /^runtime\.(gc|malloc|scan|makeslice)/.test(name) ? 'Check allocations and garbage collection in the heap profile.'
    : /^crypto\//.test(name) ? 'Inspect cryptographic work and connection reuse.'
    : 'Follow callers in the flame graph to identify the work behind this function.'
  return { lines, hot, hint, percent: (values: number[]) => (100 * values[i] / total).toFixed(1) + '%' }
}

export function ProfileEvidence({ evidence, elapsed, onClose }: { evidence: Evidence; elapsed: number; onClose: () => void }) {
  const { session, file, report, error } = evidence
  const summary = report && cpuSummary(report)
  async function open(line?: GoIDEProfileReport['lines'][number]) {
    const frame = line ? { function: '', relativePath: line.relative, line: line.line } : null
    if (!await openLocationInCodeStudio(session.goSessionId, frame)) return
    if (!line && file) {
      const { focusArtifact } = await import('@/lib/code-studio/codeStudioRemote')
      const { useCodeStudioLspStore } = await import('@/stores/codeStudioLsp')
      focusArtifact('profile', file)
      useCodeStudioLspStore.getState().showToolWindow('profile')
    }
    onClose()
  }
  return <section className="ltd-plan-summary" aria-live="polite" style={{ overflowWrap: 'anywhere' }}>
    <strong>Process CPU · {session.service} · 5 s from launch</strong>
    {error ? <p>{error}</p> : !report ? <p>Collecting CPU samples…</p> : <>
      {elapsed < 5000 && <p>The capture extends beyond this short test. Use a longer run for a closer match.</p>}
      {summary?.hot ? <p>Highest self CPU · <b>{summary.hot.function.name}</b> {summary.percent(summary.hot.flat)}. {summary.hint}</p> : <p>No usable CPU samples. Try a longer run.</p>}
      {summary?.lines.map(l => <div key={l.relative + ':' + l.line}>
        <button type="button" className="ltd-link" onClick={() => void open(l)}>{l.relative}:{l.line}</button> · {summary.percent(l.value)} self CPU
      </div>)}
      <p>Includes warm-up and other traffic. CPU shares cannot explain HTTP wait time. Trace database, lock and network waits separately.</p>
      <button type="button" className="ltd-link" onClick={() => void open()}>Open CPU profile in Code Studio</button>
    </>}
  </section>
}
