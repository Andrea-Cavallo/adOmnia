import * as ClaudeCode from '../../bindings/github.com/Andrea-Cavallo/adOmnia/claudecode'
import type { Config, Diagnosis } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/claudecode/models'
import { subscribeAgentEvents } from '@/lib/milk-api'
import { createAgentChatStore } from './agentChat'

/** Claude Code in Code Studio: same ACP client as milk, launched through its official adapter. */
export const useClaudeCodeStore = createAgentChatStore({
  status: () => ClaudeCode.Status(),
  settings: () => ClaudeCode.Settings(),
  saveSettings: (settings) => ClaudeCode.SaveSettings(settings),
  restart: () => ClaudeCode.Restart(),
  setWorkspace: (root) => ClaudeCode.SetActiveWorkspace(root),
  prompt: (request) => ClaudeCode.Prompt(request),
  cancelPrompt: (token) => ClaudeCode.CancelPrompt(token),
  resetSession: (root) => ClaudeCode.ResetSession(root),
  respondPermission: (requestId, allow) => ClaudeCode.RespondPermission(requestId, allow),
  respondPermissionChoice: (requestId, optionId) => ClaudeCode.RespondPermissionChoice(requestId, optionId),
  respondElicitation: (requestId, action, content) => ClaudeCode.RespondElicitation(requestId, action, content),
  steer: (token, message) => ClaudeCode.Steer(token, message),
  subscribe: (handlers) => subscribeAgentEvents('claude', handlers),
})

export const getClaudeCodeLog = (): Promise<string[]> => ClaudeCode.Log()
export type ClaudeCodeConfig = Config
export type ClaudeCodeDiagnosis = Diagnosis
/** What Claude Code will use in a project (provider, model, settings files), never secret values. */
export const inspectClaudeCode = (root: string): Promise<ClaudeCodeConfig> => ClaudeCode.Inspect(root)
export const diagnoseClaudeCode = (root: string): Promise<ClaudeCodeDiagnosis> => ClaudeCode.Diagnose(root)
export const installClaudeCodeAdapter = () => ClaudeCode.InstallAdapter()
