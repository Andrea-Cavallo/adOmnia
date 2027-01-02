import { useCallback, useEffect, useState } from 'react'
import { Bug, CheckCircle2, CircleAlert, Loader2, Plug, RefreshCw } from 'lucide-react'
import { CodeStudioModal } from './CodeStudioModal'
import { runVisibleInstall } from './codeStudioVisibleInstall'
import * as GoIDEBindings from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/goide'
import type { CamelDebugStatus } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/codestudio/models'
import { useCodeStudioDebugStore } from '@/stores/codeStudioDebug'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { camelJvmCandidates, CAMEL_DEBUG_JMX_URL, camelRunHint } from '@/lib/code-studio/camelDebug'

let openRequest: ((sessionId: string) => void) | null = null

/** Apre il collegamento del route debugger Camel a un'applicazione in esecuzione. */
export function openCamelDebug(sessionId: string): void {
  openRequest?.(sessionId)
}

/**
 * Route debugger Camel in tre passi: il Camel Debug Adapter installato (download visibile), camel-debug nel build
 * del modulo (aggiunto solo con anteprima del diff), la JVM a cui collegarsi. Poi la sessione è quella del
 * debugger di sempre: breakpoint sulle righe della DSL, step nodo per nodo, Exchange negli scope.
 */
