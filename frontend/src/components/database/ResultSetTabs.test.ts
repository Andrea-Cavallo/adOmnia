import { describe, expect, it } from 'vitest'
import { resultSetAt } from './ResultSetTabs'
import type { DbResult } from './dbShared'

const base: DbResult = {
  columns: ['a'], rows: [{ a: 1 }], rowsAffected: 0, durationMs: 5, driver: 'sqlserver', limited: false, destructive: false, statementType: 'EXEC',
  resultSets: [{ columns: ['b'], rows: [{ b: 2 }, { b: 3 }], limited: true }],
}

describe('resultSetAt', () => {
  it('shows the first set at index 0 and an extra set by index', () => {
    expect(resultSetAt(base, 0)?.columns).toEqual(['a'])
    const second = resultSetAt(base, 1)
    expect(second?.columns).toEqual(['b'])
    expect(second?.rows).toHaveLength(2)
    expect(second?.limited).toBe(true)
    expect(second?.durationMs).toBe(5)
  })
  it('falls back to the first set when the index is out of range', () => {
    expect(resultSetAt(base, 9)?.columns).toEqual(['a'])
    expect(resultSetAt(null, 1)).toBeNull()
  })
})
