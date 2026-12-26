import { create } from 'zustand'
import { confirm } from '@/lib/confirmDialog'
import { createOutputBatcher } from '@/lib/code-studio/outputBatcher'
import { subscribeGoIDEEvents, type GoIDEEvent } from '@/lib/code-studio-api'
import {
  detectGoIDEDelve, evaluateGoIDEDebug, getGoIDEDebugGoroutines, getGoIDEDebugScopes, getGoIDEDebugStack, getGoIDEDebugVariables, installGoIDEDelve,
  listGoIDEBreakpoints, listGoIDEDebugThreads, listGoIDEExceptionBreakpoints, listGoIDEFunctionBreakpoints, runGoIDEDebugToCursor, setGoIDEBreakpoints,
  setGoIDEExceptionBreakpoints, setGoIDEFunctionBreakpoints, startGoIDEDebug, startGoIDEJavaDebug, startCamelDebug, startJavaOsgiDebug, startNativeDebug, startPythonDebug, startRustDebug, startWebDebug, stepGoIDEDebug, stopGoIDEDebug,
  type GoIDEBreakpoint, type GoIDEBreakpointState, type GoIDEExceptionBreakpoints, type GoIDEExceptionBreakpointSettings, type GoIDEFunctionBreakpoints, type GoIDEFunctionBreakpointSettings, type GoIDEDebugFrame, type GoIDEDebugOutput, type GoIDEDebugRequest, type GoIDEDebugScope,
  type CamelDebugTarget, type GoIDEDebugSession, type GoIDEJavaDebugRequest, type GoIDEPythonDebugRequest, type GoIDERustDebugRequest, type GoIDENativeDebugRequest, type GoIDEWebDebugRequest, type GoIDEDebugStepAction, type GoIDEGoroutineOverview, type GoIDEDelveInfo, type GoIDEDebugThread, type GoIDEDebugVariable, type GoIDEFileBreakpoints,
} from '@/lib/code-studio-debug-api'
import { isRemoteSessionId } from '@/lib/code-studio/remoteSession'
import { useCodeStudioStore } from './codeStudio'
import { useCodeStudioLspStore } from './codeStudioLsp'
import { studioToast } from './codeStudioToast'

const MAX_CONSOLE_LINES = 2000
const DEBUG_OUTPUT_FLUSH_MS = 120
const MAX_DEBUGGERS_PER_SESSION = 5
/** Suggerimento del terminale di Delve: in un IDE non serve. */
const DELVE_NOISE = /^Type 'dlv help' for list of commands\.?\s*$/
/** Messaggio del backend per una variabile non visibile nel frame selezionato. */
const OUT_OF_SCOPE = /is not visible in the selected frame$/
const DELVE_MODULE = 'github.com/go-delve/delve/cmd/dlv@latest'

export interface GoIDEDebugConsoleLine {
  id: number
  category: 'stdout' | 'stderr' | 'console' | 'input' | 'result' | 'error'
  text: string
}

export interface GoIDEWatchValue {
  value: string
  type?: string
  reference: number
  error?: boolean
  /** La variabile esiste ma non nel frame selezionato: non è un errore, si mostra attenuata. */
  outOfScope?: boolean
}

/** Stato di una sessione di debug: dati di pausa validi solo finché info.state è 'stopped'. */
export interface GoIDEDebugView {
  /** Changes once per backend pause, independently of lazy scope/goroutine loads. */
  pauseRevision?: number
  info: GoIDEDebugSession
  threads: GoIDEDebugThread[]
  frames: GoIDEDebugFrame[]
  threadId: number | null
  frameId: number | null
  scopes: GoIDEDebugScope[]
  /** Figli già caricati per variablesReference. */
  children: Record<number, GoIDEDebugVariable[]>
  watchValues: Record<string, GoIDEWatchValue>
  console: GoIDEDebugConsoleLine[]
  loading: boolean
  /** Istantanea di tutte le goroutine alla pausa corrente (vista Concurrency). */
  goroutines: GoIDEGoroutineOverview | null
  goroutinesLoading: boolean
  /** Conteggio per stato a ogni pausa della sessione: la timeline della vista Concurrency. */
  timeline: GoIDEGoroutineSample[]
  /** Goroutine id → first pause (ms since epoch) where it was seen, and in how many pauses: its lifetime lower bound. */
  firstSeen?: Record<number, { at: number; pauses: number }>
  /** Richiesta originale, per Rerun. */
  request: GoIDEDebugRequest | null
  /** Richiesta di una sessione Java: serve al riavvio, che per Java non passa da Delve. */
  javaRequest?: GoIDEJavaDebugRequest | null
  /** Route debugger Camel: il riavvio si ricollega alla stessa JVM. */
  camelTarget?: { sessionId: string; target: CamelDebugTarget } | null
  /** Sessione OSGi (Equinox con JDWP): il riavvio rilancia il framework. */
  osgiSessionId?: string
  /** .product/.launch della sessione OSGi ('' = i bundle nel framework). */
  osgiFile?: string
  /** Richiesta di una sessione Python (debugpy): serve al riavvio, che non passa da Delve. */
  pythonRequest?: GoIDEPythonDebugRequest | null
  rustRequest?: GoIDERustDebugRequest | null
  /** Native executable (C/C++, Zig, Swift) under CodeLLDB: used by restart. */
  nativeRequest?: GoIDENativeDebugRequest | null
  /** Richiesta di una sessione JS/TS (js-debug): serve al riavvio, che non passa da Delve. */
  webRequest?: GoIDEWebDebugRequest | null
}

