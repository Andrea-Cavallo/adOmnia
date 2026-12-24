import { formatLatency } from './latencyFormat'
import { useLoadProfile, ProfileEvidence } from './LoadProfile'
import { liveVars } from '@/lib/devsession/liveRequest'
import { useState, useEffect, useRef } from 'react'
import { X, Download, FileJson, Square, Activity, Play, Users, Zap, Timer, Gauge, FolderOpen, Plus, Trash2 } from 'lucide-react'
import { blankKVRow, type RequestItem, type ScriptRunResult } from '@/lib/types'
import { runRequestScript } from '@/lib/scriptRuntime'
import { substVars } from '@/lib/substVars'
import { useEnvironmentsStore } from '@/stores/environments'
import { useSettingsStore } from '@/stores/settings'
import { prepareExecution } from '@/lib/sendRequest'
import {
  compareResults, listSavedSettings, listScenarioFiles, loadSettings, rememberScenarioFolder, renderReport, runLoadTest, runScenarioFile,
  saveScenarioFile, saveSettings, scenarioFolder, type LoadTestComparison, type LoadTestProgress, type LoadTestReportFormat, type LoadTestResult,
  type LoadTestRun, type LoadTestScenarioFile, type LoadTestScenarioFileEntry, readScenarioFile, followLoadTestRun,
} from '@/lib/loadtest-api'
import { APP_VERSION } from '@/lib/buildInfo'
import { appRunInput } from '@/lib/flowStress'
import { LOADTEST_AGENT_RUN, takeAgentLoadTestRun } from '@/lib/agentAppSync'
import { pickFolder } from '@/lib/fileDialogs'
import { buildLoadPlan, validateLoadInputs, MAX_PROBE, MAX_RPS, MAX_VUS, type LoadMode } from './loadTestPlan'
import { PercentileRow, ThroughputChart, Waterfall, type ThroughputBucket } from './loadTestParts'
import { LoadTestInspector } from './LoadTestInspector'
import { restoreLoadScenario } from './loadTestScenario'
import { LOAD_PRESETS, workloadSummary, type LoadPreset } from './loadTestPresets'
import { ComparisonView, LoadTestHistory } from './LoadTestHistory'
import { LoadRequestScripts } from './LoadRequestScripts'
import { useLabScripts } from './useLabScripts'
import './loadTestDrawer.css'

/** Build version shown in Run conditions; local/dev runs fall back to the compiled app version. */
function runVersion(manifestVersion?: string): string {
  const raw = manifestVersion?.trim()
  const version = raw && raw.toLowerCase() !== 'dev' ? raw : APP_VERSION
  return /^v/i.test(version) ? version : `v${version}`
}

const MODE_HINT: Record<LoadMode, string> = {
  burst: 'Fires N copies of this request at the same instant, to see what happens when they race.',
  gap: 'Sends the same request a few times, each one starting a fixed gap after the previous (no waiting for the answer).',
  load: 'Virtual users repeat the request for a number of iterations or for a time, with an optional ramp-up and think time.',
  rate: 'A fixed number of requests per second, whatever the server does: if it slows down, requests keep arriving and the ones the VU pool cannot start are reported as dropped.',
}

// SECURITY(F-50fca4789d): estrae i nomi delle variabili {{name}} referenziate
// dal target di uno scenario file (URL, header, body, auth). Usato per filtrare
// l'ambiente della vittima prima di passarlo a uno scenario condiviso.
function extractScenarioVariables(file: LoadTestScenarioFile): Set<string> {
  const names = new Set<string>()
  const pattern = /\{\{([^{}]+)\}\}/g
  const collect = (text: string | undefined | null) => {
    if (!text) return
    for (const match of text.matchAll(pattern)) names.add(match[1].trim())
  }
  const target = file.target
  if (target?.request) {
    const req = target.request as unknown as Record<string, unknown>
    collect(req.url as string)
    collect(req.method as string)
    for (const row of (req.headers as Array<Record<string, unknown>> | undefined) ?? []) {
      collect(row.key as string); collect(row.value as string)
    }
    for (const row of (req.params as Array<Record<string, unknown>> | undefined) ?? []) {
      collect(row.key as string); collect(row.value as string)
    }
    for (const body of (req.bodies as Array<Record<string, unknown>> | undefined) ?? []) {
      collect(body.raw as string)
      for (const row of (body.form as Array<Record<string, unknown>> | undefined) ?? []) {
        collect(row.key as string); collect(row.value as string)
      }
    }
    const auth = req.auth as Record<string, unknown> | undefined
    if (auth) for (const value of Object.values(auth)) collect(value as string)
  }
  // Flow graph: raccogli da tutti i nodi request.
  const graph = target?.graph as Record<string, unknown> | undefined
  if (graph) collect(JSON.stringify(graph))
  // gRPC call.
  const grpc = target?.grpc as Record<string, unknown> | undefined
  if (grpc) collect(JSON.stringify(grpc))
  return names
}

interface LoadTestDrawerProps {
  request: RequestItem
  onClose: () => void
  /** Set in the Performance Lab tab: the Header Manager edits the tab's own copy of the request. */
  onRequestChange?: (request: RequestItem) => void
  /** Collection of the saved request, so scripts edited in the lab can be written back. */
  collectionId?: string
}

