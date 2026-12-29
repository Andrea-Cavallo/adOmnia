import { applies, useLiveGit } from '@/lib/git/liveActivity'
import { GitActivity, GitWatch, servicePath } from '../GitActivity'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { ExternalLink, CircleCheck, CircleDot, GitBranch, Layers, Square } from 'lucide-react'
import { Browser } from '@wailsio/runtime'
import * as GitSync from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/gitsync'
import { useAppStore } from '@/stores/app'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useCodeStudioVCSStore } from '@/stores/codeStudioVcs'
import { useEnvironmentsStore } from '@/stores/environments'
import { APP_VERSION } from '@/lib/buildInfo'
import { useUiTranslation } from '@/lib/uiI18n'
import { openEnvironmentManager } from '@/components/environment/EnvironmentManagerHost'
import { isRemoteSessionId } from '@/lib/code-studio/remoteSession'
import { hubServices } from '@/lib/code-studio/hubServices'
import { workspaceServices } from '@/lib/devsession/workspaceFlow'
import { useDevSessionStore } from '@/stores/devSession'
import { parseLogLine, remoteLabel, type HubCommit } from './hubCommit'

/** Services of the open project started from Code Studio (Run/Debug), out of the project's units. */
export function Services({ italian }: { italian: boolean }) {
  const sessionId = useCodeStudioStore(s => s.activeSessionId)
  const units = useCodeStudioStore(s => s.sessions.find(item => item.id === s.activeSessionId)?.project.units)
  const executions = useCodeStudioStore(s => s.executions)
  const liveSessions = useDevSessionStore(s => s.sessions)
  const { running, total } = useMemo(() => {
    const live = sessionId ? workspaceServices(liveSessions, sessionId).map(session => session.service) : []
    return hubServices(units ?? [], executions, sessionId, live)
  }, [units, executions, sessionId, liveSessions])
  if (!sessionId) return <><strong>—</strong><small>{italian ? 'Apri un progetto in Code Studio' : 'Open a project in Code Studio'}</small></>
  return <>
    <strong>{running.length} / {total}</strong>
    <small title={running.join(', ')}>{running.join(' · ') || (italian ? 'Nessun servizio avviato da Code Studio' : 'None started from Code Studio')}</small>
  </>
}

async function openStudioProject(fallbackRoot?: string) {
  useAppStore.getState().setActiveRail('codestudio')
  const studio = useCodeStudioStore.getState()
  if (!studio.activeSessionId && fallbackRoot) await studio.openProject(fallbackRoot)
}

async function runProjectBuild(fallbackRoot?: string) {
  await openStudioProject(fallbackRoot)
  const sessionId = useCodeStudioStore.getState().activeSessionId
  if (!sessionId) return
  await useCodeStudioStore.getState().startRun('build', { target: '.' })
}

export function Build({ italian, root }: { italian: boolean; root?: string }) {
  const sessionId = useCodeStudioStore(s => s.activeSessionId)
  const build = useCodeStudioStore(s => s.executions.findLast(e => e.sessionId === s.activeSessionId && e.kind === 'build'))
  if (!build) {
    const canRun = Boolean(sessionId || root)
    return <>
      <strong>—</strong>
      <small>
        {italian ? 'Nessuna build' : 'No build yet'}
        {canRun && <> · <button type="button" className="hub-text-link" onClick={() => void runProjectBuild(root)}>{italian ? 'Esegui' : 'Run'} ↗</button></>}
      </small>
    </>
  }
  return <><strong title={build.status}>{build.status}</strong><small title={build.command}>{build.command}</small></>
}

export interface HubProjectFallback { name: string; root: string }

/** Git facts read once per root: last commit and the remote's web address. */
function useRepoFacts(root: string, head: string | undefined, nonce: number) {
  const [facts, setFacts] = useState<{ root: string; commit: HubCommit | null; remote: string }>({ root: '', commit: null, remote: '' })
  useEffect(() => {
    if (!root) return
    let alive = true
    // Not a repository (or git missing) leaves the cells empty: the Hub never shows a raw git error.
    Promise.all([
      GitSync.Log(root, 1).then(raw => parseLogLine((JSON.parse(raw) as string[])[0])).catch(() => null),
      GitSync.RemoteWebURL(root).catch(() => ''),
    ]).then(([commit, remote]) => { if (alive) setFacts({ root, commit, remote }) })
    return () => { alive = false }
  }, [root, head, nonce])
  return facts.root === root ? facts : { root, commit: null, remote: '' }
}

