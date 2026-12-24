import { describe, expect, it } from 'vitest'
import { compileQuery } from '@/lib/loginspector'
import { formatClause, formatClauseValue } from './FilterSidebar'

describe('formatClauseValue (F-4db09f5ee2)', () => {
  it('keeps plain values and wildcards working as before', () => {
    expect(formatClauseValue('api')).toBe('"api"')
    expect(formatClauseValue('my pod')).toBe('"my pod"')
    expect(formatClauseValue('*')).toBe('"*"')
    const compiled = compileQuery(formatClause('pod', 'my pod'))
    expect(compiled.clauses).toHaveLength(1)
    expect(compiled.clauses[0]).toMatchObject({ field: 'pod', value: 'my pod', negated: false, existence: false })
    expect(compileQuery(formatClause('service', '*')).clauses[0].existence).toBe(true)
  })

  it('neutralizes a value crafted to inject a negated clause', () => {
    // Unpatched, `service:x" y" -level:error` tokenizes into an extra
    // `-level:error` clause.
    const compiled = compileQuery(formatClause('service', 'x" y" -level:error'))
    expect(compiled.clauses).toHaveLength(1)
    expect(compiled.clauses[0].negated).toBe(false)
    expect(compiled.clauses[0].field).toBe('service')
    expect(compiled.clauses.some((clause) => clause.field === 'level')).toBe(false)
  })

  it('neutralizes a value crafted to compile a catastrophic regex literal', () => {
    const compiled = compileQuery(formatClause('service', '/((a+)+)+b/'))
    expect(compiled.clauses).toHaveLength(1)
    expect(compiled.clauses[0].field).toBe('service')
    // No regex matcher may be compiled from a data-derived value.
    expect(compiled.clauses[0].matcher).toBeNull()
    expect(compiled.clauses[0].value.startsWith('/')).toBe(false)
  })

  it('neutralizes regex literals hidden after a `|` alternative', () => {
    const compiled = compileQuery(formatClause('service', 'ok|/((a+)+)+b/'))
    expect(compiled.clauses).toHaveLength(1)
    const matcher = compiled.clauses[0].matcher
    // Whatever matcher survives must be a plain substring check: running it on
    // the catastrophic input of /((a+)+)+b/ must not backtrack exponentially.
    const start = performance.now()
    const hit = matcher ? matcher(`${'a'.repeat(40)}!`) : false
    expect(performance.now() - start).toBeLessThan(50)
    expect(hit).toBe(false)
  })

  it('strips clause-breaking characters from untrusted field paths', () => {
    const compiled = compileQuery(formatClause('x" -level:error', '*'))
    expect(compiled.clauses).toHaveLength(1)
    expect(compiled.clauses.some((clause) => clause.field === 'level' && clause.negated)).toBe(false)
  })
})
