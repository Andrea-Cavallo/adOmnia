/** Dove arriva la richiesta vera: il servizio di questo progetto che ha la route, e solo su questo computer. */
import { RequestRoute } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/remotessh'
import type { DevEntity } from '@/lib/devcontext-api'
import type { LiveSession } from '@/lib/devsession-api'
import { relativeToRoots } from '@/lib/sourcePaths'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { changedOnDiskSince } from '@/stores/codeStudioDiskLog'
import { useDevSessionStore } from '@/stores/devSession'
import { liveSessions, primarySession, timeOf } from '@/stores/devSessionModel'
import { useHostsStore } from '@/stores/hosts'
import { programFolders, programOf, routeFiles } from './fakeRunPrograms'
import { sourceDocuments, sourceExtension } from './fakeRunVerify'

const fileName = (path: string) => path.slice(path.lastIndexOf('/') + 1)
const join = (...parts: string[]) => parts.join('/').split(/[\\/]/).filter((part) => part && part !== '.').join('/')

/** Una cartella del progetto, '' per la radice; null se non si sa. */
type Folder = string | null

/** Il package avviato: "cmd/api" di "go run ./cmd/api" o del suo debug. */
function startedPackage({ kind, title, goSessionId }: LiveSession): Folder {
  const started = kind === 'debug' ? title : /\bgo(?:\.exe)? run (?:-\S+ )*(\S+)/.exec(title)?.[1]
  if (!started) return null
  const programs = programFolders(goSessionId)
  // Così si chiama il debug del package nella radice.
  if (kind === 'debug' && started === 'main' && programs.includes('')) return ''
  const folder = join(started.replace(/[^\\/]*\.go$/, ''))
  if (!/^[\w./-]*$/.test(folder) || /\.\w+$/.test(folder)) return null
  // Il titolo di un debug può essere anche un nome: senza "/" è una cartella solo se è quella di un programma.
  return kind === 'run' || folder.includes('/') || programs.includes(folder) ? folder : null
}

/** La stessa cosa, dalla radice del progetto. */
function serviceFolder(service: LiveSession): Folder {
  const from = relativeToRoots(service.workingDirectory ?? '', [{ id: '', root: service.projectRoot }])?.relativePath ?? ''
  const started = startedPackage(service)
  return started === null ? from || null : join(from, started)
}

/** Il debugger dice il package dalla cartella del suo modulo: "cmd/api" può essere "backend/cmd/api". */
const samePackage = (a: string, b: string): boolean => a === b || (a !== '' && b.endsWith(`/${a}`)) || (b !== '' && a.endsWith(`/${b}`))

function hasRoute(folder: string, program: Folder, files: string[]): boolean {
  return (program !== null && samePackage(folder, program)) || (folder !== '' && files.some((file) => file.startsWith(`${folder}/`)))
}

/** Questo servizio non ha la route: la sua cartella si conosce, e la route è di un altro programma. */
function runsAnother(service: LiveSession, program: Folder, files: string[]): boolean {
  const folder = serviceFolder(service)
  return folder !== null && program !== null && !hasRoute(folder, program, files)
}

const nameOf = (folder: Folder): string => folder || 'the root program'
const notItsRoute = (services: LiveSession[], program: Folder) =>
  new Error(`The running service is ${services.map((service) => nameOf(serviceFolder(service))).join(', ')}, but this route is in ${nameOf(program)}. Start that one under the debugger, then verify again.`)

/** Perché non è certo che service abbia la route, quando running è ciò che gira e nessuno ne è di sicuro il proprietario. */
function doubtOf(sessionId: string, service: LiveSession, running: LiveSession[], program: Folder): string | null {
  const folders = new Set(running.map((item) => serviceFolder(item)))
  const programs = new Set([...programFolders(sessionId), ...folders, program].filter((folder) => folder !== null))
  if (folders.size > 1 && programs.size > 1) return `Several services of this project are running, and adOmnia cannot tell which one serves this route. It uses ${service.service}.`
  const folder = serviceFolder(service)
  if (folder === null) return programs.size > 1 ? `adOmnia cannot tell which program ${service.service} is${program === null ? '' : `: this route is in ${nameOf(program)}`}.` : null
  return folder || programs.size > 1 ? `adOmnia cannot tell whether ${service.service} serves this route: its code is not only in ${nameOf(folder)}.` : null
}

/**
 * Partito con il debugger deve essere il servizio confermato, e avere la route: la configurazione di debug può
 * avviarne un altro. Se non dice quale programma è, si torna alla conferma, che lo mostra.
 */
export function checkStarted(sessionId: string, route: DevEntity, confirmed: LiveSession | null, debugged: LiveSession): void {
  if (confirmed?.id === debugged.id) return
  const [before, after] = [confirmed && startedPackage(confirmed) !== null ? serviceFolder(confirmed) : null, serviceFolder(debugged)]
  if (before !== null && after !== null && !samePackage(before, after)) throw new Error(`The Debug configuration started ${nameOf(after)}, not ${nameOf(before)}. Nothing was sent.`)
  const program = programOf(sessionId, route)
  if (runsAnother(debugged, program, routeFiles(route))) throw notItsRoute([debugged], program)
  const doubt = after === null && program !== null ? doubtOf(sessionId, debugged, [debugged], program) : null
  if (doubt) throw new Error(`${doubt} Nothing was sent. Verify again to confirm it.`)
}

interface ServiceChoice { service: LiveSession | null; doubt: string | null }

const isTest = ({ kind, title }: LiveSession) => kind === 'debug' && /^(?:tests |(?:Test|Benchmark|Fuzz|Example)(?![a-z]))/.test(title)

/** Il servizio avviato di questo progetto che ha la route, anche se non ascolta ancora. Lancia un errore se girano solo altri. */
export function serviceOf(sessionId: string, route: DevEntity): ServiceChoice {
  const state = useDevSessionStore.getState()
  const running = liveSessions(state).filter((session) => session.goSessionId === sessionId && !isTest(session))
  const primary = (list: LiveSession[]) => primarySession({ ...state, order: list.map(({ id }) => id) })
  const program = programOf(sessionId, route)
  const files = routeFiles(route)
  const owned = running.flatMap((service) => {
    const folder = serviceFolder(service)
    return folder !== null && hasRoute(folder, program, files) ? [{ service, depth: folder.length }] : []
  })
  const deepest = Math.max(0, ...owned.map(({ depth }) => depth))
  const owners = owned.filter(({ depth }) => depth === deepest).map(({ service }) => service)
  if (owners.length > 0) return { service: primary(owners.filter(({ port }) => port)) ?? primary(owners), doubt: null }
  const possible = running.filter((service) => !runsAnother(service, program, files))
  if (running.length > 0 && possible.length === 0) throw notItsRoute(running, program)
  const service = primary(possible.filter(({ port }) => port)) ?? primary(possible)
  return { service, doubt: service && doubtOf(sessionId, service, running, program) }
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
  // Un file chiuso può averlo cambiato un agente o un git checkout.
  const open = new Set(sources.map(({ document }) => document.relativePath))
  const closed = changedOnDiskSince(sessionId, timeOf(service.startedAt), (path) => path.endsWith(sourceExtension(sessionId)) && !open.has(path))
  const changed = newer?.document.relativePath ?? closed
  if (changed !== null) throw new Error(`${service.service} started before the last change to ${changed ? fileName(changed) : 'the files of this project'}. Stop it, then verify again: it starts with the new code.`)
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
