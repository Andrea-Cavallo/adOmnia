import { useCallback, useEffect, useRef, useState } from 'react'
import { Cog, Loader2 } from 'lucide-react'
import { BLOOD_LANGUAGE_ID } from '@/components/ide/languages/blood'
import { getBloodToolchains, installBloodToolchain, pinBloodToolchain, previewBloodToolchainInstall, type BloodToolchainReport } from '@/lib/code-studio-api'
import { serverEntry, useIdeLanguageServersStore } from '@/stores/ideLanguageServers'
import { CodeStudioButton, CodeStudioModal } from './CodeStudioModal'
import { runVisibleInstall, type VisibleInstall } from './codeStudioVisibleInstall'

type BloodProject = BloodToolchainReport['projects'][number]

const VERSION = /^\d+\.\d+\.\d+$/

let openRequest: ((sessionId: string) => void) | null = null

/** Opens the Blood version choice of a project. */
export function openBloodToolchainDialog(sessionId: string): void {
  openRequest?.(sessionId)
}

/** A running server keeps the version it started with. */
function restartServer(sessionId: string): void {
  const store = useIdeLanguageServersStore.getState()
  const { state } = serverEntry(store, sessionId, BLOOD_LANGUAGE_ID)
  if (state !== 'stopped' && state !== 'missing') void store.restart(sessionId, BLOOD_LANGUAGE_ID)
}

function installTarget(sessionId: string, version: string): VisibleInstall {
  return {
    preview: () => previewBloodToolchainInstall(sessionId, version),
    install: () => installBloodToolchain(sessionId, version, true),
    confirmLabel: 'Install',
    done: version ? `Blood ${version} is installed.` : 'Blood is installed.',
    onDone: () => {
      // First the running server, then the missing one: toolInstalled starts it, and it must not start twice.
      restartServer(sessionId)
      useIdeLanguageServersStore.getState().toolInstalled(sessionId, [BLOOD_LANGUAGE_ID])
    },
  }
}

function pinTarget(sessionId: string, project: BloodProject, version: string): VisibleInstall {
  return {
    preview: () => Promise.resolve({
      title: `Use Blood ${version} in this project?`, command: `blood toolchain use ${version}`,
      note: `This edits ${project.manifest}. Everyone who builds this project then uses Blood ${version}.`,
      task: 'use-blood-toolchain', label: `Choosing Blood ${version}`,
    }),
    install: () => pinBloodToolchain(sessionId, project.module, version, true),
    confirmLabel: 'Use this version',
    done: `This project now uses Blood ${version}.`,
    onDone: () => restartServer(sessionId),
  }
}

