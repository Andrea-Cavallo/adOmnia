import { useEffect, useRef, useState } from 'react'
import { AlertTriangle, CheckCircle2, CircleX, FileCode, FileJson, FileSpreadsheet, Gauge, GitCompare, Info, Loader2, Square, X } from 'lucide-react'
import { cn } from '@/lib/utils'
import type { FlowGraphDefinition } from '@/lib/flowStorage'
import {
  DEFAULT_STRESS_CONFIG, MAX_STRESS_VUS, STRESS_PRESETS, runFlowStress, validateStressConfig,
  type FlowStressConfig, type StressProgress, type StressRun,
} from '@/lib/flowStress'
import {
  baselineStep, deltaPct, parseStressJson, stressCsv, stressFileName, stressHtml, stressJson, stressJUnit, stressPlanFileName, stressPlanJson, utf8ToBase64,
  type StressBaseline,
} from '@/lib/flowStressExport'
import { analyzeStressRun } from '@/lib/flowStressAnalysis'
import { saveBase64File } from '@/lib/fileUtils'
import { FlowStressCharts } from '@/components/flows/FlowStressCharts'
import { FlowStressAdvancedConfig } from '@/components/flows/FlowStressAdvancedConfig'
import { parseStressDataset, type StressDataset } from '@/lib/flowStressDataset'
import { loadStressHistory, saveStressHistory, type StressHistoryEntry } from '@/lib/flowStressHistory'
import { safeSetItem } from '@/lib/safeLocalStorage'
import { LoadTestInspector } from '@/components/loadtest/LoadTestInspector'
import { LoadTestHistory } from '@/components/loadtest/LoadTestHistory'
import { importRun, planScenarioFile, rememberScenarioFolder, saveScenarioFile, scenarioFolder, type LoadTestPlan } from '@/lib/loadtest-api'
import { fromStressStats, toStressSamples, toStressStats } from '@/lib/flowStressResult'
import { pickFolder } from '@/lib/fileDialogs'
import '@/components/loadtest/loadTestDrawer.css'
import './flowStressPanel.css'
import { readTextFileCapped } from '../../lib/fileUtils'

interface FlowStressPanelProps {
  graph: FlowGraphDefinition
  flowName: string
  /** Why a run cannot start right now (invalid flow, normal run active) */
  blockedReason?: string
  getInitialVars: () => Record<string, string>
  onRunningChange: (running: boolean) => void
}

const fieldClass = 'h-8 w-full rounded-lg border border-border-2 bg-surface-0 px-2.5 font-mono text-xs text-text-1 outline-none transition-colors focus:border-accent disabled:opacity-50'
const exportButton = 'inline-flex h-7 items-center gap-1.5 rounded-lg border border-border-2 bg-surface-0 px-2.5 text-[11px] text-text-2 transition-colors hover:border-accent/50 hover:text-text-1 focus-visible:ring-2 focus-visible:ring-accent'

function NumberField({ label, value, min, max, step = 1, disabled, onChange }: {
  label: string
  value: number
  min: number
  max: number
  step?: number
  disabled: boolean
  onChange: (value: number) => void
}) {
  return (
    <label className="min-w-0 space-y-1">
      <span className="block truncate text-[10px] font-bold uppercase tracking-[0.12em] text-text-4">{label}</span>
      <input
        type="number" min={min} max={max} step={step} disabled={disabled}
        value={Number.isFinite(value) ? value : ''}
        onChange={(event) => onChange(event.target.value === '' ? Number.NaN : Number(event.target.value))}
        className={fieldClass}
      />
    </label>
  )
}

function Kpi({ label, value, tone }: { label: string; value: string; tone?: 'error' | 'success' }) {
  return (
    <div className="min-w-0 rounded-lg border border-border-1 bg-surface-0 px-2.5 py-1.5">
      <div className="truncate text-[10px] text-text-4">{label}</div>
      <div className={cn('truncate font-mono text-[13px] text-text-1', tone === 'error' && 'text-error', tone === 'success' && 'text-success')}>{value}</div>
    </div>
  )
}

