import { useEffect, useMemo, useState } from 'react'
import { Button } from '@/components/ui/button'
import { useKnownUiTranslation } from '@/lib/uiI18n'
import { useAgentModeStore, AGENT_TOOLS, type AgentThreadConfig } from '@/stores/agentMode'
import { useAiStudioStore } from '@/stores/aiStudio'
import { useCollectionsStore } from '@/stores/collections'
import { useEnvironmentsStore } from '@/stores/environments'
import type { TreeNode } from '@/lib/types'

function collectHosts(nodes: TreeNode[], into: Set<string>) {
  for (const node of nodes) {
    if (node.type === 'folder') {
      collectHosts(node.children, into)
      continue
    }
    const raw = node.url
    if (!raw || raw.includes('{{')) continue
    try {
      const host = new URL(raw).host
      if (host) into.add(host)
    } catch {
      // Not an absolute URL yet: nothing to allowlist.
    }
  }
}

function hostOf(baseUrl: string): string | null {
  try {
    return new URL(baseUrl).host
  } catch {
    return null
  }
}

/**
 * Agent mode chat: local threads over the saved AI connections. The agent can
 * inspect the selected collection and run its safe-method requests through
 * scoped tools; every tool call waits for an explicit approval unless the
 * thread runs in auto mode. Hosts are allowlisted per thread.
 */
