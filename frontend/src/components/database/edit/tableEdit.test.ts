import { describe, expect, it } from 'vitest'
import { buildChanges, editBlocker, editableSource, emptyEdits, pendingCount, validateCell, validateEdits, type TableInfo } from './tableEdit'

const info: TableInfo = {
  table: 'people',
  primaryKey: ['id'],
  editable: true,
  columns: [
    { name: 'id', type: 'integer', nullable: false, primaryKey: true },
    { name: 'name', type: 'varchar(40)', nullable: false },
    { name: 'score', type: 'numeric(8,2)', nullable: true },
    { name: 'active', type: 'boolean', nullable: true },
    { name: 'created', type: 'timestamp', nullable: false, default: 'now()' },
  ],
}

describe('editableSource', () => {
  it('finds the table of a plain single-table SELECT', () => {
    expect(editableSource('postgres', 'SELECT * FROM "public"."people" LIMIT 100')).toEqual({ schema: 'public', table: 'people' })
    expect(editableSource('sqlserver', 'SELECT TOP 100 * FROM [dbo].[orders] WHERE id > 3 ORDER BY id;')).toEqual({ schema: 'dbo', table: 'orders' })
    expect(editableSource('mysql', 'select id, name from `people` p where p.id = 1')).toEqual({ table: 'people' })
    expect(editableSource('oracle', 'SELECT * FROM orders FETCH FIRST 100 ROWS ONLY')).toEqual({ table: 'ORDERS' })
    expect(editableSource('oracle', 'SELECT * FROM "Mixed"')).toEqual({ table: 'Mixed' })
  })

  it('refuses anything whose rows are not table rows', () => {
    for (const sql of [
      'SELECT * FROM a JOIN b ON a.id = b.id',
      'SELECT city, COUNT(*) FROM people GROUP BY city',
      'SELECT DISTINCT city FROM people',
      'SELECT * FROM a UNION SELECT * FROM b',
      'SELECT * FROM (SELECT * FROM people) x',
      'SELECT * FROM a, b',
      'WITH x AS (SELECT 1) SELECT * FROM x',
      'UPDATE people SET name = 1',
      'SELECT 1; DELETE FROM people',
    ]) expect(editableSource('postgres', sql)).toBeNull()
    expect(editableSource('mongodb', 'SELECT * FROM people')).toBeNull()
  })

  it('is not fooled by keywords inside strings', () => {
    expect(editableSource('sqlite', "SELECT * FROM notes WHERE body = 'a join b'")).toEqual({ table: 'notes' })
  })
})

describe('validation and change sets', () => {
  it('checks types and nullability', () => {
    expect(validateCell(info.columns[1], null)).toMatch(/cannot be NULL/)
    expect(validateCell(info.columns[0], '12a')).toMatch(/integer/)
    expect(validateCell(info.columns[2], '1.5e3')).toBe('')
    expect(validateCell(info.columns[2], 'abc')).toMatch(/number/)
    expect(validateCell(info.columns[3], 'maybe')).toMatch(/true or false/)
    expect(validateCell({ name: 'doc', type: 'jsonb', nullable: true }, '{bad')).toMatch(/JSON/)
  })

  it('builds deletes, updates with their originals and inserts', () => {
    const ada = { id: 1, name: 'Ada', score: 1 }
    const bob = { id: 2, name: 'Bob', score: 2 }
    const edits = emptyEdits()
    edits.updates.set(ada, { name: 'Ada L.' })
    edits.updates.set(bob, { score: '3' })
    edits.deletes.add(bob)
    edits.inserts.push({ name: 'Cy' })
    expect(pendingCount(edits)).toBe(3)
    expect(buildChanges(info, edits)).toEqual([
      { op: 'delete', key: { id: 2 } },
      { op: 'update', key: { id: 1 }, original: { name: 'Ada' }, values: { name: 'Ada L.' } },
      { op: 'insert', values: { name: 'Cy' } },
    ])
    expect(validateEdits(info, edits)).toEqual([])
    edits.inserts.push({})
    expect(validateEdits(info, edits)).toEqual(['New row 2: name is required'])
  })

  it('needs every key column in the result', () => {
    expect(editBlocker(info, ['name'])).toMatch(/primary key \(id\)/)
    expect(editBlocker(info, ['id', 'name'])).toBe('')
    expect(editBlocker({ ...info, editable: false, reason: 'no key' }, ['id'])).toBe('no key')
  })
})
