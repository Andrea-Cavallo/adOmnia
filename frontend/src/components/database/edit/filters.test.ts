import { expect, it } from 'vitest'
import { filterOperators, filterSummary, hasEmptyFilterGroup } from './filters'
import { filterPayload, type ColumnFilter } from './useTableEditing'

it('offers text operators only for textual columns, and range operators for dates and numbers', () => {
  expect(filterOperators('varchar(255)')).toContain('contains')
  for (const type of ['integer', 'timestamp', 'decimal(12,2)']) {
    expect(filterOperators(type)).toContain('between')
    expect(filterOperators(type)).not.toContain('contains')
  }
  expect(filterOperators('boolean')).not.toContain('between')
})
it('preserves nested AND/OR and serializes leaf values without SQL interpolation', () => {
  const group: ColumnFilter = { column: '', op: '=', match: 'or', filters: [
    { column: 'city', op: '=', value: "O'Hara" },
    { column: '', op: '=', match: 'and', filters: [{ column: 'age', op: 'between', value: '20', value2: '40' }, { column: 'city', op: 'null' }] },
  ] }
  expect(filterPayload(group)).toEqual({ match: 'or', filters: [
    { column: 'city', op: '=', value: "O'Hara" },
    { match: 'and', filters: [{ column: 'age', op: 'between', value: '20', value2: '40' }, { column: 'city', op: 'null' }] },
  ] })
  expect(filterSummary(group)).toBe("(city = O'Hara OR (age between 20 AND 40 AND city IS NULL))")
  expect(hasEmptyFilterGroup([group])).toBe(false)
  expect(hasEmptyFilterGroup([{ ...group, filters: [] }])).toBe(true)
})
