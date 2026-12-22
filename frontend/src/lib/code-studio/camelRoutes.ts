import type { CamelDiagnostic, CamelIndex, CamelLink, CamelRoute } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/languages/java/models'

/** Route che contengono la query nell'ID, nell'URI di ingresso, in un passo o nel file. */
export function filterCamelRoutes(routes: readonly CamelRoute[], query: string): CamelRoute[] {
  const needle = query.trim().toLowerCase()
  if (!needle) return [...routes]
  return routes.filter((route) =>
    route.id.toLowerCase().includes(needle) ||
    route.from.toLowerCase().includes(needle) ||
    route.file.toLowerCase().includes(needle) ||
    route.steps.some((step) => step.kind.toLowerCase().includes(needle) || (step.label ?? '').toLowerCase().includes(needle)),
  )
}

export interface CamelRouteRelations {
  /** Route che inviano a questa (direct:, seda:…), con il link che le collega. */
  callers: { route: CamelRoute; link: CamelLink }[]
  /** Route chiamate da un passo di questa, indicizzate per passo. */
  calleesByStep: Map<number, CamelRoute>
  diagnostics: CamelDiagnostic[]
}

export function camelRouteRelations(index: CamelIndex, key: string): CamelRouteRelations {
  const byKey = new Map(index.routes.map((route) => [route.key, route]))
  const callers: CamelRouteRelations['callers'] = []
  const calleesByStep = new Map<number, CamelRoute>()
  for (const link of index.links) {
    const caller = byKey.get(link.from)
    const callee = byKey.get(link.to)
    if (link.to === key && caller) callers.push({ route: caller, link })
    if (link.from === key && callee) calleesByStep.set(link.step, callee)
  }
  return { callers, calleesByStep, diagnostics: (index.diagnostics ?? []).filter((diagnostic) => diagnostic.route === key) }
}

/** Numero di diagnostiche per route, per il badge nell'elenco. */
export function camelDiagnosticCounts(index: CamelIndex): Map<string, number> {
  const counts = new Map<string, number>()
  for (const diagnostic of index.diagnostics ?? []) {
    if (diagnostic.route) counts.set(diagnostic.route, (counts.get(diagnostic.route) ?? 0) + 1)
  }
  return counts
}

const RUNTIME_LABEL = new Map([['spring-boot', 'Camel Spring Boot'], ['quarkus', 'Camel Quarkus'], ['main', 'Camel Main'], ['core', 'Camel']])

/** "Camel Quarkus 4.14.0 · 2 modules" per il sottotitolo. */
export function camelRuntimeSummary(index: CamelIndex): string {
  const runtimes = [...new Set(index.modules.map((module) => `${RUNTIME_LABEL.get(module.runtime) ?? 'Camel'}${module.version ? ` ${module.version}` : ''}`))]
  const modules = index.modules.length > 1 ? ` · ${index.modules.length} modules` : ''
  return `${runtimes.join(', ') || 'Camel'}${modules}`
}

const INTERNAL_SCHEMES = new Set(['direct', 'seda', 'vm', 'direct-vm', 'disruptor', 'disruptor-vm'])
const CROSS_MODULE = new Set(['vm', 'direct-vm', 'disruptor-vm'])

