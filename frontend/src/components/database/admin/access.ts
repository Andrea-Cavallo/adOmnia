import type { DbDriver } from '../dbShared'
import { redis } from './catalog'

export function actions(driver: DbDriver) {
  if (driver === 'redis') return ['Create or disable user', 'Enable user', 'Grant', 'Revoke']
  return ['Create user', 'Create role', ...(driver === 'sqlserver' ? ['Rename user', 'Rename role'] :
    ['Lock user', 'Unlock user', ...(driver === 'oracle' ? [] : ['Rename role'])]), 'Grant', 'Revoke', 'Assign role', 'Remove role']
}

export function accessCommand(driver: DbDriver, action: string, name: string, target: string, privilege: string, host: string) {
  const valid = (s: string) => /^[a-zA-Z_][a-zA-Z0-9_]{0,62}$/.test(s)
  if (!valid(name) || !actions(driver).includes(action)) return ''
  const grant = action === 'Grant' || action === 'Assign role'
  const table = action === 'Grant' || action === 'Revoke'
  if (driver === 'redis') {
    if (table && !['read','write'].includes(privilege)) return ''
    return redis('ACL','SETUSER',name,table ? (grant ? '+' : '-') + '@' + privilege : action === 'Enable user' ? 'on' : 'off')
  }
  const quote = (s: string) => driver === 'mysql' ? '`' + s + '`' : '"' + s + '"'
  const mysql = driver === 'mysql'
  if (mysql && !/^[a-zA-Z0-9_.:%-]{1,255}$/.test(host)) return ''
  const user = mysql ? "'" + name + "'@'" + host + "'" : quote(name)
  const role = mysql ? "'" + name + "'@'%'" : quote(name)
  const lock = action === 'Lock user'
  switch (action) {
    case 'Create user':
      if (mysql) return 'CREATE USER ' + user + ' ACCOUNT LOCK'
      if (driver === 'oracle') return 'CREATE USER ' + user + ' NO AUTHENTICATION'
      return 'CREATE USER ' + user + (driver === 'sqlserver' ? ' WITHOUT LOGIN' : ' NOLOGIN')
    case 'Create role': return 'CREATE ROLE ' + role
    case 'Lock user': case 'Unlock user':
      return driver === 'postgres' ? 'ALTER ROLE ' + user + (lock ? ' NOLOGIN' : ' LOGIN') : 'ALTER USER ' + user + (lock ? ' ACCOUNT LOCK' : ' ACCOUNT UNLOCK')
    case 'Rename role': case 'Rename user':
      if (!valid(target)) return ''
      if (mysql) return "RENAME USER " + role + " TO '" + target + "'@'%'"
      if (driver === 'sqlserver') return (action === 'Rename role' ? 'ALTER ROLE ' : 'ALTER USER ') + user + ' WITH NAME = ' + quote(target)
      return 'ALTER ROLE ' + user + ' RENAME TO ' + quote(target)
    case 'Assign role': case 'Remove role':
      if (!valid(target)) return ''
      if (driver === 'sqlserver') return 'ALTER ROLE ' + quote(target) + (grant ? ' ADD' : ' DROP') + ' MEMBER ' + user
      return (grant ? 'GRANT ' : 'REVOKE ') + (mysql ? "'" + target + "'@'%'" : quote(target)) + (grant ? ' TO ' : ' FROM ') + user
    default: {
      const parts = target.split('.')
      if (!table || parts.length > 2 || !parts.every(valid) || !['SELECT','INSERT','UPDATE','DELETE'].includes(privilege)) return ''
      return (grant ? 'GRANT ' : 'REVOKE ') + privilege + ' ON ' + parts.map(quote).join('.') + (grant ? ' TO ' : ' FROM ') + user
    }
  }
}
