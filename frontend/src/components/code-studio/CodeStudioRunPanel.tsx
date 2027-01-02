import { CodeStudioRunLogActions } from './CodeStudioRunLogActions'
import { CodeStudioToolWindowMenu } from './CodeStudioToolStripes'
import { CodeStudioToolbarSelect } from './CodeStudioToolbarSelect'
import { CodeStudioProgramInput } from './CodeStudioProgramInput'
import { CodeStudioConsoleRow } from './CodeStudioConsoleRow'
import { CodeStudioExecutionDetails } from './CodeStudioExecutionDetails'
import { CodeStudioQuarkusDevBar } from './CodeStudioQuarkusDevBar'
import { ConsoleNoMatches, consoleMatches, consoleRedrawKey, markConsoleText, searchConsoleLines, type ConsoleMatch } from './codeStudioConsoleSearch'
import { Suspense, lazy, useEffect, useMemo, useRef, useState, memo, type ReactNode } from 'react'
import { projectHasGo } from '@/lib/code-studio/goProject'
import { CODE_STUDIO_COMMANDS, commandShortcut, type CodeStudioCommandId } from './codeStudioCommands'
import { SquareTerminal, Copy, ExternalLink, FileJson, Minus, RefreshCw, Search, Send, Square, X } from 'lucide-react'
import { Clipboard as WailsClipboard } from '@wailsio/runtime'
import { useCodeStudioStore, type GoIDEConsoleChunk } from '@/stores/codeStudio'
import { selectedTestRun, useCodeStudioTestsStore } from '@/stores/codeStudioTests'
import { selectDebugState } from './codeStudioDebugCommands'
import { useCodeStudioDebugStore } from '@/stores/codeStudioDebug'
import type { GoIDEExecution, GoIDESession } from '@/lib/code-studio-api'
import { openExternal } from '@/lib/openExternal'
import { handOffOpenApiURL } from '@/lib/moduleHandoff'
import { useAppStore } from '@/stores/app'
import { resolveConsolePath } from './codeStudioConsolePaths'
import { consoleServerURL, parseConsoleLines, type ConsoleParsedLine } from './codeStudioConsoleLines'
import { CONSOLE_WINDOW, CONSOLE_WINDOW_STEP, MAX_RENDERED_LINES, consoleVisibleStart } from './codeStudioConsoleWindow'
import { consoleHeaderWidth, consoleLogLevel, consoleSegments, type ConsoleLogLevel, type ConsoleSegmentKind } from './codeStudioLogLevels'
import { CodeStudioProblems, type CodeStudioBuildProblem } from './CodeStudioProblems'
import { CodeStudioReferences } from './CodeStudioReferences'
import { CodeStudioFindInFiles } from './CodeStudioFindInFiles'
import { diagnosticCounts, mergedReports, useCodeStudioLspStore, type GoIDEToolWindow } from '@/stores/codeStudioLsp'
import { openInApiWorkspace, portOfURL, sessionTunnels, useRemotePortsStore } from '@/stores/codeStudioRemotePorts'
import { studioToast } from '@/stores/codeStudioToast'
import { StudioToolControls } from './StudioToolControls'
import { toolKey, useStudioTools, useToolView } from './studioToolState'
import { selectToolRun } from './studioToolBridge'
import { buildKitProgress } from '@/lib/code-studio/buildKitProgress'

