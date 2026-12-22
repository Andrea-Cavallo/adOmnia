import { describe, expect, it } from 'vitest'
import { camelConsumerOf, camelDiagnosticCounts, camelEndpointKey, camelRouteRelations, camelRoutesOfFile, camelRuntimeSummary, camelTopology, camelTopologyFocus, camelUriAt, filterCamelRoutes } from './camelRoutes'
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

describe('camel editor helpers', () => {
  it('normalizes internal endpoints and ignores external or dynamic ones', () => {
    expect(camelEndpointKey('direct://save?timeout=1')).toBe('direct:save')
    expect(camelEndpointKey('kafka:topic')).toBe('')
    expect(camelEndpointKey('direct:${header.x}')).toBe('')
  })

  it('finds the URI under the cursor in Java strings and YAML values', () => {
    const java = '    .to("direct:save").to("kafka:out")'
    expect(camelUriAt(java, java.indexOf('save'))?.uri).toBe('direct:save')
    expect(camelUriAt(java, java.indexOf('out'))?.uri).toBe('kafka:out')
    expect(camelUriAt('    .log("hello world")', 12)).toBeNull()
    const yaml = '        - to: direct:save'
    expect(camelUriAt(yaml, yaml.indexOf('save'))).toEqual({ uri: 'direct:save', startColumn: 15, endColumn: 26 })
  })

  it('resolves the consumer route in the same module, also through a resolved placeholder', () => {
    const withPlaceholder = {
      ...index,
      routes: [
        route('.#funding', 'direct:funding', [{ kind: 'to', uri: 'direct:save', label: '{{target}}', depth: 0, line: 3, column: 5 }]),
        ...index.routes.slice(1),
      ],
    } as CamelIndex
    expect(camelConsumerOf(withPlaceholder, 'src/main/java/R.java', 3, '{{target}}')?.key).toBe('.#save')
    expect(camelConsumerOf(index, 'src/main/java/R.java', 3, 'direct:nobody')).toBeNull()
  })

  it('counts callers per route and builds the project topology', () => {
    expect(camelRoutesOfFile(index, 'src/main/java/R.java').map((item) => item.callers)).toEqual([0, 1])
    const { items, links } = camelTopology(index)
    expect(items.map((item) => item.id)).toContain('endpoint:kafka:funding-requests')
    expect(links).toContainEqual({ from: '.#funding', to: '.#save', value: 1 })
    expect(links).toContainEqual({ from: '.#save', to: 'endpoint:kafka:funding-requests', value: 1 })
  })
})

describe('camelTopologyFocus', () => {
  const topology = {
    items: ['a', 'b', 'c', 'd', 'endpoint:kafka:x'].map((id) => ({ id, weight: 1, data: { kind: 'route' as const, label: id, detail: '' } })),
    links: [
      { from: 'a', to: 'endpoint:kafka:x', value: 1 },
      { from: 'endpoint:kafka:x', to: 'b', value: 1 },
      { from: 'b', to: 'c', value: 1 },
      { from: 'c', to: 'd', value: 1 },
    ],
  }

  it('keeps the route, what it talks to, and the routes across a shared endpoint', () => {
    expect([...camelTopologyFocus(topology, 'a')].sort((x, y) => x.localeCompare(y))).toEqual(['a', 'b', 'endpoint:kafka:x'])
  })

  it('walks both directions', () => {
    expect([...camelTopologyFocus(topology, 'c')].sort((x, y) => x.localeCompare(y))).toEqual(['b', 'c', 'd', 'endpoint:kafka:x'])
  })
})
