import { describe, expect, it } from 'vitest'
import { traceTreeRows } from './traceTree'

describe('trace tree security regressions', () => {
  it('caps attacker-shaped depth instead of overflowing the call stack', () => {
    const spans = Array.from({ length: 400 }, (_, index) => ({
      spanId: `span-${index}`,
      parentSpanId: index === 0 ? '' : `span-${index - 1}`,
    }))
    const rows = traceTreeRows(spans)
    expect(rows).toHaveLength(257)
    expect(rows[0]).toMatchObject({ depth: 0, span: { spanId: 'span-0' } })
    expect(rows[rows.length - 1]).toMatchObject({ depth: 256, span: { spanId: 'span-256' } })
  })
})