export interface GoIDEGoroutineSample {
  pause: number
  at: number
  total: number
  counts: Record<string, number>
}

/** Pause ricordate nella timeline: bastano per vedere una crescita, senza accumulare memoria. */
const MAX_TIMELINE_SAMPLES = 60

export function goroutineSample(overview: GoIDEGoroutineOverview, pause: number, at: number): GoIDEGoroutineSample {
  const counts: Record<string, number> = {}
  for (const goroutine of overview.goroutines ?? []) counts[goroutine.state] = (counts[goroutine.state] ?? 0) + 1
  return { pause, at, total: overview.goroutines?.length ?? 0, counts }
}

export interface GoIDEExecutionPoint {
  relativePath: string
  line: number
  /** true solo per il frame in cima: gli altri frame si evidenziano in modo più tenue. */
  top: boolean
}

interface GoIDEDebugState {
  debuggers: Record<string, GoIDEDebugView>
  activeBySession: Record<string, string | null>
  breakpoints: Record<string, Record<string, GoIDEBreakpointState[]>>
  /** Breakpoint di funzione e "Stop on every panic", per sessione. */
  functionBreakpoints: Record<string, GoIDEFunctionBreakpoints>
  /** Breakpoint su eccezione (filtri del debug adapter), per sessione. */
  exceptionBreakpoints: Record<string, GoIDEExceptionBreakpoints>
  watches: Record<string, string[]>
  delve: Record<string, GoIDEDelveInfo>
  error: string | null
  start: (request: GoIDEDebugRequest) => Promise<void>
  startJava: (request: GoIDEJavaDebugRequest) => Promise<void>
  /** Route debugger Camel collegato a una JVM in esecuzione (nodi della route, Exchange). */
  startCamel: (sessionId: string, target: CamelDebugTarget) => Promise<void>
  /** Debug dei bundle OSGi: Equinox parte in attesa del debugger, che si collega da solo. */
  startOsgi: (sessionId: string, file?: string) => Promise<void>
  startRust: (request: GoIDERustDebugRequest) => Promise<void>
  startNative: (request: GoIDENativeDebugRequest) => Promise<void>
  startPython: (request: GoIDEPythonDebugRequest) => Promise<void>
  startWeb: (request: GoIDEWebDebugRequest) => Promise<void>
  stop: (debugId: string) => Promise<void>
  restart: (debugId: string) => Promise<void>
  step: (debugId: string, action: GoIDEDebugStepAction) => Promise<void>
  selectDebugger: (sessionId: string, debugId: string) => void
  selectThread: (debugId: string, threadId: number) => Promise<void>
  selectFrame: (debugId: string, frameId: number) => Promise<void>
  refreshGoroutines: (debugId: string) => Promise<void>
  loadChildren: (debugId: string, reference: number) => Promise<void>
  evaluate: (debugId: string, expression: string) => Promise<void>
  addWatch: (sessionId: string, expression: string) => void
  removeWatch: (sessionId: string, expression: string) => void
  loadBreakpoints: (sessionId: string) => Promise<void>
  toggleBreakpoint: (sessionId: string, relativePath: string, line: number) => Promise<void>
  setBreakpointLines: (sessionId: string, relativePath: string, lines: number[]) => Promise<void>
  /** Cambia condizione, hit count, logpoint o attivazione di un breakpoint; null lo rimuove. */
  updateBreakpoint: (sessionId: string, relativePath: string, line: number, patch: Partial<GoIDEBreakpoint> | null) => Promise<void>
  /** Aggiunge un breakpoint con opzioni o sostituisce quello della riga. */
  putBreakpoint: (sessionId: string, relativePath: string, breakpoint: GoIDEBreakpoint) => Promise<void>
  /** Attiva o disattiva tutti i breakpoint di riga del progetto (Mute Breakpoints). */
  setAllBreakpointsDisabled: (sessionId: string, disabled: boolean) => Promise<void>
  loadFunctionBreakpoints: (sessionId: string) => Promise<void>
  setFunctionBreakpoints: (sessionId: string, settings: GoIDEFunctionBreakpointSettings) => Promise<boolean>
  loadExceptionBreakpoints: (sessionId: string) => Promise<void>
  setExceptionBreakpoints: (sessionId: string, settings: GoIDEExceptionBreakpointSettings) => Promise<boolean>
  runToCursor: (debugId: string, relativePath: string, line: number) => Promise<void>
  installDelve: (sessionId: string) => Promise<boolean>
  detectDelve: (sessionId: string) => Promise<GoIDEDelveInfo | null>
  handleEvent: (event: GoIDEEvent) => void
}

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}

let lineSequence = 0
let unsubscribe: (() => void) | null = null
/** Ogni pausa ha un token: risposte arrivate dopo un resume vengono scartate. */
const pauseTokens: Record<string, number> = {}

function ensureSubscribed(handle: (event: GoIDEEvent) => void): void {
  if (!unsubscribe) unsubscribe = subscribeGoIDEEvents(handle)
}

function emptyView(info: GoIDEDebugSession, request: GoIDEDebugRequest | null = null): GoIDEDebugView {
  return { info, threads: [], frames: [], threadId: null, frameId: null, scopes: [], children: {}, watchValues: {}, console: [], loading: false, goroutines: null, goroutinesLoading: false, timeline: [], request }
}

