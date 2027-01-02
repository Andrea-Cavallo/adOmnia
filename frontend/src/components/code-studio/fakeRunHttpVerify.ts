/** "Verify for real" per un handler HTTP: una richiesta al servizio sotto debug, e il confronto con la risposta simulata. */
import type { HttpInput } from '@/lib/code-studio/fakeRunTypes'
import { linkFromRoute } from '@/lib/api-code-link/resolve'
import { useApiCodeLinkStore } from '@/lib/api-code-link/linkStore'
import type { DevEntity } from '@/lib/devcontext-api'
import { ensureDebugSession, waitForService } from '@/lib/devsession/debugRequest'
import { finishLiveSend, liveVars, prepareLiveSend } from '@/lib/devsession/liveRequest'
import type { LiveSession } from '@/lib/devsession-api'
import { executeRequest } from '@/lib/executeRequest'
import type { RequestItem, ResponseData } from '@/lib/types'
import { useFakeRunStore } from '@/stores/codeStudioFakeRun'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useCollectionsStore } from '@/stores/collections'
import { endDebuggerBehind, startDebuggerBehind } from '@/stores/codeStudioDebugBehind'
import { flushTyping } from '@/stores/codeStudioFreshDocuments'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { useDevSessionStore } from '@/stores/devSession'
import { baseUrlFor } from '@/stores/devSessionModel'
import { useEnvironmentsStore } from '@/stores/environments'
import { useTabsStore } from '@/stores/tabs'
import { compareResponse } from './fakeRunHttp'
import { asConfirmed, requestFor, resolvedRequest, sendProblem, urlOnService, type ResolvedRequest } from './fakeRunHttpRequest'
import { checkCode, checkLocal, checkSaved, checkStarted, serviceOf } from './fakeRunHttpTarget'
import { otherHandler } from './fakeRunPrograms'
import { chosenRoute, currentRoutes, routeLabel, routeServing } from './fakeRunRoutes'
import { currentVerification, isOutsideProject, messageOf, setVerification, stopVerification, useFakeRunVerifyStore, watchDisk, type DoneRun, type FakeRunVerification } from './fakeRunVerify'

/** Ciò che si conferma: la richiesta che parte, con le variabili già risolte. */
export interface HttpPlan extends ResolvedRequest {
  /** Com'è nella simulazione, con i nomi delle variabili. */
  http: HttpInput
  route: DevEntity
  /** Il servizio avviato che la riceve; null se deve ancora partire. */
  service: LiveSession | null
  /** L'indirizzo del servizio; null se deve ancora partire sotto il debugger e la porta non si sa. */
  base: string | null
  warnings: string[]
}

type Requesting = Extract<FakeRunVerification, { phase: 'requesting' }>

const SAW_NAMES = 'The simulation saw the names of the variables, not their values.'
const LOOK_AGAIN = 'The running services changed. Verify again.'

/** La richiesta con i suoi valori e il servizio che la riceve. Lancia un errore se non si può inviare. */
function planOf(run: DoneRun): HttpPlan {
  const { sessionId, http } = run
  if (!http) throw new Error('This simulation has no HTTP request.')
  const { sent, secrets, usesVariables } = resolvedRequest(http, liveVars(useEnvironmentsStore.getState().getResolvedVars()))
  const problem = sendProblem(sent)
  if (problem) throw new Error(problem)
  checkSaved(sessionId)
  const routes = currentRoutes(run)
  const other = otherHandler(sessionId, routes, sent)
  const named = other && `${other.handler.name} (${routeLabel(other.handler.route)})`
  if (other?.certain) throw new Error(`Another function receives this request: ${named}. Change the path with Edit input.`)
  const route = chosenRoute(routes, sent)
  if (!route) throw new Error(routes.length > 1 ? 'No route of this function receives this request. Choose the route with Edit input.' : 'This function is no longer the handler of a known route.')
  const { service, doubt } = serviceOf(sessionId, route)
  checkCode(sessionId, service)
  const base = service?.kind === 'debug' ? baseUrlFor(service) || null : null
  if (base) urlOnService(base, sent.path)
  const warnings = [
    doubt,
    named && `${named} can receive this request too: adOmnia cannot tell which one answers.`,
    !routeServing([route], sent) && `This request does not look like ${routeLabel(route)}: another handler may answer.`,
  ].filter((warning) => typeof warning === 'string')
  return { http, sent, secrets, usesVariables, route, service, base, warnings }
}