export function LoadTestDrawer({ request, onClose, onRequestChange, collectionId }: LoadTestDrawerProps) {
  const getResolvedVars = useEnvironmentsStore((s) => s.getResolvedVars)
  const canvasRef = useRef<HTMLCanvasElement>(null)

  const [mode, setMode] = useState<LoadMode>('load')
  const [burst, setBurst] = useState(5)
  const [gapRequests, setGapRequests] = useState(2)
  const [gapMs, setGapMs] = useState(200)
  const [concurrency, setConcurrency] = useState(() => useSettingsStore.getState().settings.general.maxConcurrentRequests ?? 10)
  const [totalReqs, setTotalReqs] = useState(100)
  const [durationS, setDurationS] = useState(30)
  const [useDuration, setUseDuration] = useState(false)
  const [timeoutMs, setTimeoutMs] = useState(5000)
  const [warmupReqs, setWarmupReqs] = useState(5)
  const [rampUpS, setRampUpS] = useState(0)
  const [thinkTimeMs, setThinkTimeMs] = useState(0)
  const [rps, setRps] = useState(50)
  const [maxVUs, setMaxVUs] = useState(100)
  const [progress, setProgress] = useState<LoadTestProgress | null>(null)
  const [liveTimeline, setLiveTimeline] = useState<ThroughputBucket[]>([])
  const runRef = useRef<LoadTestRun | null>(null)

  const [result, setResult] = useState<LoadTestResult | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [scenarioName, setScenarioName] = useState('')
  const [scenarios, setScenarios] = useState<string[]>([])
  const [baseline, setBaseline] = useState<LoadTestResult | null>(null)
  const [comparison, setComparison] = useState<LoadTestComparison | null>(null)
  const [historyKey, setHistoryKey] = useState(0)
  const [folder, setFolder] = useState(scenarioFolder)
  const [files, setFiles] = useState<LoadTestScenarioFileEntry[]>([])
  const [notice, setNotice] = useState('')
  const [abortOnFail, setAbortOnFail] = useState(false)
  const [gatesEnabled, setGatesEnabled] = useState(false)
  const [maxP95Ms, setMaxP95Ms] = useState(1000)
  const [maxErrorPct, setMaxErrorPct] = useState(1)
  const [minRps, setMinRps] = useState(0)
  const [resultGated, setResultGated] = useState(false)
  // A built-in preset drives the workload (stages included) until a field is edited by hand.
  const [preset, setPreset] = useState<LoadPreset | null>(null)
  // JMeter's setUp thread group: the pre-request script runs once and its variables feed every request.
  const [runSetup, setRunSetup] = useState(true)
  const [setupResult, setSetupResult] = useState<ScriptRunResult | null>(null)
  const resultsPane = useRef<HTMLDivElement>(null)
  const [exportMenuOpen, setExportMenuOpen] = useState(false)
  const scenarioInputRef = useRef<HTMLInputElement>(null)
  const cancelled = useRef(false)
  const [planFirst, setPlanFirst] = useState(true)
  const [showScripts, setShowScripts] = useState(false)
  const scriptCount = Object.values(request.scripts ?? {}).filter(code => code?.trim()).length
  const vars = liveVars(getResolvedVars())
  const resolvedUrl = substVars(request.url, vars)
  const cpu = useLoadProfile(resolvedUrl)
  const scriptEditing = useLabScripts(request, vars, collectionId, onRequestChange)
  const showResults = () => {
    cpu.reset()
    cancelled.current = false
    setShowScripts(false)
    setSetupResult(null)
    resultsPane.current?.scrollTo(0, 0)
    setPlanFirst(false)
    resultsPane.current?.parentElement?.scrollTo(0, 0)
  }
  const setupScript = request.scripts?.pre?.trim() ? request.scripts.pre : ''

  const unresolved = resolvedUrl.match(/\{\{[^{}]+\}\}/)?.[0]
  const inputs = { concurrency, totalReqs, durationS, useDuration, warmupReqs, rampUpS, thinkTimeMs, burst, gapRequests, gapMs, rps, maxVUs }
  const configProblem = preset ? undefined : validateLoadInputs(mode, inputs)
  const workload = preset?.workload ?? buildLoadPlan(mode, inputs)
  // A run still going when the drawer closes is stopped: nobody would see its result.
  useEffect(() => () => { cancelled.current = true; runRef.current?.stop() }, [])

  const fail = (e: unknown) => setError(e instanceof Error ? e.message : String(e))

  // A run an agent started (adomnia mcp stress_run): this lab shows it live, like a run started here.
  useEffect(() => {
    const follow = async (runId: string) => {
      showResults(); setLoading(true); setError(''); setResult(null); setComparison(null); setProgress(null); setLiveTimeline([])
      setNotice('Started by an agent: live progress below, Stop ends it for the agent too.')
      try {
        const run = followLoadTestRun(runId, (update) => {
          setProgress(update)
          setLiveTimeline((points) => [...points.filter((point) => point.second !== Math.floor(update.elapsedS)).slice(-599), { second: Math.floor(update.elapsedS), reqs: update.rps, avgMs: update.p95Ms }])
        })
        runRef.current = run
        const finished = await run.result
        setResultGated(Boolean(finished.gateFailures))
        setResult(finished)
        setHistoryKey((n) => n + 1)
      } catch (e) { fail(e) } finally { runRef.current = null; setLoading(false) }
    }
    if (request.id.startsWith('agent-run-')) {
      const pending = takeAgentLoadTestRun()
      if (pending && request.id === `agent-run-${pending}`) void follow(pending)
    }
    const onRun = (event: Event) => {
      const runId = (event as CustomEvent<string>).detail
      if (request.id === `agent-run-${runId}` && !runRef.current) void follow(runId)
    }
    document.addEventListener(LOADTEST_AGENT_RUN, onRun)
    return () => document.removeEventListener(LOADTEST_AGENT_RUN, onRun)
  // eslint-disable-next-line react-hooks/exhaustive-deps -- follows runs for this tab's request id only
  }, [request.id])
  const targetLabel = `${request.method} ${resolvedUrl}`
  const gates = () => (gatesEnabled ? { maxP95Ms, maxErrorPct, minRps, abortOnFail } : undefined)

  useEffect(() => { listSavedSettings().then(setScenarios, fail) }, [])
  useEffect(() => {
    if (!folder) return
    listScenarioFiles(folder).then(setFiles, fail)
  }, [folder, historyKey])

  const applyPreset = (next: LoadPreset) => {
    setPreset(next)
    const g = next.gates
    setGatesEnabled(Boolean(g))
    setMaxP95Ms(g?.maxP95Ms ?? 0)
    setMaxErrorPct(g?.maxErrorPct ?? 100)
    setMinRps(g?.minRps ?? 0)
    setAbortOnFail(Boolean(g?.abortOnFail))
    setError('')
  }
  const manual = <T,>(set: (value: T) => void) => (value: T) => { setPreset(null); set(value) }

  const saveScenario = async () => {
    if (!scenarioName.trim()) return
    try {
      const config = { url: resolvedUrl, method: request.method, mode, timeoutMs, ...inputs, gatesEnabled, maxP95Ms, maxErrorPct, minRps, abortOnFail, workload, presetId: preset?.id }
      await saveSettings(scenarioName.trim(), config)
      setScenarioName('')
      setScenarios(await listSavedSettings())
    } catch (e) { fail(e) }
  }

  const loadScenario = async (name: string) => {
    try {
      const data = await loadSettings(name)
      const restored = restoreLoadScenario(data, { mode, timeoutMs, ...inputs })
      setConcurrency(restored.concurrency); setTotalReqs(restored.totalReqs); setDurationS(restored.durationS)
      setTimeoutMs(restored.timeoutMs); setWarmupReqs(restored.warmupReqs); setRampUpS(restored.rampUpS)
      setThinkTimeMs(restored.thinkTimeMs); setUseDuration(restored.useDuration); setMode(restored.mode)
      setBurst(restored.burst); setGapRequests(restored.gapRequests); setGapMs(restored.gapMs)
      setRps(restored.rps); setMaxVUs(restored.maxVUs)
      setGatesEnabled(data.gatesEnabled === true)
      setAbortOnFail(data.abortOnFail === true)
      setMaxP95Ms(typeof data.maxP95Ms === 'number' && Number.isFinite(data.maxP95Ms) ? Math.max(0, data.maxP95Ms) : 1000)
      setMaxErrorPct(typeof data.maxErrorPct === 'number' && Number.isFinite(data.maxErrorPct) ? Math.max(0, Math.min(100, data.maxErrorPct)) : 1)
      setMinRps(typeof data.minRps === 'number' && Number.isFinite(data.minRps) ? Math.max(0, data.minRps) : 0)
      setPreset(LOAD_PRESETS.find((item) => item.id === data.presetId) ?? null)
      setError('')
    } catch (e) { fail(e) }
  }

  /** The versionable file: the request as written ({{variables}}, auth settings), never resolved values. */
  const scenarioFile = (name: string): LoadTestScenarioFile => ({
    format: 'adomnia-loadtest', version: 1, name,
    target: { kind: 'request', request: request as unknown as LoadTestScenarioFile['target']['request'] },
    workload,
    gates: gates(),
  } as LoadTestScenarioFile)

  const chooseFolder = async () => {
    const picked = await pickFolder('Workspace folder for load test scenarios (.adomnia/loadtests)')
    if (!picked) return
    rememberScenarioFolder(picked)
    setFolder(picked)
  }

  const saveToWorkspace = async () => {
    const name = scenarioName.trim() || request.name?.trim() || 'load-test'
    let target = folder
    if (!target) {
      target = await pickFolder('Workspace folder for load test scenarios (.adomnia/loadtests)')
      if (!target) return
      rememberScenarioFolder(target); setFolder(target)
    }
    try {
      const path = await saveScenarioFile(target, scenarioFile(name))
      setNotice(`Saved ${path}. Commit it to share the test; run it in CI with: adomnia stress "${path}" --env-var KEY=VALUE`)
      setFiles(await listScenarioFiles(target))
    } catch (e) { fail(e) }
  }

  const runFile = async (entry: LoadTestScenarioFileEntry) => {
    if (loading) return
    if (configProblem) { setError(configProblem); return }
    showResults(); setLoading(true); setError(''); setResult(null); setComparison(null); setProgress(null); setLiveTimeline([])
    try {
      const file = await readScenarioFile(entry.path)
      setResultGated(Boolean(file.gates))
      // SECURITY(F-50fca4789d): uno scenario file condiviso può referenziare
      // {{variable}} che vengono risolte contro TUTTO l'ambiente della vittima
      // (incl. secret vault-resolved) e inviate all'URL dell'autore del file.
      // Ora passiamo solo le variabili effettivamente referenziate dal file.
      const referencedVars = extractScenarioVariables(file)
      const filteredVars: Record<string, string> = {}
      for (const name of referencedVars) {
        if (name in vars) filteredVars[name] = vars[name]
      }
      const skippedSecrets = [...referencedVars].filter((n) => !(n in vars))
      if (skippedSecrets.length > 0) {
        setNotice(`Scenario references unknown variables (left unresolved): ${skippedSecrets.join(', ')}`)
      }
      if (referencedVars.size > 0) {
        setNotice(`Running shared scenario "${entry.name}" — it will receive these environment variables: ${[...referencedVars].join(', ')}`)
      }
      const runInput = await appRunInput(filteredVars)
      if (cancelled.current) return
      const run = runScenarioFile(file, runInput, (update) => setProgress(update))
      runRef.current = run
      setResult(await run.result)
      setHistoryKey((n) => n + 1)
    } catch (e) { fail(e) } finally { runRef.current = null; setLoading(false) }
  }

  const compareWithBaseline = async () => {
    if (!baseline || !result) return
    try { setComparison(await compareResults(baseline, result)) } catch (e) { fail(e) }
  }

  const REPORT: Record<LoadTestReportFormat, [string, string]> = {
    json: ['application/json', 'json'], md: ['text/markdown', 'md'], html: ['text/html', 'html'],
    junit: ['application/xml', 'junit.xml'], csv: ['text/csv', 'steps.csv'], samples: ['text/csv', 'requests.csv'],
  }
  const exportReport = async (format: LoadTestReportFormat) => {
    if (!result) return
    try {
      const text = await renderReport(result, format)
      const [type, ext] = REPORT[format]
      triggerDownload(new Blob([text], { type }), `loadtest-${Date.now()}.${ext}`)
    } catch (e) { fail(e) }
  }

  const handleRun = async () => {
    if (!resolvedUrl) { setError('URL is empty'); return }
    if (loading) return
    if (!Number.isFinite(timeoutMs) || timeoutMs < 100) { setError('Timeout must be at least 100 ms.'); return }
    if (gatesEnabled && (!Number.isFinite(maxP95Ms) || maxP95Ms < 0 || !Number.isFinite(maxErrorPct) || maxErrorPct < 0 || maxErrorPct > 100 || !Number.isFinite(minRps) || minRps < 0)) { setError('Enter valid SLO thresholds: nonnegative latency and throughput, errors between 0 and 100%.'); return }
    setResultGated(gatesEnabled)
    showResults(); setLoading(true); setError(''); setResult(null); setComparison(null); setProgress(null); setLiveTimeline([])
    try {
      const runVars = { ...vars }
      if (setupScript && runSetup) {
        const setup = await runRequestScript(setupScript, { request, vars: runVars, phase: 'pre' })
        if (cancelled.current) return
        setSetupResult(setup)
        if (setup && !setup.passed) { setError(`The setUp script failed: ${setup.error || 'see the script console'}`); return }
        for (const [key, value] of Object.entries(setup?.mutations ?? {})) {
          if (value === null) delete runVars[key]
          else runVars[key] = value
        }
      }
      const missing = substVars(request.url, runVars).match(/\{\{[^{}]+\}\}/)?.[0]
      if (missing) { setError(`Missing URL variable ${missing} after setup.`); return }
      // The same resolution as Send: vault, auth (OAuth2, AWS4…), cookies, hosts map, TLS, PSD2.
      const prepared = await prepareExecution(request, runVars)
      if (cancelled.current) return
      if (prepared.kind === 'error') { setError(prepared.response.error?.message || 'The request could not be prepared'); return }
      if (prepared.kind === 'browser') { setError('Multipart form-data bodies cannot be load tested yet: use a raw, JSON or URL-encoded body.'); return }
      cpu.start(prepared.fullUrl, prepared.exec.hostsMap)
      const run = runLoadTest({ ...prepared.exec, timeoutMs }, workload, (update) => {
        setProgress(update)
        setLiveTimeline((points) => [...points.filter((point) => point.second !== Math.floor(update.elapsedS)).slice(-599), { second: Math.floor(update.elapsedS), reqs: update.rps, avgMs: update.p95Ms }])
      }, request.name, gates())
      runRef.current = run
      setResult(await run.result)
      setHistoryKey((n) => n + 1)
    } catch (e) { fail(e) } finally { runRef.current = null; setLoading(false) }
  }

  const maxP = result ? Math.max(result.p50Ms, result.p75Ms, result.p90Ms, result.p95Ms, result.p99Ms, result.p999Ms, 1) : 1
  const executor = result?.executor ?? workload.executor
  const probe = executor === 'probe'
  const firstError = result?.timeline?.find((t) => t.error)?.error
  const numberField = (label: string, value: number, set: (n: number) => void, min = 1, max?: number) => (
    <label className="ltd-field">
      <span className="ltd-label">{label}</span>
      <input type="number" step="any" className="ltd-input" value={value} min={min} max={max} disabled={loading} onChange={(e) => { setPreset(null); set(Number(e.target.value)) }} />
    </label>
  )

  return (
    <div className="ltd">
      <div className="ltd-head">
        <Activity size={24} className="ltd-brand-icon" />
        <div className="ltd-heading"><span className="ltd-title">Performance lab</span><span className="ltd-subtitle">{loading ? 'Running' : result ? result.aborted ? 'Stopped' : 'Run complete' : 'HTTP load test'}</span></div>
        <span className="ltd-method">{request.method}</span>
        {onRequestChange ? (
          <input
            type="text"
            className="ltd-url-input"
            aria-label="Target URL"
            value={request.url}
            disabled={loading}
            placeholder="https://…"
            title={resolvedUrl || request.url}
            onChange={(event) => onRequestChange({ ...request, url: event.target.value })}
          />
        ) : (
          <span className="ltd-url-readonly" title={resolvedUrl}>
            <span className="ltd-url">{resolvedUrl || request.url || '—'}</span>
            <span className="ltd-readonly-badge">API Core · read-only</span>
          </span>
        )}
        {loading
          ? <button type="button" className="ltd-run" data-running onClick={() => {
            cancelled.current = true
            runRef.current?.stop()
          }}><Square size={11} /> <span className="ltd-run-label">Stop</span></button>
          : <button type="button" className="ltd-run" onClick={() => void handleRun()} disabled={!resolvedUrl || Boolean(unresolved && !(runSetup && setupScript)) || Boolean(configProblem)}><Play size={14} fill="currentColor" /><span className="ltd-run-label">Start test</span></button>}
        <button type="button" className="ltd-icon" onClick={onClose} aria-label="Close load test"><X size={14} /></button>
      </div>

      <button className="ltd-switch-pane" type="button" onClick={() => {
        setPlanFirst(!planFirst)
        resultsPane.current?.parentElement?.scrollTo(0, 0)
      }}>{planFirst ? loading || result ? 'Show results & scripts' : 'Show overview & scripts' : 'Show test plan'}</button>
      <div className="ltd-workbench" data-plan-first={planFirst}>
      <aside className="ltd-plan" aria-label="Test plan configuration">
      <div className="ltd-plan-heading"><span>Workload presets</span><span>01</span></div>
      <div className="ltd-presets" role="group" aria-label="Load test presets">
        {LOAD_PRESETS.map((item) => (
          <button key={item.id} type="button" className="ltd-preset" disabled={loading} aria-pressed={preset?.id === item.id} title={item.description} onClick={() => applyPreset(item)}>{item.name}</button>
        ))}
      </div>
      {preset && <p className="ltd-hint">{preset.description}</p>}
      <div className="ltd-plan-heading"><span>Custom load</span><span>02</span></div>
      <div className="ltd-modes" role="group" aria-label="Test type">
        {([['load', 'Virtual users', Users], ['rate', 'Arrival rate', Gauge], ['burst', 'Parallel burst', Zap], ['gap', 'Paced requests', Timer]] as const).map(([id, label, Icon]) => (
          <button key={id} type="button" className="ltd-mode" disabled={loading} aria-pressed={!preset && mode === id} onClick={() => manual(setMode)(id)}><Icon size={16} />{label}</button>
        ))}
      </div>
      {!preset && <p className="ltd-hint">{MODE_HINT[mode]}</p>}

      <div className="ltd-config">
        {!preset && <>
        {mode === 'burst' && numberField('At once', burst, setBurst, 1, MAX_PROBE)}
        {mode === 'gap' && <>{numberField('Requests', gapRequests, setGapRequests, 2, 50)}{numberField('Gap (ms)', gapMs, setGapMs, 0, 60000)}</>}
        {mode === 'load' && <>
          {numberField('Virtual users', concurrency, setConcurrency, 1, MAX_VUS)}
          <div className="ltd-field">
            <span className="ltd-label">{useDuration ? 'Duration (s)' : 'Requests'} <button type="button" className="ltd-link" disabled={loading} onClick={() => manual(setUseDuration)(!useDuration)}>{useDuration ? '→ count' : '→ time'}</button></span>
            <input type="number" className="ltd-input" min={1} disabled={loading} value={useDuration ? durationS : totalReqs} onChange={(e) => manual(useDuration ? setDurationS : setTotalReqs)(Number(e.target.value))} />
          </div>
          {useDuration && numberField('Ramp-up (s)', rampUpS, setRampUpS, 0)}
          
        </>}
        {mode === 'rate' && <>
          {numberField('Requests/s', rps, setRps, 0.1, MAX_RPS)}
          {numberField('Duration (s)', durationS, setDurationS)}
          {numberField('Ramp-up (s)', rampUpS, setRampUpS, 0)}
          {numberField('Max VUs', maxVUs, setMaxVUs, 1, MAX_VUS)}
        </>}
        </>}
        <details className="ltd-advanced">
          <summary className="ltd-advanced-summary">Advanced options (Warmup, Think, Timeout)</summary>
          <div className="ltd-advanced-grid">
            {!preset && mode === 'load' && !(useDuration && rampUpS > 0) && numberField('Warmup', warmupReqs, setWarmupReqs, 0)}
            {!preset && mode === 'load' && numberField('Think (ms)', thinkTimeMs, setThinkTimeMs, 0)}
            {numberField('Timeout (ms)', timeoutMs, setTimeoutMs, 100)}
          </div>
        </details>
        <label className="ltd-check ltd-gate-toggle"><input type="checkbox" disabled={loading} checked={gatesEnabled} onChange={(event) => setGatesEnabled(event.target.checked)} /> Evaluate SLO thresholds</label>
        {gatesEnabled && <>
          {numberField('p95 ≤ ms (0 off)', maxP95Ms, setMaxP95Ms, 0)}
          {numberField('Errors ≤ %', maxErrorPct, setMaxErrorPct, 0, 100)}
          {numberField('Min req/s (0 off)', minRps, setMinRps, 0)}
          <label className="ltd-check"><input type="checkbox" disabled={loading} checked={abortOnFail} onChange={(event) => setAbortOnFail(event.target.checked)} /> Stop as soon as p95 or errors break (last 10 s)</label>
        </>}

      </div>
      {configProblem && <p className="ltd-note" data-tone="error" role="status">{configProblem}</p>}
      {cpu.session && <label className="ltd-check"><input type="checkbox" disabled={loading} checked={cpu.enabled} onChange={e => cpu.toggle(e.target.checked)} /> Profile CPU · {cpu.session.service} (Go pprof, 5 s)</label>}
      {!configProblem && <div className="ltd-plan-summary" aria-live="polite"><strong>Planned workload{preset ? ` · ${preset.name}` : ''}</strong><p>{preset ? workloadSummary(preset.workload) : mode === 'burst' ? `${burst} requests start in parallel.` : mode === 'gap' ? `${gapRequests} requests, starting ${gapMs} ms apart.` : mode === 'rate' ? `${rps} requests/s for ${durationS} s, with a pool of up to ${maxVUs} users.${rampUpS ? ` Plus ${rampUpS} s of unmeasured ramp-up.` : ''}` : useDuration ? `${concurrency} users for ${durationS} s.${rampUpS ? ` Plus ${rampUpS} s of unmeasured ramp-up.` : ` ${warmupReqs} initial requests excluded from metrics.`}` : `${totalReqs} total requests across ${concurrency} users. ${Math.min(warmupReqs, Math.max(0, totalReqs - 1))} warm-up requests excluded; ${totalReqs - Math.min(warmupReqs, Math.max(0, totalReqs - 1))} measured.`}</p></div>}
      {onRequestChange && <HeaderManager request={request} disabled={loading} onChange={onRequestChange} />}
      </aside>

      <div ref={resultsPane} className="ltd-body">
        <div className="ltd-viewbar ltd-viewbar-sticky">
          <button type="button" aria-pressed={!showScripts} onClick={() => setShowScripts(false)}>{loading ? 'Live results' : result ? 'Results' : 'Overview'}</button>
          <button type="button" aria-pressed={showScripts} onClick={() => setShowScripts(true)}>Scripts · {scriptCount}</button>
          {setupScript && <span className="ltd-viewbar-status">{setupResult ? setupResult.passed ? 'Setup passed' : 'Setup failed' : runSetup ? 'Setup enabled' : 'Setup off'}</span>}
          {result && !showScripts && (
            <div className="ltd-viewbar-actions">
              <button type="button" className="ltd-btn" onClick={() => { setBaseline(result); setComparison(null) }} title="Save this run as baseline to compare future runs">Use as baseline</button>
              <div className="ltd-export-menu">
                <button type="button" className="ltd-btn" aria-haspopup="menu" aria-expanded={exportMenuOpen} onClick={() => setExportMenuOpen((open) => !open)}><Download size={12} /> Export</button>
                {exportMenuOpen && (
                  <div role="menu" className="ltd-export-popover">
                    <button type="button" role="menuitem" onClick={() => { setExportMenuOpen(false); void exportReport('json') }}><FileJson size={12} /> JSON</button>
                    <button type="button" role="menuitem" onClick={() => { setExportMenuOpen(false); void exportReport('html') }}><Download size={12} /> HTML report</button>
                    <button type="button" role="menuitem" onClick={() => { setExportMenuOpen(false); void exportReport('md') }}><Download size={12} /> Markdown</button>
                    <button type="button" role="menuitem" onClick={() => { setExportMenuOpen(false); void exportReport('junit') }}><Download size={12} /> JUnit XML</button>
                    <button type="button" role="menuitem" onClick={() => { setExportMenuOpen(false); void exportReport('csv') }}><Download size={12} /> CSV steps</button>
                    <button type="button" role="menuitem" onClick={() => { setExportMenuOpen(false); void exportReport('samples') }}><Download size={12} /> CSV requests</button>
                  </div>
                )}
              </div>
            </div>
          )}
        </div>
        {unresolved && !loading && !result && !error && <div className="ltd-note" data-tone="warn">Missing <b>{unresolved}</b>. {setupScript && runSetup ? 'The pre-request script must set this variable before the test starts.' : 'Set the variable in the active environment.'}</div>}
        {error && <div className="ltd-note" data-tone="error" role="alert">{error}</div>}
        {!result && !loading && !showScripts && (
          <div className="ltd-brief">
            <h2>{request.name || 'Request overview'}</h2>
            <p>{configProblem || (probe ? mode === 'burst' ? `${burst} simultaneous requests` : `${gapRequests} requests · ${gapMs} ms apart` : workloadSummary(workload))}</p>
            <div>
              <span>Timeout<strong>{timeoutMs} ms</strong></span>
              <span>p95 target<strong>{gatesEnabled && maxP95Ms ? `≤ ${maxP95Ms} ms` : 'Off'}</strong></span>
              <span>Error budget<strong>{gatesEnabled ? `${maxErrorPct}%` : 'Off'}</strong></span>
              <span>Min throughput<strong>{gatesEnabled && minRps ? `${minRps} req/s` : 'Off'}</strong></span>
            </div>
          </div>
        )}
        {(showScripts || (!result && !loading && scriptCount > 0)) && <LoadRequestScripts
          key={request.id} scripts={request.scripts} enabled={runSetup} disabled={loading} onToggle={setRunSetup} setup={setupResult} editing={scriptEditing} />}
        {!showScripts && <>
        {loading && <LiveProgress progress={progress} timeline={liveTimeline} />}

        {result && (
          <>
            {cpu.evidence && <ProfileEvidence evidence={cpu.evidence} elapsed={result.totalTimeMs} onClose={onClose} />}
            {(resultGated || Boolean(result.gateFailures?.length)) && <div className="ltd-verdict" data-failed={Boolean(result.gateFailures?.length) || !result.totalRequests}><strong>{result.gateFailures?.length ? 'SLO thresholds failed' : result.totalRequests ? 'SLO thresholds passed' : 'No measured requests'}</strong>{result.gateFailures?.map((failure) => <p key={failure}>{failure}</p>)}</div>}
            {(result.droppedIterations ?? 0) > 0 && <div className="ltd-note" data-tone="warn"><b>{result.droppedIterations}</b> requests were not sent: all {result.maxVUs} VUs were busy. The server could not keep up with the rate, or the VU pool is too small.</div>}
            {(result.schedulerLagP99Ms ?? 0) > 10 && <div className="ltd-note" data-tone="warn">Requests started up to {result.schedulerLagP99Ms?.toFixed(0)} ms late (p99): this machine is saturated, so the latencies include its own delay. Lower the rate or the VUs.</div>}
            {result.abortReason
              ? <div className="ltd-note" data-tone="error">Stopped by a threshold: {result.abortReason}. These are the results up to the stop.</div>
              : result.aborted && <div className="ltd-note" data-tone="warn">Stopped before the end. Requests cancelled in flight are excluded from the recorded results and are not counted as API failures.</div>}
            {result.manifest?.saturated && <div className="ltd-note" data-tone="warn">This machine was saturated during the run: treat these latencies as unreliable.</div>}
            {result.failed > 0 && result.successful === 0 && firstError && <div className="ltd-note" data-tone="error">Every request failed: {firstError}</div>}
            {!!result.warmupSkipped && <p className="ltd-hint">{result.warmupSkipped} warm-up requests excluded from measurements.</p>}
            {(() => {
              const measured = result.successful + result.failed
              const errorPct = measured > 0 ? (result.failed / measured) * 100 : 0
              const rpsVal = result.totalTimeMs > 0 ? (measured / (result.totalTimeMs / 1000)) : 0
              const sloFailed = Boolean(result.gateFailures?.length)
              const sloLabel = !resultGated && !sloFailed ? 'Off' : sloFailed ? 'Failed' : measured > 0 ? 'Passed' : 'No data'
              return (
                <div className="ltd-kpi-primary" aria-label="Key performance indicators">
                  <div className="ltd-kpi-card">
                    <span className="ltd-kpi-label">Throughput</span>
                    <strong className="ltd-kpi-value">{rpsVal.toFixed(rpsVal >= 100 ? 0 : 1)} <small>req/s</small></strong>
                  </div>
                  <div className="ltd-kpi-card">
                    <span className="ltd-kpi-label">p95 latency</span>
                    <strong className="ltd-kpi-value">{formatLatency(result.p95Ms)}</strong>
                  </div>
                  <div className="ltd-kpi-card" data-tone={errorPct > 0 ? 'bad' : 'good'}>
                    <span className="ltd-kpi-label">Error rate</span>
                    <strong className="ltd-kpi-value">{errorPct.toFixed(errorPct > 0 && errorPct < 0.1 ? 2 : 1)}%</strong>
                  </div>
                  <div className="ltd-kpi-card" data-tone={sloLabel === 'Failed' ? 'bad' : sloLabel === 'Passed' ? 'good' : undefined}>
                    <span className="ltd-kpi-label">SLO status</span>
                    <strong className="ltd-kpi-value">{sloLabel}</strong>
                  </div>
                </div>
              )
            })()}
            <div className="ltd-stats ltd-completed ltd-stats-secondary">
              {[
                { label: 'Measured', value: String(result.successful + result.failed), bad: false },
                { label: 'Success', value: String(result.successful), bad: false },
                { label: 'Failed', value: String(result.failed), bad: result.failed > 0 },
                { label: 'p95 latency', value: `${formatLatency(result.p95Ms)}`, bad: false },
                { label: 'Avg', value: `${formatLatency(result.avgMs)}`, bad: false },
                { label: 'Min', value: `${formatLatency(result.minMs)}`, bad: false },
                { label: 'Max', value: `${formatLatency(result.maxMs)}`, bad: false },
                ...(probe ? [] : [
                  { label: 'Peak VUs', value: String(result.maxVUs ?? 0), bad: false },
                  ...(executor === 'arrival-rate' ? [{ label: 'Dropped', value: String(result.droppedIterations ?? 0), bad: (result.droppedIterations ?? 0) > 0 }] : []),
                  { label: 'Throughput', value: `${result.throughput.toFixed(1)}/s`, bad: false },
                  { label: 'Error %', value: `${result.errorRate.toFixed(1)}%`, bad: result.errorRate > 1 },
                ]),
              ].map(({ label, value, bad }) => (
                <div key={label} className="ltd-stat">
                  <div className="ltd-stat-value" data-bad={bad}>{value}</div>
                  <div className="ltd-stat-label">{label}</div>
                </div>
              ))}
            </div>

            {result.timeline && result.timeline.length > 0 && (probe || result.timeline.length <= 60) && (
              <div className="ltd-section">
                <div className="ltd-section-head">Waterfall</div>
                <Waterfall timeline={result.timeline} />
              </div>
            )}

            {!probe && result.throughputTimeline && result.throughputTimeline.length > 0 && (
              <div className="ltd-section">
                <div className="ltd-section-head">Throughput req/s</div>
                <ThroughputChart timeline={result.throughputTimeline} canvasRef={canvasRef} />
              </div>
            )}

            {!probe && (
              <div className="ltd-section">
                <div className="ltd-section-head">Latency percentiles</div>
                {([['p50', result.p50Ms], ['p75', result.p75Ms], ['p90', result.p90Ms], ['p95', result.p95Ms], ['p99', result.p99Ms], ['p99.9', result.p999Ms]] as const).map(([label, value]) => (
                  <PercentileRow key={label} label={label} value={value} max={maxP} />
                ))}
              </div>
            )}

            {result.errorGroups && result.errorGroups.length > 0 && (
              <div className="ltd-section">
                <div className="ltd-section-head">Errors</div>
                {result.errorGroups.map((g) => (
                  <div key={`${g.code}:${g.message}`} className="ltd-error-row">
                    <b>{g.code}</b><span title={g.message}>{g.message}</span><span>×{g.count}</span>
                  </div>
                ))}
              </div>
            )}

            <div className="ltd-section">
              <div className="ltd-section-head">Status codes</div>
              <div className="ltd-codes">
                {Object.keys(result.statusCodes ?? {}).length === 0 && <span style={{ color: 'var(--color-text-4)' }}>none (no response received)</span>}
                {Object.entries(result.statusCodes ?? {}).sort(([a], [b]) => a.localeCompare(b)).map(([code, count]) => (
                  <span key={code}><b style={{ color: Number(code) < 400 ? 'var(--color-success)' : 'var(--color-error)' }}>{code}</b> <span style={{ color: 'var(--color-text-4)' }}>×{count}</span></span>
                ))}
              </div>
            </div>

            <LoadTestInspector key={result.startedAt ?? result.totalRequests} result={result} />

            <div className="ltd-section ltd-row">
              <span className="ltd-label">Export</span>
              <button type="button" className="ltd-btn" onClick={() => void exportReport('json')}><FileJson size={12} /> JSON</button>
              <button type="button" className="ltd-btn" onClick={() => void exportReport('html')}><Download size={12} /> HTML</button>
              <button type="button" className="ltd-btn" onClick={() => void exportReport('md')}><Download size={12} /> Markdown</button>
              <button type="button" className="ltd-btn" onClick={() => void exportReport('junit')}><Download size={12} /> JUnit</button>
              <button type="button" className="ltd-btn" onClick={() => void exportReport('csv')}><Download size={12} /> CSV steps</button>
              <button type="button" className="ltd-btn" onClick={() => void exportReport('samples')}><Download size={12} /> CSV requests</button>
              <button type="button" className="ltd-btn" onClick={() => { setBaseline(result); setComparison(null) }}>Use as baseline</button>
              {result.warmupSkipped ? <span className="ltd-label">{result.warmupSkipped} warmup excluded</span> : null}
            </div>

            {result.manifest && (
              <p className="ltd-hint" title={result.manifest.scenarioHash}>
                Run conditions: seed {result.manifest.seed} · scenario {result.manifest.scenarioHash.slice(0, 12)} · adOmnia {runVersion(result.manifest.appVersion)} · {result.manifest.os}/{result.manifest.arch}, {result.manifest.cpus} CPU
              </p>
            )}

            {baseline && (
              <div className="ltd-section">
                <div className="ltd-section-head">Baseline</div>
                <div className="ltd-row">
                  <span style={{ fontSize: 12 }}>{baseline.totalRequests} requests · p95 {formatLatency(baseline.p95Ms)} · {baseline.startedAt ? new Date(baseline.startedAt).toLocaleString() : ''}</span>
                  <button type="button" className="ltd-btn" disabled={baseline === result} onClick={() => void compareWithBaseline()}>Compare current</button>
                </div>
                {comparison && <ComparisonView comparison={comparison} />}
              </div>
            )}
          </>
        )}

        {notice && <div className="ltd-note">{notice}</div>}

        <details className="ltd-section ltd-details">
          <summary className="ltd-section-head">Scenarios ({scenarios.length + files.length})</summary>
          {scenarios.length === 0 && files.length === 0 && (
            <div className="ltd-scenarios-empty">
              <span>No saved scenarios yet. Save this test plan to reuse it or commit it for CI.</span>
              <button type="button" className="ltd-btn" onClick={() => { if (!scenarioName.trim()) setScenarioName((request.name || 'load-test').toLowerCase().replace(/[^a-z0-9-]+/g, '-')); scenarioInputRef.current?.focus() }}>+ New scenario</button>
            </div>
          )}
          <div className="ltd-row">
            <input ref={scenarioInputRef} className="ltd-text" aria-label="Scenario name" value={scenarioName} onChange={(e) => setScenarioName(e.target.value)} placeholder="Name this test plan" />
            <button type="button" className="ltd-btn" onClick={() => void saveScenario()} disabled={!scenarioName.trim()} title="Saved on this machine, listed below">Save preset</button>
            <button type="button" className="ltd-btn" onClick={() => void saveToWorkspace()} title="A .loadtest.json file to commit and run in CI">Save to workspace</button>
          </div>
          {scenarios.length > 0 && <div className="ltd-row" style={{ marginTop: 8 }}>{scenarios.map((name) => <button key={name} type="button" className="ltd-btn" disabled={loading} onClick={() => void loadScenario(name)}>{name}</button>)}</div>}
          <div className="ltd-row" style={{ marginTop: 8 }}>
            <span className="ltd-label" title={folder}>Workspace files {folder ? `· ${folder}` : ''}</span>
            <button type="button" className="ltd-icon" onClick={() => void chooseFolder()} aria-label="Choose the workspace folder"><FolderOpen size={12} /></button>
          </div>
          {files.map((entry) => (
            <div key={entry.path} className="ltd-saved">
              <div style={{ flex: 1, minWidth: 0 }} title={entry.error || entry.path}>
                <div style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{entry.name}</div>
                <div style={{ color: entry.error ? 'var(--color-error)' : 'var(--color-text-4)', fontFamily: 'var(--font-mono)' }}>{entry.error || entry.target}</div>
              </div>
              <button type="button" className="ltd-btn" disabled={loading || Boolean(entry.error)} onClick={() => void runFile(entry)}>Run</button>
            </div>
          ))}
        </details>

        <LoadTestHistory refreshKey={historyKey} targetLabel={targetLabel} disabled={loading} onOpen={(saved) => { showResults(); setResult(saved); setResultGated(Boolean(saved.gateFailures)); setComparison(null) }} />
        </>}
      </div>
      </div>
    </div>
  )
}