export function CodeStudioCamelDebug() {
  const [sessionId, setSessionId] = useState('')
  const [status, setStatus] = useState<CamelDebugStatus | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState('')
  const [jmxUrl, setJmxUrl] = useState(CAMEL_DEBUG_JMX_URL)

  const load = useCallback((id: string) => {
    setError('')
    GoIDEBindings.CamelDebugStatus(id).then(
      (value) => setStatus(value),
      (reason: unknown) => setError(reason instanceof Error ? reason.message : String(reason)),
    )
  }, [])

  useEffect(() => {
    openRequest = (id) => { setSessionId(id); setStatus(null); setBusy(''); load(id) }
    return () => { openRequest = null }
  }, [load])

  const close = () => setSessionId('')
  const install = () => void runVisibleInstall(sessionId, {
    preview: () => GoIDEBindings.PreviewCamelDebuggerInstall(sessionId),
    install: () => GoIDEBindings.InstallCamelDebugger(sessionId, true),
    confirmLabel: 'Install debugger',
    initialFocus: 'confirm',
    done: 'Camel route debugger installed.',
    onDone: () => load(sessionId),
  })
  const addDependency = async (root: string) => {
    setBusy(root)
    try {
      const change = await GoIDEBindings.CamelDebugSetup(sessionId, root)
      useCodeStudioLspStore.setState({ pendingChange: change })
      close()
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason))
    } finally {
      setBusy('')
    }
  }
  const attach = async (target: { pid?: number; jmxUrl?: string; display?: string }, key: string) => {
    setBusy(key); setError('')
    try {
      await useCodeStudioDebugStore.getState().startCamel(sessionId, target)
      close()
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason))
    } finally {
      setBusy('')
    }
  }

  const modulesReady = status ? status.modules.every((module) => module.missing.length === 0) : false
  const jvms = status ? camelJvmCandidates(status.jvms ?? []) : []
  const canAttach = !!status?.installed && !status.javaError

  return (
    <CodeStudioModal open={!!sessionId} onClose={close} title="Debug Camel routes" subtitle="Stop a running Camel application on route nodes and inspect the Exchange" icon={Bug} size="lg">
      {!status && !error && <p className="flex items-center gap-2 px-4 py-6 text-xs text-text-3"><Loader2 size={14} className="animate-spin" />Checking the project…</p>}
      {error && <p className="mx-4 mt-3 rounded border border-danger/40 bg-danger/10 px-3 py-2 text-xs text-danger">{error}</p>}
      {status && (
        <ol className="space-y-4 px-4 py-3 text-xs">
          <Step done={status.installed && !status.javaError} title="1 · Camel route debugger">
            {status.installed
              ? <p className="text-text-3">Installed in adOmnia&apos;s tools folder.</p>
              : <button type="button" onClick={install} className="gs-btn gs-btn-primary h-7">Install Camel debugger…</button>}
            {status.javaError && <p className="mt-1 text-warning">{status.javaError}</p>}
          </Step>

          <Step done={modulesReady} title="2 · camel-debug in the application">
            {status.modules.length === 0 && <p className="text-text-3">No Camel module found in the build files.</p>}
            <ul className="space-y-1">
              {status.modules.map((module) => (
                <li key={module.root} className="flex items-center gap-2">
                  <span className="font-mono text-text-2">{module.root === '.' ? module.buildFile : module.root}</span>
                  <span className="gs-badge">{module.runtime}</span>
                  {module.missing.length === 0
                    ? <span className="ml-auto flex items-center gap-1 text-success"><CheckCircle2 size={12} />ready</span>
                    : (
                      <button type="button" disabled={busy === module.root} onClick={() => void addDependency(module.root)} className="gs-btn ml-auto h-6 px-2 text-[11px]" title="Shows the change to the build file before writing it">
                        {busy === module.root && <Loader2 size={11} className="animate-spin" />}Add {module.missing.map((item) => item.artifactId).join(', ')}…
                      </button>
                    )}
                </li>
              ))}
            </ul>
            <p className="mt-1.5 text-text-4">Development only: keep it out of production builds. After adding it, restart the application ({camelRunHint(status.modules)}).</p>
          </Step>

          <Step done={false} title="3 · Attach to the running application">
            <div className="mb-1 flex items-center gap-2 text-text-4">
              <span>Local JVMs</span>
              <button type="button" onClick={() => load(sessionId)} className="code-studio-icon-button h-5 w-5" aria-label="Refresh the JVM list"><RefreshCw size={11} /></button>
            </div>
            {status.jvmError && <p className="text-warning">{status.jvmError}</p>}
            {jvms.length === 0 && !status.jvmError && <p className="text-text-3">No running JVM. Start the application from Run, then refresh.</p>}
            <ul className="space-y-1">
              {jvms.map(({ jvm, likely }) => (
                <li key={jvm.pid} className="flex items-center gap-2">
                  <span className="w-14 shrink-0 font-mono text-text-3">{jvm.pid}</span>
                  <span className={`min-w-0 flex-1 truncate font-mono ${likely ? 'text-text-1' : 'text-text-3'}`} title={`${jvm.mainClass} ${jvm.args ?? ''}`}>{jvm.mainClass} {jvm.args ?? ''}</span>
                  <button type="button" disabled={!canAttach || !!busy} onClick={() => void attach({ pid: jvm.pid, display: `pid ${jvm.pid}` }, String(jvm.pid))} className={`gs-btn h-6 px-2 text-[11px] ${likely ? 'gs-btn-primary' : ''}`}>
                    {busy === String(jvm.pid) ? <Loader2 size={11} className="animate-spin" /> : <Plug size={11} />}Attach
                  </button>
                </li>
              ))}
            </ul>
            <div className="mt-2 flex items-center gap-2">
              <input value={jmxUrl} onChange={(event) => setJmxUrl(event.target.value)} aria-label="JMX URL" className="gs-input gs-mono h-7 flex-1 text-[11px]" />
              <button type="button" disabled={!canAttach || !!busy || !jmxUrl.startsWith('service:jmx:')} onClick={() => void attach({ jmxUrl, display: 'JMX' }, 'jmx')} className="gs-btn h-7 px-2 text-[11px]" title="camel-debug opens this JMX connector by default">
                {busy === 'jmx' ? <Loader2 size={11} className="animate-spin" /> : <Plug size={11} />}Attach via JMX
              </button>
            </div>
            <p className="mt-2 text-text-4">Then put breakpoints on route lines (<code>.process</code>, <code>.to</code>, <code>.log</code>, a YAML or XML step): the next message stops there. Step moves node by node; the Variables pane shows Exchange, Message (Body, Headers, Properties) and the debugger settings.</p>
          </Step>
        </ol>
      )}
    </CodeStudioModal>
  )
}

function Step({ done, title, children }: { done: boolean; title: string; children: React.ReactNode }) {
  return (
    <li>
      <p className="mb-1 flex items-center gap-1.5 text-[12px] font-semibold text-text-1">
        {done ? <CheckCircle2 size={13} className="text-success" /> : <CircleAlert size={13} className="text-text-4" />}{title}
      </p>
      <div className="pl-5">{children}</div>
    </li>
  )
}