// Tool windows load when first opened: at startup the bottom panel shows the console only,
// so Debug, Profiler, Sonar, Architecture, the terminal (xterm) and the others cost nothing.
const CodeStudioTestsPanel = lazy(() => import('./CodeStudioTestsPanel').then((module) => ({ default: module.CodeStudioTestsPanel })))
const CodeStudioDebugPanel = lazy(() => import('./CodeStudioDebugPanel').then((module) => ({ default: module.CodeStudioDebugPanel })))
const CodeStudioTodoPanel = lazy(() => import('./CodeStudioTodoPanel').then((module) => ({ default: module.CodeStudioTodoPanel })))
const CodeStudioContextPanel = lazy(() => import('./CodeStudioContextPanel').then((module) => ({ default: module.CodeStudioContextPanel })))
const CodeStudioProfilePanel = lazy(() => import('./CodeStudioProfilePanel').then((module) => ({ default: module.CodeStudioProfilePanel })))
const CodeStudioTracePanel = lazy(() => import('./CodeStudioTracePanel').then((module) => ({ default: module.CodeStudioTracePanel })))
const CodeStudioFuzzPanel = lazy(() => import('./CodeStudioFuzzPanel').then((module) => ({ default: module.CodeStudioFuzzPanel })))
const CodeStudioErrorsPanel = lazy(() => import('./CodeStudioErrorsPanel').then((module) => ({ default: module.CodeStudioErrorsPanel })))
const CodeStudioArchitecturePanel = lazy(() => import('./CodeStudioArchitecturePanel').then((module) => ({ default: module.CodeStudioArchitecturePanel })))
const CodeStudioImpactPanel = lazy(() => import('./CodeStudioImpactPanel').then((module) => ({ default: module.CodeStudioImpactPanel })))
const CodeStudioConfigPanel = lazy(() => import('./CodeStudioConfigPanel').then((module) => ({ default: module.CodeStudioConfigPanel })))
const CodeStudioDocsPanel = lazy(() => import('./CodeStudioDocsPanel').then((module) => ({ default: module.CodeStudioDocsPanel })))
const CodeStudioSonarPanel = lazy(() => import('./CodeStudioSonarPanel').then((module) => ({ default: module.CodeStudioSonarPanel })))
const CodeStudioSecurityPanel = lazy(() => import('./CodeStudioSecurityPanel').then((module) => ({ default: module.CodeStudioSecurityPanel })))
const CodeStudioGitPanel = lazy(() => import('./CodeStudioGitPanel').then((module) => ({ default: module.CodeStudioGitPanel })))
const CodeStudioGoPanel = lazy(() => import('./CodeStudioGoPanel').then((module) => ({ default: module.CodeStudioGoPanel })))
const CodeStudioTerminalPanel = lazy(() => import('./CodeStudioTerminalPanel').then((module) => ({ default: module.CodeStudioTerminalPanel })))
const CodeStudioPortsPanel = lazy(() => import('./CodeStudioPortsPanel').then((module) => ({ default: module.CodeStudioPortsPanel })))
const CodeStudioRoutesPanel = lazy(() => import('./CodeStudioRoutesPanel').then((module) => ({ default: module.CodeStudioRoutesPanel })))
const CodeStudioFakeRunPanel = lazy(() => import('./CodeStudioFakeRunPanel').then((module) => ({ default: module.CodeStudioFakeRunPanel })))
const CodeStudioLivePreview = lazy(() => import('./CodeStudioLivePreview').then((module) => ({ default: module.CodeStudioLivePreview })))

interface CodeStudioRunPanelProps {
  session: GoIDESession
  fixedView?: 'run' | 'terminal'
  logsOnly?: boolean
  standalone?: boolean
  visible?: boolean
  onCommand?: (id: CodeStudioCommandId) => void
}

type ParsedLine = ConsoleParsedLine

const EMPTY_CHUNKS: GoIDEConsoleChunk[] = []
const EMPTY_LINES: ParsedLine[] = []