function syncLabel(status: { ahead: number; behind: number; changes: unknown[]; conflicts: number } | null | undefined, italian: boolean) {
  if (!status) return null
  if (status.conflicts) return { ok: false, text: italian ? `${status.conflicts} conflitti` : `${status.conflicts} conflicts` }
  const parts = [
    status.behind && `↓${status.behind}`,
    status.ahead && `↑${status.ahead}`,
    status.changes.length && (italian ? `${status.changes.length} modifiche` : `${status.changes.length} changes`),
  ].filter(Boolean)
  return parts.length ? { ok: false, text: parts.join(' · ') } : { ok: true, text: italian ? 'Aggiornato' : 'Up to date' }
}

/** Live services of the open project, inline in the Current Project header. */
function HubLiveServices({ italian }: { italian: boolean }) {
  const sessionId = useCodeStudioStore(s => s.activeSessionId)
  const liveSessions = useDevSessionStore(s => s.sessions)
  const stop = useDevSessionStore(s => s.stop)
  const services = useMemo(() => {
    const scoped = sessionId ? workspaceServices(liveSessions, sessionId) : []
    if (scoped.length > 0) return scoped
    return Object.values(liveSessions).filter(session => !session.endedAt).sort((left, right) => left.service.localeCompare(right.service))
  }, [liveSessions, sessionId])
  if (services.length === 0) return null
  return (
    <div className="hub-live" aria-label={italian ? 'Servizi in esecuzione' : 'Running services'}>
      {services.map(session => (
        <span key={session.id} className="hub-live-item">
          <i className="hub-live-dot" data-state={session.state} aria-hidden="true" />
          <button type="button" className="hub-live-name" onClick={() => useAppStore.getState().setActiveRail('codestudio')} title={session.service}>
            {session.service}
          </button>
          {!isRemoteSessionId(session.goSessionId) && <GitActivity path={servicePath(session)} compact />}
          {session.port ? <span className="hub-live-port">:{session.port}</span> : null}
          <button
            type="button"
            className="hub-live-stop"
            aria-label={italian ? `Ferma ${session.service}` : `Stop ${session.service}`}
            title={italian ? `Ferma ${session.service}` : `Stop ${session.service}`}
            onClick={() => void stop(session.id)}
          >
            <Square size={8} fill="currentColor" />
          </button>
        </span>
      ))}
    </div>
  )
}

/** Current Project card: the open Code Studio project (or the last one used) with its git state. */
function HubGitUpdates() {
  const sessions = useCodeStudioStore(s => s.sessions)
  const notices = useLiveGit(s => s.notices)
  const projects = new Map<string, string>()
  for (const session of sessions) if (!isRemoteSessionId(session.id)) projects.set(session.project.rootPath, session.project.name)
  const updated = [...projects].filter(([root]) => notices.some(n => applies(n, root)))
  return <>
    {[...projects.keys()].map(path => <GitWatch key={path} path={path} />)}
    {!!updated.length && <div className="hub-git-updates">
      {updated.map(([root, name]) => <div key={root} title={root}>{name}<GitActivity path={root} /></div>)}
    </div>}
  </>
}

