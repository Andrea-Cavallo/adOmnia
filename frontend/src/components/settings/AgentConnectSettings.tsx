import { lazy, Suspense, useEffect, useState } from 'react'
import { Call } from '@wailsio/runtime'
import { Check, Copy, Plug } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { SectionHeader, SettingsCard } from './SettingsLayout'

const McpSetupDialog = lazy(() => import('@/components/settings/McpSetupDialog').then((module) => ({ default: module.McpSetupDialog })))

interface AgentConfig {
  id: string
  client: string
  where: string
  kind: 'command' | 'file'
  text: string
}

interface AgentConnectInfo {
  executable: string
  configs: AgentConfig[]
}

function loadAgentConnect(write: boolean): Promise<AgentConnectInfo> {
  return Call.ByName('main.App.AgentConnect', write) as Promise<AgentConnectInfo>
}

/** Settings → Agents: connect Claude, Cursor, VS Code or Codex to this adOmnia through `adomnia mcp`. */
export function AgentConnectSettings() {
  const [setupOpen, setSetupOpen] = useState(false)
  const [write, setWrite] = useState(false)
  const [info, setInfo] = useState<AgentConnectInfo | null>(null)
  const [error, setError] = useState('')
  const [copied, setCopied] = useState('')

  useEffect(() => {
    let alive = true
    loadAgentConnect(write).then((next) => { if (alive) { setInfo(next); setError('') } }, (e: unknown) => { if (alive) setError(e instanceof Error ? e.message : String(e)) })
    return () => { alive = false }
  }, [write])

  const copy = async (config: AgentConfig) => {
    try {
      await navigator.clipboard.writeText(config.text)
      setCopied(config.id)
      window.setTimeout(() => setCopied((current) => (current === config.id ? '' : current)), 1600)
    } catch { setError('Could not copy to the clipboard') }
  }

  return (
    <>
      {setupOpen && <Suspense fallback={null}><McpSetupDialog onClose={() => setSetupOpen(false)} /></Suspense>}
      <SectionHeader
        title="Agents (MCP)"
        subtitle="Connect Claude or another agent to adOmnia. The agent runs this executable as an MCP server (adomnia mcp): it reads and edits collections, runs tests and load tests, drives the mock server, prepares Kafka connections in Broker Studio and controls Code Studio. With adOmnia open, what it does appears here live."
      />
      <div className="mb-3 flex items-center gap-3">
        <Button size="sm" onClick={() => setSetupOpen(true)}>Set up MCP…</Button>
        <span className="text-[11px] text-text-3">Finds your clients, adds adOmnia to the ones you choose and checks the connection. The texts below are for a setup by hand.</span>
      </div>
      <SettingsCard>
        <label className="flex items-start gap-3 px-1 py-3 text-xs text-text-2">
          <input type="checkbox" checked={write} onChange={(event) => setWrite(event.target.checked)} className="mt-0.5 accent-accent" />
          <span>
            <span className="font-medium text-text-1">Allow changes (--write)</span>
            <span className="mt-0.5 block text-[11px] text-text-3">The agent can save requests, environments and Broker Studio connections, write workspace files and start runs, tests and debuggers. Without it the agent only reads.</span>
          </span>
        </label>
        <div className="px-1 py-3 text-[11px] text-text-3">
          Executable: <code className="font-mono text-text-2">{info?.executable ?? '…'}</code>
        </div>
      </SettingsCard>
      {error && <p className="mb-3 text-xs text-danger">{error}</p>}
      <div className="flex flex-col gap-3">
        {info?.configs.map((config) => (
          <section key={config.id} className="rounded border border-border-1 bg-surface-1">
            <header className="flex items-center gap-2 border-b border-border-1 px-3 py-2">
              <Plug size={13} className="text-accent" />
              <h3 className="text-xs font-semibold text-text-1">{config.client}</h3>
              <span className="truncate text-[11px] text-text-3">{config.where}</span>
              <button
                type="button"
                onClick={() => void copy(config)}
                className="ml-auto inline-flex h-7 shrink-0 items-center gap-1.5 rounded border border-border-2 px-2 text-[11px] text-text-2 transition-colors hover:border-accent hover:text-accent"
                aria-label={`Copy the ${config.client} configuration`}
              >
                {copied === config.id ? <><Check size={12} /> Copied</> : <><Copy size={12} /> Copy</>}
              </button>
            </header>
            <pre className="overflow-x-auto px-3 py-2 font-mono text-[11px] leading-relaxed text-text-2 select-text">{config.text}</pre>
          </section>
        ))}
      </div>
      <p className="mt-4 text-[11px] text-text-3">Tool list, permissions and examples: docs/MCP.md.</p>
    </>
  )
}