/** Prepara la conferma. Solo da un click; non avvia e non invia nulla. */
export async function previewHttpVerification(sessionId: string): Promise<void> {
  flushTyping(sessionId)
  const run = useFakeRunStore.getState().runs[sessionId]
  const before = currentVerification(sessionId)
  if (run?.phase !== 'done' || run.stale || isOutsideProject(run) || (before && before.phase !== 'done' && before.phase !== 'refused')) return
  watchDisk()
  const attempt = Symbol('verification')
  const owner = { trace: run.trace, inputs: run.inputs, attempt }
  // Lasciata perdere o superata mentre si controllava: la conferma non deve comparire.
  const waiting = () => {
    const now = currentVerification(sessionId)
    return now?.attempt === attempt && now.phase === 'previewing'
  }
  setVerification(sessionId, { ...owner, phase: 'previewing' })
  try {
    const plan = planOf(run)
    await checkLocal(plan.service?.port)
    flushTyping(sessionId)
    if (waiting()) setVerification(sessionId, { ...owner, phase: 'confirm-http', plan })
  } catch (error) {
    if (waiting()) setVerification(sessionId, { ...owner, phase: 'refused', reason: messageOf(error) })
  }
}

/** Il tab aperto per una route, e la richiesta com'era stata scritta: se è ancora quella, nessuno l'ha modificata. */
const openedTabs = new Map<string, { tabId: string; written: string }>()

/** Rimette la nuova richiesta nel tab della verifica precedente; null se non c'è più, o se ora è dell'utente. */
function reuseTab(key: string, request: RequestItem): string | null {
  const opened = openedTabs.get(key)
  const { tabs, detachedTabIds, setActiveTab } = useTabsStore.getState()
  const tab = tabs.find(({ id }) => id === opened?.tabId)
  const workspace = useCollectionsStore.getState().activeWorkspaceId
  if (!tab || tab.dirty || tab.loading || tab.pinned || tab.collectionId || detachedTabIds[tab.id] || (tab.workspaceId ?? workspace) !== workspace || JSON.stringify(tab.request) !== opened?.written) return null
  useTabsStore.setState({ tabs: tabs.map((item) => (item.id === tab.id ? { ...item, request, response: null } : item)) })
  setActiveTab(tab.id)
  return tab.id
}

/** Apre la richiesta nel suo tab, uno per ogni route, e lo collega; le richieste salvate non cambiano. */
function openTab({ http, route }: HttpPlan, sessionId: string, name: string, { service }: LiveSession, base: string): string {
  // Con il nome del servizio il tab vale anche dopo un riavvio su un'altra porta.
  const origin = liveVars({})[`service:${service}`] === base ? `{{service:${service}}}` : base
  const request = requestFor(http, `${origin}${http.path}`, name)
  const key = `${sessionId}\u0000${route.id}`
  const reused = reuseTab(key, request)
  if (!reused) useTabsStore.getState().openTab(request)
  const tabId = reused ?? useTabsStore.getState().tabs.find((tab) => tab.request.id === request.id)?.id
  if (!tabId) throw new Error('The request tab could not be opened.')
  openedTabs.set(key, { tabId, written: JSON.stringify(request) })
  useApiCodeLinkStore.getState().setLink(linkFromRoute(sessionId, route, tabId))
  return tabId
}

const NOT_SENT: ResponseData = { status: 0, statusText: '', headers: {}, body: '', contentType: '', ms: 0, size: 0 }

/** Invia la richiesta e aspetta la sua risposta; il tab la mostra come ogni altra. */
async function send(sessionId: string, plan: HttpPlan, service: LiveSession, url: string, tabId: string, signal: AbortSignal, started: (runId: string) => void): Promise<ResponseData> {
  const name = useTabsStore.getState().tabs.find(({ id }) => id === tabId)?.request.name ?? sessionId
  const live = await prepareLiveSend(tabId, asConfirmed(requestFor(plan.sent, url, name), plan.secrets), plan.secrets, service.id)
  if (!live.runId) throw new Error('The service stopped before the request was sent. Verify again.')
  try {
    await checkLocal(service.port)
    signal.throwIfAborted()
  } catch (error) {
    await finishLiveSend(live, { ...NOT_SENT, error: { code: 'NOT_SENT', message: messageOf(error) } })
    throw error
  }
  started(live.runId)
  const tabIsOpen = () => useTabsStore.getState().tabs.some(({ id }) => id === tabId)
  if (tabIsOpen()) useTabsStore.getState().setLoading(tabId, true)
  // Senza registrare un Flow e senza cambiare l'ambiente.
  const { response } = await executeRequest(live.request, live.vars, { signal, asWritten: true, record: false })
  if (tabIsOpen()) useTabsStore.getState().setResponse(tabId, response)
  await finishLiveSend(live, response)
  return response
}

