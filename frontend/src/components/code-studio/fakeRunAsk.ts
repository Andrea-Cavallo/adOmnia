/** "Ask why": una domanda su un passo della simulazione, pronta nella chat. Non invia nulla. */
import { createAIRedactor } from '@/lib/aiRedaction'
import { redactContext, redactHttp, redactInputs, redactKnown, redactNamed, redactText, type FakeRunRedact } from '@/lib/code-studio/fakeRunRedact'
import { codeLines } from '@/lib/code-studio/fakeRunParse'
import type { FakeRunSource } from '@/lib/code-studio/fakeRunTypes'
import { fenced } from '@/lib/code-studio/promptFence'
import { useCodeStudioAssistantStore } from '@/stores/codeStudioAssistant'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useFakeRunStore, type FakeRunState } from '@/stores/codeStudioFakeRun'
import { blockedByPolicy, pathForAI } from './aiPolicyGate'
import { targetAssistant } from './codeStudioAIActionsRunner'

type DoneRun = Extract<FakeRunState, { phase: 'done' }>

/** Il codice con i numeri di riga, oscurato prima: dopo il numero un segreto a inizio riga non si riconosce. */
function numberedCode(source: FakeRunSource, language: string, redact: FakeRunRedact): string {
  const { code } = redactContext(redact, { language, target: source, called: [], declared: [], unread: [] }).target
  return fenced(codeLines(code).map((line, index) => `${source.startLine + index}| ${line}`).join('\n'), language)
}

function buildQuestion(run: DoneRun, redact: FakeRunRedact): string {
  const { language, sources, trace: { steps } } = run
  const step = steps[run.step]
  const at = ({ path, line }: { path: string; line: number }) => `${pathForAI(path)}:${line}`
  const source = sources.find(({ path, startLine, code }) => path === step.path && step.line >= startLine && step.line < startLine + codeLines(code).length)
  // Le ipotesi restano fuori: possono nominare funzioni che non si possono inviare a ogni provider.
  return [
    `An AI simulated ${run.target.name} without running it. Explain why step ${run.step + 1} of ${steps.length} goes this way, and check it against the code: say if the simulation is wrong.`,
    [
      `Function: ${run.target.name} (${at({ path: run.relativePath, line: run.target.line })})`,
      `Step: ${step.function} (${at(step)})`,
      ...(step.note ? [`Note: ${redactText(redact, step.note)}`] : []),
      ...(step.stack.length ? [`Call stack: ${step.stack.map((frame) => `${frame.function} (${at(frame)})`).join(' < ')}`] : []),
    ].join('\n'),
    `Inputs:\n${fenced(JSON.stringify(run.http ? redactHttp(redact, run.http) : redactInputs(redact, run.inputs), null, 2), 'json')}`,
    ...(step.variables.length ? [`Variables:\n${fenced(step.variables.map(({ name, value }) => `${name} = ${redactNamed(redact, name, value)}`).join('\n'))}`] : []),
    ...(source ? [`Code:\n${numberedCode(source, language, redact)}`] : []),
  ].join('\n\n')
}

/** Mette la domanda nel campo della chat. Le regole del progetto valgono per l'assistente che la riceverà. */
export async function askWhy(run: DoneRun): Promise<void> {
  const { sessionId, relativePath, trace } = run
  const step = trace.steps[run.step]
  const assistant = targetAssistant()
  for (const path of new Set([relativePath, step.path, ...step.stack.map((frame) => frame.path)])) {
    const blocked = await blockedByPolicy(sessionId, path, assistant === 'local')
    if (blocked) throw new Error(`Question not prepared: ${blocked}.`)
  }
  // Intanto si può essere passati a un'altra simulazione o a un altro progetto: la chat non è più di questa.
  if (useCodeStudioStore.getState().activeSessionId !== sessionId) return
  if (useFakeRunStore.getState().runs[sessionId]?.trace !== trace) return
  const redact = redactKnown(createAIRedactor().redact, run.secrets)
  useCodeStudioAssistantStore.getState().openWithDraft(assistant, redact(buildQuestion(run, redact)))
}