/** Blood versions of this machine and the one a project uses. Every change is confirmed and runs in the Run console. */
export function CodeStudioBloodToolchain() {
  const [sessionId, setSessionId] = useState<string | null>(null)
  const [report, setReport] = useState<BloodToolchainReport | null>(null)
  const [projectIndex, setProjectIndex] = useState(0)
  const [version, setVersion] = useState('')
  const [error, setError] = useState('')
  const request = useRef(0)

  const load = useCallback(async (id: string) => {
    const current = ++request.current
    setReport(null)
    setError('')
    try {
      const loaded = await getBloodToolchains(id)
      if (current === request.current) setReport(loaded)
    } catch (reason) {
      if (current === request.current) setError(reason instanceof Error ? reason.message : String(reason))
    }
  }, [])

  useEffect(() => {
    openRequest = (id) => {
      setSessionId(id)
      setProjectIndex(0)
      setVersion('')
      void load(id)
    }
    return () => { openRequest = null }
  }, [load])

  const close = () => {
    request.current++
    setSessionId(null)
  }

  const run = (target: VisibleInstall) => {
    if (!sessionId) return
    const opened = request.current
    void runVisibleInstall(sessionId, {
      ...target,
      onDone: () => {
        target.onDone?.()
        if (opened === request.current) void load(sessionId)
      },
    })
  }

  const project: BloodProject | undefined = report?.projects[projectIndex]
  const pinned = project?.pinned ?? ''
  const pinnedMissing = !!report?.installed && pinned !== '' && !report.toolchains.some((item) => item.version === pinned)
  const requested = version.trim()
  const unpinned = project ? 'The project does not choose a version' : undefined
  const subtitle = pinned ? `The project uses Blood ${pinned}` : unpinned

  return (
    <CodeStudioModal
      open={!!sessionId}
      onClose={close}
      title="Blood Version"
      subtitle={subtitle}
      icon={Cog}
      size="lg"
      divided
      flush
      top
    >
      {report && report.projects.length > 1 && (
        <label className="flex items-center gap-2 border-b border-border-1 px-3 py-2 text-[11px] text-text-3">
          Project
          <select aria-label="Blood project" className="gs-input min-w-0 flex-1 text-[11px]" value={projectIndex} onChange={(event) => setProjectIndex(Number(event.target.value))}>
            {report.projects.map((item, index) => <option key={item.module} value={index}>{item.module || 'Project root'}</option>)}
          </select>
        </label>
      )}
      <div className="gs-list max-h-[60vh] overflow-auto">
        {!report && !error && <p className="flex items-center gap-2 px-3 py-3 text-[11px] text-text-3"><Loader2 size={12} className="animate-spin" /> Looking for Blood versions…</p>}
        {error && sessionId && (
          <div className="flex items-center gap-2 px-3 py-3 text-[11px] text-danger">
            <span className="flex-1">{error}</span>
            <CodeStudioButton small onClick={() => void load(sessionId)}>Try again</CodeStudioButton>
          </div>
        )}
        {report && !report.installed && sessionId && (
          <div className="flex items-center gap-2 px-3 py-3 text-[11px] text-text-3">
            <span className="flex-1">Blood is not installed on this machine.</span>
            <CodeStudioButton small onClick={() => run(installTarget(sessionId, ''))}>Install Blood…</CodeStudioButton>
          </div>
        )}
        {report?.installed && report.toolchains.length === 0 && (
          <p className="px-3 py-3 text-[11px] text-text-3">No version installed side by side. Blood itself works: this list has only the versions in its toolchains folder.</p>
        )}
        {report?.toolchains.map((item) => (
          <div key={item.version} data-testid="blood-version" className="gs-list-row">
            <span className="w-28 shrink-0 font-mono text-[12px] text-text-1">{item.version}</span>
            <span className="flex min-w-0 flex-1 items-center gap-1">
              {item.version === pinned && <span className="gs-badge text-success">this project</span>}
              {item.active && <span className="gs-badge">on PATH</span>}
              {item.default && <span className="gs-badge">default</span>}
            </span>
            {sessionId && project?.manifest && item.version !== pinned && (
              <CodeStudioButton small variant="ghost" aria-label={`Use Blood ${item.version} in this project`} onClick={() => run(pinTarget(sessionId, project, item.version))}>Use in this project…</CodeStudioButton>
            )}
          </div>
        ))}
        {pinnedMissing && sessionId && (
          <div className="flex items-center gap-2 px-3 py-3 text-[11px] text-warning">
            <span className="flex-1">The project asks for Blood {pinned}, which is not in the list.</span>
            <CodeStudioButton small onClick={() => run(installTarget(sessionId, pinned))}>Install {pinned}…</CodeStudioButton>
          </div>
        )}
      </div>
      {report?.installed && sessionId && (
        <div className="flex items-center gap-2 border-t border-border-1 px-3 py-2">
          <input aria-label="Blood version" value={version} onChange={(event) => setVersion(event.target.value)} placeholder="0.0.30" className="gs-input w-28 font-mono text-[11px]" />
          <CodeStudioButton small variant="ghost" disabled={!VERSION.test(requested)} onClick={() => run(installTarget(sessionId, requested))}>Install version…</CodeStudioButton>
        </div>
      )}
      <p className="border-t border-border-1 px-3 py-2 text-[10.5px] text-text-4">
        {project?.manifest ? <>The choice is saved in <span className="font-mono">{project.manifest}</span>, shared with the project.</> : 'Open a folder with package.blood to choose its version.'}
      </p>
    </CodeStudioModal>
  )
}
