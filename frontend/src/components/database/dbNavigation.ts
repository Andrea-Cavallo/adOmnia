import type { ConfirmDetail } from '@/lib/confirmDialog'
import type { DbConnection, QueryTab } from './dbShared'

export const environments = ['Automatic', 'Local', 'Development', 'Test', 'Staging', 'Production'] as const
export type Environment = typeof environments[number]
export interface DbPreference { schema?: string; favorite?: boolean; environment?: Environment }
export function environmentOf(c: DbConnection, preference?: DbPreference) {
  if (c.environment && c.environment !== 'Automatic') return c.environment as Environment
  if (preference?.environment && preference.environment !== 'Automatic') return preference.environment
  const label = [c.name, c.host, c.database].join(' ')
  if (/(^|[^a-z])(prod(uction)?|prd)([^a-z]|$)/i.test(label)) return 'Production'
  if (/(^|[^a-z])(stag(e|ing)|stg)([^a-z]|$)/i.test(label)) return 'Staging'
  if (/(^|[^a-z])(test|qa)([^a-z]|$)/i.test(label)) return 'Test'
  if (c.driver === 'sqlite' || c.driver === 'duckdb' || /^(localhost|127\.0\.0\.1|::1)$/i.test(c.host)) return 'Local'
  return 'Unspecified'
}
/** Safe Mode asks before every write; on by default for Production. */
export function safeModeOf(c: DbConnection, preference?: DbPreference) {
  return c.safeMode ?? environmentOf(c, preference) === 'Production'
}
/** The database a statement reaches, as far as the saved connection tells. A DSN is sealed, so its database is unknown here. */
export function databaseLabel(c: DbConnection) {
  if (c.dsn.trim()) return 'From the connection string'
  return (c.driver === 'sqlite' || c.driver === 'duckdb' ? c.sqlitePath : c.database).trim() || 'Server default'
}
/** Where a confirmed operation lands: shown in every confirmation dialog. */
export function targetDetails(c: DbConnection, environment: string, database = ''): ConfirmDetail[] {
  return [
    { label: 'Connection', value: c.name },
    { label: 'Database', value: database || databaseLabel(c) },
    { label: 'Environment', value: environment },
  ]
}
export function moveTab(tabs: QueryTab[], from: string, to: string) {
  const start = tabs.findIndex(t => t.id === from)
  const end = tabs.findIndex(t => t.id === to)
  if (start < 0 || end < 0 || start === end) return tabs
  const next = [...tabs]
  next.splice(end, 0, ...next.splice(start, 1))
  return next
}
export const defaultKeys = { open: 'Mod+Shift+P', add: 'Mod+Alt+T', refresh: 'Mod+Shift+R', next: 'Alt+]', previous: 'Alt+[', test: 'Mod+Alt+K' }
export type DbAction = keyof typeof defaultKeys
export function chord(e: Pick<KeyboardEvent, 'key' | 'ctrlKey' | 'metaKey' | 'altKey' | 'shiftKey'>) {
  if (['Control', 'Alt', 'Meta', 'Shift'].includes(e.key)) return ''
  return [e.ctrlKey || e.metaKey ? 'Mod' : '', e.altKey ? 'Alt' : '', e.shiftKey ? 'Shift' : '', e.key.length === 1 ? e.key.toUpperCase() : e.key].filter(Boolean).join('+')
}
export function readPreference<T>(name: string, fallback: T): T {
  try { return { ...fallback, ...JSON.parse(localStorage.getItem('adomnia.database.' + name) ?? '{}') } }
  catch { return fallback }
}
