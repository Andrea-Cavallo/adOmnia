import { describe, expect, it } from 'vitest'
import { formatSqlLayout, indentQuery, newlineQuery } from './queryEditing'

describe('formatSqlLayout', () => {
  it('puts each clause on its own line', () => {
    expect(formatSqlLayout('select a, b from t where a = 1 order   by b limit 5   '))
      .toBe('SELECT a, b\nFROM t\nWHERE a = 1\nORDER BY b\nLIMIT 5')
  })

  it('leaves quoted text and comments alone', () => {
    expect(formatSqlLayout("select 'from  where' as x -- from here\nfrom t"))
      .toBe("SELECT 'from  where' as x -- from here\nFROM t")
  })

  it('keeps a single blank line between statements', () => {
    expect(formatSqlLayout('select 1;\n\n\n\nselect 2;')).toBe('SELECT 1;\n\nSELECT 2;')
  })

  it('leaves T-SQL bracket identifiers and Postgres dollar-quoted bodies untouched', () => {
    expect(formatSqlLayout('select [order by] from t')).toBe('SELECT [order by]\nFROM t')
    expect(formatSqlLayout('create function f() returns int as $$ select 1 from t where x $$ language sql'))
      .toBe('create function f() returns int as $$ select 1 from t where x $$ language sql')
    expect(formatSqlLayout('do $fn$ select 1 from t $fn$')).toBe('do $fn$ select 1 from t $fn$')
  })
})

it('indents selected lines without touching the following line and reverses the selection', () => {
  const original = 'select a,\n  b\nfrom t'
  const end = original.indexOf('from')
  const indented = indentQuery(original, 0, end)
  expect(indented.text).toBe('  select a,\n    b\nfrom t')
  expect(indentQuery(indented.text, indented.start, indented.end, true)).toEqual({ text: original, start: 0, end })
})
it('preserves indentation on Enter and handles an initial blank line', () => {
  expect(newlineQuery('  SELECT 1', 10, 10)).toEqual({ text: '  SELECT 1\n  ', start: 13, end: 13 })
  expect(indentQuery('\nselect 1', 0, 1).text).toBe('  \nselect 1')
  expect(indentQuery('  select', 0, 0, true)).toEqual({ text: 'select', start: 0, end: 0 })
})