function appendLines(lines: GoIDEDebugConsoleLine[], category: GoIDEDebugConsoleLine['category'], text: string): GoIDEDebugConsoleLine[] {
  const next = [...lines, { id: ++lineSequence, category, text }]
  return next.length > MAX_CONSOLE_LINES ? next.slice(next.length - MAX_CONSOLE_LINES) : next
}

function consoleCategory(output: GoIDEDebugOutput): GoIDEDebugConsoleLine['category'] {
  if (output.category === 'stderr') return 'stderr'
  if (output.category === 'stdout') return 'stdout'
  return 'console'
}

/** Prima riga del frame con sorgente di progetto: in pausa manuale la cima è spesso nel runtime. */
function preferredFrame(frames: GoIDEDebugFrame[]): GoIDEDebugFrame | null {
  return frames.find((frame) => frame.relativePath) ?? frames[0] ?? null
}

/** Punto di esecuzione del debug attivo della sessione, per evidenziare la riga nell'editor. */
export function executionPoint(state: Pick<GoIDEDebugState, 'debuggers' | 'activeBySession'>, sessionId: string): GoIDEExecutionPoint | null {
  const debugId = state.activeBySession[sessionId]
  const view = debugId ? state.debuggers[debugId] : null
  if (!view || view.info.state !== 'stopped') return null
  const frame = view.frames.find((item) => item.id === view.frameId)
  if (!frame?.relativePath) return null
  return { relativePath: frame.relativePath, line: frame.line, top: view.frames[0]?.id === frame.id }
}

/** Sessione di debug mostrata nella tool window: quella scelta o la più recente. */
export function activeDebugView(state: Pick<GoIDEDebugState, 'debuggers' | 'activeBySession'>, sessionId: string): GoIDEDebugView | null {
  const debugId = state.activeBySession[sessionId]
  return debugId ? state.debuggers[debugId] ?? null : null
}

/** true se c'è un debug non terminato nella sessione. */
export function hasLiveDebugger(state: Pick<GoIDEDebugState, 'debuggers'>, sessionId: string): boolean {
  return Object.values(state.debuggers).some((view) => view.info.sessionId === sessionId && view.info.state !== 'terminated')
}

/** Tiene solo le ultime sessioni terminate del progetto, così la console dei debug vecchi non cresce senza limite. */
function pruneFinished(debuggers: Record<string, GoIDEDebugView>, sessionId: string): Record<string, GoIDEDebugView> {
  const finished = Object.values(debuggers).filter((view) => view.info.sessionId === sessionId && view.info.state === 'terminated')
  const dropped = new Set(finished.slice(0, Math.max(0, finished.length - (MAX_DEBUGGERS_PER_SESSION - 1))).map((view) => view.info.id))
  return Object.fromEntries(Object.entries(debuggers).filter(([id]) => !dropped.has(id)))
}

function linesOf(states: Array<{ line: number }> | undefined): number[] {
  return (states ?? []).map((item) => item.line)
}

/** Solo la parte salvata di un breakpoint: la verifica di Delve non torna al backend. */
export function breakpointSpec(state: GoIDEBreakpointState): GoIDEBreakpoint {
  const spec: GoIDEBreakpoint = { line: state.line }
  if (state.condition) spec.condition = state.condition
  if (state.hitCondition) spec.hitCondition = state.hitCondition
  if (state.logMessage) spec.logMessage = state.logMessage
  if (state.disabled) spec.disabled = true
  return spec
}

/** Breakpoint con condizione, hit count o messaggio: si disegna con un glifo diverso. */
export function hasBreakpointOptions(state: Pick<GoIDEBreakpoint, 'condition' | 'hitCondition' | 'logMessage'>): boolean {
  return !!(state.condition || state.hitCondition || state.logMessage)
}

function sameLines(left: number[], right: number[]): boolean {
  return left.length === right.length && left.every((line, index) => line === right[index])
}

export async function confirmDelveInstall(sessionId: string): Promise<boolean> {
  const remote = isRemoteSessionId(sessionId)
  return confirm({
    title: 'Install Delve?',
    message: `The Go debugger (dlv) is not installed${remote ? ' on the server' : ''}.\n\nCommand: go install ${DELVE_MODULE}\n\n${remote ? 'The server downloads Delve and installs it into ~/.adomnia-server/tools, with its own Go. No sudo, and this computer is not changed.' : "Downloads Delve through your Go proxy and installs it into adOmnia's local tools folder, using the Go SDK selected for this project."} Output appears in the Run console.`,
    confirmLabel: 'Install Delve',
  })
}