/** JMeter's HTTP Header Manager: the headers of this lab's copy of the request. */
function HeaderManager({ request, disabled, onChange }: { request: RequestItem; disabled: boolean; onChange: (request: RequestItem) => void }) {
  const rows = request.headers
  const update = (index: number, patch: Partial<RequestItem['headers'][number]>) => onChange({ ...request, headers: rows.map((row, i) => (i === index ? { ...row, ...patch } : row)) })
  return (
    <div className="ltd-headers">
      <div className="ltd-plan-heading"><span>HTTP Header Manager</span><span>03</span></div>
      <p className="ltd-hint">Only for this test: the saved request is not changed. Use {'{{variables}}'} for tokens.</p>
      {rows.map((row, index) => (
        <div key={row.id} className="ltd-header-row">
          <input type="checkbox" aria-label="Send this header" disabled={disabled} checked={row.enabled} onChange={(event) => update(index, { enabled: event.target.checked })} />
          <input className="ltd-text" aria-label="Header name" placeholder="Name" title={row.key} disabled={disabled} value={row.key} onChange={(event) => update(index, { key: event.target.value })} />
          <input className="ltd-text" aria-label="Header value" placeholder="Value" title={row.value} disabled={disabled} value={row.value} onChange={(event) => update(index, { value: event.target.value })} />
          <button type="button" className="ltd-icon" aria-label="Remove header" disabled={disabled} onClick={() => onChange({ ...request, headers: rows.filter((_, i) => i !== index) })}><Trash2 size={12} /></button>
        </div>
      ))}
      <button type="button" className="ltd-btn" disabled={disabled} onClick={() => onChange({ ...request, headers: [...rows, blankKVRow()] })}><Plus size={12} /> Add header</button>
    </div>
  )
}

