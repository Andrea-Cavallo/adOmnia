/** Dove arriva la richiesta vera: il servizio di questo progetto che ha la route, e solo su questo computer. */
import { RequestRoute } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/remotessh'
import type { DevEntity } from '@/lib/devcontext-api'
import type { LiveSession } from '@/lib/devsession-api'
import { relativeToRoots } from '@/lib/sourcePaths'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useDevSessionStore } from '@/stores/devSession'
import { liveSessions, primarySession, timeOf } from '@/stores/devSessionModel'
import { useHostsStore } from '@/stores/hosts'
import { programFolders, programOf, routeFiles } from './fakeRunPrograms'
import { sourceDocuments } from './fakeRunVerify'

const fileName = (path: string) => path.slice(path.lastIndexOf('/') + 1)
const join = (...parts: string[]) => parts.join('/').split(/[\\/]/).filter((part) => part && part !== '.').join('/')

/** Il package avviato: "cmd/api" di "go run ./cmd/api" o del suo debug. '' se è la radice o non si sa. */
function startedPackage({ kind, title, goSessionId }: LiveSession): string {
  const started = kind === 'debug' ? title : /\bgo(?:\.exe)? run (?:-\S+ )*(\S+)/.exec(title)?.[1] ?? ''
  const folder = join(started.replace(/[^\\/]*\.go$/, ''))
  if (!/^[\w./-]*$/.test(folder) || /\.\w+$/.test(folder)) return ''
  // Il titolo di un debug può essere anche un nome: senza "/" è una cartella solo se è quella di un programma.
  return kind === 'run' || folder.includes('/') || programFolders(goSessionId).includes(folder) ? folder : ''
}

/** La stessa cosa, dalla radice del progetto. */
function serviceFolder(service: LiveSession): string {
  const from = relativeToRoots(service.workingDirectory ?? '', [{ id: '', root: service.projectRoot }])?.relativePath ?? ''
  return join(from, startedPackage(service))
}

/** Il debugger dice il package dalla cartella del suo modulo: "cmd/api" può essere "backend/cmd/api". */
function isProgram(folder: string, program: string | null): boolean {
  return !!folder && !!program && (program === folder || program.endsWith(`/${folder}`))
}

/** Questo servizio non ha la route: la sua cartella si conosce, e la route è di un altro programma. */
function runsAnother(service: LiveSession, program: string | null, files: string[]): boolean {
  const folder = serviceFolder(service)
  return !!folder && !!program && !isProgram(folder, program) && !files.some((file) => file.startsWith(`${folder}/`))
}

const notItsRoute = (services: LiveSession[], program: string | null) =>
  new Error(`The running service is ${services.map((service) => serviceFolder(service)).join(', ')}, but this route is in ${program}. Start that one under the debugger, then verify again.`)

/** Partito con il debugger deve essere il servizio confermato, e avere la route: la configurazione di debug può avviarne un altro. */
export function checkStarted(sessionId: string, route: DevEntity, confirmed: LiveSession | null, debugged: LiveSession): void {
  const [before, after] = [confirmed ? startedPackage(confirmed) : '', startedPackage(debugged)]
  if (before && after && before !== after) throw new Error(`The Debug configuration started ${after}, not ${before}. Nothing was sent.`)
  const program = programOf(sessionId, route)
  if (runsAnother(debugged, program, routeFiles(route))) throw notItsRoute([debugged], program)
}

/** doubt: perché non è certo che sia quello che ha la route. */
interface ServiceChoice { service: LiveSession | null; doubt: string | null }

const isTest = ({ kind, title }: LiveSession) => kind === 'debug' && /^(?:tests |(?:Test|Benchmark|Fuzz|Example)(?![a-z]))/.test(title)

/** Il servizio avviato di questo progetto che ha la route, anche se non ascolta ancora. Lancia un errore se girano solo altri. */
export function serviceOf(sessionId: string, route: DevEntity): ServiceChoice {
  const state = useDevSessionStore.getState()
  const running = liveSessions(state).filter((session) => session.goSessionId === sessionId && !isTest(session))
  const primary = (list: LiveSession[]) => primarySession({ ...state, order: list.map(({ id }) => id) })
  const program = programOf(sessionId, route)
  const files = routeFiles(route)
  const owned = running.map((service) => ({ service, folder: serviceFolder(service) })).filter(({ folder }) => folder && (isProgram(folder, program) || files.some((file) => file.startsWith(`${folder}/`))))
  const deepest = Math.max(0, ...owned.map(({ folder }) => folder.length))
  const owners = owned.filter(({ folder }) => folder.length === deepest).map(({ service }) => service)
  if (owners.length > 0) return { service: primary(owners.filter(({ port }) => port)) ?? primary(owners), doubt: null }
  const possible = running.filter((service) => !runsAnother(service, program, files))
  if (running.length > 0 && possible.length === 0) throw notItsRoute(running, program)
  const service = primary(possible.filter(({ port }) => port)) ?? primary(possible)
  const folders = new Set(running.map((item) => serviceFolder(item)))
  const doubt = folders.size > 1
    ? `Several services of this project are running, and adOmnia cannot tell which one serves this route. It uses ${service?.service}.`
    : `adOmnia cannot tell whether ${service?.service} serves this route: its code is not in ${[...folders][0]}.`
  return { service, doubt: folders.size > 1 || (folders.size === 1 && !folders.has('')) ? doubt : null }
}

/** Il servizio gira sui file salvati, e anche le route si leggono da lì. */
export function checkSaved(sessionId: string): void {
  const unsaved = sourceDocuments(useCodeStudioStore.getState().documents, sessionId).find(({ dirty }) => dirty)
  if (unsaved) throw new Error(`Save ${fileName(unsaved.document.relativePath)} first: the service runs the saved code.`)
}

/** Il codice simulato deve essere quello letto dal servizio quando è partito. */
export function checkCode(sessionId: string, service: LiveSession | null): void {
  checkSaved(sessionId)
  const sources = sourceDocuments(useCodeStudioStore.getState().documents, sessionId)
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
