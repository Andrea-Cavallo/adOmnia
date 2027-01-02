/** "Verify for real": esegue la funzione Go con i valori della simulazione e confronta i risultati. */
import { create } from 'zustand'
import { previewGoIDEVerification, runGoIDEVerification, stopGoIDEVerification, type GoIDEVerifyPreview, type GoIDEVerifyRequest, type GoIDEVerifyResult } from '@/lib/code-studio-debug-api'
import { flushBufferSync } from '@/lib/code-studio/codeStudioBufferSync'
import type { FakeRunTrace } from '@/lib/code-studio/fakeRunTypes'
import { useCodeStudioStore, type GoIDEEditorDocument } from '@/stores/codeStudio'
import { fakeRunTargetLocation, useFakeRunStore, type FakeRunState } from '@/stores/codeStudioFakeRun'
import type { Verdict } from './FakeRunVerdict'

type DoneRun = Extract<FakeRunState, { phase: 'done' }>

type Phase =
  | { phase: 'previewing' | 'running' }
  /** Con questi valori e questo codice non si può: il pulsante resta spento. */
  | { phase: 'blocked'; reason: string }
  /** Non è andata, ma si può riprovare. */
  | { phase: 'refused'; reason: string }
  /** Ciò che si conferma è ciò che parte: la stessa richiesta e lo stesso testo. */
  | { phase: 'confirm'; request: GoIDEVerifyRequest; preview: GoIDEVerifyPreview }
  /** Si aspetta la fine del processo; la sua risposta non vale più. problem: lo stop non è riuscito. */
  | { phase: 'stopping'; reason: string; problem: string | null }
  | { phase: 'done'; verdict: Verdict }

/** Vale solo per questa simulazione. attempt riconosce le risposte arrivate tardi. */
export type FakeRunVerification = Phase & { trace: FakeRunTrace; inputs: FakeRunState['inputs']; attempt: symbol }

export const useFakeRunVerifyStore = create<{ verifications: Readonly<Record<string, FakeRunVerification | undefined>> }>(() => ({ verifications: {} }))

const CODE_CHANGED = 'The code changed meanwhile. Verify again.'
const STOPPED = 'Stopped. Nothing was compared.'

const messageOf = (error: unknown): string => (error instanceof Error ? error.message : String(error))
const current = (sessionId: string) => useFakeRunVerifyStore.getState().verifications[sessionId]
const set = (sessionId: string, next: FakeRunVerification | undefined): void =>
  useFakeRunVerifyStore.setState(({ verifications }) => ({ verifications: { ...verifications, [sessionId]: next } }))

const isGo = ({ document }: GoIDEEditorDocument, sessionId: string) => document.sessionId === sessionId && !document.external && document.relativePath.endsWith('.go')
const goDocuments = (documents: GoIDEEditorDocument[], sessionId: string) => documents.filter((item) => isGo(item, sessionId))

/** Porta nello store ciò che si sta ancora scrivendo. */
function flushTyping(sessionId: string): void {
  for (const { document } of goDocuments(useCodeStudioStore.getState().documents, sessionId)) flushBufferSync(document.id)
}

/** La richiesta per il backend, con il testo dell'editor; null se la funzione non si ritrova. */
export function verifyRequest(run: DoneRun, documents: GoIDEEditorDocument[]): GoIDEVerifyRequest | null {
  const location = fakeRunTargetLocation(run)
  if (!location) return null
  const values = run.inputs.map(({ value }) => value)
  // Anche una funzione può avere un parametro che si chiama receiver.
  const receiver = run.target.kind === 'method' && run.inputs[0]?.name === 'receiver' ? values.shift() ?? '' : ''
  const unsaved = goDocuments(documents, run.sessionId).filter(({ dirty }) => dirty)
  return {
    ...location,
    buffers: Object.fromEntries(unsaved.map(({ document, buffer }) => [document.relativePath, buffer])),
    receiver,
    arguments: values,
    expected: run.trace.panic === null ? run.trace.returns : [],
    expectedPanic: run.trace.panic !== null,
  }
}

