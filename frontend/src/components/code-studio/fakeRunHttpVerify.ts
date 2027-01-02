/** "Verify for real" per un handler HTTP: una richiesta al servizio sotto debug, e il confronto con la risposta simulata. */
import type { HttpInput } from '@/lib/code-studio/fakeRunTypes'
import { linkFromRoute } from '@/lib/api-code-link/resolve'
import { useApiCodeLinkStore } from '@/lib/api-code-link/linkStore'
import type { DevEntity } from '@/lib/devcontext-api'
import { ensureDebugSession, waitForService } from '@/lib/devsession/debugRequest'
import { finishLiveSend, liveVars, prepareLiveSend } from '@/lib/devsession/liveRequest'
import type { LiveSession } from '@/lib/devsession-api'
import { executeRequest } from '@/lib/executeRequest'
import type { ResponseData } from '@/lib/types'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useFakeRunStore } from '@/stores/codeStudioFakeRun'
import { useDevSessionStore } from '@/stores/devSession'
import { baseUrlFor, primarySession, timeOf } from '@/stores/devSessionModel'
import { useEnvironmentsStore } from '@/stores/environments'
import { useTabsStore } from '@/stores/tabs'
import { compareResponse } from './fakeRunHttp'
import { requestFor, resolvedPath, sendProblem, urlOnService } from './fakeRunHttpRequest'
import { chosenRoute, currentRoutes, routeLabel, routeServing } from './fakeRunRoutes'
import { currentVerification, flushTyping, isOutsideProject, messageOf, setVerification, sourceDocuments, stopVerification, watchDisk, type DoneRun, type FakeRunVerification } from './fakeRunVerify'

/** Ciò che si conferma: la richiesta che parte, con il percorso già risolto. */
export interface HttpPlan {
  http: HttpInput
  route: DevEntity
  path: string
  /** L'indirizzo del servizio; null se deve ancora partire sotto il debugger e la porta non si sa. */
  base: string | null
  vars: Record<string, string>
  /** La richiesta non sembra arrivare alla route di questa funzione. */
  warning: string | null
}

type Requesting = Extract<FakeRunVerification, { phase: 'requesting' }>

const fileName = (path: string) => path.slice(path.lastIndexOf('/') + 1)

/** La sessione live di questo progetto: prima quelle che ascoltano su una porta, non il debug di un test. */
function projectService(sessionId: string): LiveSession | null {
  const state = useDevSessionStore.getState()
  const order = state.order.filter((id) => state.sessions[id]?.goSessionId === sessionId)
  return primarySession({ ...state, order: order.filter((id) => state.sessions[id].port) }) ?? primarySession({ ...state, order })
}

/** Il servizio gira sui file salvati, letti quando è partito: il codice simulato deve essere quello. */
function checkCode(sessionId: string, service: LiveSession | null): void {
  const sources = sourceDocuments(useCodeStudioStore.getState().documents, sessionId)
  const unsaved = sources.find(({ dirty }) => dirty)
  if (unsaved) throw new Error(`Save ${fileName(unsaved.document.relativePath)} first: the service runs the saved code.`)
  if (service?.kind !== 'debug') return
  const newer = sources.find(({ modifiedAt }) => timeOf(modifiedAt) > timeOf(service.startedAt))
  if (newer) throw new Error(`${service.service} started before the last change to ${fileName(newer.document.relativePath)}. Stop it, then verify again: it starts with the new code.`)
}

function planOf(run: DoneRun): HttpPlan {
  const { sessionId, http } = run
  if (!http) throw new Error('This simulation has no HTTP request.')
  const problem = sendProblem(http)
  if (problem) throw new Error(problem)
  const service = projectService(sessionId)
  checkCode(sessionId, service)
  const routes = currentRoutes(run)
  const route = chosenRoute(routes, http)
  if (!route) throw new Error(routes.length > 1 ? 'No route of this function receives this request. Choose the route with Edit input.' : 'This function is no longer the handler of a known route.')
  const vars = useEnvironmentsStore.getState().getResolvedVars()
  const path = resolvedPath(http.path, liveVars(vars))
  const base = service?.kind === 'debug' ? baseUrlFor(service) || null : null
  if (base) urlOnService(base, path)
  const warning = routeServing([route], { ...http, path }) ? null : `This request does not look like ${routeLabel(route)}: another handler may answer.`
  return { http, route, path, base, vars, warning }
}