function LiveProgress({ progress, timeline }: { progress: LoadTestProgress | null; timeline: ThroughputBucket[] }) {
  const liveCanvasRef = useRef<HTMLCanvasElement>(null)
  if (!progress) return <div className="ltd-empty">Starting…</div>
  const cells = [
    ['Elapsed', `${progress.elapsedS.toFixed(0)}s`],
    ['VUs', String(progress.vus)],
    ['Sent', String(progress.sent)],
    ['req/s', progress.rps.toFixed(0)],
    ['p95 (1s)', `${formatLatency(progress.p95Ms)}`],
    ['Errors', `${progress.errorRate.toFixed(1)}%`],
    ...(progress.dropped ? [['Dropped', String(progress.dropped)] as const] : []),
  ]
  return (
    <div className="ltd-section" aria-live="polite">
      <div className="ltd-section-head">{progress.measuring ? 'Running' : 'Warming up (not measured)'}</div>
      <div className="ltd-stats">
        {cells.map(([label, value]) => (
          <div key={label} className="ltd-stat">
            <div className="ltd-stat-value" data-bad={(label === 'Errors' && progress.errorRate > 1) || label === 'Dropped'}>{value}</div>
            <div className="ltd-stat-label">{label}</div>
          </div>
        ))}
      </div>
      {timeline.length > 1 && <div className="ltd-section"><div className="ltd-section-head">Live throughput · req/s</div><ThroughputChart timeline={timeline} canvasRef={liveCanvasRef} /></div>}
    </div>
  )
}

function triggerDownload(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url; a.download = filename; a.click()
  URL.revokeObjectURL(url)
}
