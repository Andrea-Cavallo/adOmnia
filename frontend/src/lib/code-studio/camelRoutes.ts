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
