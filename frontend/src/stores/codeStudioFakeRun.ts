/** Fake Run: una simulazione per sessione. Gli stati impossibili non si possono scrivere. */
import { create } from 'zustand'
import { functionKey, type ScopedExplainTarget } from '@/lib/code-studio/explainTarget'
import { FREE_INPUT, keepValues, sameSignature, signatureInputs } from '@/lib/code-studio/fakeRunSignature'
import { currentLine, locateCode, relocateTarget } from '@/lib/code-studio/fakeRunSource'
import type { FakeRunInput, FakeRunSource, FakeRunTrace, HttpInput } from '@/lib/code-studio/fakeRunTypes'
import { isRemoteSessionId } from '@/lib/code-studio/remoteSession'
import { useCodeStudioStore } from './codeStudio'
import { changedOnDiskAt, useDiskLog } from './codeStudioDiskLog'
import { flushTyping } from './codeStudioFreshDocuments'

interface FakeRunSetup {
  sessionId: string
  documentId: string
  relativePath: string
  language: string
  target: ScopedExplainTarget
  /** Chiave dei casi salvati: non cambia quando si modifica il corpo. */
  functionKey: string
  description: string
  inputs: FakeRunInput[]
  /** Diverso da null quando la funzione è un handler HTTP: vale al posto di inputs. */
  http: HttpInput | null
  /** Gli input sono stati proposti o scritti, oppure non ce ne sono. */
  prepared: boolean
  /** La descrizione da cui l'AI ha proposto gli input; null se non li ha proposti lei. Diversa da description: gli input sono di prima. */
  preparedFrom: string | null
  /** Segreti che l'AI ha rimandato e che ora si leggono in chiaro negli input o nel risultato: solo in memoria. */
  secrets: string[]
}

interface NoResult { trace: null; step: 0; error: null; stale: false }

type FakeRunPhase =
  | (NoResult & { phase: 'inputs' | 'ready' })
  | (NoResult & { phase: 'preparing' | 'running'; controller: AbortController })
  /** sources: il codice letto, senza oscurare; resta in locale e serve a riconoscere le modifiche, una per una in changed. */
  | { phase: 'done'; trace: FakeRunTrace; sources: FakeRunSource[]; step: number; error: null; stale: boolean; changed?: readonly boolean[] }
  | (Omit<NoResult, 'error'> & { phase: 'error'; error: string; failed: 'prepare' | 'run' })

export type FakeRunState = FakeRunSetup & FakeRunPhase

const NO_RESULT: NoResult = { trace: null, step: 0, error: null, stale: false }

export const useFakeRunStore = create<{ runs: Readonly<Record<string, FakeRunState>> }>(() => ({ runs: {} }))

const runOf = (sessionId: string): FakeRunState | undefined => useFakeRunStore.getState().runs[sessionId]
const put = (state: FakeRunState): void => useFakeRunStore.setState(({ runs }) => ({ runs: { ...runs, [state.sessionId]: state } }))
const isBusy = (state: FakeRunState) => state.phase === 'preparing' || state.phase === 'running'

function setupOf({ sessionId, documentId, relativePath, language, target, functionKey: key, description, inputs, http, prepared, preparedFrom, secrets }: FakeRunState): FakeRunSetup {
  return { sessionId, documentId, relativePath, language, target, functionKey: key, description, inputs, http, prepared, preparedFrom, secrets }
}

const atRest = (setup: FakeRunSetup): FakeRunState => ({ ...setup, ...NO_RESULT, phase: setup.prepared ? 'ready' : 'inputs' })

function stop(state: FakeRunState | undefined): void {
  if (state && 'controller' in state) state.controller.abort()
}

const openBuffer = (sessionId: string, relativePath: string): string | undefined =>
  useCodeStudioStore.getState().documents.find(({ document }) => document.sessionId === sessionId && document.relativePath === relativePath)?.buffer

/** Per ogni codice letto, se è cambiato. Di un file chiuso resta ciò che si sapeva, o ciò che dice il disco. */
function changedSources(sessionId: string, sources: FakeRunSource[], before: readonly boolean[] = [], onDisk: (path: string) => boolean = () => false): boolean[] {
  return sources.map(({ path, code, startLine }, index) => {
    const buffer = openBuffer(sessionId, path)
    return buffer === undefined ? (before[index] ?? false) || onDisk(path) : locateCode(buffer, code, startLine) === null
  })
}