export function HubProjectCard({ fallback, italian, children }: { fallback: HubProjectFallback | null; italian: boolean; children: ReactNode }) {
  const session = useCodeStudioStore(s => s.sessions.find(item => item.id === s.activeSessionId))
  const status = useCodeStudioVCSStore(s => (session ? s.status[session.id] : null))
  const refresh = useCodeStudioVCSStore(s => s.refreshStatus)
  const checkout = useCodeStudioVCSStore(s => s.checkout)
  const sessionId = session?.id
  const [repoNonce, setRepoNonce] = useState(0)
  const [inited, setInited] = useState(false)
  useEffect(() => { if (sessionId) void refresh(sessionId) }, [sessionId, refresh])
  const name = session?.project.name ?? fallback?.name ?? ''
  // A folder on a server is not a path of this computer: only its session-scoped repository root reaches Git.
  const onServer = isRemoteSessionId(sessionId)
  const root = status?.repoRoot || (onServer ? '' : session?.project.rootPath || fallback?.root || '')
  const shownRoot = onServer ? session?.project.rootPath ?? '' : root
  const { commit, remote } = useRepoFacts(root, status?.head, repoNonce)
  const sync = syncLabel(status, italian)
  const branches = status?.branches?.length ? status.branches : status?.branch ? [status.branch] : []
  const openProject = async () => {
    useAppStore.getState().setActiveRail('codestudio')
    if (!session && fallback) await useCodeStudioStore.getState().openProject(fallback.root)
  }
  const initRepo = async () => {
    if (!root || onServer) return
    try {
      await GitSync.InitRepo(JSON.stringify({ repoPath: root, branch: 'main' }))
      setInited(true)
      setRepoNonce(value => value + 1)
      if (sessionId) void refresh(sessionId)
    } catch {
      // The Hub keeps the empty commit cell: a raw git error does not belong here.
    }
  }

  return (
    <section className="hub-overview">
      <header className="hub-project">
        <h2 className="hub-project-title">{italian ? 'Progetto corrente' : 'Current Project'}</h2>
        <div className="hub-project-name">
          <button type="button" onClick={() => void openProject()} title={shownRoot}>
            <strong>{name || (italian ? 'Nessun progetto' : 'No project')}</strong>
            <i className="hub-signal-dot" aria-hidden="true" />
          </button>
          {remote
            ? <button type="button" onClick={() => { if (/^https?:\/\//i.test(remote)) void Browser.OpenURL(remote) }}><GitBranch size={15} />{remoteLabel(remote)}</button>
            : <span><GitBranch size={15} />{shownRoot || (italian ? 'Apri un progetto in Code Studio' : 'Open a project in Code Studio')}</span>}
        </div>
        {!onServer && <GitActivity path={session?.project.rootPath || root} watch />}
        {sessionId && branches.length > 0 && (
          <label className="hub-branch">
            <GitBranch size={16} />
            <select aria-label={italian ? 'Branch' : 'Branch'} value={status?.branch ?? ''} onChange={e => void checkout(sessionId, e.target.value)}>
              {branches.map(branch => <option key={branch} value={branch}>{branch}</option>)}
            </select>
          </label>
        )}
        <HubLiveServices italian={italian} />
        {sync && <span className="hub-sync" data-ok={sync.ok}>{sync.ok ? <CircleCheck size={20} /> : <CircleDot size={20} />}{sync.text}</span>}
        <button type="button" className="hub-open-project" title={italian ? 'Apri in Code Studio' : 'Open in Code Studio'} onClick={() => void openProject()}><ExternalLink size={14} /></button>
      </header>
      <HubGitUpdates />
      <div className="hub-stats">
        {children}
        <div><div>{italian ? 'Ultimo commit' : 'Last Commit'}
          <strong>{commit?.age ?? '—'}</strong>
          <small title={commit ? `${commit.hash} ${commit.subject}` : undefined}>
            {commit?.subject ?? (italian ? 'Nessun commit' : 'No commits')}
            {!commit && root && !onServer && !inited && <> · <button type="button" className="hub-text-link" onClick={() => void initRepo()}>{italian ? 'Inizializza' : 'Init'} ↗</button></>}
          </small></div>
          {commit && <i className="hub-signal-dot hub-commit-dot" aria-hidden="true" />}</div>
      </div>
    </section>
  )
}

export function HubContext() {
  const tr = useUiTranslation()
  const id = useCodeStudioStore(s => s.activeSessionId)
  const branch = useCodeStudioVCSStore(s => id && s.status[id]?.branch)
  const env = useEnvironmentsStore(s => s.environments.find(e => e.id === s.activeEnvId)?.name)
  return <div className="hub-context">
    <span>adOmnia {APP_VERSION}</span>
    {branch && <span><GitBranch size={16} />{branch}</span>}
    <span><button type="button" className="hub-context-env" onClick={openEnvironmentManager}
      title={tr('Open environment matrix')}><Layers size={16} />{env ?? tr('Environments')}</button></span>
  </div>
}