/** `direct://name?opts` → `direct:name`, come nel backend; vuota per URI esterni o dinamici. */
export function camelEndpointKey(uri: string): string {
  const colon = uri.indexOf(':')
  if (colon <= 0) return ''
  const scheme = uri.slice(0, colon)
  if (!INTERNAL_SCHEMES.has(scheme) || uri.includes('${')) return ''
  const name = uri.slice(colon + 1).replace(/^\/\//, '').split('?')[0]
  return name ? `${scheme}:${name}` : ''
}

export interface CamelUriAt {
  uri: string
  /** Colonne 1-based dell'URI nella riga, fine esclusa. */
  startColumn: number
  endColumn: number
}

const URI_START = /^[a-z][a-z0-9+.-]*:/i

/**
 * L'URI di endpoint sotto il cursore: il contenuto della stringa Java/XML tra virgolette, o il valore YAML dopo `:`.
 * Null se il testo non comincia con `schema:`.
 */
export function camelUriAt(line: string, column: number): CamelUriAt | null {
  const at = column - 1
  for (const quote of ['"', "'"]) {
    const open = line.lastIndexOf(quote, at - 1)
    const close = open < 0 ? -1 : line.indexOf(quote, Math.max(at, open + 1))
    if (open >= 0 && close >= at && close > open) {
      const uri = line.slice(open + 1, close)
      if (URI_START.test(uri)) return { uri, startColumn: open + 2, endColumn: close + 1 }
    }
  }
  const yaml = /^(\s*-?\s*[\w-]+:\s+)(\S+)\s*$/.exec(line)
  if (yaml && at >= yaml[1].length && URI_START.test(yaml[2])) {
    return { uri: yaml[2], startColumn: yaml[1].length + 1, endColumn: yaml[1].length + yaml[2].length + 1 }
  }
  return null
}

/** La route di `file` che contiene la riga (l'ultima che comincia prima): dà il modulo al resto della ricerca. */
export function camelRouteAtLine(index: CamelIndex, file: string, line: number): CamelRoute | null {
  let best: CamelRoute | null = null
  for (const route of index.routes) {
    if (route.file === file && route.line <= line && (!best || route.line > best.line)) best = route
  }
  return best
}

/**
 * La route che consuma l'endpoint interno scritto in `uri`: nello stesso modulo del file, o ovunque per vm/direct-vm.
 * Accetta anche il testo di un placeholder (`{{prop}}`): si usa l'URI risolto del passo sulla stessa riga.
 */
export function camelConsumerOf(index: CamelIndex, file: string, line: number, uri: string): CamelRoute | null {
  const container = camelRouteAtLine(index, file, line)
  const module = container?.module ?? index.routes.find((route) => route.file === file)?.module
  const resolved = container?.steps.find((step) => step.line === line && step.label === uri)?.uri ?? uri
  const key = camelEndpointKey(resolved)
  if (!key) return null
  const crossModule = CROSS_MODULE.has(key.slice(0, key.indexOf(':')))
  return index.routes.find((route) => !route.fromDynamic && camelEndpointKey(route.from) === key && (crossModule || route.module === module)) ?? null
}

/** Le route dichiarate in un file, con quante le chiamano (route e REST DSL): alimenta il code lens sopra `from(...)`. */
export function camelRoutesOfFile(index: CamelIndex, file: string): { route: CamelRoute; callers: number }[] {
  const callers = new Map<string, number>()
  for (const link of index.links) callers.set(link.to, (callers.get(link.to) ?? 0) + 1)
  for (const rest of index.rest ?? []) if (rest.route) callers.set(rest.route, (callers.get(rest.route) ?? 0) + 1)
  return index.routes.filter((route) => route.file === file).map((route) => ({ route, callers: callers.get(route.key) ?? 0 }))
}

export interface CamelTopologyNode {
  kind: 'route' | 'endpoint' | 'rest'
  label: string
  detail: string
  route?: CamelRoute
}

export interface CamelTopology {
  items: { id: string; weight: number; data: CamelTopologyNode }[]
  links: { from: string; to: string; value: number }[]
}

/**
 * Il grafo di tutto il progetto: route collegate da direct/seda (link certi) e gli endpoint esterni che producono o
 * consumano (Kafka, HTTP, JMS…) come nodi propri. Due route sullo stesso topic passano dallo stesso nodo endpoint:
 * è un'evidenza da verificare (cluster e ambiente contano), non un collegamento certo.
 */
export function camelTopology(index: CamelIndex): CamelTopology {
  const items = new Map<string, CamelTopology['items'][number]>()
  const links = new Map<string, CamelTopology['links'][number]>()
  const link = (from: string, to: string) => {
    const key = `${from}>${to}`
    links.set(key, { from, to, value: (links.get(key)?.value ?? 0) + 1 })
  }
  const endpoint = (uri: string) => {
    const label = uri.split('?')[0]
    const id = `endpoint:${label}`
    if (!items.has(id)) items.set(id, { id, weight: 1, data: { kind: 'endpoint', label, detail: label.slice(0, label.indexOf(':')) } })
    return id
  }
  for (const route of index.routes) {
    items.set(route.key, { id: route.key, weight: route.steps.length + 1, data: { kind: 'route', label: route.id, detail: route.module === '.' ? route.dsl : `${route.module} · ${route.dsl}`, route } })
  }
  for (const route of index.routes) {
    if (!route.fromDynamic && !camelEndpointKey(route.from)) link(endpoint(route.from), route.key)
    for (const step of route.steps) {
      if (step.uri && !step.dynamic && !camelEndpointKey(step.uri)) link(route.key, endpoint(step.uri))
    }
  }
  for (const item of index.links) link(item.from, item.to)
  for (const rest of index.rest ?? []) {
    if (!rest.route) continue
    const id = `rest:${rest.method} ${rest.path}`
    items.set(id, { id, weight: 1, data: { kind: 'rest', label: `${rest.method} ${rest.path}`, detail: 'REST DSL' } })
    link(id, rest.route)
  }
  return { items: [...items.values()], links: [...links.values()] }
}

/**
 * What stays lit when a route is selected on the topology map: the route, the endpoints and routes it
 * talks to, and one hop further, so the routes across a shared Kafka topic or direct endpoint show up too.
 */
export function camelTopologyFocus(topology: CamelTopology, key: string, hops = 2): Set<string> {
  const neighbours = new Map<string, string[]>()
  for (const { from, to } of topology.links) {
    neighbours.set(from, [...neighbours.get(from) ?? [], to])
    neighbours.set(to, [...neighbours.get(to) ?? [], from])
  }
  const seen = new Set([key])
  let frontier = [key]
  for (let hop = 0; hop < hops; hop++) {
    frontier = frontier.flatMap((id) => neighbours.get(id) ?? []).filter((id) => !seen.has(id))
    for (const id of frontier) seen.add(id)
  }
  return seen
}