/** La stessa funzione con un altro testo: restano la descrizione e i valori ancora validi. */
function retarget(setup: FakeRunSetup, target: ScopedExplainTarget): FakeRunSetup {
  const fields = signatureInputs(target, setup.language)
  if (sameSignature(fields, signatureInputs(setup.target, setup.language))) return { ...setup, target }
  return { ...setup, target, inputs: keepValues(fields ?? [FREE_INPUT], setup.inputs), prepared: setup.http ? setup.prepared : fields?.length === 0, preparedFrom: setup.http ? setup.preparedFrom : null }
}

/** Ciò che si era scritto per le altre funzioni della sessione: tornandoci si ritrova. Solo in memoria. */
const leftSetups = new Map<string, Map<string, FakeRunSetup>>()

function leave(state: FakeRunState): void {
  stop(state)
  const setups = leftSetups.get(state.sessionId) ?? new Map<string, FakeRunSetup>()
  leftSetups.set(state.sessionId, setups.set(state.functionKey, setupOf(state)))
}

/** Prepara la simulazione della funzione. Riaprirla sulla stessa, non modificata, lascia tutto com'è. */
export function openFakeRun(sessionId: string, documentId: string, relativePath: string, language: string, target: ScopedExplainTarget): void {
  const projectPath = useCodeStudioStore.getState().sessions.find(({ id }) => id === sessionId)?.project.realPath
  if (!projectPath || isRemoteSessionId(sessionId)) return
  const key = functionKey(projectPath, relativePath, target)
  const previous = runOf(sessionId)
  if (previous?.functionKey === key) {
    if (previous.target.body === target.body) {
      // Il file può essere stato chiuso e riaperto.
      if (previous.documentId !== documentId) put({ ...previous, documentId })
      return
    }
    stop(previous)
    put(atRest({ ...retarget({ ...setupOf(previous), documentId }, target), preparedFrom: null }))
    return
  }
  if (previous) leave(previous)
  const left = leftSetups.get(sessionId)?.get(key)
  if (left) {
    const setup = retarget({ ...left, documentId }, target)
    put(atRest(left.target.body === target.body ? setup : { ...setup, preparedFrom: null }))
    return
  }
  const fields = signatureInputs(target, language)
  put(atRest({
    sessionId, documentId, relativePath, language, target, functionKey: key,
    description: '', inputs: fields ?? [FREE_INPUT], http: null, prepared: fields?.length === 0, preparedFrom: null, secrets: [],
  }))
}

/** La descrizione serve solo a proporre gli input: cambiarla non toglie il risultato. */
export function setDescription(sessionId: string, description: string): void {
  const state = runOf(sessionId)
  if (state && !isBusy(state)) put({ ...state, description })
}

/** Cambiare gli input toglie il risultato, che valeva per quelli di prima. Durante una richiesta non fa nulla. */
function edit(sessionId: string, change: (state: FakeRunState) => Partial<FakeRunSetup>): void {
  const state = runOf(sessionId)
  if (state && !isBusy(state)) put(atRest({ ...setupOf(state), ...change(state) }))
}

export function setInputs(sessionId: string, inputs: FakeRunInput[]): void {
  edit(sessionId, () => ({ inputs, prepared: true }))
}

/** Passa a una richiesta HTTP, o con null torna ai parametri. prepared è false per una richiesta vuota, ancora da proporre. */
export function setHttp(sessionId: string, http: HttpInput | null, prepared = true): void {
  edit(sessionId, (state) => ({
    http,
    prepared: http ? prepared : state.inputs.length === 0,
    preparedFrom: (http === null) === (state.http === null) ? state.preparedFrom : null,
  }))
}

type Engine = typeof import('@/components/code-studio/fakeRunEngine')

/** Una richiesta alla volta; la risposta vale solo se la sessione aspetta ancora questa. */
async function request(
  sessionId: string,
  failed: 'prepare' | 'run',
  work: (engine: Engine, setup: FakeRunSetup & { signal: AbortSignal }) => Promise<(setup: FakeRunSetup) => FakeRunState>,
): Promise<void> {
  const state = runOf(sessionId)
  if (!state || isBusy(state)) return
  const controller = new AbortController()
  const setup = setupOf(state)
  put({ ...setup, ...NO_RESULT, phase: failed === 'prepare' ? 'preparing' : 'running', controller })
  const finish = (next: (setup: FakeRunSetup) => FakeRunState) => {
    const now = runOf(sessionId)
    if (now && 'controller' in now && now.controller === controller) put(next(setupOf(now)))
  }
  try {
    finish(await work(await import('@/components/code-studio/fakeRunEngine'), { ...setup, signal: controller.signal }))
  } catch (error) {
    finish((now) => ({ ...now, ...NO_RESULT, phase: 'error', failed, error: error instanceof Error ? error.message : String(error) }))
  }
}

