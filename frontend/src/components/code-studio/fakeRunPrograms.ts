/** In quale programma del progetto sta una route, e quale altro handler può ricevere la stessa richiesta. */
import type { HttpInput } from '@/lib/code-studio/fakeRunTypes'
import type { DevEntity } from '@/lib/devcontext-api'
import { findRouteCandidates, literalSegments, type RouteCandidate } from '@/lib/devsession/routeMatch'
import { useDevContextStore } from '@/stores/devcontext'

const entitiesOf = (sessionId: string): DevEntity[] => useDevContextStore.getState().snapshots[sessionId]?.entities ?? []

/** Le cartelle dei programmi riconosciuti: '' è la radice. */
export const programFolders = (sessionId: string): string[] =>
  [...new Set(entitiesOf(sessionId).filter(({ kind, attrs }) => kind === 'service' && attrs.dir).map(({ attrs }) => (attrs.dir === '.' ? '' : attrs.dir)))]

export const routeFiles = ({ attrs, sources }: DevEntity): string[] =>
  [attrs.declFile, attrs.handlerFile, ...sources.map(({ file }) => file)].filter((file) => !!file)

/** La cartella del programma che ha la route; null se il codice è in comune o non si sa. */
export function programOf(sessionId: string, route: DevEntity): string | null {
  const folders = programFolders(sessionId)
  const files = routeFiles(route)
  const inside = folders.filter((folder) => folder && files.some((file) => file.startsWith(`${folder}/`))).toSorted((a, b) => b.length - a.length)[0]
  const byName = files.map((file) => /^(?:.*\/)?cmd\/[^/]+(?=\/)/.exec(file)?.[0]).find((folder) => folder)
  const atRoot = folders.includes('') && files.some((file) => !file.includes('/')) ? '' : null
  return inside ?? byName ?? atRoot ?? (folders.length === 1 ? folders[0] : null)
}

/** Senza programmi riconosciuti valgono il modulo ("orders" di "orders/src/…") o la stessa cartella. */
function moduleOf(route: DevEntity): string {
  const [file = ''] = routeFiles(route)
  return /^(?:.*?\/)?(?=src\/)/.exec(file)?.[0] ?? file.slice(0, file.lastIndexOf('/') + 1)
}

function sameProgram(sessionId: string, a: DevEntity, b: DevEntity): boolean {
  const [first, second] = [programOf(sessionId, a), programOf(sessionId, b)]
  if (first !== null || second !== null) return first === second
  return programFolders(sessionId).length === 0 && moduleOf(a) === moduleOf(b)
}

const precision = (route: DevEntity | undefined): number => (route ? literalSegments(route.attrs.path ?? '') : -1)

/**
 * Un altro handler del progetto che può ricevere questa richiesta al posto della funzione. certain: sta nello stesso
 * programma e il suo percorso è più preciso; un metodo scritto contro ANY non basta.
 */
export function otherHandler(sessionId: string, own: DevEntity[], { method, path }: HttpInput): { handler: RouteCandidate; certain: boolean } | null {
  const snapshot = useDevContextStore.getState().snapshots[sessionId]
  if (!snapshot || own.length === 0) return null
  let found: RouteCandidate[]
  try {
    found = findRouteCandidates({ [sessionId]: snapshot }, method, `http://localhost${path}`)
  } catch {
    // Un percorso con una codifica "%" sbagliata.
    return null
  }
  const mine = new Set(own.map(({ id }) => id))
  const [serving] = found.filter(({ route }) => mine.has(route.id)).toSorted((a, b) => precision(b.route) - precision(a.route))
  const others = found.filter(({ route }) => !mine.has(route.id) && precision(route) >= precision(serving?.route)).toSorted((a, b) => precision(b.route) - precision(a.route))
  const surely = others.find(({ route }) => precision(route) > precision(serving?.route) && sameProgram(sessionId, serving?.route ?? own[0], route))
  const handler = surely ?? others[0]
  return handler ? { handler, certain: surely !== undefined } : null
}
