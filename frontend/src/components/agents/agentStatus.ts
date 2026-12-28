export type AgentStatus = 'ready' | 'running' | 'waiting' | 'completed' | 'interrupted' | 'error'

export interface AgentSignals {
  /** It has a terminal, even one whose process ended. */
  live: boolean
  exitCode: number | null
  /** The user stopped it in this run of the app. */
  stopped: boolean
  /** Time since the last output. */
  quietMs: number
  screen: string
}

const QUIET_MS = 2500
const SCREEN_LINES = 20
const QUESTION = /\b(do you want|would you like|allow (once|always|this)|approve|permission required|proceed\?|\(y\/n\)|\[y\/n\]|enter to confirm)/i

// ponytail: read from the terminal, since the CLIs share no status protocol. A CLI that words its
// question differently shows as ready; its hooks can report the exact state when one is adopted.
export function agentStatus({ live, exitCode, stopped, quietMs, screen }: AgentSignals): AgentStatus {
  if (!live) return stopped ? 'interrupted' : 'ready'
  if (exitCode !== null) return exitCode === 0 ? 'completed' : 'error'
  if (quietMs < QUIET_MS) return 'running'
  return QUESTION.test(screen.trimEnd().split('\n').slice(-SCREEN_LINES).join('\n')) ? 'waiting' : 'ready'
}

export const STATUS_LABEL: Record<AgentStatus, [string, string]> = {
  ready: ['Pronto', 'Ready'],
  running: ['In esecuzione', 'Running'],
  waiting: ['In attesa di conferma', 'Waiting for you'],
  completed: ['Completato', 'Completed'],
  interrupted: ['Interrotto', 'Interrupted'],
  error: ['Errore', 'Error'],
}

export const STATUS_TONE: Record<AgentStatus, string> = {
  ready: 'bg-text-4', running: 'bg-accent', waiting: 'bg-warning', completed: 'bg-success', interrupted: 'bg-text-3', error: 'bg-error',
}
