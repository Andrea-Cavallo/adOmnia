import type { AgentSessionControls, MilkCommand } from '@/lib/milk-api'

type SessionControl = AgentSessionControls['controls'][number]

/**
 * `/model` handled by the chat itself. Pi in RPC mode (and any agent that exposes a model session
 * control without a `/model` command of its own) would otherwise send the text to the model: no
 * switch, and a paid turn (or a 402 when the account has no credit).
 */
export const MODEL_COMMAND: MilkCommand = { name: 'model', description: 'Switch the model of this chat' }

/** Draft that is a complete `/model` command, with or without the model to pick. */
const MODEL_COMMAND_DRAFT = /^\/models?(?:\s+(.*))?$/is
/** Draft where the model list shows: `/model ` plus an optional filter. */
const MODEL_FILTER_DRAFT = /^\/models?\s+(.*)$/is

export interface ModelChoice {
  value: string
  name: string
  current: boolean
}

/** The model control the chat switches for `/model`, or null when the agent handles `/model` itself. */
export function localModelControl(controls: AgentSessionControls | null, agentCommands: readonly MilkCommand[]): SessionControl | null {
  if (agentCommands.some((command) => command.name.toLowerCase() === MODEL_COMMAND.name)) return null
  const control = controls?.controls.find((item) => item.category === 'model' && item.type === 'select')
  return control && modelChoices(control, '').length > 0 ? control : null
}

/** Models of the control (option groups flattened) whose name or id contains every query word. */
export function modelChoices(control: SessionControl, query: string): ModelChoice[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean)
  const current = String(control.currentValue ?? '')
  return (control.options ?? [])
    .flatMap((option) => option.options?.length ? option.options : [option])
    .map((option) => ({ value: String(option.value), name: option.name || String(option.value), current: String(option.value) === current }))
    .filter((choice) => words.every((word) => `${choice.name} ${choice.value}`.toLowerCase().includes(word)))
}

/** The filter typed after `/model `; null when the draft is not in that form. */
export function modelFilter(draft: string): string | null {
  const match = MODEL_FILTER_DRAFT.exec(draft)
  return match ? match[1].trim() : null
}

export function isModelCommand(draft: string): boolean {
  return MODEL_COMMAND_DRAFT.test(draft.trim())
}
