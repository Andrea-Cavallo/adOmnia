/** Dove arriva la richiesta vera: il servizio di questo progetto che ha la route, e solo su questo computer. */
import { RequestRoute } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/remotessh'
import type { DevEntity } from '@/lib/devcontext-api'
import type { LiveSession } from '@/lib/devsession-api'
import { relativeToRoots } from '@/lib/sourcePaths'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useDevSessionStore } from '@/stores/devSession'
import { liveSessions, primarySession, timeOf } from '@/stores/devSessionModel'
import { useHostsStore } from '@/stores/hosts'
import { sourceDocuments } from './fakeRunVerify'

const fileName = (path: string) => path.slice(path.lastIndexOf('/') + 1)
const join = (...parts: string[]) => parts.join('/').split(/[\\/]/).filter((part) => part && part !== '.').join('/')

/** Il package avviato: "cmd/api" di "go run ./cmd/api" o del suo debug. '' se è la radice o non si sa. */
function startedPackage({ kind, title }: LiveSession): string {
  const started = kind === 'debug' ? title : /\bgo(?:\.exe)? run (?:-\S+ )*(\S+)/.exec(title)?.[1] ?? ''
  return /^[\w.\\/-]*$/.test(started) && started !== 'main' ? join(started.replace(/[^\\/]*\.go$/, '')) : ''
}

/** La stessa cosa, dalla radice del progetto. */
function serviceFolder(service: LiveSession): string {
  const from = relativeToRoots(service.workingDirectory ?? '', [{ id: '', root: service.projectRoot }])?.relativePath ?? ''
  return join(from, startedPackage(service))
}

/** Riavviato con il debugger deve essere lo stesso servizio: la configurazione di debug può avviarne un altro. */
export function checkRestarted(confirmed: LiveSession | null, debugged: LiveSession): void {
  const [before, after] = [confirmed ? startedPackage(confirmed) : '', startedPackage(debugged)]
  if (before && after && before !== after) throw new Error(`The Debug configuration started ${after}, not ${before}. Nothing was sent.`)
}

interface ServiceChoice { service: LiveSession | null; /** Ce ne sono altri, e non si sa quale serve la route. */ unsure: boolean }

/** Il servizio avviato di questo progetto che ha la route; prima quelli che ascoltano su una porta, non il debug di un test. */
export function serviceOf(sessionId: string, route: DevEntity): ServiceChoice {
  const state = useDevSessionStore.getState()
  const running = liveSessions(state).filter(({ goSessionId }) => goSessionId === sessionId)
  const listening = running.filter(({ port }) => port)
  const candidates = listening.length > 0 ? listening : running
  const primary = (list: LiveSession[]) => primarySession({ ...state, order: list.map(({ id }) => id) })
  const files = [route.attrs.declFile, route.attrs.handlerFile, ...route.sources.map(({ file }) => file)]
  const owned = candidates.map((service) => ({ service, folder: serviceFolder(service) })).filter(({ folder }) => folder && files.some((file) => file?.startsWith(`${folder}/`)))
  const deepest = Math.max(0, ...owned.map(({ folder }) => folder.length))
  const owners = owned.filter(({ folder }) => folder.length === deepest).map(({ service }) => service)
  if (owners.length > 0) return { service: primary(owners), unsure: false }
  return { service: primary(candidates), unsure: new Set(candidates.map((service) => serviceFolder(service))).size > 1 }
}

/** Il servizio gira sui file salvati, letti quando è partito: il codice simulato deve essere quello. */
export function checkCode(sessionId: string, service: LiveSession | null): void {
  const sources = sourceDocuments(useCodeStudioStore.getState().documents, sessionId)
  const unsaved = sources.find(({ dirty }) => dirty)
  if (unsaved) throw new Error(`Save ${fileName(unsaved.document.relativePath)} first: the service runs the saved code.`)
  if (service?.kind !== 'debug') return
  const newer = sources.find(({ modifiedAt }) => timeOf(modifiedAt) > timeOf(service.startedAt))
  if (newer) throw new Error(`${service.service} started before the last change to ${fileName(newer.document.relativePath)}. Stop it, then verify again: it starts with the new code.`)
}

const LOOPBACK = /^(?:127(?:\.\d{1,3}){3}|::1)$/

/** Lancia un errore se "localhost" non è questo computer: una richiesta vera non deve cambiare i dati di un altro. */
export async function checkLocal(port?: number): Promise<void> {
  if (await RequestRoute()) throw new Error('Requests go through an SSH server now: localhost would be that server. Send requests from this computer, then verify again.')
  const moved = useHostsStore.getState().getActiveEntries().find(({ host, ip }) => {
    const name = host.trim().toLowerCase()
    return !LOOPBACK.test(ip.trim()) && (name === 'localhost' || (port !== undefined && name === `localhost:${port}`))
  })
  if (moved) throw new Error(`The active hosts profile sends ${moved.host.trim()} to ${moved.ip.trim()}. Turn that entry off, then verify again.`)
}