/** Chiede all'AI gli input. Solo da un click. */
export function prepareInputs(sessionId: string): Promise<void> {
  return request(sessionId, 'prepare', async (engine, setup) => {
    const { target, inputs, http, secrets } = await engine.prepareFakeRun(setup)
    return (now) => {
      // In una richiesta HTTP i parametri restano da parte, ma seguono la firma.
      const current = retarget(now, target)
      return atRest({ ...current, inputs: http ? current.inputs : inputs, http, secrets, prepared: true, preparedFrom: now.description })
    }
  })
}

/** Chiede all'AI la simulazione. Solo da un click. */
export function run(sessionId: string): Promise<void> {
  return request(sessionId, 'run', async (engine, setup) => {
    const asked = Date.now()
    const { target, result } = await engine.simulateFakeRun(setup)
    if (!result) return (now) => ({ ...retarget(now, target), ...NO_RESULT, phase: 'error', failed: 'run', error: 'The parameters changed. Check the inputs, then run again.' })
    return (now) => {
      flushTyping(sessionId)
      const changed = changedSources(sessionId, result.sources, [], (path) => changedOnDiskAt(sessionId, path) > asked)
      return { ...retarget(now, target), phase: 'done', ...result, step: 0, error: null, stale: changed.includes(true), changed }
    }
  })
}

/** Ferma l'attesa: la risposta, se arriva, è ignorata. */
export function cancel(sessionId: string): void {
  const current = runOf(sessionId)
  if (!current || !isBusy(current)) return
  stop(current)
  put(atRest(setupOf(current)))
}

/** Toglie il risultato o l'errore e tiene gli input. */
export function reset(sessionId: string): void {
  const current = runOf(sessionId)
  if (!current) return
  stop(current)
  put(atRest(setupOf(current)))
}

export function goToStep(sessionId: string, step: number): void {
  const current = runOf(sessionId)
  if (current?.phase === 'done') put({ ...current, step: Math.min(Math.max(0, step), current.trace.steps.length - 1) })
}

/** Dove sta adesso la funzione, per il backend: una riga della sua dichiarazione. null se è cambiata o il file è chiuso. */
export function fakeRunTargetLocation({ sessionId, relativePath, target }: FakeRunState): { relativePath: string; line: number } | null {
  const buffer = openBuffer(sessionId, relativePath)
  const now = buffer === undefined ? null : relocateTarget(target, buffer)
  return now && { relativePath, line: now.line }
}

/** La riga di adesso di un passo o di un frame, dopo modifiche altrove nel file; null se quel codice è cambiato. */
export function fakeRunStepLine(state: FakeRunState, path: string, line: number): number | null {
  const source = state.phase === 'done' ? state.sources.find((item) => item.path === path && line >= item.startLine && line < item.startLine + item.code.split('\n').length) : undefined
  if (!source) return null
  const buffer = openBuffer(state.sessionId, path)
  return buffer === undefined ? line : currentLine(buffer, source, line)
}

function dropClosedSessions(open: ReadonlySet<string>): void {
  const runs = Object.entries(useFakeRunStore.getState().runs)
  const closed = runs.filter(([id]) => !open.has(id))
  if (closed.length === 0) return
  for (const [, state] of closed) stop(state)
  useFakeRunStore.setState({ runs: Object.fromEntries(runs.filter(([id]) => open.has(id))) })
}

function refreshStale(onDisk?: (sessionId: string, path: string) => boolean): void {
  for (const state of Object.values(useFakeRunStore.getState().runs)) {
    if (state.phase !== 'done') continue
    const changed = changedSources(state.sessionId, state.sources, state.changed, (path) => onDisk?.(state.sessionId, path) ?? false)
    if (changed.some((value, index) => value !== (state.changed?.[index] ?? false))) put({ ...state, stale: changed.includes(true), changed })
  }
}

useCodeStudioStore.subscribe((state, previous) => {
  if (state.sessions !== previous.sessions) dropClosedSessions(new Set(state.sessions.map(({ id }) => id)))
  if (state.documents !== previous.documents) refreshStale()
})
useFakeRunStore.subscribe(({ runs }, previous) => {
  for (const id of Object.keys(previous.runs)) if (!runs[id]) leftSetups.delete(id)
})
useDiskLog.subscribe((now, previous) => refreshStale((id, path) => now[id] !== previous[id] && changedOnDiskAt(id, path, now[id]) > changedOnDiskAt(id, path, previous[id])))