function DeltaCell({ current, base }: { current: number; base?: number }) {
  const delta = base === undefined ? undefined : deltaPct(current, base)
  // ponytail: ±10% is treated as noise; make the band configurable if it misleads.
  const tone = delta === undefined ? 'text-text-4' : delta > 10 ? 'text-error' : delta < -10 ? 'text-success' : 'text-text-3'
  return (
    <td className={cn('px-2.5 py-1.5 text-right', tone)} title={base === undefined ? 'Step not in baseline' : `Baseline p95 ${base} ms`}>
      {delta === undefined ? '—' : `${delta > 0 ? '+' : ''}${delta}%`}
    </td>
  )
}

const formatSeconds = (ms: number) => `${(ms / 1000).toFixed(1)}s`
const formatStamp = (iso: string) => iso.slice(0, 19).replace('T', ' ')
const formatBytes = (bytes: number) => bytes >= 1_000_000 ? `${(bytes / 1_000_000).toFixed(1)} MB/s` : bytes >= 1_000 ? `${(bytes / 1_000).toFixed(1)} kB/s` : `${bytes} B/s`

export function FlowStressPanel({ graph, flowName, blockedReason, getInitialVars, onRunningChange }: FlowStressPanelProps) {
  const configKey = `adomnia.flow-stress.config.${encodeURIComponent(flowName.trim().toLowerCase())}`
  const [config, setConfig] = useState<FlowStressConfig>(() => {
    try { return { ...DEFAULT_STRESS_CONFIG, ...JSON.parse(localStorage.getItem(configKey) || '{}') } } catch { return DEFAULT_STRESS_CONFIG }
  })
  const [progress, setProgress] = useState<StressProgress | null>(null)
  const [run, setRun] = useState<StressRun | null>(null)
  const [running, setRunning] = useState(false)
  const [notice, setNotice] = useState<{ text: string; ok: boolean } | null>(null)
  const abortRef = useRef<AbortController | null>(null)
  const [baseline, setBaseline] = useState<StressBaseline | null>(null)
  const baselineInputRef = useRef<HTMLInputElement>(null)
  const datasetInputRef = useRef<HTMLInputElement>(null)
  const [dataset, setDataset] = useState<StressDataset | null>(null)
  const [history, setHistory] = useState<StressHistoryEntry[]>(() => loadStressHistory(flowName))
  const [historyKey, setHistoryKey] = useState(0)
  const [resultView, setResultView] = useState<'overview' | 'samples'>('overview')

  useEffect(() => () => abortRef.current?.abort(), [])
  useEffect(() => {
    try { setConfig({ ...DEFAULT_STRESS_CONFIG, ...JSON.parse(localStorage.getItem(configKey) || '{}') }) } catch { setConfig(DEFAULT_STRESS_CONFIG) }
    setDataset(null)
  }, [configKey])
  useEffect(() => { safeSetItem(configKey, JSON.stringify(config)) }, [config, configKey])
  useEffect(() => { setHistory(loadStressHistory(flowName)) }, [flowName])
  // The runs kept in localStorage before the engine had a history move there once (the old key stays).
  useEffect(() => {
    const marker = `adomnia.flow-stress.migrated.${encodeURIComponent(flowName.trim().toLowerCase())}`
    if (!flowName.trim() || localStorage.getItem(marker)) return
    const entries = loadStressHistory(flowName)
    void Promise.all(entries.map((entry) => importRun(fromStressStats(flowName, entry.startedAt, entry.status === 'stopped', entry.stats))))
      .then(() => { safeSetItem(marker, '1'); setHistoryKey((n) => n + 1) }, () => { /* retried next time the dock opens */ })
  }, [flowName])

  const configErrors = validateStressConfig(config)
  const problem = configErrors[0] ?? blockedReason
  const patch = (next: Partial<FlowStressConfig>) => setConfig((current) => ({ ...current, scenario: next.scenario ?? 'custom', ...next }))

  const start = async () => {
    if (running || problem) return
    const controller = new AbortController()
    abortRef.current = controller
    setRunning(true)
    onRunningChange(true)
    setRun(null)
    setProgress(null)
    setNotice(null)
    try {
      const nextRun = await runFlowStress(graph, config, { initialVars: getInitialVars(), flowName, signal: controller.signal, onProgress: setProgress, dataset: dataset ?? undefined })
      setRun(nextRun)
      if (nextRun.stats.totalRequests > 0) setHistory(saveStressHistory(flowName, nextRun))
      setHistoryKey((n) => n + 1)
    } catch (error) {
      setNotice({ text: error instanceof Error ? error.message : String(error), ok: false })
    } finally {
      abortRef.current = null
      setRunning(false)
      onRunningChange(false)
    }
  }

  const exportRun = async (ext: 'csv' | 'json' | 'html' | 'xml') => {
    if (!run) return
    const text = ext === 'csv' ? stressCsv(run.samples) : ext === 'json' ? stressJson(run, flowName) : ext === 'xml' ? stressJUnit(run, flowName) : stressHtml(run, flowName)
    try {
      const path = await saveBase64File(stressFileName(flowName, run.startedAt, ext), utf8ToBase64(text))
      setNotice({ text: path ? `Saved ${path}` : 'Export cancelled.', ok: true })
    } catch (error) {
      setNotice({ text: error instanceof Error ? error.message : 'Export failed', ok: false })
    }
  }

  const loadDataset = async (file: File) => {
    try {
      const next = parseStressDataset(await readTextFileCapped(file), file.name)
      setDataset(next)
      setNotice({ text: `Loaded ${next.rows.length} dataset rows with ${next.columns.length} variables.`, ok: true })
    } catch (error) { setNotice({ text: error instanceof Error ? error.message : 'Could not read the dataset.', ok: false }) }
  }

  const saveToWorkspace = async () => {
    let folder = scenarioFolder()
    if (!folder) {
      folder = await pickFolder('Workspace folder for load test scenarios (.adomnia/loadtests)')
      if (!folder) return
      rememberScenarioFolder(folder)
    }
    try {
      const plan = JSON.parse(stressPlanJson(graph, config, flowName)) as LoadTestPlan
      const path = await saveScenarioFile(folder, await planScenarioFile(plan))
      setNotice({ text: `Saved ${path}. Commit it; CI: adomnia stress "${path}" --reporter junit`, ok: true })
    } catch (error) { setNotice({ text: error instanceof Error ? error.message : 'Could not save the scenario file', ok: false }) }
  }

  const exportPlan = async () => {
    try {
      const path = await saveBase64File(stressPlanFileName(flowName), utf8ToBase64(stressPlanJson(graph, config, flowName)))
      setNotice({ text: path ? `Saved CI plan ${path}. Run: adomnia stress <plan> --reporter junit` : 'Export cancelled.', ok: true })
    } catch (error) { setNotice({ text: error instanceof Error ? error.message : 'Plan export failed', ok: false }) }
  }

  const loadBaseline = async (file: File) => {
    try {
      const next = parseStressJson(await readTextFileCapped(file))
      setBaseline(next)
      setNotice({ text: `Comparing with the baseline from ${formatStamp(next.startedAt)}.`, ok: true })
    } catch (error) {
      setNotice({ text: error instanceof Error ? error.message : 'Could not read the baseline.', ok: false })
    }
  }

  const stats = run?.stats ?? progress?.stats
  const elapsedMs = run ? run.stats.elapsedMs : progress?.elapsedMs ?? 0
  const done = run ? run.stats.iterationsOk + run.stats.iterationsFailed : progress?.iterationsDone ?? 0
  const pct = config.mode === 'iterations'
    ? Math.min(100, (done / Math.max(1, config.iterations)) * 100)
    : Math.min(100, (elapsedMs / Math.max(1, config.durationS * 1000)) * 100)
  const errorPct = stats?.totalRequests ? Math.round((stats.totalErrors / stats.totalRequests) * 1000) / 10 : 0
  const truncated = run?.truncated ?? progress?.truncated ?? false
  const rpsDelta = baseline && stats ? deltaPct(stats.rps, baseline.stats.rps) : undefined
  const assessment = stats ? analyzeStressRun(stats, config, baseline?.stats) : null

  return (
    <div className="stress-lab">
      <header className="stress-lab-header">
        <div className="stress-lab-mark"><Gauge size={24} strokeWidth={1.6} /></div>
        <div><h2>Performance lab</h2><p>Multi-step scenarios · {flowName || 'Untitled flow'}</p></div>
        <span className="stress-lab-state" data-running={running}>{running ? 'Test in progress' : run ? run.status === 'stopped' ? 'Stopped' : 'Run complete' : 'Ready to configure'}</span>
      </header>
      <div className="stress-lab-workspace">
      <section aria-label="Stress test configuration" className="stress-lab-config flex shrink-0 flex-col gap-2.5 border-b border-border-1 p-3 lg:w-[292px] lg:overflow-y-auto lg:border-b-0 lg:border-r">
        <div className="stress-lab-section-label">Workload configuration</div>
        <div>
          <div className="mb-1 text-[10px] font-bold uppercase tracking-[0.12em] text-text-4">Scenario</div>
          <div className="grid grid-cols-2 gap-1.5">
            {STRESS_PRESETS.map((preset) => (
              <button key={preset.id} type="button" disabled={running} title={preset.description} onClick={() => patch({ ...preset.config, scenario: preset.id })} className={cn('rounded-lg border px-2 py-1.5 text-left transition-colors disabled:opacity-50', config.scenario === preset.id ? 'border-accent/60 bg-accent/10 text-accent' : 'border-border-1 bg-surface-0 text-text-3 hover:border-border-3 hover:text-text-1')}>
                <span className="block text-[11px] font-semibold">{preset.label}</span>
                <span className="block truncate text-[9px] opacity-75">{preset.description}</span>
              </button>
            ))}
          </div>
        </div>
        {config.mode !== 'stages' && <div className="grid grid-cols-2 gap-2">
          <NumberField label={config.mode === 'rate' ? `VU pool (max ${MAX_STRESS_VUS})` : `Users (max ${MAX_STRESS_VUS})`} value={config.vus} min={1} max={MAX_STRESS_VUS} disabled={running} onChange={(vus) => patch({ vus })} />
          <NumberField label="Ramp-up (s)" value={config.rampUpS} min={0} max={600} disabled={running} onChange={(rampUpS) => patch({ rampUpS })} />
        </div>}
        <div className="border-t border-border-1 pt-2.5">
          <div className="mb-1.5 text-[10px] font-bold uppercase tracking-[0.12em] text-text-4">Release gates · p95/RPS 0 disables</div>
          <div className="grid grid-cols-3 gap-1.5">
            <NumberField label="p95 ≤ ms" value={config.maxP95Ms ?? 0} min={0} max={600000} disabled={running} onChange={(maxP95Ms) => patch({ maxP95Ms })} />
            <NumberField label="Errors ≤ %" value={config.maxErrorPct ?? 0} min={0} max={100} step={0.1} disabled={running} onChange={(maxErrorPct) => patch({ maxErrorPct })} />
            <NumberField label="RPS ≥" value={config.minRps ?? 0} min={0} max={1000000} step={0.1} disabled={running} onChange={(minRps) => patch({ minRps })} />
          </div>
        </div>
        <div className="grid grid-cols-4 gap-1 rounded-lg border border-border-2 bg-surface-0 p-0.5" role="radiogroup" aria-label="Workload model">
          {(['iterations', 'duration', 'stages', 'rate'] as const).map((mode) => (
            <button
              key={mode} role="radio" aria-checked={config.mode === mode} disabled={running}
              onClick={() => patch({ mode })}
              className={cn('h-7 rounded-md text-[11px] font-medium capitalize transition-colors disabled:opacity-50', config.mode === mode ? 'bg-accent/15 text-accent' : 'text-text-3 hover:text-text-1')}
            >
              {mode}
            </button>
          ))}
        </div>
        <div className="grid grid-cols-2 gap-2">
          {config.mode === 'iterations'
            ? <NumberField label="Total iterations" value={config.iterations} min={1} max={100000} disabled={running} onChange={(iterations) => patch({ iterations })} />
            : config.mode === 'duration' || config.mode === 'rate'
              ? <NumberField label="Duration (s)" value={config.durationS} min={1} max={86400} disabled={running} onChange={(durationS) => patch({ durationS })} />
              : <NumberField label="Peak users" value={Math.max(0, ...(config.stages ?? []).map((item) => item.targetVus))} min={0} max={MAX_STRESS_VUS} disabled={true} onChange={() => undefined} />}
          {config.mode === 'rate'
            ? <NumberField label="Flow runs / s" value={config.rps ?? 10} min={0.1} max={100000} step={0.1} disabled={running} onChange={(rps) => patch({ rps })} />
            : <NumberField label="Think time (ms)" value={config.thinkTimeMs} min={0} max={60000} step={50} disabled={running} onChange={(thinkTimeMs) => patch({ thinkTimeMs })} />}
        </div>
        {config.mode === 'rate' && <p className="text-[10.5px] leading-snug text-text-4">Open model: the flow starts at this rate whatever the API does. Runs the pool cannot start are reported as dropped, not queued.</p>}
        {config.mode !== 'stages' && <NumberField label="Exclude warm-up (s)" value={config.warmupS ?? 0} min={0} max={3600} disabled={running} onChange={(warmupS) => patch({ warmupS })} />}
        <div className="grid grid-cols-2 gap-2">
          <NumberField label="APDEX T (ms)" value={config.apdexTMs ?? 500} min={1} max={600000} disabled={running} onChange={(apdexTMs) => patch({ apdexTMs })} />
          <NumberField label="APDEX ≥" value={config.minApdex ?? 0} min={0} max={1} step={0.01} disabled={running} onChange={(minApdex) => patch({ minApdex })} />
        </div>
        <FlowStressAdvancedConfig config={config} running={running} dataset={dataset} onPatch={patch} onChooseDataset={() => datasetInputRef.current?.click()} onClearDataset={() => setDataset(null)} />
        <input ref={datasetInputRef} type="file" accept=".csv,text/csv" hidden onChange={(event) => { const file = event.target.files?.[0]; event.target.value = ''; if (file) void loadDataset(file) }} />
        {problem && !running && (
          <p className="flex items-start gap-1.5 text-[11px] text-warning"><AlertTriangle size={12} className="mt-0.5 shrink-0" />{problem}</p>
        )}
        <button type="button" onClick={() => void exportPlan()} disabled={running || configErrors.length > 0} className={`${exportButton} justify-center disabled:opacity-40`}><FileJson size={12} /> Export CI plan</button>
        <button type="button" onClick={() => void saveToWorkspace()} disabled={running || configErrors.length > 0} title="A .adomnia/loadtests file to commit and run with adomnia stress" className={`${exportButton} justify-center disabled:opacity-40`}><FileJson size={12} /> Save to workspace</button>
        <button
          onClick={() => running ? abortRef.current?.abort() : void start()}
          disabled={!running && Boolean(problem)}
          className={cn('mt-auto flex h-8 items-center justify-center gap-2 rounded-lg text-xs font-medium text-white transition-colors focus-visible:ring-2 focus-visible:ring-accent disabled:cursor-not-allowed disabled:opacity-45', running ? 'bg-error hover:bg-error/85' : 'bg-accent hover:bg-accent-hover')}
        >
          {running ? <Square size={11} fill="currentColor" /> : <Gauge size={13} />}
          {running ? 'Stop stress test' : 'Start stress test'}
        </button>
      </section>

      <section aria-label="Stress test results" className="stress-lab-results flex min-w-0 flex-1 flex-col gap-2.5 p-3 lg:overflow-y-auto">
        {stats && <div className="stress-lab-result-nav" role="group" aria-label="Result view"><button type="button" aria-pressed={resultView === 'overview'} onClick={() => setResultView('overview')}>Overview & analysis</button><button type="button" aria-pressed={resultView === 'samples'} onClick={() => setResultView('samples')}>Request inspector {run ? `(${run.samples.length})` : ''}</button><span>{stats.totalRequests.toLocaleString()} measured requests</span></div>}
        {!stats ? (
          <div className="stress-lab-empty grid flex-1 place-items-center px-4 py-6 text-center text-xs text-text-3">
            <div className="max-w-md space-y-1">
              <Gauge size={44} strokeWidth={1.1} className="mx-auto mb-6 text-accent" />
              <h3>Test the whole journey.</h3>
              <p>From the first request to the last assertion. Each virtual user runs the entire flow with isolated variables.</p>
              <div className="stress-lab-empty-features"><span>Smoke & spike presets</span><span>CSV datasets</span><span>SLO release gates</span><span>Baseline comparison</span></div>
              <p className="stress-lab-empty-help">Choose a scenario on the left, adjust your targets, then start the test.</p>
            </div>
          </div>
        ) : (
          <>
            <div className="flex items-center gap-2.5">
              {running && <Loader2 size={12} className="shrink-0 animate-spin text-accent" />}
              <div className="h-1.5 min-w-0 flex-1 overflow-hidden rounded-full bg-surface-3" role="progressbar" aria-valuenow={Math.round(pct)} aria-valuemin={0} aria-valuemax={100}>
                <div className={cn('h-full rounded-full transition-transform duration-300', run?.status === 'stopped' ? 'bg-warning' : 'bg-accent')} style={{ width: '100%', transform: `translateX(${pct - 100}%)` }} />
              </div>
              <span className="shrink-0 font-mono text-[11px] text-text-3">
                {config.mode === 'iterations' ? `${done}/${config.iterations}` : `${formatSeconds(elapsedMs)}/${config.durationS}s`}
                {run && ` · ${run.status}`}
              </span>
            </div>

            <div className="grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-4 2xl:grid-cols-7">
              <Kpi label="Requests" value={String(stats.totalRequests)} />
              <Kpi label="Throughput" value={`${stats.rps} req/s`} />
              <Kpi label="Overall p95 / p99" value={`${stats.overall.p95} / ${stats.overall.p99} ms`} tone={assessment?.checks.find((check) => check.id === 'p95' && !check.passed) ? 'error' : undefined} />
              <Kpi label="Errors" value={`${stats.totalErrors} · ${errorPct}%`} tone={stats.totalErrors ? 'error' : undefined} />
              <Kpi label="Iterations ok / failed" value={`${stats.iterationsOk} / ${stats.iterationsFailed}`} tone={stats.iterationsFailed ? 'error' : stats.iterationsOk ? 'success' : undefined} />
              <Kpi label="Data rate" value={formatBytes(stats.bytesPerSecond)} />
              <Kpi label="APDEX" value={`${stats.apdex.score} · T=${stats.apdex.thresholdMs}ms`} tone={assessment?.checks.find((check) => check.id === 'apdex' && !check.passed) ? 'error' : undefined} />
            </div>

            {assessment && (
              <div className={cn('rounded-xl border p-3', assessment.verdict === 'fail' ? 'border-error/35 bg-error/10' : assessment.verdict === 'pass' ? 'border-success/35 bg-success/10' : 'border-warning/35 bg-warning/10')}>
                <div className="flex items-center gap-2">
                  {assessment.verdict === 'fail' ? <CircleX size={15} className="text-error" /> : assessment.verdict === 'pass' ? <CheckCircle2 size={15} className="text-success" /> : <AlertTriangle size={15} className="text-warning" />}
                  <span className="text-xs font-bold uppercase tracking-[0.1em] text-text-1">{assessment.verdict === 'fail' ? 'SLO failed' : assessment.verdict === 'pass' ? 'SLO passed' : 'More evidence needed'}</span>
                  <span className="ml-auto font-mono text-[10px] text-text-3">{progress?.activeVus ?? 0}/{config.vus} active · {formatSeconds(elapsedMs)}</span>
                </div>
                {assessment.checks.length > 0 && <div className="mt-2 flex flex-wrap gap-1.5">{assessment.checks.map((check) => <span key={check.id} className={cn('rounded-md border px-2 py-1 font-mono text-[10px]', check.passed ? 'border-success/25 text-success' : 'border-error/25 text-error')}>{check.label}: {check.actual}{check.unit} / {check.target}{check.unit}</span>)}</div>}
              </div>
            )}

            {assessment && (
              <div className="grid gap-2 xl:grid-cols-2">
                {assessment.insights.slice(0, 4).map((insight) => (
                  <div key={insight.title} className="rounded-lg border border-border-1 bg-surface-0 p-2.5">
                    <div className="flex items-center gap-1.5 text-[11px] font-semibold text-text-1">{insight.severity === 'error' ? <CircleX size={12} className="text-error" /> : insight.severity === 'warn' ? <AlertTriangle size={12} className="text-warning" /> : <Info size={12} className="text-info" />}{insight.title}</div>
                    <p className="mt-1 text-[10px] leading-4 text-text-3">{insight.detail}</p>
                    <p className="mt-1 text-[10px] leading-4 text-text-2">Next: {insight.action}</p>
                  </div>
                ))}
              </div>
            )}

            {stats.errorGroups.length > 0 && (
              <div className="rounded-lg border border-error/25 bg-surface-0 p-2.5">
                <div className="mb-1.5 text-[10px] font-bold uppercase tracking-[0.12em] text-text-4">Top error fingerprints</div>
                <div className="space-y-1">{stats.errorGroups.slice(0, 5).map((group) => <div key={group.fingerprint} className="flex gap-2 font-mono text-[10px] text-text-3"><span className="shrink-0 text-error">×{group.count}</span><span className="min-w-0 flex-1 truncate" title={group.fingerprint}>{group.fingerprint}</span><span className="shrink-0 text-text-4">{group.steps.join(', ')} · {group.statuses.join('/')}</span></div>)}</div>
              </div>
            )}

            {resultView === 'overview' && <FlowStressCharts stats={stats} config={config} baseline={baseline} history={history} />}

            {resultView === 'samples' && (run ? <LoadTestInspector result={{ timelineTruncated: run.truncated, distribution: stats.distribution, timeline: run.samples.map((sample) => ({ timeMs: sample.t, startMs: Math.max(0, sample.t - sample.stepMs), latencyMs: sample.latencyMs ?? sample.stepMs, status: sample.httpStatus ?? 0, ok: sample.status === 'success', step: sample.step, vu: sample.vu, iteration: sample.iteration, bytes: sample.bytes, measured: sample.measured, error: sample.error })) }} /> : <p className="text-xs text-text-3">The request log becomes available when the run finishes. Live aggregate metrics continue updating above.</p>)}

            <div className="overflow-x-auto rounded-lg border border-border-1">
              <table className="w-full font-mono text-[11px]">
                <thead className="bg-surface-2 text-[10px] text-text-4">
                  <tr>
                    <th className="px-2.5 py-1.5 text-left font-semibold">Step</th>
                    {['Count', 'p50', 'p90', 'p95', 'p99', 'Max', 'Errors'].map((head) => <th key={head} className="px-2.5 py-1.5 text-right font-semibold">{head}</th>)}
                    {baseline && <th className="px-2.5 py-1.5 text-right font-semibold" title="p95 change versus the baseline">Δ p95</th>}
                  </tr>
                </thead>
                <tbody>
                  {stats.steps.map((step) => (
                    <tr key={step.nodeId} className="border-t border-border-1 text-text-2">
                      <td className="max-w-[220px] truncate px-2.5 py-1.5 text-left text-text-1" title={Object.entries(step.statuses).map(([code, n]) => `${code}×${n}`).join(' ')}>
                        {step.step}{step.step === stats.slowestStep && stats.steps.length > 1 && <span className="ml-1.5 text-[9px] uppercase text-warning">slowest</span>}
                      </td>
                      <td className="px-2.5 py-1.5 text-right">{step.count}</td>
                      <td className="px-2.5 py-1.5 text-right">{step.p50}</td>
                      <td className="px-2.5 py-1.5 text-right">{step.p90}</td>
                      <td className="px-2.5 py-1.5 text-right text-text-1">{step.p95}</td>
                      <td className="px-2.5 py-1.5 text-right">{step.p99}</td>
                      <td className="px-2.5 py-1.5 text-right">{step.max}</td>
                      <td className={cn('px-2.5 py-1.5 text-right', step.errors ? 'text-error' : 'text-text-3')}>{step.errorPct}%</td>
                      {baseline && <DeltaCell current={step.p95} base={baselineStep(baseline.stats, step)?.p95} />}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>

            {baseline && (
              <p className="text-[11px] text-text-3">
                Baseline {formatStamp(baseline.startedAt)}
                {baseline.flowName && baseline.flowName !== flowName && ` · flow “${baseline.flowName}”`}
                {` · throughput ${baseline.stats.rps} → ${stats.rps} req/s`}
                {rpsDelta !== undefined && <span className={cn('ml-1', rpsDelta < -10 ? 'text-error' : rpsDelta > 10 ? 'text-success' : '')}>({rpsDelta > 0 ? '+' : ''}{rpsDelta}%)</span>}
              </p>
            )}

            {stats.excludedRequests > 0 && <p className="text-[11px] text-info">{stats.excludedRequests} warm-up/cooldown requests generated load but were excluded from release metrics.</p>}
            {(stats?.droppedIterations ?? 0) > 0 && <p className="text-[11px] text-warning">{stats?.droppedIterations} flow runs were not started: every VU of the pool was busy. The API could not keep up with the rate, or the pool is too small.</p>}
            {(stats?.schedulerLagP99Ms ?? 0) > 10 && <p className="text-[11px] text-warning">Runs started up to {stats?.schedulerLagP99Ms?.toFixed(0)} ms late (p99): this machine is saturated, the latencies include its own delay.</p>}
            {truncated && <p className="text-[11px] text-warning">Raw request log is capped; statistics still cover every measured request.</p>}

            {run && (
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-[10px] font-bold uppercase tracking-[0.12em] text-text-4">Export</span>
                <button onClick={() => void exportRun('csv')} className={exportButton}><FileSpreadsheet size={12} /> CSV log</button>
                <button onClick={() => void exportRun('json')} className={exportButton}><FileJson size={12} /> JSON</button>
                <button onClick={() => void exportRun('html')} className={exportButton}><FileCode size={12} /> HTML report</button>
                <button onClick={() => void exportRun('xml')} className={exportButton}><CheckCircle2 size={12} /> JUnit CI</button>
                <span className="mx-1 h-4 w-px bg-border-2" aria-hidden="true" />
                <button onClick={() => baselineInputRef.current?.click()} className={exportButton}>
                  <GitCompare size={12} /> {baseline ? 'Change baseline' : 'Compare with baseline'}
                </button>
                {baseline && (
                  <button onClick={() => setBaseline(null)} title="Clear baseline" aria-label="Clear baseline" className="grid h-7 w-7 place-items-center rounded-lg text-text-4 transition-colors hover:bg-surface-2 hover:text-text-1 focus-visible:ring-2 focus-visible:ring-accent">
                    <X size={12} />
                  </button>
                )}
                <input
                  ref={baselineInputRef} type="file" accept=".json,application/json" hidden
                  onChange={(event) => { const file = event.target.files?.[0]; event.target.value = ''; if (file) void loadBaseline(file) }}
                />
                {history.length > 0 && (
                  <select aria-label="Compare with a saved run" value="" onChange={(event) => { const item = history.find((candidate) => candidate.startedAt === event.target.value); if (item) setBaseline({ flowName: item.flowName, startedAt: item.startedAt, stats: item.stats }) }} className="h-7 rounded-lg border border-border-2 bg-surface-0 px-2 text-[10px] text-text-2">
                    <option value="">Recent runs ({history.length})</option>
                    {history.map((item) => <option key={item.startedAt} value={item.startedAt}>{formatStamp(item.startedAt)} · p95 {item.stats.overall.p95}ms · {item.stats.rps} rps</option>)}
                  </select>
                )}
              </div>
            )}
          </>
        )}
        <LoadTestHistory refreshKey={historyKey} targetLabel={flowName} disabled={running} onOpen={(saved) => setRun({
          config, startedAt: saved.startedAt ?? '', finishedAt: saved.endedAt ?? saved.startedAt ?? '', status: saved.aborted ? 'stopped' : 'completed',
          stats: toStressStats(saved), samples: toStressSamples(saved.timeline), truncated: saved.timelineTruncated ?? false,
        })} />
        {notice && <p className={cn('truncate text-[11px]', notice.ok ? 'text-text-3' : 'text-error')} title={notice.text}>{notice.text}</p>}
      </section>
      </div>
    </div>
  )
}