function renderAnsi(raw: string, matches: ConsoleMatch[]) {
  const segments: Array<{ text: string; className: string }> = []
  const expression = /\x1b\[([0-9;]*)m/g
  let index = 0
  let className = ''
  for (const match of raw.matchAll(expression)) {
    const offset = match.index ?? 0
    if (offset > index) segments.push({ text: raw.slice(index, offset), className })
    for (const code of (match[1] || '0').split(';').map(Number)) {
      if (code === 0 || code === 39) className = ''
      else if (code === 1) className = `${className} font-semibold`.trim()
      else if (code === 31 || code === 91) className = 'text-danger'
      else if (code === 32 || code === 92) className = 'text-success'
      else if (code === 33 || code === 93) className = 'text-warning'
      else if ([34, 35, 36, 94, 95, 96].includes(code)) className = 'text-accent'
      else if (code === 90) className = 'text-text-4'
      else if (code === 37 || code === 97) className = 'text-text-1'
    }
    index = offset + match[0].length
  }
  if (index < raw.length) segments.push({ text: raw.slice(index), className })
  let offset = 0
  return segments.map((segment, segmentIndex) => {
    const start = offset
    offset += segment.text.length
    return <span key={segmentIndex} className={segment.className}>{markConsoleText(segment.text, start, matches)}</span>
  })
}

const LEVEL_TEXT: Record<ConsoleLogLevel, string> = {
  error: 'text-danger',
  warn: 'text-warning',
  info: 'text-text-2',
  debug: 'text-text-4',
  success: 'text-success',
}

const LEVEL_TOKEN: Record<ConsoleLogLevel, string> = {
  error: 'rounded-[3px] bg-danger/15 px-1 font-semibold text-danger',
  warn: 'rounded-[3px] bg-warning/15 px-1 font-semibold text-warning',
  info: 'rounded-[3px] bg-accent/12 px-1 font-semibold text-accent',
  debug: 'rounded-[3px] bg-surface-3 px-1 font-semibold text-text-3',
  success: 'font-semibold text-success',
}

/**
 * Una riga senza ANSI viene colorata dal suo livello di log (timestamp attenuato, livello in evidenza);
 * con ANSI vince il colore scelto dal programma. Lo stderr non è rosso di default: il pacchetto log
 * di Go ci scrive tutto. Restano rossi gli errori di compilazione (riga con file:linea).
 */
function consoleLineClass(line: ParsedLine, level: ConsoleLogLevel | null): string {
  if (level) return LEVEL_TEXT[level]
  if (line.stream === 'system') return 'text-text-3'
  return line.stream === 'stderr' && line.path ? 'text-danger' : 'text-text-1'
}

const SEGMENT_CLASS: Partial<Record<ConsoleSegmentKind, string>> = {
  timestamp: 'text-text-4',
  thread: 'text-text-4',
  logger: 'text-info',
  'json-key': 'text-info',
  'json-string': 'text-success',
  'json-number': 'text-warning',
  'json-literal': 'text-method-patch',
}

// Un colore stabile per servizio docker compose, come fa `docker compose logs`.
const SOURCE_CLASS = ['text-info', 'text-success', 'text-warning', 'text-method-patch', 'text-danger']
function sourceClass(name: string): string {
  let hash = 0
  for (const char of name) hash = (hash * 31 + (char.codePointAt(0) ?? 0)) % 1_000_003
  return `${SOURCE_CLASS[hash % SOURCE_CLASS.length]} font-semibold`
}

// ponytail: oltre 48 colonne l'intestazione è troppo larga, le righe a capo ripartono da sinistra.
const MAX_HANGING_INDENT = 48

function renderConsoleLine(line: ParsedLine, level: ConsoleLogLevel | null, matches: ConsoleMatch[]): { content: ReactNode; indent: number } {
  if (line.raw !== line.text) return { content: renderAnsi(line.raw, matches), indent: 0 }
  const segments = consoleSegments(line.text)
  const header = consoleHeaderWidth(segments)
  let offset = 0
  const content = segments.map((segment, index) => {
    const start = offset
    offset += segment.text.length
    const className = segment.kind === 'level' && level ? LEVEL_TOKEN[level]
      : segment.kind === 'source' ? sourceClass(segment.text.split('|')[0].trim())
      : SEGMENT_CLASS[segment.kind]
    return <span key={index} className={className}>{markConsoleText(segment.text, start, matches)}</span>
  })
  return { content, indent: header <= MAX_HANGING_INDENT ? header : 0 }
}

/** Memoizzata: un aggiornamento disegna solo le righe nuove, non le mille già a schermo. */
const ConsoleLine = memo(function ConsoleLine({ line, query, wrap, workingDirectory, openLocation }: Readonly<{ line: ParsedLine; query: string; wrap: boolean; workingDirectory: string; openLocation: (path: string, line: number, column?: number) => unknown }>) {
  const level = line.stream === 'system' ? null : consoleLogLevel(line.text)
  const matches = consoleMatches(line.text, query)
  const { content, indent } = line.stream === 'system' ? { content: renderAnsi(line.raw, matches), indent: 0 } : renderConsoleLine(line, level, matches)
  return <CodeStudioConsoleRow line={line} wrap={wrap} indent={indent} className={consoleLineClass(line, level)} onNavigate={line.path && line.line ? () => void openLocation(resolveConsolePath(line.path!, workingDirectory), line.line!, line.column) : undefined}>{content}</CodeStudioConsoleRow>
})

function formatDuration(milliseconds: number): string {
  if (milliseconds < 1000) return `${milliseconds} ms`
  if (milliseconds < 60_000) return `${(milliseconds / 1000).toFixed(1)} s`
  return `${Math.floor(milliseconds / 60_000)}m ${Math.round((milliseconds % 60_000) / 1000)}s`
}

function executionDetails(execution: GoIDEExecution): string {
  const parts = [execution.status]
  if (execution.pid) parts.push(`PID ${execution.pid}`)
  if (execution.status !== 'running') {
    if (execution.exitCode !== undefined && execution.exitCode !== null) parts.push(`exit ${execution.exitCode}`)
    parts.push(formatDuration(execution.durationMillis))
  }
  return parts.join(' · ')
}

/** Nome breve di un'esecuzione nella barra dei servizi: l'ultima cartella di lavoro, altrimenti il tipo. */
function executionLabel(execution: GoIDEExecution): string {
  const folder = execution.workingDirectory.replace(/\\/g, '/').split('/').filter(Boolean).pop()
  return folder ? `${folder} · ${execution.kind}` : execution.kind
}

const TOOL_WINDOW_TITLES: Record<GoIDEToolWindow, string> = {
  run: 'Run',
  problems: 'Problems',
  references: 'Usages',
  find: 'Find in Files',
  tests: 'Tests',
  debug: 'Debug',
  todo: 'TODO',
  terminal: 'Terminal',
  context: 'Context',
  profile: 'Performance',
  trace: 'Trace',
  sonar: 'SonarQube',
  vulns: 'Security',
  fuzz: 'Fuzzing',
  errors: 'Error Handling',
  architecture: 'Architecture',
  impact: 'Impact',
  interfaces: 'Interfaces',
  goroutines: 'Goroutines',
  docs: 'Documentation',
  config: 'Config & Environment',
  git: 'Git',
  go: 'Go',
  preview: 'Live Preview',
  ports: 'Ports',
  routes: 'Routes',
  fakerun: 'Fake Run',
}

const STATUS_DOT: Record<string, string> = {
  running: 'bg-success animate-pulse',
  exited: 'bg-success',
  failed: 'bg-danger',
  stopped: 'bg-warning',
}

function statusClass(status: string): string {
  if (status === 'running') return 'text-success'
  if (status === 'failed') return 'text-danger'
  if (status === 'stopped') return 'text-warning'
  return 'text-text-3'
}

/** Memoizzato: il pannello genitore si ridisegna a ogni tasto, questo solo quando cambia la sessione. */
/** Righe disegnate nella Run console; le precedenti restano nel buffer e si aprono a richiesta (REFACTOR.md voce 7). */
export const CodeStudioRunPanel = memo(function CodeStudioRunPanel({ session, fixedView, logsOnly = false, standalone = false, visible = true, onCommand }: CodeStudioRunPanelProps) {
  const sessionId = session.id
  const selectedView = useCodeStudioLspStore((state) => state.toolWindow)
  const view = fixedView ?? selectedView
  // The terminal mounts the first time it is shown, then stays mounted: a live shell is never torn down.
  const [terminalShown, setTerminalShown] = useState(view === 'terminal')
  if (view === 'terminal' && !terminalShown) setTerminalShown(true)
  const tool = view === 'terminal' ? 'terminal' : logsOnly ? 'logs' : 'run'
  const detached = useStudioTools((state) => state.detached.includes(toolKey(sessionId, tool))) && !standalone
  const terminalDetached = useStudioTools((state) => state.detached.includes(toolKey(sessionId, 'terminal'))) && !standalone
  const showToolWindow = useCodeStudioLspStore((state) => state.showToolWindow)
  const reports = useCodeStudioLspStore((state) => state.diagnostics[sessionId])
  const lintReports = useCodeStudioLspStore((state) => state.lint[sessionId]?.reports)
  const [search, setSearch] = useToolView(sessionId, tool, 'filter', '')
  const [input, setInput] = useToolView(sessionId, tool, 'stdin', '')
  const [wrapOutput, setWrapOutput] = useToolView(sessionId, tool, 'wrapOutput', true)
  const inputRef = useRef<HTMLInputElement>(null)
  const inputToggleRef = useRef<HTMLButtonElement>(null)
  const [inputOpen, setInputOpen] = useState(false)
  const sendingInput = useRef(false)
  const allExecutions = useCodeStudioStore((state) => state.executions)
  const executions = useMemo(() => allExecutions.filter((execution) => execution.sessionId === sessionId), [allExecutions, sessionId])
  const activeRunId = useCodeStudioStore((state) => state.activeRunBySession[sessionId] ?? null)
  const runConfigs = useCodeStudioStore((state) => state.runConfigsBySession[sessionId])
  const configId = useCodeStudioStore(state => state.activeConfigBySession[sessionId])
  const config = runConfigs?.find(item => item.id === configId)
  const runShortcut = commandShortcut(CODE_STUDIO_COMMANDS.find(item => item.id === 'run.run')!)
  const configByRun = useCodeStudioStore((state) => state.configByRun)
  const stopRun = useCodeStudioStore((state) => state.stopRun)
  const restartRun = useCodeStudioStore((state) => state.restartRun)
  const closeRun = useCodeStudioStore((state) => state.closeRun)
  const sendRunInput = useCodeStudioStore((state) => state.sendRunInput)
  const openLocation = useCodeStudioStore((state) => state.openLocation)
  const active = executions.find((execution) => execution.id === activeRunId) ?? executions[executions.length - 1] ?? null
  const executionTitle = (execution: GoIDEExecution) => {
    const configId = configByRun[execution.id]
    return runConfigs?.find((config) => config.id === configId)?.name ?? executionLabel(execution)
  }
  useEffect(() => setInputOpen(false), [active?.id, active?.status])
  // On a server the URL is not reachable from here: a tunnel is proposed first.
  const withReachableURL = async (use: (url: string) => void) => {
    if (!serverURL) return
    const url = await useRemotePortsStore.getState().reachableURL(sessionId, serverURL)
    if (url) return use(url)
    const failure = useRemotePortsStore.getState().errors[sessionId]
    if (failure) studioToast(failure, 'info')
  }
  const closeInput = () => { setInputOpen(false); inputToggleRef.current?.focus() }
  // Solo i chunk dell'esecuzione attiva: l'output di un'altra run (o di un altro progetto) non deve
  // ridisegnare questa console.
  const chunks = useCodeStudioStore((state) => (active ? state.consoleByRun[active.id] : undefined) ?? EMPTY_CHUNKS)
  // PY-7.3: l'URL locale dichiarato dal server avviato si apre solo su azione esplicita.
  // Con la console nascosta l'analisi aspetta: riparte incrementale da dove era arrivata.
  const consoleInUse = visible && (view === 'run' || view === 'problems')
  const redrawKey = consoleRedrawKey(active?.kind)
  const serverURL = useMemo(() => consoleInUse ? consoleServerURL(chunks, redrawKey) : undefined, [chunks, consoleInUse, redrawKey])
  // Una nuova esecuzione porta in primo piano la finestra Run; i test hanno la loro finestra.
  const seenRunId = useRef(activeRunId)
  useEffect(() => {
    if (standalone || fixedView || !activeRunId || activeRunId === seenRunId.current) return
    seenRunId.current = activeRunId
    const started = executions.find((execution) => execution.id === activeRunId)
    if (started?.status === 'running' && started.kind !== 'tests' && started.kind !== 'devserver') showToolWindow('run')
  }, [activeRunId, executions, showToolWindow, standalone, fixedView])
  const lines = useMemo(() => consoleInUse ? parseConsoleLines(chunks, redrawKey) : EMPTY_LINES, [chunks, consoleInUse, redrawKey])
  const buildSteps = useMemo(() => active?.kind === 'docker-build' ? buildKitProgress(chunks.map(chunk=>chunk.text).join('')) : [], [active?.kind, chunks])
  const buildProblems = useMemo<CodeStudioBuildProblem[]>(() => lines
    .filter((line) => line.path && line.line)
    .map((line) => ({ path: resolveConsolePath(line.path!, active?.workingDirectory ?? ''), line: line.line!, column: line.column ?? 1, text: line.text })), [active?.workingDirectory, lines])
  const counts = diagnosticCounts(mergedReports(reports, lintReports))
  const debugState = useCodeStudioDebugStore(selectDebugState(sessionId))
  const failedTests = useCodeStudioTestsStore((state) => selectedTestRun(state, sessionId)?.summary.failed ?? 0)
  const problemCount = counts.errors + counts.warnings + buildProblems.length
  // "Service logs" vive dentro Run: la barra in alto sceglie il servizio e può nascondere le righe di sistema.
  const [serviceLogs, setServiceLogs] = useToolView(sessionId, tool, 'serviceLogs', false)
  const onlyLogs = logsOnly || serviceLogs
  // Uno spazio finale, invisibile nella casella, non deve far sparire i risultati.
  const query = search.trim()
  const matchingLines = useMemo(() => searchConsoleLines(lines, query, onlyLogs), [lines, onlyLogs, query])
  const otherRuns = useMemo(() => executions.filter((execution) => execution.id !== active?.id), [executions, active?.id])
  // Output intenso: si disegna solo la coda, con "mostra precedenti" a richiesta; Copy e la
  // ricerca lavorano comunque su tutto il buffer (4 MB). Con la ricerca attiva la finestra
  // si apre al cap per non nascondere i match vecchi.
  const [consoleWindow, setConsoleWindow] = useState(CONSOLE_WINDOW)
  const windowStart = consoleVisibleStart(matchingLines.length, consoleWindow, Boolean(query))
  const hiddenLines = windowStart.hidden
  const visibleLines = matchingLines.slice(windowStart.start)

  const submitInput = async () => {
    if (active?.status !== 'running' || sendingInput.current) return
    sendingInput.current = true
    try {
      if (await sendRunInput(active.id, `${input}\n`)) {
        setInput((current) => current === input ? '' : current)
      }
    } finally {
      sendingInput.current = false
    }
  }

  const hide = () => logsOnly ? useStudioTools.setState((state) => ({ views: { ...state.views, [toolKey(sessionId, 'logs')]: { ...state.views[toolKey(sessionId, 'logs')], open: false } } })) : useCodeStudioStore.getState().updateLayout({ bottomOpen: false })

  return (
    <section aria-label="Code Studio tool window" className="flex h-full min-h-0 flex-col">
      <div className="code-studio-tool-header gs-console-header">
        {!standalone && !fixedView && !logsOnly
          ? <>
              <div className="gs-console-tabs" role="group" aria-label="Console views">
                {(['run', 'problems', 'terminal'] as const).map(id => (
                  <button type="button" key={id} aria-pressed={view === id} onClick={() => showToolWindow(id)}>
                    {TOOL_WINDOW_TITLES[id]}
                    {id === 'problems' && problemCount > 0 && <span className={counts.errors || buildProblems.length ? 'text-danger' : 'text-warning'}>{problemCount}</span>}
                  </button>
                ))}
              </div>
              <CodeStudioToolWindowMenu session={session} title={TOOL_WINDOW_TITLES[view]} compact={view === 'run' || view === 'terminal' || view === 'problems'} />
            </>
          : <span className="code-studio-tool-title pr-2">{logsOnly ? 'Service logs' : TOOL_WINDOW_TITLES[view]}</span>}
        {(standalone || fixedView || logsOnly) && view === 'problems' && <span className={`rounded-full px-1.5 text-[10.5px] font-semibold ${counts.errors || buildProblems.length ? 'bg-danger/15 text-danger' : counts.warnings ? 'bg-warning/15 text-warning' : 'bg-surface-3 text-text-3'}`}>{problemCount}</span>}
        {view === 'tests' && failedTests > 0 && <span className="rounded-full bg-danger/15 px-1.5 text-[10.5px] font-semibold text-danger">{failedTests} failed</span>}
        {view === 'debug' && debugState !== 'none' && <span className={`flex items-center gap-1.5 text-[11px] ${debugState === 'stopped' ? 'text-warning' : 'text-success'}`}><span className={`h-1.5 w-1.5 rounded-full ${debugState === 'stopped' ? 'bg-warning' : 'bg-success'}`} />{debugState === 'stopped' ? 'Paused' : 'Debugging'}</span>}
        {view === 'run' && active && <>
          <CodeStudioToolbarSelect label="Active run" value={active.id} className="w-48 max-w-60"
            options={executions.map((execution) => ({ value: execution.id, label: executionTitle(execution), description: `${execution.kind} · ${execution.status} · ${execution.command}`, icon: SquareTerminal }))}
            onChange={(id) => void selectToolRun(sessionId, tool, id)} />
          <span className={`ml-2 flex min-w-0 items-center gap-1.5 truncate font-mono text-[11px] ${statusClass(active.status)}`} title={`${active.command}\n${active.workingDirectory}`}>
            <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${STATUS_DOT[active.status] ?? 'bg-text-4'}`} aria-hidden="true" />
            <span className="truncate">{executionDetails(active)}</span>
          </span>
        </>}
        <div className="ml-auto flex shrink-0 items-center gap-1">
          {view === 'run' && <button type="button" aria-pressed={wrapOutput} onClick={() => setWrapOutput(!wrapOutput)} title="Wrap long output lines" className={`h-7 rounded px-2 text-[12px] ${wrapOutput ? 'bg-surface-3 text-text-1' : 'text-text-3'}`}>Wrap</button>}
          {view === 'run' && (
            <label className="mr-1 flex h-7 w-52 items-center gap-2 rounded-lg bg-[var(--gs-ground)] px-2.5 text-text-4 focus-within:ring-1 focus-within:ring-accent">
              <Search size={12} /><input value={search} onChange={(event) => setSearch(event.target.value)} placeholder="Find in output" aria-label="Filter console output" className="min-w-0 flex-1 bg-transparent text-[11.5px] text-text-2 outline-none" />
              {query && active && <span role="status" title="Matching lines in this run" className={`shrink-0 text-[10.5px] ${matchingLines.length ? 'text-text-3' : 'text-warning'}`}>{matchingLines.length.toLocaleString()}</span>}
            </label>
          )}
          {(view === 'run' || view === 'terminal') && !standalone && <StudioToolControls session={sessionId} tool={tool} />}
          {!standalone && <button type="button" onClick={hide} aria-label="Hide tool window" title="Hide · Alt+4" className="code-studio-icon-button h-7 w-7"><Minus size={14} /></button>}
        </div>
      </div>
      {view === 'run' && !detached && <div className="flex min-h-0 flex-1">
        {active && <div className="flex w-11 shrink-0 flex-col items-center gap-0.5 pt-0.5" role="toolbar" aria-label="Run actions" aria-orientation="vertical">
          <button type="button" onClick={() => active && void restartRun(active.id)} disabled={!active || active.kind === 'dependency' || active.kind === 'install'} aria-label="Rerun" title="Rerun" className="code-studio-icon-button h-7 w-7 text-success"><RefreshCw size={14} /></button>
          <button type="button" onClick={() => active && void stopRun(active.id)} disabled={active?.status !== 'running'} aria-label="Stop" title="Stop process tree" className="code-studio-icon-button h-7 w-7 text-danger"><Square size={11} fill="currentColor" /></button>
          <span className="my-1 h-px w-4 bg-border-1" aria-hidden="true" />
          {active?.status === 'running' && <button ref={inputToggleRef} type="button" aria-label="Program input" aria-expanded={inputOpen} aria-controls={`run-input-${active.id}`} title="Show or hide program input" onClick={() => setInputOpen(open => !open)} className={`code-studio-icon-button h-7 w-7 ${inputOpen ? 'bg-surface-3 text-text-1' : ''}`}><SquareTerminal size={14} /></button>}
          <CodeStudioRunLogActions execution={active} chunks={chunks} />
          <button type="button" disabled={!chunks.length} onClick={() => void WailsClipboard.SetText(chunks.map((chunk) => chunk.text).join(''))} aria-label="Copy console" title="Copy console" className="code-studio-icon-button h-7 w-7"><Copy size={13} /></button>
          {serverURL && <button type="button" onClick={() => void withReachableURL((url) => openInApiWorkspace(url, sessionTunnels(useRemotePortsStore.getState().tunnels, sessionId).find((tunnel) => tunnel.localPort === portOfURL(url))))} aria-label="Open in API Workspace" title={`Open a GET ${serverURL} request in the API Workspace`} className="code-studio-icon-button h-7 w-7"><Send size={13} /></button>}
          {serverURL && <button type="button" onClick={() => void withReachableURL(openExternal)} aria-label="Open in browser" title={`Open ${serverURL} in the browser`} className="code-studio-icon-button h-7 w-7"><ExternalLink size={13} /></button>}
          {serverURL && <button type="button" onClick={() => void withReachableURL((url) => { handOffOpenApiURL(url); useAppStore.getState().setActiveRail('apidocs') })} aria-label="API docs" title={`Import the OpenAPI document of ${serverURL} into API Docs`} className="code-studio-icon-button h-7 w-7"><FileJson size={13} /></button>}
        </div>}
        <div className="flex min-w-0 flex-1 flex-col">
        {(executions.length > 1 || executions.some((execution) => execution.status !== 'running')) && (
          <div role="tablist" aria-label="Service logs" className="flex h-8 shrink-0 items-center gap-1 overflow-x-auto border-b border-border-1 px-2">
            {executions.map((execution) => (
              <span key={execution.id} className={`group flex h-6 shrink-0 items-center rounded-md text-[11px] ${execution.id === active?.id ? 'bg-[var(--gs-raised)] text-text-1' : 'text-text-3 hover:bg-surface-3'}`}>
                <button type="button" role="tab" aria-selected={execution.id === active?.id} onClick={() => void selectToolRun(sessionId, tool, execution.id)} title={`${execution.command}\n${execution.workingDirectory}`}
                  className={`flex h-6 items-center gap-1.5 pl-2 ${execution.status === 'running' ? 'pr-2' : 'pr-1'}`}>
                  <span className={`h-1.5 w-1.5 rounded-full ${STATUS_DOT[execution.status] ?? 'bg-text-4'}`} aria-hidden="true" />
                  <span className="max-w-40 truncate">{executionLabel(execution)}</span>
                </button>
                {execution.status !== 'running' && (
                  <button type="button" onClick={() => void closeRun(execution.id)} aria-label={`Close ${executionLabel(execution)}`} title="Close run"
                    className="mr-1 flex h-4 w-4 items-center justify-center rounded text-text-4 opacity-60 hover:bg-surface-3 hover:text-text-1 hover:opacity-100 group-hover:opacity-100">
                    <X size={11} />
                  </button>
                )}
              </span>
            ))}
            <button type="button" aria-pressed={serviceLogs} onClick={() => setServiceLogs(!serviceLogs)} title="Show only the service's own output, without adOmnia's system lines"
              className={`ml-auto h-6 shrink-0 rounded-md px-2 text-[10.5px] font-semibold ${serviceLogs ? 'bg-accent/15 text-text-1' : 'text-text-3 hover:bg-surface-3'}`}>Logs only</button>
          </div>
        )}
        <CodeStudioQuarkusDevBar execution={active} serverURL={serverURL} />
        {buildSteps.length > 0 && <details className="max-h-40 shrink-0 overflow-auto border-b border-border-1 px-3 py-2 text-[11px]">
          <summary className="cursor-pointer text-accent">BuildKit · {buildSteps.filter(step=>step.state==='done'||step.state==='cached').length}/{buildSteps.length} steps · {buildSteps.filter(step=>step.state==='cached').length} cached</summary>
          {buildSteps.map(step=><p key={step.id} className={step.state==='error'?'text-danger':'text-text-3'}>#{step.id} · {step.state} · {step.title} {step.duration ?? ''}</p>)}
        </details>}
        {/* When input is explicitly open, clicking the transcript focuses its field; it is already
            reachable with Tab, so this div is a pointer convenience and not a control. */}
        <div data-a11y-click-exempt role="presentation" onClick={(event) => {
          if ((event.target as HTMLElement).closest('button, a') || window.getSelection()?.toString()) return
          inputRef.current?.focus({ preventScroll: true })
        }} className="min-h-0 flex-1 overflow-auto px-4 pb-6 pt-3 text-[14px] leading-6" style={{ fontFamily: 'var(--skin-font-mono, var(--font-mono))', fontVariantLigatures: 'none' }}>
          {active && !onlyLogs && <CodeStudioExecutionDetails key={active.id} execution={active} search={query} />}
          {!active && <div className="gs-run-ready">
            <div><span aria-hidden>$</span> {config?.name || (projectHasGo(session.project) ? 'go run .' : session.project.name)}<i aria-hidden /></div>
            <p>{session.project.authorization === 'tooling-permitted'
              ? <>Ready · press <button type="button" disabled={!onCommand} onClick={() => onCommand?.('run.run')}>▶ Run</button>{runShortcut && ` or ${runShortcut}`}</>
              : 'Trust this project to run code'}</p>
          </div>}
          {active && visibleLines.length === 0 && (query
            ? <ConsoleNoMatches query={query} onlyLogs={onlyLogs} otherRuns={otherRuns} label={executionLabel} onSelect={(id) => void selectToolRun(sessionId, tool, id)} />
            : <p className="text-text-3">{active.status === 'running' ? 'Waiting for output…' : 'Process produced no output.'}</p>)}
          {hiddenLines > 0 && (
            <button
              type="button"
              onClick={() => setConsoleWindow((value) => Math.min(value + CONSOLE_WINDOW_STEP, MAX_RENDERED_LINES))}
              className="font-sans text-[11px] text-text-4 underline decoration-dotted underline-offset-2 hover:text-text-2"
            >
              {Math.min(hiddenLines, CONSOLE_WINDOW_STEP).toLocaleString()} earlier lines not shown · show more (search and Copy console use the full output)
            </button>
          )}
          {visibleLines.map((line) => <ConsoleLine key={line.id} line={line} query={query} wrap={wrapOutput} workingDirectory={active?.workingDirectory ?? ''} openLocation={openLocation} />)}
        </div>
        {active?.status === 'running' && inputOpen && (
            <CodeStudioProgramInput id={`run-input-${active.id}`} onClose={closeInput} inputRef={inputRef} value={input} onChange={setInput} onSubmit={() => void submitInput()} />
        )}
        </div>
      </div>}
      <Suspense fallback={<div className="min-h-0 flex-1" />}>
      {view === 'problems' && <div className="min-h-0 flex-1 overflow-auto"><CodeStudioProblems sessionId={sessionId} buildProblems={buildProblems} onOpenBuildProblem={(problem) => void openLocation(problem.path, problem.line, problem.column)} /></div>}
      {view === 'references' && <div className="min-h-0 flex-1 overflow-auto"><CodeStudioReferences sessionId={sessionId} /></div>}
      {view === 'find' && <div className="min-h-0 flex-1"><CodeStudioFindInFiles sessionId={sessionId} /></div>}
      {view === 'tests' && <div className="min-h-0 flex-1"><CodeStudioTestsPanel session={session} /></div>}
      {view === 'debug' && <div className="min-h-0 flex-1"><CodeStudioDebugPanel session={session} /></div>}
      {view === 'todo' && <div className="min-h-0 flex-1"><CodeStudioTodoPanel sessionId={sessionId} /></div>}
      {view === 'preview' && <div className="min-h-0 flex-1"><CodeStudioLivePreview session={session} embedded /></div>}
      {view === 'ports' && <div className="min-h-0 flex-1"><CodeStudioPortsPanel sessionId={sessionId} /></div>}
      {view === 'routes' && <div className="min-h-0 flex-1"><CodeStudioRoutesPanel sessionId={sessionId} /></div>}
      {view === 'fakerun' && <div className="min-h-0 flex-1"><CodeStudioFakeRunPanel key={sessionId} sessionId={sessionId} visible={visible} /></div>}
      {view === 'context' && <div className="min-h-0 flex-1"><CodeStudioContextPanel sessionId={sessionId} /></div>}
      {view === 'profile' && <div className="min-h-0 flex-1"><CodeStudioProfilePanel session={session} /></div>}
      {view === 'trace' && <div className="min-h-0 flex-1"><CodeStudioTracePanel session={session} /></div>}
      {view === 'sonar' && <div className="min-h-0 flex-1"><CodeStudioSonarPanel session={session} /></div>}
      {view === 'docs' && <div className="min-h-0 flex-1"><CodeStudioDocsPanel session={session} /></div>}
      {view === 'architecture' && <div className="min-h-0 flex-1"><CodeStudioArchitecturePanel session={session} /></div>}
      {view === 'impact' && <div className="min-h-0 flex-1"><CodeStudioImpactPanel session={session} /></div>}
      {view === 'config' && <div className="flex min-h-0 flex-1 flex-col"><CodeStudioConfigPanel session={session} /></div>}
      {view === 'interfaces' && <div className="min-h-0 flex-1"><CodeStudioArchitecturePanel session={session} initialTab="interfaces" /></div>}
      {view === 'goroutines' && <div className="min-h-0 flex-1"><CodeStudioArchitecturePanel session={session} initialTab="goroutines" /></div>}
      {view === 'errors' && <div className="min-h-0 flex-1"><CodeStudioErrorsPanel session={session} /></div>}
      {view === 'fuzz' && <div className="min-h-0 flex-1"><CodeStudioFuzzPanel session={session} /></div>}
      {view === 'vulns' && <div className="min-h-0 flex-1"><CodeStudioSecurityPanel session={session} /></div>}
      {view === 'git' && <div className="min-h-0 flex-1"><CodeStudioGitPanel session={session} onCommand={onCommand} /></div>}
      {view === 'go' && <div className="min-h-0 flex-1"><CodeStudioGoPanel session={session} onCommand={onCommand} /></div>}
      {/* Il terminale resta montato quando si cambia scheda: una shell interattiva non si distrugge. */}
      {!terminalDetached && !logsOnly && terminalShown && <div className="min-h-0 flex-1" style={{ display: view === 'terminal' ? 'block' : 'none' }}><CodeStudioTerminalPanel session={session} visible={view === 'terminal' && visible} /></div>}
      </Suspense>
    </section>
  )
})
