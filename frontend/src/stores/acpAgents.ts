import * as Acp from '../../bindings/github.com/Andrea-Cavallo/adOmnia/acpagents'
import { subscribeAgentEvents } from '@/lib/milk-api'
import { createAgentChatStore, type AgentChatStore } from './agentChat'
import type { AcpAgentId } from '@/lib/acpAgentCatalog'

function acpStore(id: AcpAgentId): AgentChatStore {
  return createAgentChatStore({
    status: () => Acp.Status(id), settings: () => Acp.Settings(id),
    saveSettings: (settings) => Acp.SaveSettings(id, settings), restart: () => Acp.Restart(id),
    setWorkspace: (root) => Acp.SetActiveWorkspace(id, root), prompt: (request) => Acp.Prompt(id, request),
    cancelPrompt: (token) => Acp.CancelPrompt(id, token), resetSession: (root) => Acp.ResetSession(id, root),
    respondPermission: (requestId, allow) => Acp.RespondPermission(id, requestId, allow),
    respondPermissionChoice: (requestId, optionId) => Acp.RespondPermissionChoice(id, requestId, optionId),
    respondElicitation: (requestId, action, content) => Acp.RespondElicitation(id, requestId, action, content),
    steer: (token, message) => Acp.Steer(id, token, message),
    subscribe: (handlers) => subscribeAgentEvents(`acp-${id}`, handlers),
  })
}

export const ACP_AGENT_STORES: Record<AcpAgentId, AgentChatStore> = {
  opencode: acpStore('opencode'),
  vibe: acpStore('vibe'),
  gemini: acpStore('gemini'),
  qwen: acpStore('qwen'),
  goose: acpStore('goose'),
  kimi: acpStore('kimi'),
  codex: acpStore('codex'),
  hermes: acpStore('hermes'),
}
