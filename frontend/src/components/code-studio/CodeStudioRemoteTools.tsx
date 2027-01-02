import { useEffect, useState } from 'react'
import { AlertCircle, CheckCircle2, CircleAlert, RefreshCw } from 'lucide-react'
import type { ServerTool } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/remotessh/models'
import { installGopls } from '@/lib/code-studio-lsp-api'
import { installGoIDEDelve } from '@/lib/code-studio-debug-api'
import { useCodeStudioTasksStore } from '@/stores/codeStudioTasks'
import { useRemoteToolsStore } from '@/stores/codeStudioRemoteTools'
import { CodeStudioAlert, CodeStudioButton } from './CodeStudioModal'
import { runVisibleInstall } from './codeStudioVisibleInstall'

const PURPOSE: Record<string, string> = { go: 'Go toolchain', git: 'Version control', gopls: 'Go language server', dlv: 'Go debugger' }
const MODULES: Record<string, { module: string; install: typeof installGopls }> = {
  gopls: { module: 'golang.org/x/tools/gopls@latest', install: installGopls },
  dlv: { module: 'github.com/go-delve/delve/cmd/dlv@latest', install: installGoIDEDelve },
}

/** What the server has to build, run and debug: found there, never on this computer. */
export function CodeStudioRemoteTools({ sessionId, host, trusted }: { sessionId: string; host: string; trusted: boolean }) {
  const { tools, errors, busy, detect } = useRemoteToolsStore()
  const found = tools[sessionId] ?? []
  const error = errors[sessionId]
  const loading = !!busy[sessionId]
  useEffect(() => { if (trusted) void useRemoteToolsStore.getState().detect(sessionId) }, [sessionId, trusted])
  const goReady = found.some((tool) => tool.name === 'go' && tool.available)
  return (
    <section className="flex flex-col gap-2">
      <div className="flex items-center">
        <h3 className="gs-section-title">Tools on the server</h3>
        <CodeStudioButton small variant="ghost" className="ml-auto" icon={RefreshCw} loading={loading} disabled={!trusted} onClick={() => void detect(sessionId)}>Check again</CodeStudioButton>
      </div>
      {!trusted && <p className="text-[12px] text-text-3">Trust this remote folder to look for the tools: it runs your login shell and their version commands on the server.</p>}
      {trusted && <div className="gs-list">{found.map((tool) => <ToolRow key={`${tool.name}:${tool.override ?? ''}`} tool={tool} sessionId={sessionId} host={host} goReady={goReady} loading={loading} />)}</div>}
      {error && <CodeStudioAlert icon={AlertCircle}>{error}</CodeStudioAlert>}
    </section>
  )
}

function ToolRow({ tool, sessionId, host, goReady, loading }: { tool: ServerTool; sessionId: string; host: string; goReady: boolean; loading: boolean }) {
  const [editing, setEditing] = useState(false)
  const [path, setPath] = useState(tool.override ?? '')
  const installing = useCodeStudioTasksStore((state) => (state.tasks[sessionId] ?? []).some((task) => task.status === 'running' && task.id === `remote-${tool.name}-install`))
  const { choose, detect, installGo } = useRemoteToolsStore()
  const module = MODULES[tool.name]
  const install = () => {
    if (!module) return void installGo(sessionId, host)
    void runVisibleInstall(sessionId, {
      preview: async () => ({
        title: `Install ${tool.name} on ${host}?`, command: `go install ${module.module}`,
        note: 'It runs on the server and installs into ~/.adomnia-server/tools. An older compatible version is used when the Go of the server needs it. Output appears in the Run console.',
        task: `remote-${tool.name}-install`, label: `Installing ${tool.name}…`,
      }),
      install: () => module.install(sessionId), confirmLabel: 'Install on Server', initialFocus: 'confirm', done: `${tool.name} is installed on ${host}`,
      onDone: () => void detect(sessionId),
    })
  }
  return (
    <div className="gs-list-row flex-wrap">
      {tool.available ? <CheckCircle2 size={15} className="shrink-0 text-success" aria-hidden="true" /> : <CircleAlert size={15} className="shrink-0 text-warning" aria-hidden="true" />}
      <div className="min-w-0 flex-1">
        <div className="font-medium text-text-1">{tool.name} <span className="font-normal text-text-4">· {PURPOSE[tool.name]}{tool.version ? ` · ${tool.version}` : ''}{tool.source ? ` (${tool.source})` : ''}</span></div>
        {tool.available
          ? <div className="gs-mono truncate text-[11px] text-text-4" title={tool.binary}>{tool.binary}</div>
          : <div className="text-[11px] text-text-3">{tool.error} <span className="gs-mono break-all text-text-4">Searched: {tool.searched.join(', ') || '—'}</span>{tool.name === 'git' && ' Install it with the package manager of the server.'}</div>}
      </div>
      <div className="flex items-center gap-1">
        {!tool.available && !tool.override && tool.name !== 'git' && (
          <CodeStudioButton small loading={installing} disabled={loading || (!!module && !goReady)} title={module && !goReady ? 'Needs Go on the server first' : undefined} onClick={install}>Install…</CodeStudioButton>
        )}
        <CodeStudioButton small variant="ghost" aria-expanded={editing} onClick={() => setEditing(!editing)}>{tool.override ? 'Change path' : 'Set path'}</CodeStudioButton>
      </div>
      {editing && (
        <form className="flex w-full gap-2 pt-1" onSubmit={(event) => { event.preventDefault(); void choose(sessionId, tool.name, path).then((ok) => { if (ok) setEditing(false) }) }}>
          <input autoFocus value={path} onChange={(event) => setPath(event.target.value)} aria-label={`Path of ${tool.name} on the server`} placeholder={`Full path on the server, e.g. /usr/local/bin/${tool.name}`} className="gs-input gs-mono flex-1" />
          <CodeStudioButton small type="submit" loading={loading} disabled={!path.trim() && !tool.override}>{path.trim() || !tool.override ? 'Use for this host' : 'Search automatically'}</CodeStudioButton>
        </form>
      )}
    </div>
  )
}