const panicText = (message: string) => `panic: ${message}`

function verdictRows({ outcome, values, panic: realPanic }: GoIDEVerifyResult, { returns, panic }: FakeRunTrace): Verdict['rows'] {
  // Due panic: conta l'esito, non il messaggio, che può essere vuoto e non si confronta.
  if (realPanic || (panic === null ? outcome === 'different' && values.length === 0 : outcome === 'matches')) {
    return [{ label: 'Result', simulated: panic === null ? returns.join(', ') || 'Returns normally' : panicText(panic), real: panicText(realPanic), matches: panic === null ? false : null }]
  }
  if (panic !== null && outcome === 'different') {
    return [{ label: 'Result', simulated: panicText(panic), real: values.map(({ text }) => text).join(', ') || 'Returned normally', matches: false }]
  }
  return values.map(({ type, text, expected, matches, rounded }, index) => ({
    label: values.length > 1 ? `Return ${index + 1}` : 'Return', type, simulated: expected || 'Unknown', real: text, matches, rounded,
  }))
}

/** I testi del backend cominciano in minuscolo e scrivono "30s", "5m0s". */
const readable = (text: string): string => text
  .replace(/^stopped after (\d+)(?:s|m0s)\b/, (match, amount: string) => `stopped after ${amount} ${match.endsWith('m0s') ? 'min' : 's'}`)
  .replace(/^(?:stopped|returned|the)\b/, (word) => word[0].toUpperCase() + word.slice(1))

function verdictNote(result: GoIDEVerifyResult, { panic }: FakeRunTrace): string | null {
  if (result.error) return readable(result.error)
  if (panic !== null && result.outcome === 'matches') return 'Both end in a panic. The two messages are not compared.'
  if (result.outcome === 'not-comparable') return 'At least one value could not be compared.'
  return null
}

export function verdictOf(result: GoIDEVerifyResult, trace: FakeRunTrace): Verdict {
  return {
    // Un esito che non si conosce non è un confronto riuscito.
    outcome: result.outcome === 'matches' || result.outcome === 'different' ? result.outcome : 'not-comparable',
    rows: verdictRows(result, trace),
    note: verdictNote(result, trace),
    location: result.errorPath ? { path: result.errorPath, line: Math.max(1, result.errorLine) } : null,
    output: result.output,
  }
}

/** Mostra il test che partirebbe. Solo da un click; non esegue nulla. */
export async function previewVerification(sessionId: string): Promise<void> {
  flushTyping(sessionId)
  const run = useFakeRunStore.getState().runs[sessionId]
  const before = current(sessionId)
  if (run?.phase !== 'done' || run.stale || (before && before.phase !== 'done' && before.phase !== 'refused')) return
  const attempt = Symbol('verification')
  const owner = { trace: run.trace, inputs: run.inputs, attempt }
  const finish = (next: Phase) => { if (current(sessionId)?.attempt === attempt) set(sessionId, { ...owner, ...next }) }
  const request = verifyRequest(run, useCodeStudioStore.getState().documents)
  if (!request) return set(sessionId, { ...owner, phase: 'refused', reason: 'Open the file of the function, then verify again.' })
  set(sessionId, { ...owner, phase: 'previewing' })
  try {
    const preview = await previewGoIDEVerification(sessionId, request)
    flushTyping(sessionId)
    if (current(sessionId)?.phase !== 'previewing') return
    finish(preview.blocked ? { phase: 'blocked', reason: preview.blocked } : { phase: 'confirm', request, preview })
  } catch (error) {
    if (current(sessionId)?.phase === 'previewing') finish({ phase: 'refused', reason: messageOf(error) })
  }
}

export function declineVerification(sessionId: string): void {
  if (current(sessionId)?.phase === 'confirm') set(sessionId, undefined)
}

