import { describe, expect, it } from 'vitest'
import { blankConnection, browseQuery, columnsQuery, countQuery, createObjectQuery, introspectionQuery, parseQueryWorkspace } from './dbShared'
import { chord, environmentOf, moveTab, safeModeOf } from './dbNavigation'

describe('Database Studio navigation', () => {
  it('keeps the active tab and connection after reordering and restoring', () => {
    const tabs = ['dev', 'prod', 'sandbox'].map(id => ({ id, connectionId: id, name: id, query: 'SELECT 1' }))
    const moved = moveTab(tabs, 'prod', 'dev')
    expect(moved.map(t => t.id)).toEqual(['prod', 'dev', 'sandbox'])
    expect(tabs[0].id).toBe('dev')
    expect(moveTab(tabs, 'missing', 'dev')).toBe(tabs)
    const workspace = parseQueryWorkspace(JSON.stringify({ tabs: moved, activeTabId: 'prod' }))
    expect(workspace?.tabs[0].connectionId).toBe('prod')
    expect(workspace?.activeTabId).toBe('prod')
  })

  it('identifies production without treating products as prod', () => {
    const connection = { ...blankConnection(), driver: 'postgres' as const, host: 'db.prod.example' }
    expect(environmentOf(connection)).toBe('Production')
    expect(environmentOf({ ...connection, host: 'products.example' })).toBe('Unspecified')
    expect(environmentOf(connection, { environment: 'Staging' })).toBe('Staging')
  })

  it('uses the selected PostgreSQL schema consistently', () => {
    for (const sql of [columnsQuery('postgres', "O'Brien"), introspectionQuery('postgres', "O'Brien")]) expect(sql).toContain("O''Brien")
    for (const query of [browseQuery, countQuery, createObjectQuery]) expect(query('postgres', 'orders', 'A"B')).toContain('"A""B"."orders"')
    expect(browseQuery('sqlite', 'orders', 'public')).not.toContain('public')
  })

  it('matches Ctrl and Command bindings', () => {
    for (const ctrlKey of [true, false]) expect(chord({ key: 'p', ctrlKey, metaKey: !ctrlKey, shiftKey: true, altKey: false })).toBe('Mod+Shift+P')
  })
})

describe('connection environment and Safe Mode', () => {
  const base = { id: 'c', name: 'orders', driver: 'postgres', dsn: '', host: 'db.prod.internal', port: 5432, database: 'app', collection: '', user: '', password: '', sslMode: '', sqlitePath: '' } as const
  it('stores the environment on the connection, ahead of the old preference', () => {
    expect(environmentOf({ ...base, environment: 'Staging' }, { environment: 'Production' })).toBe('Staging')
    expect(environmentOf({ ...base, environment: '' }, { environment: 'Test' })).toBe('Test')
  })
  it('turns Safe Mode on for Production unless the connection says otherwise', () => {
    expect(safeModeOf(base)).toBe(true)
    expect(safeModeOf({ ...base, safeMode: false })).toBe(false)
    expect(safeModeOf({ ...base, host: 'localhost' })).toBe(false)
  })
})
