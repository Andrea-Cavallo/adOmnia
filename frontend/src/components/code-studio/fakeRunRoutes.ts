/** Le route servite dalla funzione di Fake Run: con una route la simulazione parte da una richiesta HTTP. */
import { useEffect, useMemo } from 'react'
import { create } from 'zustand'
import type { ScopedExplainTarget } from '@/lib/code-studio/explainTarget'
import { relocateTarget } from '@/lib/code-studio/fakeRunSource'
import type { HttpInput } from '@/lib/code-studio/fakeRunTypes'
import type { DevEntity, DevSnapshot } from '@/lib/devcontext-api'
import { findRoute, findRouteCandidates, routeHandlerLocation, type RouteCandidate } from '@/lib/devsession/routeMatch'
import { httpMethodForRoute } from '@/lib/entities/routeRequest'
import { useCodeStudioStore, type GoIDEEditorDocument } from '@/stores/codeStudio'
import { setHttp, useFakeRunStore, type FakeRunState } from '@/stores/codeStudioFakeRun'
import { useDevContextStore } from '@/stores/devcontext'
import { useLoadedCase } from './fakeRunLoadedCase'

export const routeLabel = (route: DevEntity): string => `${route.attrs.method ?? 'ANY'} ${route.attrs.path ?? '/'}`

/** "(*Cart).Add", "Cart.Add", "add(Order) : Cart" → il nome del metodo. */
const lastName = (name: string): string => /[\p{L}\p{N}_$]+$/u.exec(name.startsWith('(') ? name : name.split('(')[0].trim())?.[0] ?? ''

/** Le route si leggono dal disco: la riga vale nel testo salvato, non in quello ancora da salvare. */
function savedTarget({ target }: FakeRunState, document: GoIDEEditorDocument | undefined): ScopedExplainTarget | null {
  return document ? relocateTarget(target, document.savedContent) : target
}

/** La riga della dichiarazione; in altri linguaggi può essere quella dell'annotazione subito sopra. */
function declares(route: DevEntity, target: ScopedExplainTarget, language: string, saved: string): boolean {
  const { line, name } = routeHandlerLocation(route)
  if (line > target.line || (route.attrs.declName && lastName(name) !== lastName(target.name))) return false
  if (line >= target.startLine) return true
  return language !== 'go' && line > 0 && !!route.attrs.declName && saved.split('\n').slice(line - 1, target.startLine - 1).every((text) => text.trim() !== '') && saved !== ''
}

export function handlerRoutes(run: FakeRunState, snapshot: DevSnapshot | undefined, documents: GoIDEEditorDocument[]): DevEntity[] {
  const document = documents.find((item) => item.document.sessionId === run.sessionId && item.document.relativePath === run.relativePath)
  const target = savedTarget(run, document)
  if (!target) return []
  return (snapshot?.entities ?? []).filter((route) => route.kind === 'route' && !!route.attrs.declFile
    && routeHandlerLocation(route).file === run.relativePath && declares(route, target, run.language, document?.savedContent ?? ''))
}

/** La route più precisa che riceve questa richiesta. */
export function routeServing(routes: DevEntity[], { method, path }: HttpInput): DevEntity | null {
  const snapshot = { entities: routes, root: '' } as Partial<DevSnapshot> as DevSnapshot
  try {
    return findRoute({ here: snapshot }, method, `http://localhost${path}`, 'here')?.route ?? null
  } catch {
    // Un percorso con una codifica "%" sbagliata.
    return null
  }
}

/** La route scelta: l'unica, oppure quella che riceve la richiesta; null quando la deve scegliere l'utente. */
export function chosenRoute(routes: DevEntity[], http: HttpInput): DevEntity | null {
  return routes.length === 1 ? routes[0] : routeServing(routes, http)
}

/** Un altro handler del progetto che riceve questa richiesta al posto della funzione. certain: la sua route è più precisa. */
export function otherHandler({ sessionId }: FakeRunState, own: DevEntity[], { method, path }: HttpInput): { handler: RouteCandidate; certain: boolean } | null {
  const snapshot = useDevContextStore.getState().snapshots[sessionId]
  if (!snapshot) return null
  let found: RouteCandidate[]
  try {
    found = findRouteCandidates({ [sessionId]: snapshot }, method, `http://localhost${path}`)
  } catch {
    // Un percorso con una codifica "%" sbagliata.
    return null
  }
  const mine = new Set(own.map(({ id }) => id))
  const handler = found.find(({ route }) => !mine.has(route.id))
  const score = found.find(({ route }) => mine.has(route.id))?.score ?? -1
  return handler && handler.score >= score ? { handler, certain: handler.score > score } : null
}

const BLANK: HttpInput = { method: 'GET', path: '', headers: {}, body: '' }

/** Passa alla richiesta di una route, ancora da proporre. Header e body già scritti restano. */
export function chooseRoute(sessionId: string, route: DevEntity | null): void {
  const http = useFakeRunStore.getState().runs[sessionId]?.http ?? BLANK
  setHttp(sessionId, route ? { ...http, method: httpMethodForRoute(route.attrs.method ?? 'GET'), path: route.attrs.path ?? '/' } : http, false)
}

/** Per sessione, la funzione per cui il modo è già stato deciso: quello scelto dall'utente non cambia da solo. */
export const useDecidedMode = create<Readonly<Record<string, string>>>(() => ({}))

/** Per un handler appena aperto la richiesta HTTP è il modo iniziale; con più route la sceglie l'utente. */
function startWithRequest({ sessionId, functionKey, phase, http, inputs }: FakeRunState, routes: DevEntity[]): void {
  const decided = useDecidedMode.getState()[sessionId]
  if (decided && decided !== functionKey) useDecidedMode.setState({ [sessionId]: '' })
  if (routes.length === 0 || decided === functionKey) return
  useDecidedMode.setState({ [sessionId]: functionKey })
  const untouched = (phase === 'inputs' || phase === 'ready') && http === null && inputs.every(({ value }) => value === '') && !useLoadedCase.getState()[sessionId]
  if (untouched) chooseRoute(sessionId, routes.length === 1 ? routes[0] : null)
}

export function useHandlerRoutes(run: FakeRunState): DevEntity[] {
  const { sessionId } = run
  const snapshot = useDevContextStore((state) => state.snapshots[sessionId])
  const documents = useCodeStudioStore((state) => state.documents)
  const routes = useMemo(() => handlerRoutes(run, snapshot, documents), [run, snapshot, documents])
  useEffect(() => { void useDevContextStore.getState().ensure(sessionId) }, [sessionId])
  useEffect(() => startWithRequest(run, routes), [run, routes])
  return routes
}

/** Le route di adesso, fuori da un componente. */
export function currentRoutes(run: FakeRunState): DevEntity[] {
  return handlerRoutes(run, useDevContextStore.getState().snapshots[run.sessionId], useCodeStudioStore.getState().documents)
}

/** La route della richiesta simulata, per chi la deve proporre; '' se non si sa. */
export function routeOfRun(sessionId: string): string {
  const run = useFakeRunStore.getState().runs[sessionId]
  const route = run?.http && chosenRoute(currentRoutes(run), run.http)
  return route ? routeLabel(route) : ''
}