/** Esegue il test appena confermato. */
export async function confirmVerification(sessionId: string): Promise<void> {
  flushTyping(sessionId)
  const confirmed = current(sessionId)
  if (confirmed?.phase !== 'confirm') return
  const { request, preview, trace, inputs, attempt } = confirmed
  set(sessionId, { trace, inputs, attempt, phase: 'running' })
  const finish = (next: Phase, stopped = STOPPED) => {
    const now = current(sessionId)
    if (now?.attempt !== attempt) return
    if (now.phase !== 'stopping') return set(sessionId, { trace, inputs, attempt, ...next })
    // Fermata: la risposta non si usa, ma un processo rimasto in vita si dice.
    set(sessionId, belongs(sessionId, now) ? { trace, inputs, attempt, phase: 'refused', reason: stopped === STOPPED ? now.reason : stopped } : undefined)
  }
  try {
    const result = await runGoIDEVerification(sessionId, request, preview.source)
    flushTyping(sessionId)
    finish({ phase: 'done', verdict: verdictOf(result, trace) }, result.error.includes('may still be running') ? readable(result.error) : STOPPED)
  } catch (error) {
    finish({ phase: 'refused', reason: messageOf(error) })
  }
}

/** Ferma il processo. Finché non è finito non se ne avvia un altro. */
export async function stopVerification(sessionId: string, reason = STOPPED): Promise<void> {
  const state = current(sessionId)
  const again = state?.phase === 'stopping' && state.problem !== null
  if (!state || (state.phase !== 'running' && !again)) return
  const { trace, inputs, attempt } = state
  const stopping = { trace, inputs, attempt, phase: 'stopping', reason: again ? state.reason : reason } as const
  set(sessionId, { ...stopping, problem: null })
  try {
    await stopGoIDEVerification(sessionId)
  } catch (error) {
    const now = current(sessionId)
    if (now?.attempt === attempt && now.phase === 'stopping') set(sessionId, { ...stopping, problem: messageOf(error) })
  }
}

/** La simulazione è ancora quella verificata. */
function belongs(sessionId: string, { trace, inputs }: FakeRunVerification): boolean {
  const run = useFakeRunStore.getState().runs[sessionId]
  return run?.trace === trace && run.inputs === inputs
}

/** Il risultato non vale più: sparisce, e se il processo è in corso si ferma. */
function invalidate(sessionId: string, state: FakeRunVerification): void {
  if (state.phase === 'stopping') return
  if (state.phase === 'running') return void stopVerification(sessionId, CODE_CHANGED)
  const waiting = (state.phase === 'previewing' || state.phase === 'confirm') && belongs(sessionId, state)
  const { trace, inputs, attempt } = state
  set(sessionId, waiting ? { trace, inputs, attempt, phase: 'refused', reason: CODE_CHANGED } : undefined)
}

/** Il codice Go che il backend leggerebbe è diverso: aprire, salvare o chiudere un file non lo cambia, scartare le modifiche sì. */
export function goCodeChanged(sessionId: string, before: GoIDEEditorDocument[], after: GoIDEEditorDocument[]): boolean {
  const byPath = (documents: GoIDEEditorDocument[]) => new Map(goDocuments(documents, sessionId).map((item) => [item.document.relativePath, item]))
  const old = byPath(before)
  const now = byPath(after)
  return [...new Set([...old.keys(), ...now.keys()])].some((path) => {
    const was = old.get(path)
    const is = now.get(path)
    return (was?.buffer ?? is?.savedContent) !== (is?.buffer ?? was?.savedContent)
  })
}

const active = () => Object.entries(useFakeRunVerifyStore.getState().verifications).filter((entry): entry is [string, FakeRunVerification] => entry[1] !== undefined)

useFakeRunStore.subscribe(() => {
  for (const [sessionId, state] of active()) if (!belongs(sessionId, state)) invalidate(sessionId, state)
})
useCodeStudioStore.subscribe((now, previous) => {
  if (now.sessions !== previous.sessions) {
    // Il backend ferma da solo ciò che girava in un progetto chiuso.
    for (const [sessionId] of active()) if (!now.sessions.some(({ id }) => id === sessionId)) set(sessionId, undefined)
  }
  if (now.documents === previous.documents) return
  for (const [sessionId, state] of active()) if (goCodeChanged(sessionId, previous.documents, now.documents)) invalidate(sessionId, state)
})