export const useCodeStudioDebugStore = create<GoIDEDebugState>((set, get) => {
  const updateView = (debugId: string, update: (view: GoIDEDebugView) => Partial<GoIDEDebugView>) => set((state) => {
    const view = state.debuggers[debugId]
    return view ? { debuggers: { ...state.debuggers, [debugId]: { ...view, ...update(view) } } } : {}
  })

  // Il debug adapter manda un evento per riga: un programma che scrive molto non deve ridisegnare il pannello a ogni riga.
  const debugOutput = createOutputBatcher<GoIDEDebugOutput>((items) => {
    for (const debugId of new Set(items.map((item) => item.debugId))) {
      updateView(debugId, (view) => ({
        console: items.filter((item) => item.debugId === debugId).reduce((lines, item) => appendLines(lines, consoleCategory(item), item.text.replace(/\n$/, '')), view.console),
      }))
    }
  }, DEBUG_OUTPUT_FLUSH_MS)

  const isCurrentPause = (debugId: string, token: number) => pauseTokens[debugId] === token && get().debuggers[debugId]?.info.state === 'stopped'

  const evaluateWatches = async (debugId: string, frameId: number, token: number) => {
    const view = get().debuggers[debugId]
    if (!view) return
    const values: Record<string, GoIDEWatchValue> = {}
    for (const expression of get().watches[view.info.sessionId] ?? []) {
      try {
        // oxlint-disable-next-line eslint/no-await-in-loop -- watches are evaluated one by one: the debug adapter serialises requests on a paused frame
        const result = await evaluateGoIDEDebug(debugId, expression, frameId, 'watch')
        values[expression] = { value: result.result, type: result.type, reference: result.variablesReference }
      } catch (error) {
        const message = errorMessage(error)
        values[expression] = { value: message, reference: 0, error: true, outOfScope: OUT_OF_SCOPE.test(message) }
      }
    }
    if (isCurrentPause(debugId, token)) updateView(debugId, () => ({ watchValues: values }))
  }

  // The path of a frame belongs to the debugged project: another one, on this computer or on a server, can have the same.
  const revealFrame = (debugId: string, frame: GoIDEDebugFrame) => {
    const studio = useCodeStudioStore.getState()
    const sessionId = get().debuggers[debugId]?.info.sessionId
    if (sessionId === studio.activeSessionId) return void studio.openLocation(frame.relativePath!, frame.line, frame.column || 1)
    const project = studio.sessions.find((session) => session.id === sessionId)?.project.name ?? 'another project'
    studioToast(`Paused in ${project} at ${frame.relativePath}:${frame.line}. Switch to that project to see it.`, 'info')
  }

  const loadFrame = async (debugId: string, frame: GoIDEDebugFrame, token: number, reveal: boolean) => {
    const scopes = await getGoIDEDebugScopes(debugId, frame.id)
    const children: Record<number, GoIDEDebugVariable[]> = {}
    for (const scope of scopes.filter((item) => !item.expensive && item.variablesReference > 0)) {
      // oxlint-disable-next-line eslint/no-await-in-loop -- scopes are expanded sequentially against the single paused debug adapter
      children[scope.variablesReference] = await getGoIDEDebugVariables(debugId, scope.variablesReference)
    }
    if (!isCurrentPause(debugId, token)) return
    updateView(debugId, () => ({ frameId: frame.id, scopes, children, loading: false }))
    if (reveal && frame.relativePath) revealFrame(debugId, frame)
    await evaluateWatches(debugId, frame.id, token)
  }

  // Dopo variabili e frame, così la riga in pausa e i valori arrivano per primi.
  const loadGoroutines = async (debugId: string, token: number) => {
    updateView(debugId, () => ({ goroutinesLoading: true }))
    try {
      const overview = await getGoIDEDebugGoroutines(debugId)
      if (!isCurrentPause(debugId, token)) return
      updateView(debugId, (view) => {
        const last = view.timeline[view.timeline.length - 1]
        const sample = goroutineSample(overview, token, Date.now())
        // Un Refresh nella stessa pausa aggiorna l'ultimo punto invece di aggiungerne uno.
        const timeline = last?.pause === token ? [...view.timeline.slice(0, -1), sample] : [...view.timeline, sample].slice(-MAX_TIMELINE_SAMPLES)
        const firstSeen = { ...(view.firstSeen ?? {}) }
        const newPause = last?.pause !== token
        for (const goroutine of overview.goroutines ?? []) {
          const seen = firstSeen[goroutine.id]
          firstSeen[goroutine.id] = seen ? { at: seen.at, pauses: seen.pauses + (newPause ? 1 : 0) } : { at: Date.now(), pauses: 1 }
        }
        return { goroutines: overview, goroutinesLoading: false, timeline, firstSeen }
      })
    } catch (error) {
      if (isCurrentPause(debugId, token)) updateView(debugId, (view) => ({ goroutinesLoading: false, console: appendLines(view.console, 'error', `Goroutines: ${errorMessage(error)}`) }))
    }
  }

  const loadPause = async (debugId: string, preferredThread: number) => {
    const token = pauseTokens[debugId] ?? 0
    try {
      const threads = await listGoIDEDebugThreads(debugId)
      const threadId = threads.some((thread) => thread.id === preferredThread) ? preferredThread : threads[0]?.id ?? null
      const frames = threadId === null ? [] : await getGoIDEDebugStack(debugId, threadId)
      if (!isCurrentPause(debugId, token)) return
      updateView(debugId, () => ({ threads, threadId, frames }))
      const frame = preferredFrame(frames)
      // A manual Pause often lands in the runtime without source: the frame can fail, the goroutines must still load.
      try {
        if (frame) await loadFrame(debugId, frame, token, true)
        else updateView(debugId, () => ({ loading: false }))
      } catch (error) {
        if (isCurrentPause(debugId, token)) updateView(debugId, (view) => ({ loading: false, console: appendLines(view.console, 'error', errorMessage(error)) }))
      }
      await loadGoroutines(debugId, token)
    } catch (error) {
      if (isCurrentPause(debugId, token)) updateView(debugId, (view) => ({ loading: false, console: appendLines(view.console, 'error', errorMessage(error)) }))
    }
  }

  const applyState = (info: GoIDEDebugSession) => {
    const previous = get().debuggers[info.id]
    pauseTokens[info.id] = (pauseTokens[info.id] ?? 0) + 1
    set((state) => {
      const base = previous ?? emptyView(info)
      const paused = info.state === 'stopped'
      let console = base.console
      if (info.state === 'terminated' && previous?.info.state !== 'terminated') {
        console = appendLines(console, info.error ? 'error' : 'console', info.error ? `Debugger stopped: ${info.error}` : 'Debug session finished.')
      }
      // In esecuzione i dati di pausa non valgono più: si svuotano per non mostrare valori vecchi.
      const view: GoIDEDebugView = paused
        ? { ...base, info, console, threadId: info.threadId ?? null, loading: true, pauseRevision: pauseTokens[info.id] }
        : { ...base, info, console, frames: [], scopes: [], children: {}, watchValues: {}, frameId: null, loading: false, goroutines: null, goroutinesLoading: false }
      return { debuggers: { ...state.debuggers, [info.id]: view } }
    })
    if (info.state === 'stopped') void loadPause(info.id, info.threadId ?? 0)
  }

  const showFileBreakpoints = (sessionId: string, relativePath: string, states: GoIDEBreakpointState[]) =>
    set((state) => ({ breakpoints: { ...state.breakpoints, [sessionId]: { ...state.breakpoints[sessionId], [relativePath]: states } } }))

  // Aggiornamento ottimistico: il pallino compare subito, Delve lo verifica dopo; su errore torna lo stato di prima.
  const sendBreakpoints = async (sessionId: string, relativePath: string, breakpoints: GoIDEBreakpoint[]) => {
    const previous = get().breakpoints[sessionId]?.[relativePath] ?? []
    showFileBreakpoints(sessionId, relativePath, breakpoints.map((item) => ({ ...item, verified: false })))
    try {
      showFileBreakpoints(sessionId, relativePath, await setGoIDEBreakpoints(sessionId, relativePath, breakpoints))
    } catch (error) {
      showFileBreakpoints(sessionId, relativePath, previous)
      set({ error: errorMessage(error) })
      useCodeStudioStore.setState({ error: errorMessage(error) })
    }
  }

  const specsOf = (sessionId: string, relativePath: string) => (get().breakpoints[sessionId]?.[relativePath] ?? []).map(breakpointSpec)

  return {
    debuggers: {},
    activeBySession: {},
    breakpoints: {},
    functionBreakpoints: {},
    exceptionBreakpoints: {},
    watches: {},
    delve: {},
    error: null,

    start: async (request) => {
      ensureSubscribed((event) => get().handleEvent(event))
      set({ error: null })
      const sessionId = request.sessionId
      try {
        // Un server remoto è già un Delve in ascolto; attach e remote non compilano i file del progetto.
        if (request.mode !== 'remote') {
          const delve = await get().detectDelve(sessionId)
          if (!delve) return
          if (!delve.available) {
            if (await confirmDelveInstall(sessionId)) await get().installDelve(sessionId)
            return
          }
        }
        if ((request.mode === 'debug' || request.mode === 'test') && !await useCodeStudioStore.getState().saveAllDocuments(sessionId)) return
        const info = await startGoIDEDebug(request)
        set((state) => ({
          debuggers: { ...pruneFinished(state.debuggers, sessionId), [info.id]: { ...(state.debuggers[info.id] ?? emptyView(info)), request } },
          activeBySession: { ...state.activeBySession, [sessionId]: info.id },
        }))
        useCodeStudioStore.getState().updateLayout({ bottomOpen: true })
        useCodeStudioLspStore.getState().showToolWindow('debug')
      } catch (error) {
        set({ error: errorMessage(error) })
        useCodeStudioStore.setState({ error: errorMessage(error) })
      }
    },

    startJava: async (request) => {
      ensureSubscribed((event) => get().handleEvent(event))
      set({ error: null })
      const sessionId = request.sessionId
      try {
        if (!await useCodeStudioStore.getState().saveAllDocuments(sessionId)) return
        const info = await startGoIDEJavaDebug(request)
        set((state) => ({
          debuggers: { ...pruneFinished(state.debuggers, sessionId), [info.id]: { ...(state.debuggers[info.id] ?? emptyView(info)), javaRequest: request } },
          activeBySession: { ...state.activeBySession, [sessionId]: info.id },
        }))
        useCodeStudioStore.getState().updateLayout({ bottomOpen: true })
        useCodeStudioLspStore.getState().showToolWindow('debug')
      } catch (error) {
        set({ error: errorMessage(error) })
        useCodeStudioStore.setState({ error: errorMessage(error) })
      }
    },

    startCamel: async (sessionId, target) => {
      ensureSubscribed((event) => get().handleEvent(event))
      set({ error: null })
      try {
        const info = await startCamelDebug(sessionId, target)
        set((state) => ({
          debuggers: { ...pruneFinished(state.debuggers, sessionId), [info.id]: { ...(state.debuggers[info.id] ?? emptyView(info)), camelTarget: { sessionId, target } } },
          activeBySession: { ...state.activeBySession, [sessionId]: info.id },
        }))
        useCodeStudioStore.getState().updateLayout({ bottomOpen: true })
        useCodeStudioLspStore.getState().showToolWindow('debug')
      } catch (error) {
        set({ error: errorMessage(error) })
        throw error
      }
    },

    startOsgi: async (sessionId, file = '') => {
      ensureSubscribed((event) => get().handleEvent(event))
      set({ error: null })
      try {
        if (!await useCodeStudioStore.getState().saveAllDocuments(sessionId)) return
        const info = await startJavaOsgiDebug(sessionId, file)
        set((state) => ({
          debuggers: { ...pruneFinished(state.debuggers, sessionId), [info.id]: { ...(state.debuggers[info.id] ?? emptyView(info)), osgiSessionId: sessionId, osgiFile: file } },
          activeBySession: { ...state.activeBySession, [sessionId]: info.id },
        }))
        useCodeStudioStore.getState().updateLayout({ bottomOpen: true })
        useCodeStudioLspStore.getState().showToolWindow('debug')
      } catch (error) {
        set({ error: errorMessage(error) })
        useCodeStudioStore.setState({ error: errorMessage(error) })
      }
    },

    startPython: async (request) => {
      ensureSubscribed((event) => get().handleEvent(event))
      set({ error: null })
      const sessionId = request.sessionId
      try {
        if (!await useCodeStudioStore.getState().saveAllDocuments(sessionId)) return
        const info = await startPythonDebug(request)
        set((state) => ({
          debuggers: { ...pruneFinished(state.debuggers, sessionId), [info.id]: { ...(state.debuggers[info.id] ?? emptyView(info)), pythonRequest: request } },
          activeBySession: { ...state.activeBySession, [sessionId]: info.id },
        }))
        useCodeStudioStore.getState().updateLayout({ bottomOpen: true })
        useCodeStudioLspStore.getState().showToolWindow('debug')
      } catch (error) {
        set({ error: errorMessage(error) })
        useCodeStudioStore.setState({ error: errorMessage(error) })
      }
    },

    startRust: async (request) => {
      ensureSubscribed((event) => get().handleEvent(event))
      set({ error: null })
      const sessionId = request.sessionId
      try {
        if (!await useCodeStudioStore.getState().saveAllDocuments(sessionId)) return
        const info = await startRustDebug(request)
        set((state) => ({
          debuggers: { ...pruneFinished(state.debuggers, sessionId), [info.id]: { ...(state.debuggers[info.id] ?? emptyView(info)), rustRequest: request } },
          activeBySession: { ...state.activeBySession, [sessionId]: info.id },
        }))
        useCodeStudioStore.getState().updateLayout({ bottomOpen: true })
        useCodeStudioLspStore.getState().showToolWindow('debug')
      } catch (error) {
        set({ error: errorMessage(error) })
        useCodeStudioStore.setState({ error: errorMessage(error) })
      }
    },

    startNative: async (request) => {
      ensureSubscribed((event) => get().handleEvent(event))
      set({ error: null })
      const sessionId = request.sessionId
      try {
        if (!await useCodeStudioStore.getState().saveAllDocuments(sessionId)) return
        const info = await startNativeDebug(request)
        set((state) => ({
          debuggers: { ...pruneFinished(state.debuggers, sessionId), [info.id]: { ...(state.debuggers[info.id] ?? emptyView(info)), nativeRequest: request } },
          activeBySession: { ...state.activeBySession, [sessionId]: info.id },
        }))
        useCodeStudioStore.getState().updateLayout({ bottomOpen: true })
        useCodeStudioLspStore.getState().showToolWindow('debug')
      } catch (error) {
        set({ error: errorMessage(error) })
        useCodeStudioStore.setState({ error: errorMessage(error) })
      }
    },

    startWeb: async (request) => {
      ensureSubscribed((event) => get().handleEvent(event))
      set({ error: null })
      const sessionId = request.sessionId
      try {
        if (!await useCodeStudioStore.getState().saveAllDocuments(sessionId)) return
        const info = await startWebDebug(request)
        set((state) => ({
          debuggers: { ...pruneFinished(state.debuggers, sessionId), [info.id]: { ...(state.debuggers[info.id] ?? emptyView(info)), webRequest: request } },
          activeBySession: { ...state.activeBySession, [sessionId]: info.id },
        }))
        useCodeStudioStore.getState().updateLayout({ bottomOpen: true })
        useCodeStudioLspStore.getState().showToolWindow('debug')
      } catch (error) {
        set({ error: errorMessage(error) })
        useCodeStudioStore.setState({ error: errorMessage(error) })
      }
    },

    stop: async (debugId) => {
      try { await stopGoIDEDebug(debugId) } catch (error) { set({ error: errorMessage(error) }) }
    },

    restart: async (debugId) => {
      const view = get().debuggers[debugId]
      if (!view?.request && !view?.javaRequest && !view?.camelTarget && !view?.osgiSessionId && !view?.pythonRequest && !view?.rustRequest && !view?.nativeRequest && !view?.webRequest) return
      if (view.info.state !== 'terminated') await get().stop(debugId)
      if (view.webRequest) await get().startWeb(view.webRequest)
      else if (view.rustRequest) await get().startRust(view.rustRequest)
      else if (view.nativeRequest) await get().startNative(view.nativeRequest)
      else if (view.pythonRequest) await get().startPython(view.pythonRequest)
      else if (view.javaRequest) await get().startJava(view.javaRequest)
      else if (view.camelTarget) await get().startCamel(view.camelTarget.sessionId, view.camelTarget.target)
      else if (view.osgiSessionId) await get().startOsgi(view.osgiSessionId, view.osgiFile)
      else if (view.request) await get().start(view.request)
    },

    step: async (debugId, action) => {
      const view = get().debuggers[debugId]
      if (!view || view.info.state !== (action === 'pause' ? 'running' : 'stopped')) return
      try {
        await stepGoIDEDebug(debugId, action, view.threadId ?? view.info.threadId ?? 0)
      } catch (error) {
        updateView(debugId, (current) => ({ console: appendLines(current.console, 'error', errorMessage(error)) }))
      }
    },

    selectDebugger: (sessionId, debugId) => set((state) => ({ activeBySession: { ...state.activeBySession, [sessionId]: debugId } })),

    selectThread: async (debugId, threadId) => {
      const token = pauseTokens[debugId] ?? 0
      if (!isCurrentPause(debugId, token)) return
      try {
        const frames = await getGoIDEDebugStack(debugId, threadId)
        if (!isCurrentPause(debugId, token)) return
        updateView(debugId, () => ({ threadId, frames }))
        const frame = preferredFrame(frames)
        if (frame) await loadFrame(debugId, frame, token, true)
      } catch (error) {
        updateView(debugId, (view) => ({ console: appendLines(view.console, 'error', errorMessage(error)) }))
      }
    },

    refreshGoroutines: async (debugId) => {
      const token = pauseTokens[debugId] ?? 0
      if (isCurrentPause(debugId, token)) await loadGoroutines(debugId, token)
    },

    selectFrame: async (debugId, frameId) => {
      const token = pauseTokens[debugId] ?? 0
      const frame = get().debuggers[debugId]?.frames.find((item) => item.id === frameId)
      if (!frame || !isCurrentPause(debugId, token)) return
      updateView(debugId, () => ({ frameId }))
      try {
        await loadFrame(debugId, frame, token, true)
      } catch (error) {
        updateView(debugId, (view) => ({ console: appendLines(view.console, 'error', errorMessage(error)) }))
      }
    },

    loadChildren: async (debugId, reference) => {
      const token = pauseTokens[debugId] ?? 0
      if (reference <= 0 || get().debuggers[debugId]?.children[reference]) return
      try {
        const variables = await getGoIDEDebugVariables(debugId, reference)
        if (isCurrentPause(debugId, token)) updateView(debugId, (view) => ({ children: { ...view.children, [reference]: variables } }))
      } catch (error) {
        updateView(debugId, (view) => ({ console: appendLines(view.console, 'error', errorMessage(error)) }))
      }
    },

    evaluate: async (debugId, expression) => {
      const trimmed = expression.trim()
      const view = get().debuggers[debugId]
      if (!trimmed || !view) return
      updateView(debugId, (current) => ({ console: appendLines(current.console, 'input', trimmed) }))
      if (view.info.state !== 'stopped') {
        updateView(debugId, (current) => ({ console: appendLines(current.console, 'error', 'Pause the program to evaluate expressions.') }))
        return
      }
      try {
        const result = await evaluateGoIDEDebug(debugId, trimmed, view.frameId ?? 0, 'repl')
        updateView(debugId, (current) => ({ console: appendLines(current.console, 'result', result.type ? `${result.result}  (${result.type})` : result.result) }))
      } catch (error) {
        updateView(debugId, (current) => ({ console: appendLines(current.console, 'error', errorMessage(error)) }))
      }
    },

    addWatch: (sessionId, expression) => {
      const trimmed = expression.trim()
      if (!trimmed || (get().watches[sessionId] ?? []).includes(trimmed)) return
      set((state) => ({ watches: { ...state.watches, [sessionId]: [...(state.watches[sessionId] ?? []), trimmed] } }))
      const debugId = get().activeBySession[sessionId]
      const view = debugId ? get().debuggers[debugId] : null
      if (debugId && view?.info.state === 'stopped' && view.frameId !== null) void evaluateWatches(debugId, view.frameId, pauseTokens[debugId] ?? 0)
    },

    removeWatch: (sessionId, expression) => set((state) => ({ watches: { ...state.watches, [sessionId]: (state.watches[sessionId] ?? []).filter((item) => item !== expression) } })),

    loadBreakpoints: async (sessionId) => {
      ensureSubscribed((event) => get().handleEvent(event))
      if (get().breakpoints[sessionId]) return
      try {
        const saved = await listGoIDEBreakpoints(sessionId)
        const byPath = Object.fromEntries(saved.map((file: GoIDEFileBreakpoints) => [file.relativePath, file.breakpoints]))
        set((state) => ({ breakpoints: { ...state.breakpoints, [sessionId]: { ...byPath, ...state.breakpoints[sessionId] } } }))
      } catch (error) {
        set({ error: errorMessage(error) })
      }
    },

    toggleBreakpoint: async (sessionId, relativePath, line) => {
      const current = specsOf(sessionId, relativePath)
      const next = current.some((item) => item.line === line)
        ? current.filter((item) => item.line !== line)
        : [...current, { line }].sort((left, right) => left.line - right.line)
      await sendBreakpoints(sessionId, relativePath, next)
    },

    // Le righe arrivano nello stesso ordine dei breakpoint: le opzioni seguono la riga spostata.
    setBreakpointLines: async (sessionId, relativePath, lines) => {
      const current = specsOf(sessionId, relativePath)
      if (sameLines(lines, linesOf(current))) return
      const byLine = new Map<number, GoIDEBreakpoint>()
      lines.forEach((line, index) => { if (current[index]) byLine.set(line, { ...current[index], line }) })
      await sendBreakpoints(sessionId, relativePath, [...byLine.values()].sort((left, right) => left.line - right.line))
    },

    updateBreakpoint: async (sessionId, relativePath, line, patch) => {
      const current = specsOf(sessionId, relativePath)
      const next = patch === null
        ? current.filter((item) => item.line !== line)
        : current.map((item) => (item.line === line ? { ...item, ...patch, line } : item))
      await sendBreakpoints(sessionId, relativePath, next)
    },

    putBreakpoint: async (sessionId, relativePath, breakpoint) => {
      const next = [...specsOf(sessionId, relativePath).filter((item) => item.line !== breakpoint.line), breakpoint]
      await sendBreakpoints(sessionId, relativePath, next.sort((left, right) => left.line - right.line))
    },

    setAllBreakpointsDisabled: async (sessionId, disabled) => {
      const files = get().breakpoints[sessionId] ?? {}
      await Promise.all(Object.entries(files).map(([relativePath, states]) =>
        sendBreakpoints(sessionId, relativePath, states.map((state) => ({ ...breakpointSpec(state), disabled: disabled || undefined })))))
    },

    loadFunctionBreakpoints: async (sessionId) => {
      ensureSubscribed((event) => get().handleEvent(event))
      if (get().functionBreakpoints[sessionId]) return
      try {
        const view = await listGoIDEFunctionBreakpoints(sessionId)
        set((state) => ({ functionBreakpoints: { [sessionId]: view, ...state.functionBreakpoints } }))
      } catch (error) {
        set({ error: errorMessage(error) })
      }
    },

    setFunctionBreakpoints: async (sessionId, settings) => {
      try {
        const view = await setGoIDEFunctionBreakpoints(sessionId, settings)
        set((state) => ({ functionBreakpoints: { ...state.functionBreakpoints, [sessionId]: view } }))
        return true
      } catch (error) {
        useCodeStudioStore.setState({ error: errorMessage(error) })
        return false
      }
    },

    loadExceptionBreakpoints: async (sessionId) => {
      ensureSubscribed((event) => get().handleEvent(event))
      if (get().exceptionBreakpoints[sessionId]) return
      try {
        const view = await listGoIDEExceptionBreakpoints(sessionId)
        set((state) => ({ exceptionBreakpoints: { [sessionId]: view, ...state.exceptionBreakpoints } }))
      } catch (error) {
        set({ error: errorMessage(error) })
      }
    },

    setExceptionBreakpoints: async (sessionId, settings) => {
      try {
        const view = await setGoIDEExceptionBreakpoints(sessionId, settings)
        set((state) => ({ exceptionBreakpoints: { ...state.exceptionBreakpoints, [sessionId]: view } }))
        return true
      } catch (error) {
        useCodeStudioStore.setState({ error: errorMessage(error) })
        return false
      }
    },

    runToCursor: async (debugId, relativePath, line) => {
      const view = get().debuggers[debugId]
      if (!view || view.info.state !== 'stopped') return
      try {
        await runGoIDEDebugToCursor(debugId, relativePath, line, view.threadId ?? view.info.threadId ?? 0)
      } catch (error) {
        updateView(debugId, (current) => ({ console: appendLines(current.console, 'error', `Run to Cursor: ${errorMessage(error)}`) }))
        useCodeStudioStore.setState({ error: errorMessage(error) })
      }
    },

    detectDelve: async (sessionId) => {
      try {
        const info = await detectGoIDEDelve(sessionId)
        set((state) => ({ delve: { ...state.delve, [sessionId]: info } }))
        return info
      } catch (error) {
        set({ error: errorMessage(error) })
        useCodeStudioStore.setState({ error: errorMessage(error) })
        return null
      }
    },

    installDelve: async (sessionId) => {
      try {
        await installGoIDEDelve(sessionId)
        useCodeStudioStore.getState().updateLayout({ bottomOpen: true })
        useCodeStudioLspStore.getState().showToolWindow('run')
        return true
      } catch (error) {
        set({ error: errorMessage(error) })
        useCodeStudioStore.setState({ error: errorMessage(error) })
        return false
      }
    },

    handleEvent: (event) => {
      if (!event.sessionId) return
      if (event.type === 'debug.state') {
        const info = event.payload as GoIDEDebugSession
        debugOutput.flush() // lo stato (fine sessione, pausa) deve seguire l'output che lo precede
        if (info?.id) applyState(info)
        return
      }
      if (event.type === 'debug.output') {
        const output = event.payload as GoIDEDebugOutput
        if (!output?.debugId || DELVE_NOISE.test(output.text)) return
        debugOutput.add(output)
        return
      }
      if (event.type === 'debug.functionBreakpoints') {
        const view = event.payload as GoIDEFunctionBreakpoints
        if (view?.sessionId) set((state) => ({ functionBreakpoints: { ...state.functionBreakpoints, [view.sessionId]: view } }))
        return
      }
      if (event.type === 'debug.exceptionBreakpoints') {
        const view = event.payload as GoIDEExceptionBreakpoints
        if (view?.sessionId) set((state) => ({ exceptionBreakpoints: { ...state.exceptionBreakpoints, [view.sessionId]: view } }))
        return
      }
      if (event.type === 'debug.breakpoints') {
        const file = event.payload as GoIDEFileBreakpoints
        if (!file?.relativePath) return
        set((state) => ({ breakpoints: { ...state.breakpoints, [file.sessionId]: { ...state.breakpoints[file.sessionId], [file.relativePath]: file.breakpoints } } }))
      }
    },
  }
})
