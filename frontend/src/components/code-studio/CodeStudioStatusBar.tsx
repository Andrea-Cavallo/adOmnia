import { isRemoteSessionId, projectStorageKey } from '@/lib/code-studio/remoteSession'
import { CodeStudioRemoteIndicator } from './CodeStudioRemoteIndicator'
import { useCodeStudioLowResources } from '@/stores/codeStudioLowResources'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { logBackgroundError } from '@/lib/code-studio/backgroundError'
import { goModules, goProjectLayout } from '@/lib/code-studio/goProject'
import { isLowResource, watchBattery } from './codeStudioResourceMode'
import { useEffect, useMemo, useRef, useState } from 'react'
import { recordLintSample } from './codeStudioQualityHistory'
import { Activity, AlertCircle, AlertTriangle, BatteryLow, EyeOff, Flame, Gauge, GitBranch, Loader2, LockKeyhole, Moon, ChevronUp, PanelsTopLeft, ScanSearch, ShieldAlert, ShieldCheck, Sun } from 'lucide-react'
import { getGoIDEWatcherStatus, type GoIDEExecution, type GoIDESession, type GoIDEToolchainInfo, type GoIDEWatcherStatus } from '@/lib/code-studio-api'
import { CodeStudioToolchainSwitcher } from './CodeStudioToolchainSwitcher'
import { CodeStudioDocumentStatus } from './CodeStudioDocumentStatus'
import { CodeStudioChromeDisclosure } from './CodeStudioChromeDisclosure'
import { IDE_LANGUAGES, IDE_LANGUAGE_NAMES, ideLanguage, ideLanguageForEditor } from '@/components/ide/languages'
import { WEB_LANGUAGE_IDS } from '@/components/ide/languages/web'
import { projectProfile } from '@/lib/code-studio/projectProfile'
import { CodeStudioStatusPopover } from './CodeStudioStatusPopover'
import { CodeStudioCopilotStatus } from './CodeStudioCopilotStatus'
import { diagnosticCounts, mergedReports, useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { useThemesStore } from '@/stores/themes'
import { useThemeContext } from '@/components/themes/ThemeProvider'
import { inferThemeMode } from '@/lib/themeCatalog'
import { useCodeStudioTasksStore } from '@/stores/codeStudioTasks'
import { CodeStudioPreviewStatus } from './CodeStudioPreviewStatus'
import { useIdeLanguageServersStore, serverLanguageForEditor, serverEntry } from '@/stores/ideLanguageServers'

interface CodeStudioStatusBarProps {
  session: GoIDESession
  toolchain: GoIDEToolchainInfo | null
  /** File attivo: percorso per il breadcrumb, linguaggio, sola lettura e separatore di riga; null senza file aperti. */
  documentInfo: { id: string; relativePath: string; language: string; readOnly: boolean; lineEnding: 'LF' | 'CRLF' } | null
  execution: GoIDEExecution | null
  onLanguageServer: () => void
  onLinter: () => void
  onSetAuthorization: (allowed: boolean) => void
  onManageToolchains: () => void
}

const ITEM = 'flex h-5 shrink-0 items-center gap-1.5 whitespace-nowrap rounded px-1.5 transition-colors hover:bg-surface-3 hover:text-text-1'
const LABEL = 'shrink-0 whitespace-nowrap px-1.5'

/** Il watcher parte in background dopo l'apertura: lo stato si rilegge poco dopo e poi di rado. */
const WATCHER_STATUS_DELAYS_MS = [1500, 10_000, 60_000]

function useWatcherStatus(sessionId: string): GoIDEWatcherStatus | null {
  const [status, setStatus] = useState<GoIDEWatcherStatus | null>(null)
  const [statusSession, setStatusSession] = useState(sessionId)
  if (statusSession !== sessionId) {
    setStatusSession(sessionId)
    setStatus(null)
  }
  useEffect(() => {
    const timers = WATCHER_STATUS_DELAYS_MS.map((delay) => window.setTimeout(() => {
      getGoIDEWatcherStatus(sessionId).then(setStatus).catch(logBackgroundError('watcher status'))
    }, delay))
    return () => timers.forEach((timer) => window.clearTimeout(timer))
  }, [sessionId])
  return status
}

/** `server` comes from the language contribution (e.g. "gopls"), never hardcoded here. */
export function languageServerLabel(state: string, server: string, version?: string): string {
  switch (state) {
    case 'ready': return `${server} ${version ?? ''}`.trim()
    case 'starting': return `${server} starting…`
    case 'crashed': return `${server} crashed`
    case 'unavailable': return `${server} not installed`
    default: return `${server} off`
  }
}

/**
 * Con il server Java non pronto l'editor serve completamento e Structure dall'analisi locale del
 * buffer (JS-14): la fonte è esplicita invece di sembrare un tooling semplicemente spento.
 */
export function localAnalysisLabel(language: string | undefined, state: string, label: string): string {
  return language === 'java' && state !== 'ready' ? `Local Java analysis (${label})` : label
}

// Use the panel width: split workspaces can be much narrower than the window.
export function statusLayout(width: number) {
  return width >= 1440 ? 'expanded' : width >= 1120 ? 'wide' : width >= 860 ? 'normal' : width >= 640 ? 'compact' : 'small'
}

export function CodeStudioStatusBar({ session, toolchain, documentInfo, execution, onLanguageServer, onLinter, onSetAuthorization, onManageToolchains }: CodeStudioStatusBarProps) {
  const status = useCodeStudioLspStore((state) => state.status[session.id])
  const progress = useCodeStudioLspStore((state) => state.progress[session.id] ?? null)
  const reports = useCodeStudioLspStore((state) => state.diagnostics[session.id])
  const linter = useCodeStudioLspStore((state) => state.linter[session.id] ?? null)
  const lint = useCodeStudioLspStore((state) => state.lint[session.id])
  const lintResult = lint?.result
  useEffect(() => {
    // Solo le run complete: un lint dei soli file modificati non misura il debito del progetto.
    if (lintResult && !lintResult.changedOnly) recordLintSample(projectStorageKey(session.id, session.project.rootPath), { at: new Date().toISOString(), linter: lintResult.linter, issues: lintResult.issueCount, baselined: lintResult.baselined ?? 0 })
  }, [lintResult, session.id, session.project.rootPath])
  const showToolWindow = useCodeStudioLspStore((state) => state.showToolWindow)
  const counts = diagnosticCounts(mergedReports(reports, lint?.reports))
  const watcher = useWatcherStatus(session.id)
  // Per un file web la voce parla del suo language server, non di gopls.
  // Senza un file aperto la voce segue il linguaggio del progetto: un'app Node non deve parlare di gopls.
  const profile = useMemo(() => projectProfile(session.project, IDE_LANGUAGE_NAMES), [session.project])
  const projectWebLanguage = !profile.hasGo && profile.primaryLanguage && WEB_LANGUAGE_IDS.includes(profile.primaryLanguage) ? profile.primaryLanguage : undefined
  const webLanguage = documentInfo ? serverLanguageForEditor(documentInfo.language) : projectWebLanguage
  // Il pulsante del language server c'è solo se qualcuno lo serve: Go, un server web o il server del linguaggio del file.
  const showLsp = profile.hasGo || !!webLanguage || (!!documentInfo && !!ideLanguageForEditor(documentInfo.language)?.languageServer)
  const showGo = profile.hasGo || (!!documentInfo && ideLanguageForEditor(documentInfo.language)?.id === 'go')
  const webServer = useIdeLanguageServersStore((state) => webLanguage ? serverEntry(state, session.id, webLanguage) : null)
  const lspState = webServer ? (webServer.state === 'missing' ? 'unavailable' : webServer.state) : status?.state ?? 'stopped'
  const serverName = (documentInfo ? ideLanguageForEditor(documentInfo.language)?.languageServer : profile.primaryLanguage ? ideLanguage(profile.primaryLanguage)?.languageServer : undefined) || IDE_LANGUAGES.find((language) => language.languageServer)?.languageServer || 'Language server'
  const lspTone = lspState === 'ready' ? 'text-success' : lspState === 'crashed' ? 'text-danger' : lspState === 'starting' ? 'text-accent' : 'text-text-4'

  const resourceMode = useCodeStudioLspStore((state) => state.preferences.resourceMode)
  const onBattery = useCodeStudioLspStore((state) => state.onBattery)
  const lowResource = isLowResource(resourceMode, onBattery)
  // La batteria si segue solo in modalità auto: nelle altre modalità non serve.
  useEffect(() => {
    if (resourceMode !== 'auto') return
    return watchBattery((value) => useCodeStudioLspStore.setState({ onBattery: value }))
  }, [resourceMode])
  const authorized = session.project.authorization === 'tooling-permitted'
  const running = execution?.status === 'running'
  // Seleziona l'array stabile per sessione: un `.filter` dentro il selettore
  // restituirebbe un nuovo array a ogni render (Zustand 5 / useSyncExternalStore
  // lo vede come snapshot diverso) e causerebbe un loop infinito (React #185).
  const sessionTasks = useCodeStudioTasksStore((state) => state.tasks[session.id])
  const tasks = useMemo(() => (sessionTasks ?? []).filter((task) => task.status === 'running'), [sessionTasks])
  const themes = useThemesStore((state) => state.themes)
  const activeThemeId = useThemesStore((state) => state.activeThemeId)
  const { applyTheme } = useThemeContext()
  const activeTheme = themes.find((theme) => theme.id === activeThemeId)
  const themeMode = inferThemeMode(activeTheme)
  const applyThemeMode = (mode: 'light' | 'dark') => {
    const preferredId = mode === 'light' ? 'builtin-light' : 'builtin-dark'
    const next = themes.find((theme) => theme.id === preferredId)
      ?? themes.find((theme) => inferThemeMode(theme) === mode)
    if (next) applyTheme(next)
  }

  const bar = useRef<HTMLDivElement>(null)
  const [layout, setLayout] = useState<ReturnType<typeof statusLayout>>('normal')
  useEffect(() => {
    if (!bar.current || typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(([entry]) => setLayout(statusLayout(entry.contentRect.width)))
    observer.observe(bar.current)
    return () => observer.disconnect()
  }, [])
  const expanded = layout === 'expanded'
  const wide = expanded || layout === 'wide'
  const compact = layout === 'small' || layout === 'compact'
  const serverLabel = localAnalysisLabel(webLanguage, lspState, languageServerLabel(lspState, serverName, webServer ? webServer.version : status?.version))
  const serverAction = webLanguage ? () => void useIdeLanguageServersStore.getState().restart(session.id, webLanguage) : onLanguageServer
  const serverTitle = webServer ? webServer.error || 'Click to restart' : status?.error || 'Click for start, restart or log'
  const preview = <CodeStudioPreviewStatus sessionId={session.id} className={ITEM} />
  const git = <button type="button" aria-label="Git" onClick={() => showToolWindow('git')} title="Open project Git" className={ITEM}><GitBranch size={14} />Git</button>
  const copilot = <CodeStudioCopilotStatus className={ITEM} />
  const sdk = <CodeStudioToolchainSwitcher sessionId={session.id} toolchain={toolchain} className={ITEM} onManage={onManageToolchains} />
  const security = <button type="button" onClick={() => showToolWindow('vulns')} title="Security: code scan and known vulnerabilities" className={ITEM}><ShieldAlert size={14} />Security</button>
  return (
    <div ref={bar} className="code-studio-statusbar" data-layout={layout}>
      <button type="button" aria-label={`Problems: ${counts.errors} errors, ${counts.warnings} warnings`} onClick={() => showToolWindow('problems')} title="Problems · Alt+6" className={`${ITEM} gs-diagnostics`}>
        <span className={counts.errors ? 'text-danger' : ''}><AlertCircle size={14} />{counts.errors}</span>
        <span className={counts.warnings ? 'text-warning' : ''}><AlertTriangle size={14} />{counts.warnings}</span>
      </button>
      <div className="gs-status-activity">
        <CodeStudioRemoteIndicator session={session} />
        {execution && (
          <span className={`flex shrink-0 items-center gap-1.5 whitespace-nowrap px-1.5 ${running ? 'text-success' : ''}`} title={execution.command}>
            <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${running ? 'animate-pulse bg-success' : execution.status === 'failed' ? 'bg-danger' : 'bg-text-4'}`} aria-hidden="true" />
            {execution.kind} · {execution.status}
          </span>
        )}
        {tasks.slice(0, 2).map((task) => (
          <span key={task.id} role="status" className="flex shrink-0 items-center gap-1 whitespace-nowrap px-1.5 text-accent" title={task.label}>
            <Loader2 size={11} className="animate-spin" aria-hidden="true" />
            <span className="max-w-40 truncate">{task.label}</span>
          </span>
        ))}
        {tasks.length > 2 && <span className="shrink-0 text-text-4">+{tasks.length - 2}</span>}
        {watcher?.limited && (
          <button type="button" onClick={() => void useCodeStudioStore.getState().refreshProject()} title={`Watching ${watcher.directories} of ${watcher.limit}+ folders: changes made outside Code Studio in the others are not detected automatically. Click to re-read the project from disk.`} className="flex shrink-0 items-center gap-1 whitespace-nowrap px-1.5 text-warning hover:underline">
            <EyeOff size={12} /> Partially watched · {watcher.directories}/{watcher.limit} · Refresh
          </button>
        )}
        {lowResource && (
          <button
            type="button"
            onClick={() => void useCodeStudioLowResources.getState().deactivate('normal')}
            title={`Low-resource mode${resourceMode === 'auto' ? ' (on battery)' : ''}: optional editor features are paused; language servers stay available. Click to restore services.`}
            className="flex shrink-0 items-center gap-1 whitespace-nowrap rounded px-1.5 text-warning hover:bg-surface-3"
          >
            {resourceMode === 'auto' ? <BatteryLow size={12} /> : <Gauge size={12} />} Low-resource
          </button>
        )}
      </div>
      {layout !== 'small' && <div className="gs-status-group">
        {showLsp && <button type="button" className={ITEM} onClick={serverAction} aria-label={serverLabel} title={`${serverLabel} · ${serverTitle}`}>
          {lspState === 'starting' || progress ? <Loader2 size={13} className="animate-spin" /> : <span aria-hidden className={`gs-server-dot ${lspTone}`} />}
          <span className="max-w-36 truncate">{compact || serverName.length > 19 ? 'LSP' : serverName}</span>
        </button>}
        {expanded && showGo && sdk}
        {git}
        {!compact && preview}
        {wide && security}
        {expanded && copilot}
      </div>}
      <CodeStudioChromeDisclosure className="code-studio-status-details" label="Editor tools and project settings" title="Editor tools and project settings" icon={<><PanelsTopLeft size={14} /><span>Tools</span><ChevronUp size={12} /></>}>
      <CodeStudioStatusPopover>
      <section className="code-studio-status-section" aria-label="Language">
      <h4>Language</h4>
      {showLsp && <div data-status-item data-search="language server lsp restart log"><button type="button" onClick={serverAction} title={serverTitle} className={`${ITEM} ${lspTone}`}>
        {lspState === 'starting' || progress ? <Loader2 size={12} className="animate-spin" /> : <span className={`h-1.5 w-1.5 rounded-full ${lspState === 'ready' ? 'bg-success' : lspState === 'crashed' ? 'bg-danger' : 'bg-text-4'}`} aria-hidden="true" />}
        <span className="max-w-56 truncate">{progress ? `${progress.title ?? serverName}${progress.message ? `: ${progress.message}` : ''}${progress.percentage !== undefined ? ` ${progress.percentage}%` : ''}` : serverLabel}</span>
      </button></div>}
      {showGo && <div data-status-item data-search="lint linter golangci"><button type="button" onClick={onLinter} title={lint?.error || linter?.error || (linter?.available ? `Run ${linter.kind}${linter.configPath ? ` with ${linter.configPath}` : ''} · Ctrl/Cmd+Alt+Shift+L` : 'Install a linter from the Go menu')} className={`${ITEM} ${lint?.error ? 'text-danger' : linter?.available ? '' : 'text-text-4'}`}>
        {lint?.running ? <Loader2 size={12} className="animate-spin" /> : <ScanSearch size={12} />}
        {lint?.running ? `${linter?.kind ?? 'lint'}…` : linter?.available ? `${linter.kind}${lint?.result ? ` · ${lint.result.issueCount}${lint.result.changedOnly ? ' in changed files' : ''}${lint.result.baselined ? ` (+${lint.result.baselined} in baseline)` : ''}` : ''}` : 'No linter'}
      </button></div>}
      {showGo && !expanded && <div data-status-item data-search="go version toolchain sdk">{sdk}</div>}
      </section>
      <section className="code-studio-status-section" aria-label="Tools">
      <h4>Tools</h4>
      {compact && <div data-status-item data-search="live preview server">{preview}</div>}
      {layout === 'small' && <div data-status-item data-search="git version control">{git}</div>}
      {goModules(session.project).length > 0 && (
        <div data-status-item data-search="go optimization profiling escape analysis struct layout"><button type="button" aria-label="Go optimization" onClick={() => showToolWindow('go')} title="Go optimization · profiling, escape analysis, struct layout and tools · Alt+0" className={`${ITEM} gap-1`}>
          <Flame size={12} />Go optimization
        </button></div>
      )}
      <div data-status-item data-search="trace go trace.out"><button type="button" onClick={() => showToolWindow('trace')} title="Go trace (trace.out)" className={`${ITEM} gap-1`}><Activity size={12} />Trace</button></div>
      <div data-status-item data-search="sonar sonarqube quality"><button type="button" onClick={() => showToolWindow('sonar')} title="SonarQube (optional)" className={`${ITEM} gap-1`}><ShieldCheck size={12} />SonarQube</button></div>
      {!wide && <div data-status-item data-search="security vulnerabilities scan govulncheck">{security}</div>}
      {!expanded && <div data-status-item data-search="copilot ai">{copilot}</div>}
      </section>
      <section className="code-studio-status-section" aria-label="Project">
      <h4>Project</h4>
      <div data-status-item data-search="theme appearance light dark"><div className="flex items-center gap-1" role="group" aria-label="Code Studio appearance">
        <span className="mr-auto text-text-3">Theme</span>
        <button type="button" onClick={() => applyThemeMode('light')} aria-label="Light theme" aria-pressed={themeMode === 'light'} title="Light theme" className={`${ITEM} h-6 px-1.5 ${themeMode === 'light' ? 'bg-surface-3 text-accent' : ''}`}><Sun size={12} /></button>
        <button type="button" onClick={() => applyThemeMode('dark')} aria-label="Dark theme" aria-pressed={themeMode === 'dark'} title="Dark theme" className={`${ITEM} h-6 px-1.5 ${themeMode === 'dark' ? 'bg-surface-3 text-accent' : ''}`}><Moon size={12} /></button>
      </div></div>
      <div data-status-item data-search="trust trusted restricted authorization permit tools"><button type="button" onClick={() => onSetAuthorization(!authorized)} aria-pressed={authorized} title={isRemoteSessionId(session.id) ? (authorized ? 'Tools, runs and terminals on the server are permitted. Click to revoke; open ones are closed.' : 'Permit tools, runs and terminals on the server; nothing starts automatically') : authorized ? 'Local project tools are permitted. Click to revoke.' : 'Permit local project tools; nothing starts automatically'} className={`${ITEM} ${authorized ? 'text-success' : 'text-warning'}`}>
        {authorized ? <ShieldCheck size={12} /> : <LockKeyhole size={12} />}{authorized ? 'Trusted' : 'Restricted'}
      </button></div>
      </section>
      </CodeStudioStatusPopover>
      </CodeStudioChromeDisclosure>
      {!authorized && <button type="button" onClick={() => onSetAuthorization(true)} title="Review project trust" aria-label="Restricted project. Review trust" className={`${ITEM} text-warning`}><LockKeyhole size={14} />{!compact && 'Restricted'}</button>}
      {wide && <button type="button" className={ITEM} onClick={() => applyThemeMode(themeMode === 'dark' ? 'light' : 'dark')}
        aria-label={themeMode === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'} title="Switch light / dark theme">
        {themeMode === 'dark' ? <Sun size={14} /> : <Moon size={14} />}
      </button>}
      <CodeStudioDocumentStatus />
      {!documentInfo && <span className={LABEL}>{!profile.hasGo ? (profile.primaryLanguage ? IDE_LANGUAGE_NAMES[profile.primaryLanguage] ?? profile.primaryLanguage : 'Folder') : goProjectLayout(session.project).goWorkPath ? 'go.work' : goProjectLayout(session.project).goModPath ? 'go.mod' : 'Go folder'}</span>}
    </div>
  )
}