/** Finché si aspetta: il tab chiuso, la richiesta annullata da lì e il servizio fermato mettono fine al confronto. */
function watchRequest(tabId: string, serviceId: string, end: (reason: string) => void): () => void {
  const onCancel = (event: Event) => {
    if ((event as CustomEvent<{ tabId: string }>).detail.tabId === tabId) end('The request was cancelled. Nothing was compared.')
  }
  document.addEventListener('adomnia:cancel-request', onCancel)
  const offTabs = useTabsStore.subscribe(({ tabs }) => { if (!tabs.some(({ id }) => id === tabId)) end('The request tab was closed. Nothing was compared.') })
  const offService = useDevSessionStore.subscribe(({ sessions }) => { if (sessions[serviceId]?.endedAt) end('The service stopped before it answered. Nothing was compared.') })
  return () => {
    document.removeEventListener('adomnia:cancel-request', onCancel)
    offTabs()
    offService()
  }
}

/** Avvia o riusa il servizio, invia la richiesta appena confermata e confronta la risposta. */
export async function confirmHttpVerification(sessionId: string): Promise<void> {
  flushTyping(sessionId)
  const confirmed = currentVerification(sessionId)
  const run = useFakeRunStore.getState().runs[sessionId]
  if (confirmed?.phase !== 'confirm-http' || !run) return
  const { plan, trace, inputs, attempt } = confirmed
  const controller = new AbortController()
  const { signal } = controller
  const waiting: Requesting = { trace, inputs, attempt, phase: 'requesting', message: 'Looking for the service…', controller, liveSessionId: null, runId: null }
  setVerification(sessionId, waiting)
  // Fermata, superata o del progetto chiuso: da qui in poi nulla parte e nessuna risposta conta.
  const active = (): Requesting | null => {
    const now = currentVerification(sessionId)
    return now?.attempt === attempt && now.phase === 'requesting' ? now : null
  }
  const update = (changes: Partial<Pick<Requesting, 'message' | 'liveSessionId' | 'runId'>>) => {
    const now = active()
    if (now) setVerification(sessionId, { ...now, ...changes })
  }
  let stopWatching = () => {}
  // Il debugger parte dietro: avanzamento, Stop e verdetto restano in vista.
  startDebuggerBehind(sessionId)
  try {
    const found = serviceOf(sessionId, plan.route).service
    if (found?.id !== plan.service?.id) throw new Error(LOOK_AGAIN)
    checkCode(sessionId, found)
    const debugged = await ensureDebugSession(found, found?.service ?? null, (message) => update({ message }), sessionId, signal)
    if (!active()) return
    checkStarted(sessionId, plan.route, plan.service, debugged)
    update({ liveSessionId: debugged.id, message: `Waiting for ${debugged.service}…` })
    const service = await waitForService(debugged)
    if (!active()) return
    const base = baseUrlFor(service)
    if (service.endedAt || !base) throw new Error(`${service.service} is not listening on a port. Nothing was sent.`)
    if (plan.base && plan.base !== base) throw new Error('The address of the service changed. Verify again.')
    const url = urlOnService(base, plan.sent.path)
    const tabId = openTab(plan, sessionId, `Fake Run: ${run.target.name}`, service, base)
    stopWatching = watchRequest(tabId, service.id, (reason) => void stopVerification(sessionId, reason))
    const response = await send(sessionId, plan, service, url, tabId, signal, (runId) => update({ runId, message: 'Waiting for the response…' }))
    flushTyping(sessionId)
    if (!active()) return
    if (response.error) throw new Error(`The request failed: ${response.error.message}`)
    const verdict = compareResponse(trace, response, plan.sent.method)
    const note = [verdict.note, plan.usesVariables && SAW_NAMES, ...plan.warnings].filter(Boolean).join(' ') || null
    setVerification(sessionId, { trace, inputs, attempt, phase: 'done', verdict: { ...verdict, note } })
  } catch (error) {
    if (active()) setVerification(sessionId, { trace, inputs, attempt, phase: 'refused', reason: messageOf(error) })
  } finally {
    stopWatching()
    endDebuggerBehind(sessionId)
  }
}

/** A un breakpoint: mostra il debugger, e torna a Fake Run quando c'è il verdetto, se intanto non si è scelto altro. */
export function openDebugger(sessionId: string): void {
  const attempt = currentVerification(sessionId)?.attempt
  const { showToolWindow } = useCodeStudioLspStore.getState()
  showToolWindow('debug')
  const stopWatching = useFakeRunVerifyStore.subscribe(({ verifications }) => {
    const now = verifications[sessionId]
    if (now?.attempt === attempt && now?.phase === 'requesting') return
    stopWatching()
    const inView = useCodeStudioStore.getState().activeSessionId === sessionId && useCodeStudioLspStore.getState().toolWindow === 'debug'
    if (now?.attempt === attempt && now?.phase === 'done' && inView) showToolWindow('fakerun')
  })
}
