/** "Verify for real": esegue la funzione Go con i valori della simulazione e confronta i risultati. */
import { create } from 'zustand'
import { subscribeGoIDEEvents } from '@/lib/code-studio-api'
import { previewGoIDEVerification, runGoIDEVerification, stopGoIDEVerification, type GoIDEVerifyPreview, type GoIDEVerifyRequest } from '@/lib/code-studio-debug-api'
import { flushBufferSync } from '@/lib/code-studio/codeStudioBufferSync'
import type { GoIDEFilesChanged } from '@/lib/code-studio/codeStudioDiskChanges'
import type { FakeRunTrace } from '@/lib/code-studio/fakeRunTypes'
import { useCodeStudioStore, type GoIDEEditorDocument } from '@/stores/codeStudio'
import { fakeRunTargetLocation, useFakeRunStore, type FakeRunState } from '@/stores/codeStudioFakeRun'
import type { Verdict } from './FakeRunVerdict'
import { readable, verdictOf } from './fakeRunVerifyOutcome'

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

/** Ciò che il backend non è riuscito a togliere: si dice sempre, anche se il risultato non serve più. */
const LEFT_BEHIND = /could not remove the temporary folder|may still be running/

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

/** Una funzione di libreria: il suo percorso è assoluto e il backend verifica solo il progetto. */
export const isOutsideProject = ({ relativePath }: FakeRunState): boolean => /^(?:\/|[A-Za-z]:)/.test(relativePath)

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

/** Mostra il test che partirebbe. Solo da un click; non esegue nulla. */
export async function previewVerification(sessionId: string): Promise<void> {
  flushTyping(sessionId)
  const run = useFakeRunStore.getState().runs[sessionId]
  const before = current(sessionId)
  if (run?.phase !== 'done' || run.stale || isOutsideProject(run) || (before && before.phase !== 'done' && before.phase !== 'refused')) return
  watchDisk()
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

/** Chiude la conferma, o lascia perdere il test che si stava preparando. */
export function declineVerification(sessionId: string): void {
  const phase = current(sessionId)?.phase
  if (phase === 'confirm' || phase === 'previewing') set(sessionId, undefined)
}

/** La risposta di un'esecuzione fermata non si usa; detail è ciò che il backend dice della sua fine, se conta. */
function settleStopped(sessionId: string, attempt: symbol, detail: string | null): void {
  const now = current(sessionId)
  if (now?.attempt === attempt && now.phase === 'stopping' && belongs(sessionId, now)) {
    return set(sessionId, { trace: now.trace, inputs: now.inputs, attempt, phase: 'refused', reason: detail ?? now.reason })
  }
  if (now?.attempt === attempt) set(sessionId, undefined)
  // Il pannello mostra altro, o il progetto è chiuso: resta l'avviso di Code Studio.
  if (detail && LEFT_BEHIND.test(detail)) useCodeStudioStore.setState({ error: `Verify for real: ${detail}` })
}

/** Esegue il test appena confermato. */
export async function confirmVerification(sessionId: string): Promise<void> {
  flushTyping(sessionId)
  const confirmed = current(sessionId)
  if (confirmed?.phase !== 'confirm') return
  const { request, preview, trace, inputs, attempt } = confirmed
  set(sessionId, { trace, inputs, attempt, phase: 'running' })
  const finish = (next: Phase, detail: string | null) => {
    const now = current(sessionId)
    if (now?.attempt === attempt && now.phase === 'running') set(sessionId, { trace, inputs, attempt, ...next })
    else settleStopped(sessionId, attempt, detail)
  }
  try {
    const result = await runGoIDEVerification(sessionId, request, preview.source)
    flushTyping(sessionId)
    finish({ phase: 'done', verdict: verdictOf(result, trace) }, LEFT_BEHIND.test(result.error) ? readable(result.error) : null)
  } catch (error) {
    const reason = messageOf(error)
    finish({ phase: 'refused', reason }, reason)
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

/** Un file Go chiuso, o una cartella eliminata: di un file aperto conta il testo dell'editor, che si aggiorna da solo. */
function diskChangeCounts(sessionId: string, { changes, overflow }: GoIDEFilesChanged): boolean {
  const open = new Set(goDocuments(useCodeStudioStore.getState().documents, sessionId).map(({ document }) => document.relativePath))
  return overflow || changes.some(({ relativePath, kind }) => (relativePath.endsWith('.go') && !open.has(relativePath)) || (kind === 3 && !/\.[^/]*$/.test(relativePath)))
}

let stopWatching: (() => void) | undefined
/** Dalla prima verifica: prima non c'è nulla da togliere. */
function watchDisk(): void {
  stopWatching ??= subscribeGoIDEEvents(({ type, sessionId, payload }) => {
    if (type !== 'files.changed' || !sessionId) return
    const state = current(sessionId)
    if (state && diskChangeCounts(sessionId, payload as GoIDEFilesChanged)) invalidate(sessionId, state)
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
  // Pannello nascosto: una conferma non deve comparire da sola quando si riapre.
  if (now.layout !== previous.layout && !now.layout.bottomOpen) for (const [sessionId] of active()) declineVerification(sessionId)
  if (now.documents === previous.documents) return
  for (const [sessionId, state] of active()) if (goCodeChanged(sessionId, previous.documents, now.documents)) invalidate(sessionId, state)
})
