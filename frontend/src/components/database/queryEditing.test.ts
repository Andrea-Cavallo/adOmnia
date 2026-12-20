import { describe, expect, it } from 'vitest'
import { formatSqlLayout } from './queryEditing'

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
