import { describe, expect, it } from 'vitest'
import { sqlCompletions } from './sqlComplete'
import { sqlFunctions, type SqlCompletionContext } from './sqlComplete'

const schema = { users: ['id', 'email', 'created_at'], orders: ['id', 'user_id', 'total'] }
const labels = (q: string, caret = q.length, explicit = false) => sqlCompletions(q, caret, schema, explicit)?.items.map((i) => i.label) ?? []

describe('sqlCompletions', () => {
  it('suggests only tables after FROM/JOIN', () => {
    expect(labels('SELECT * FROM u')).toEqual(['users'])
    expect(labels('SELECT * FROM users JOIN ', undefined, true)).toEqual(['users', 'orders'])
  })

  it('resolves aliases for qualified columns', () => {
    const q = 'SELECT o. FROM orders o'
    expect(labels(q, 'SELECT o.'.length)).toEqual(['id', 'user_id', 'total'])
    expect(labels('SELECT u.em FROM users AS u', 'SELECT u.em'.length)).toEqual(['email'])
  })

  it('ranks in-scope columns before tables and keywords', () => {
    const q = 'SELECT us FROM orders'
    expect(labels(q, 'SELECT us'.length)).toEqual(['user_id', 'users'])
    expect(labels('SEL')).toContain('SELECT')
  })

  it('stays quiet in strings, comments and without a word', () => {
    expect(sqlCompletions("SELECT 'us", 10, schema)).toBeNull()
    expect(sqlCompletions('-- us', 5, schema)).toBeNull()
    expect(sqlCompletions('SELECT ', 7, schema)).toBeNull()
  })

  it('reports the replace start', () => {
    expect(sqlCompletions('SELECT * FROM us', 16, schema)?.start).toBe(14)
  })
})

describe('contextual completion', () => {
  const at = (q: string, explicit = true) => sqlCompletions(q, q.length, schema, explicit)?.items.map((i) => i.label) ?? []

  it('offers only the updated table columns after SET', () => {
    expect(at('UPDATE users SET ')).toEqual(['id', 'email', 'created_at'])
    expect(at('UPDATE users SET email = 1, cr', false)).toEqual(['created_at'])
  })

  it('offers only the target table columns inside INSERT INTO t (', () => {
    expect(at('INSERT INTO orders (')).toEqual(['id', 'user_id', 'total'])
    expect(at('INSERT INTO orders (id, ')).toEqual(['user_id', 'total'])
  })

  it('offers columns in scope after WHERE and ON, not tables', () => {
    expect(at('SELECT * FROM orders o JOIN users u ON o.user_id = u.id WHERE ')).toEqual(
      expect.arrayContaining(['total', 'email']),
    )
    expect(at('SELECT * FROM users WHERE em', false)).toEqual(['email'])
  })

  it('shows the column type next to the suggestion', () => {
    const types = { users: { email: 'text' } }
    const items = sqlCompletions('SELECT * FROM users WHERE em', 28, schema, false, types)?.items
    expect(items?.[0]).toMatchObject({ label: 'email', detail: 'users · text' })
  })
})

describe('sqlCompletions: schemas and functions', () => {
  const schema = { users: ['id', 'email'], orders: ['id'] }
  const ctx: SqlCompletionContext = { namespaces: ['public', 'billing'], namespace: 'public', functions: sqlFunctions('postgres') }
  const labels = (q: string, c = ctx, s: Record<string, string[]> = schema) => sqlCompletions(q, q.length, s, true, undefined, c)?.items.map((i) => `${i.kind}:${i.label}`) ?? []

  it('suggests schemas next to tables after FROM, and only schemas after USE', () => {
    expect(labels('SELECT * FROM bi')).toEqual(['schema:billing'])
    expect(labels('SELECT * FROM ')).toEqual(expect.arrayContaining(['table:users', 'schema:public']))
    expect(labels('USE ')).toEqual(['schema:public', 'schema:billing'])
  })

  it('suggests engine functions', () => {
    expect(labels('SELECT date_tr')).toContain('function:DATE_TRUNC')
    expect(labels('SELECT GETD', { functions: sqlFunctions('sqlserver') })).toContain('function:GETDATE')
    expect(sqlFunctions('postgres')).not.toContain('GETDATE')
  })

  it('suggests the tables of a schema after `schema.`', () => {
    expect(labels('SELECT * FROM public.')).toEqual(expect.arrayContaining(['table:users', 'table:orders']))
    expect(labels('SELECT * FROM billing.')).toEqual([])
    const mssql = { 'dbo.users': ['id'], 'sales.orders': ['id'] }
    expect(labels('SELECT * FROM sales.', {}, mssql)).toEqual(['table:orders'])
    expect(labels('SELECT * FROM sa', {}, mssql)).toContain('schema:sales')
  })
})
