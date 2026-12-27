import * as AgentModeBindings from '../../bindings/github.com/Andrea-Cavallo/adOmnia/agentmode'
import { Events } from '@wailsio/runtime'
import { ApprovalDecision } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/agentmode/models'
import type {
  Thread,
  ThreadRef,
  ThreadScope,
  ThreadSummary,
  Turn,
  TurnHandle,
  TurnRequest,
  PendingApproval,
  Message,
  ContentBlock,
  TokenUsage,
} from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/agentmode/models'

/**
 * Facade over the generated AgentMode Wails bindings plus the desktop event
 * stream the Go service emits while a turn runs. Wire shapes mirror
 * internal/agentmode; inputs are plain objects cast at the binding boundary.
 */

export { ApprovalDecision }
export type {
  Thread,
  ThreadRef,
  ThreadScope,
  ThreadSummary,
  Turn,
  TurnHandle,
  TurnRequest,
  PendingApproval,
  Message,
  ContentBlock,
  TokenUsage,
}

export const AGENT_EVENT_DELTA = 'agent-mode:delta'
export const AGENT_EVENT_TURN_FINISHED = 'agent-mode:turn-finished'
export const AGENT_EVENT_APPROVAL_PENDING = 'agent-mode:approval-pending'
export const AGENT_EVENT_APPROVAL_RESOLVED = 'agent-mode:approval-resolved'

/** StreamDelta payload of agent-mode:delta (internal/agentmode/runtime.go). */
export interface AgentStreamDelta {
  chatId: string
  turnId: string
  step: number
  index?: number
  type: string
  text?: string
  id?: string
  name?: string
  input?: string
  signature?: string
}

export interface AgentModeEventHandlers {
  delta: (delta: AgentStreamDelta) => void
  turnFinished: (turn: Turn) => void
  approvalPending: (approval: PendingApproval) => void
  approvalResolved: (approval: PendingApproval) => void
}

export function subscribeAgentModeEvents(handlers: AgentModeEventHandlers): () => void {
  const offs = [
    Events.On(AGENT_EVENT_DELTA, (event) => handlers.delta(event.data as AgentStreamDelta)),
    Events.On(AGENT_EVENT_TURN_FINISHED, (event) => handlers.turnFinished(event.data as Turn)),
    Events.On(AGENT_EVENT_APPROVAL_PENDING, (event) => handlers.approvalPending(event.data as PendingApproval)),
    Events.On(AGENT_EVENT_APPROVAL_RESOLVED, (event) => handlers.approvalResolved(event.data as PendingApproval)),
  ]
  return () => offs.forEach((off) => off())
}

export const createThread = (thread: Partial<Thread>): Promise<Thread> =>
  AgentModeBindings.CreateThread(thread as Thread)

export const startTurn = (request: Partial<TurnRequest>): Promise<TurnHandle> =>
  AgentModeBindings.StartTurn(request as TurnRequest)

export const cancelTurn = (ref: ThreadRef): Promise<boolean> => AgentModeBindings.CancelTurn(ref)

export const resolveApproval = (ref: ThreadRef, turnID: string, toolUseID: string, decision: ApprovalDecision): Promise<void> =>
  AgentModeBindings.ResolveApproval(ref, turnID, toolUseID, decision)

export const pendingApprovals = (scope: ThreadScope): Promise<PendingApproval[]> => AgentModeBindings.PendingApprovals(scope)

export const listThreads = (scope: ThreadScope): Promise<ThreadSummary[]> => AgentModeBindings.ListThreads(scope)

export const getThread = (ref: ThreadRef): Promise<Thread> => AgentModeBindings.GetThread(ref)

export const getTurns = (ref: ThreadRef): Promise<Turn[]> => AgentModeBindings.GetTurns(ref)

export const renameThread = (ref: ThreadRef, title: string): Promise<Thread> => AgentModeBindings.RenameThread(ref, title)

export const removeThread = (ref: ThreadRef): Promise<void> => AgentModeBindings.RemoveThread(ref)
