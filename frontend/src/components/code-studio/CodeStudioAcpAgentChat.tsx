import { useEffect, useState } from 'react'
import { RefreshCw } from 'lucide-react'
import type { MilkSettings } from '@/lib/milk-api'
import type { GoIDESession } from '@/lib/code-studio-api'
import type { GoIDEEditorDocument } from '@/stores/codeStudio'
import * as Acp from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/acpagents'
import { ACP_AGENTS, type AcpAgentId } from '@/lib/acpAgentCatalog'
import { ACP_AGENT_STORES } from '@/stores/acpAgents'
import { CodeStudioAgentChat, type ChatAgent } from './CodeStudioAgentChat'
import { CodeStudioAlert, CodeStudioButton, CodeStudioField, CodeStudioModal } from './CodeStudioModal'
import { ACP_AGENT_ICONS } from './acpAgentIcons'

function chatAgent(id: AcpAgentId): ChatAgent {
  const { label } = ACP_AGENTS.find((agent) => agent.id === id) ?? ACP_AGENTS[0]
  return {
    tool: id, name: label, store: ACP_AGENT_STORES[id], Logo: ACP_AGENT_ICONS[id],
    sessionControls: (root) => Acp.SessionControls(id, root), setSessionControl: (root, control, value) => Acp.SetSessionControl(id, root, control, value),
    suggestions: ['Explain how this project is structured', 'Find and fix the issue in the open file', 'Write tests for this function'],
    intro: `${label} works in this project with its own login, model and tools. Tool actions ask for confirmation in adOmnia.`,
    setupHint: `Install ${label}, sign in with its own CLI, then enable it here.`,
    setupTitle: (status) => status?.state === 'not-installed' ? `Connect ${label} to this project` : `${label} is not running`,
    setupAction: () => `Open ${label} settings`,
  }
}

const CHAT_AGENTS = Object.fromEntries(ACP_AGENTS.map((agent) => [agent.id, chatAgent(agent.id)])) as Record<AcpAgentId, ChatAgent>

/** Chat con un agente CLI che parla ACP (OpenCode, Mistral Vibe, …): stesso host e stessa UI di Pi. */
export function CodeStudioAcpAgentChat({ agent: id, ...props }: { agent: AcpAgentId; session: GoIDESession; document?: GoIDEEditorDocument | null }) {
  const store = ACP_AGENT_STORES[id]
  const spec = ACP_AGENTS.find((agent) => agent.id === id) ?? ACP_AGENTS[0]
  const open = store((state) => state.dialogOpen), settings = store((state) => state.settings), busy = store((state) => state.busy), error = store((state) => state.error)
  const [draft, setDraft] = useState<MilkSettings | null>(null)
  useEffect(() => { if (open) setDraft(settings) }, [open, settings])
  const close = () => store.getState().setDialogOpen(false)
  return <><CodeStudioAgentChat key={id} agent={CHAT_AGENTS[id]} {...props} /><CodeStudioModal open={open} onClose={close} title={spec.label} subtitle="Native ACP · project sessions · its own login and models" persistent={busy} divided footer={<><CodeStudioButton variant="ghost" onClick={close}>Close</CodeStudioButton><CodeStudioButton variant="primary" disabled={!draft} loading={busy} onClick={() => { if (draft) void store.getState().saveSettings(draft).then((saved) => { if (saved) close() }) }}>Save settings</CodeStudioButton></>}>
    {error && <CodeStudioAlert>{error}</CodeStudioAlert>}
    <p className="text-xs leading-relaxed text-text-3">{spec.label} uses its own credentials and model configuration: adOmnia never sees the keys. Install it, sign in once in a terminal, then enable it here.</p>
    <pre className="whitespace-pre-wrap break-all rounded border border-border-1 bg-surface-2 p-3 text-xs text-text-2"><code>{`${spec.install}\n${spec.login}`}</code></pre>
    <CodeStudioButton icon={RefreshCw} disabled={busy} onClick={() => void store.getState().restart()}>Restart</CodeStudioButton>
    {draft && <><label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={draft.enabled} onChange={(event) => setDraft({ ...draft, enabled: event.target.checked })} />Enable {spec.label}</label><CodeStudioField label="Custom executable" hint="Leave empty to find it on PATH."><input className="gs-input" aria-label={`${spec.label} executable`} value={draft.binaryPath} onChange={(event) => setDraft({ ...draft, binaryPath: event.target.value })} /></CodeStudioField><CodeStudioField label="Turn timeout (minutes)" hint="Zero uses the shared ten-minute default."><input className="gs-input" type="number" min={0} max={120} value={draft.turnTimeoutMinutes ?? 0} onChange={(event) => setDraft({ ...draft, turnTimeoutMinutes: Number(event.target.value) })} /></CodeStudioField></>}
    <p className="gs-hint">Project AI exclusions apply to file tools; shell commands still require review and are not sandboxed.</p>
  </CodeStudioModal></>
}