export function AiAgentSection() {
  const tr = useKnownUiTranslation()
  const activeWorkspaceId = useCollectionsStore((s) => s.activeWorkspaceId)
  const collections = useCollectionsStore((s) => s.collections)
  const environments = useEnvironmentsStore((s) => s.environments)
  const activeEnvId = useEnvironmentsStore((s) => s.activeEnvId)
  const connections = useAiStudioStore((s) => s.connections)

  const threads = useAgentModeStore((s) => s.threads)
  const activeRef = useAgentModeStore((s) => s.activeRef)
  const activeThread = useAgentModeStore((s) => s.activeThread)
  const turns = useAgentModeStore((s) => s.turns)
  const streamingText = useAgentModeStore((s) => s.streamingText)
  const streamingTools = useAgentModeStore((s) => s.streamingTools)
  const busy = useAgentModeStore((s) => s.busy)
  const error = useAgentModeStore((s) => s.error)
  const approvals = useAgentModeStore((s) => s.approvals)
  const loaded = useAgentModeStore((s) => s.loaded)
  const init = useAgentModeStore((s) => s.init)
  const newThread = useAgentModeStore((s) => s.newThread)
  const selectThread = useAgentModeStore((s) => s.selectThread)
  const sendPrompt = useAgentModeStore((s) => s.sendPrompt)
  const cancel = useAgentModeStore((s) => s.cancel)
  const respondApproval = useAgentModeStore((s) => s.respondApproval)
  const deleteActiveThread = useAgentModeStore((s) => s.deleteActiveThread)

  const [configOpen, setConfigOpen] = useState(false)
  const [prompt, setPrompt] = useState('')
  const [pendingPrompt, setPendingPrompt] = useState<string | null>(null)
  // maxSteps is a per-turn setting (the thread does not store one), so the
  // composer owns it and resets it when another thread becomes active instead
  // of reusing the thread-creation form state.
  const [threadMaxSteps, setThreadMaxSteps] = useState(8)
  const [config, setConfig] = useState<AgentThreadConfig>({
    title: '',
    collectionId: '',
    environmentId: '',
    connectionId: '',
    model: '',
    mode: 'ask',
    allowedTools: [],
    allowedHosts: [],
  })

  const activeChatId = activeRef?.chatId ?? null

  useEffect(() => {
    setThreadMaxSteps(8)
  }, [activeChatId])

  const scope = useMemo(
    () => ({ workspace: 'api', workspaceId: activeWorkspaceId ?? '' }),
    [activeWorkspaceId],
  )

  useEffect(() => {
    if (scope.workspaceId) void init(scope)
  }, [scope, init])

  useEffect(() => {
    if (!busy) setPendingPrompt(null)
  }, [busy])

  const defaultConnection = connections.find((c) => c.default) ?? connections[0] ?? null

  const openConfig = () => {
    const collection = collections[0]
    const connection = defaultConnection
    const hosts = new Set<string>()
    if (collection) collectHosts(collection.children, hosts)
    const connectionHost = connection ? hostOf(connection.baseUrl) : null
    if (connectionHost) hosts.add(connectionHost)
    setConfig({
      title: '',
      collectionId: collection?.id ?? '',
      environmentId: activeEnvId ?? environments[0]?.id ?? '',
      connectionId: connection?.id ?? '',
      model: connection?.model ?? '',
      mode: 'ask',
      allowedTools: [],
      allowedHosts: [...hosts].slice(0, 50),
    })
    setConfigOpen(true)
  }

  const create = async () => {
    const ok = await newThread({ ...config, title: config.title.trim() || tr('New thread') })
    if (ok) setConfigOpen(false)
  }

  const send = async () => {
    const text = prompt.trim()
    if (!text || busy || !activeRef) return
    setPendingPrompt(text)
    setPrompt('')
    const ok = await sendPrompt(text, threadMaxSteps || 8)
    if (!ok) setPendingPrompt(null)
  }

  return (
    <div className="grid h-full min-h-0 grid-cols-1 gap-4 overflow-hidden p-4 lg:grid-cols-[260px_1fr]">
      <section className="flex min-h-0 flex-col gap-2 overflow-y-auto">
        <div className="flex items-center justify-between">
          <h3 className="text-xs font-semibold uppercase tracking-wide text-text-3">{tr('Threads')}</h3>
          <Button size="sm" variant="outline" disabled={!scope.workspaceId || connections.length === 0} onClick={openConfig}>
            {tr('New thread')}
          </Button>
        </div>
        {!scope.workspaceId && (
          <p className="rounded-md border border-dashed border-border-2 p-3 text-xs text-text-3">
            {tr('Open a collection workspace first: agent threads belong to a workspace.')}
          </p>
        )}
        {scope.workspaceId && connections.length === 0 && (
          <p className="rounded-md border border-dashed border-border-2 p-3 text-xs text-text-3">
            {tr('Save an AI connection first: the agent runs on your saved connections.')}
          </p>
        )}
        {loaded && threads.length === 0 && scope.workspaceId && connections.length > 0 && (
          <p className="rounded-md border border-dashed border-border-2 p-3 text-xs text-text-3">
            {tr('No thread yet. Start one to let the agent work on your collection.')}
          </p>
        )}
        <ul className="flex flex-col gap-1">
          {threads.map((thread) => (
            <li key={thread.id}>
              <button
                onClick={() => void selectThread({ chatId: thread.id, workspace: scope.workspace, workspaceId: scope.workspaceId })}
                className={`w-full rounded-md border px-3 py-2 text-left text-sm transition-colors ${
                  activeRef?.chatId === thread.id ? 'border-accent bg-surface-2' : 'border-border-1 bg-surface-1 hover:bg-surface-2'
                }`}
              >
                <span className="block truncate font-medium">{thread.title || tr('Untitled')}</span>
                <span className="block text-xs text-text-3">{new Date(thread.updatedAt).toLocaleString()}</span>
              </button>
            </li>
          ))}
        </ul>
      </section>

      <section className="flex min-h-0 flex-col gap-3 rounded-md border border-border-1 bg-surface-1 p-4">
        {configOpen && (
          <div className="flex flex-col gap-2 rounded-md border border-border-2 bg-surface-0 p-3">
            <h4 className="text-xs font-semibold uppercase tracking-wide text-text-3">{tr('New agent thread')}</h4>
            <div className="flex flex-wrap gap-3">
              <label className="flex min-w-36 flex-1 flex-col gap-1 text-xs">
                <span className="text-text-2">{tr('Title')}</span>
                <input className="rounded-md border border-border-2 bg-surface-1 px-2 py-1 text-sm" value={config.title} onChange={(e) => setConfig((c) => ({ ...c, title: e.target.value }))} />
              </label>
              <label className="flex min-w-36 flex-col gap-1 text-xs">
                <span className="text-text-2">{tr('Collection')}</span>
                <select className="rounded-md border border-border-2 bg-surface-1 px-2 py-1 text-sm" value={config.collectionId} onChange={(e) => setConfig((c) => ({ ...c, collectionId: e.target.value }))}>
                  {collections.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
                </select>
              </label>
              <label className="flex min-w-36 flex-col gap-1 text-xs">
                <span className="text-text-2">{tr('Environment')}</span>
                <select className="rounded-md border border-border-2 bg-surface-1 px-2 py-1 text-sm" value={config.environmentId} onChange={(e) => setConfig((c) => ({ ...c, environmentId: e.target.value }))}>
                  {environments.map((env) => <option key={env.id} value={env.id}>{env.name}</option>)}
                </select>
              </label>
              <label className="flex min-w-36 flex-col gap-1 text-xs">
                <span className="text-text-2">{tr('Connection')}</span>
                <select className="rounded-md border border-border-2 bg-surface-1 px-2 py-1 text-sm" value={config.connectionId} onChange={(e) => setConfig((c) => ({ ...c, connectionId: e.target.value }))}>
                  {connections.map((c) => <option key={c.id} value={c.id}>{c.label || c.kind}</option>)}
                </select>
              </label>
              <label className="flex min-w-28 flex-col gap-1 text-xs">
                <span className="text-text-2">{tr('Model')}</span>
                <input className="rounded-md border border-border-2 bg-surface-1 px-2 py-1 text-sm" value={config.model} onChange={(e) => setConfig((c) => ({ ...c, model: e.target.value }))} />
              </label>
              <label className="flex min-w-36 flex-col gap-1 text-xs">
                <span className="text-text-2">{tr('Tool approvals')}</span>
                <select className="rounded-md border border-border-2 bg-surface-1 px-2 py-1 text-sm" value={config.mode} onChange={(e) => setConfig((c) => ({ ...c, mode: e.target.value as 'ask' | 'auto' }))}>
                  <option value="ask">{tr('Ask before every tool call')}</option>
                  <option value="auto">{tr('Auto-approve tool calls')}</option>
                </select>
              </label>
            </div>
            <p className="text-[11px] text-text-3">
              {tr('Allowed hosts')}: {config.allowedHosts.length > 0 ? config.allowedHosts.join(', ') : tr('none (the agent cannot call any host)')}
            </p>
            <div className="flex items-center gap-2">
              <Button size="sm" disabled={!config.collectionId || !config.connectionId} onClick={() => void create()}>{tr('Create thread')}</Button>
              <Button size="sm" variant="ghost" onClick={() => setConfigOpen(false)}>{tr('Cancel')}</Button>
            </div>
          </div>
        )}

        {!activeRef ? (
          <div className="flex flex-1 items-center justify-center rounded-md border border-dashed border-border-2 p-6 text-center text-xs text-text-3">
            {tr('Select a thread or create a new one to start talking to the agent.')}
          </div>
        ) : (
          <>
            <div className="flex items-center justify-between">
              <h4 className="truncate text-sm font-medium">{activeThread?.title || tr('Thread')}</h4>
              <Button size="sm" variant="ghost" disabled={busy} onClick={() => void deleteActiveThread()}>{tr('Delete thread')}</Button>
            </div>

            <div className="min-h-0 flex-1 space-y-3 overflow-y-auto rounded-md border border-border-1 bg-surface-0 p-3">
              {turns.map((turn) => (
                <div key={turn.id} className="space-y-2">
                  {turn.messages.map((message, mi) => (
                    <div key={mi} className={message.role === 'user' ? 'text-right' : 'text-left'}>
                      <div className={`inline-block max-w-[85%] rounded-md px-3 py-2 text-xs ${message.role === 'user' ? 'bg-accent text-accent-foreground' : 'bg-surface-2 text-text-1'}`}>
                        {message.blocks.map((block, bi) =>
                          block.type === 'text' ? (
                            <p key={bi} className="whitespace-pre-wrap">{block.text}</p>
                          ) : (
                            <p key={bi} className="font-mono text-[11px] opacity-80">
                              {block.name ?? block.type}{block.input ? ` ${block.input}` : ''}
                            </p>
                          ),
                        )}
                      </div>
                    </div>
                  ))}
                  {turn.error && <p className="text-xs text-danger">{turn.error}</p>}
                </div>
              ))}

              {pendingPrompt && (
                <div className="text-right">
                  <div className="inline-block max-w-[85%] rounded-md bg-accent px-3 py-2 text-xs text-accent-foreground">{pendingPrompt}</div>
                </div>
              )}
              {busy && (
                <div className="space-y-1 text-left">
                  {streamingText && <div className="inline-block max-w-[85%] rounded-md bg-surface-2 px-3 py-2 text-xs">{streamingText}</div>}
                  {streamingTools.map((tool) => (
                    <p key={tool.id} className="font-mono text-[11px] text-text-3">
                      {tr('Tool')}: {tool.name} {tool.input ?? ''} · {tool.status === 'done' ? tr('Done') : tr('Running…')}
                    </p>
                  ))}
                  {!streamingText && streamingTools.length === 0 && <p className="text-xs text-text-3">{tr('Thinking…')}</p>}
                </div>
              )}

              {approvals.map((approval) => (
                <div key={`${approval.turnId}:${approval.toolUseId}`} className="rounded-md border border-amber-500/40 bg-amber-500/5 p-3">
                  <p className="text-xs font-medium">{tr('Approval needed')}: <span className="font-mono">{approval.tool}</span></p>
                  <p className="mt-1 max-h-24 overflow-auto font-mono text-[11px] text-text-3">{approval.arguments}</p>
                  <p className="mt-1 text-[11px] text-text-3">{approval.reason}</p>
                  <div className="mt-2 flex gap-2">
                    <Button size="sm" onClick={() => void respondApproval(approval, true)}>{tr('Allow')}</Button>
                    <Button size="sm" variant="destructive" onClick={() => void respondApproval(approval, false)}>{tr('Deny')}</Button>
                  </div>
                </div>
              ))}
            </div>

            <div className="flex items-end gap-2">
              <textarea
                className="min-h-16 flex-1 rounded-md border border-border-2 bg-surface-0 px-2 py-1.5 text-sm"
                value={prompt}
                disabled={busy}
                placeholder={tr('Ask the agent to inspect the collection or run a request…')}
                onChange={(e) => setPrompt(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
                    e.preventDefault()
                    void send()
                  }
                }}
              />
              {busy ? (
                <Button size="sm" variant="destructive" onClick={() => void cancel()}>{tr('Stop')}</Button>
              ) : (
                <>
                  <input
                    type="number"
                    min={1}
                    max={32}
                    className="w-16 rounded-md border border-border-2 bg-surface-0 px-2 py-1.5 text-sm"
                    value={threadMaxSteps}
                    title={tr('Max steps')}
                    aria-label={tr('Max steps')}
                    onChange={(e) => setThreadMaxSteps(Number(e.target.value))}
                  />
                  <Button size="sm" disabled={!prompt.trim()} onClick={() => void send()}>{tr('Send')}</Button>
                </>
              )}
            </div>
            <p className="text-[11px] text-text-3">{tr('Ctrl+Enter to send')}. {tr('Tools')}: {AGENT_TOOLS.join(', ')}</p>
          </>
        )}
        {error && <p className="rounded-md border border-red-500/40 bg-red-500/10 p-2 text-xs text-danger">{error}</p>}
      </section>
    </div>
  )
}
