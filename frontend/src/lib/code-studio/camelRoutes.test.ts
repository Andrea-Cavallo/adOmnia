import { describe, expect, it } from 'vitest'
import { camelDiagnosticCounts, camelRouteRelations, camelRuntimeSummary, filterCamelRoutes } from './camelRoutes'
import type { CamelIndex, CamelRoute } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/languages/java/models'

const route = (key: string, from: string, steps: CamelRoute['steps'] = []): CamelRoute =>
  ({ key, id: key.split('#')[1], module: '.', dsl: 'java', from, steps, file: 'src/main/java/R.java', line: 1, column: 1 }) as CamelRoute

const index = {
  detected: true,
  modules: [{ root: '.', buildFile: 'pom.xml', runtime: 'quarkus', version: '4.14.0' }],
  routes: [
    route('.#funding', 'direct:funding', [{ kind: 'to', uri: 'direct:save', label: 'direct:save', depth: 0, line: 3, column: 5 }]),
    route('.#save', 'direct:save', [{ kind: 'to', uri: 'kafka:funding-requests', label: 'kafka:funding-requests', depth: 0, line: 9, column: 5 }]),
  ],
  rest: [],
  links: [{ from: '.#funding', step: 0, to: '.#save', uri: 'direct:save' }],
  diagnostics: [{ severity: 'warning', message: 'x', route: '.#save' }],
} as unknown as CamelIndex

describe('camelRoutes', () => {
  it('filters by id, endpoint and step label', () => {
    expect(filterCamelRoutes(index.routes, 'kafka').map((r) => r.id)).toEqual(['save'])
    expect(filterCamelRoutes(index.routes, 'FUNDING').map((r) => r.id)).toEqual(['funding', 'save'])
    expect(filterCamelRoutes(index.routes, ' ')).toHaveLength(2)
  })

  it('resolves callers, callees per step and diagnostics of a route', () => {
    const save = camelRouteRelations(index, '.#save')
    expect(save.callers.map((c) => c.route.id)).toEqual(['funding'])
    expect(save.diagnostics).toHaveLength(1)
    expect(camelRouteRelations(index, '.#funding').calleesByStep.get(0)?.id).toBe('save')
    expect(camelDiagnosticCounts(index).get('.#save')).toBe(1)
  })

  it('summarizes runtime and version', () => {
    expect(camelRuntimeSummary(index)).toBe('Camel Quarkus 4.14.0')
  })
})