/** Prepara la conferma. Solo da un click; non avvia e non invia nulla. */
export function previewHttpVerification(sessionId: string): void {
  flushTyping(sessionId)
  const run = useFakeRunStore.getState().runs[sessionId]
  const before = currentVerification(sessionId)
  if (run?.phase !== 'done' || run.stale || isOutsideProject(run) || (before && before.phase !== 'done' && before.phase !== 'refused')) return
  watchDisk()
  const owner = { trace: run.trace, inputs: run.inputs, attempt: Symbol('verification') }
  try {
    setVerification(sessionId, { ...owner, phase: 'confirm-http', plan: planOf(run) })
  } catch (error) {
    setVerification(sessionId, { ...owner, phase: 'refused', reason: messageOf(error) })
  }
}

/** Apre la richiesta in un tab nuovo, collegato alla route; le richieste salvate non cambiano. */
function openTab({ http, route }: HttpPlan, sessionId: string, name: string, { service }: LiveSession, base: string): string {
  // Con il nome del servizio il tab vale anche dopo un riavvio su un'altra porta.
  const origin = liveVars({})[`service:${service}`] === base ? `{{service:${service}}}` : base
  const request = requestFor(http, `${origin}${http.path}`, name)
  useTabsStore.getState().openTab(request)
  const tabId = useTabsStore.getState().tabs.find((tab) => tab.request.id === request.id)?.id
  if (!tabId) throw new Error('The request tab could not be opened.')
  useApiCodeLinkStore.getState().setLink(linkFromRoute(sessionId, route, tabId))
  return tabId
}

/** Invia la richiesta e aspetta la sua risposta; il tab la mostra come ogni altra. */
async function send(sessionId: string, plan: HttpPlan, service: LiveSession, url: string, tabId: string, signal: AbortSignal, started: (runId: string) => void): Promise<ResponseData> {
  const name = useTabsStore.getState().tabs.find(({ id }) => id === tabId)?.request.name ?? sessionId
  const live = await prepareLiveSend(tabId, requestFor(plan.http, url, name), plan.vars, service.id)
  if (!live.runId) throw new Error('The service stopped before the request was sent. Verify again.')
  started(live.runId)
  const tabIsOpen = () => useTabsStore.getState().tabs.some(({ id }) => id === tabId)
  if (tabIsOpen()) useTabsStore.getState().setLoading(tabId, true)
  // Senza registrare un Flow e senza cambiare l'ambiente.
  const { response } = await executeRequest(live.request, live.vars, { signal, headersAsWritten: true, record: false })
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
  try {
    const found = projectService(sessionId)
    checkCode(sessionId, found)
    const debugged = await ensureDebugSession(found, found?.service ?? null, (message) => update({ message }), sessionId)
    if (!active()) return
    update({ liveSessionId: debugged.id, message: `Waiting for ${debugged.service}…` })
    const service = await waitForService(debugged)
    if (!active()) return
    const base = baseUrlFor(service)
    if (service.endedAt || !base) throw new Error(`${service.service} is not listening on a port. Nothing was sent.`)
    if (plan.base && plan.base !== base) throw new Error('The address of the service changed. Verify again.')
    const url = urlOnService(base, plan.path)
    const tabId = openTab(plan, sessionId, `Fake Run: ${run.target.name}`, service, base)
    stopWatching = watchRequest(tabId, service.id, (reason) => void stopVerification(sessionId, reason))
    const response = await send(sessionId, plan, service, url, tabId, signal, (runId) => update({ runId, message: 'Waiting for the response…' }))
    flushTyping(sessionId)
    if (!active()) return
    if (response.error) throw new Error(`The request failed: ${response.error.message}`)
    const verdict = compareResponse(trace, response, plan.http.method)
    setVerification(sessionId, { trace, inputs, attempt, phase: 'done', verdict: { ...verdict, note: [verdict.note, plan.warning].filter(Boolean).join(' ') || null } })
  } catch (error) {
    if (active()) setVerification(sessionId, { trace, inputs, attempt, phase: 'refused', reason: messageOf(error) })
  } finally {
    stopWatching()
  }
}
