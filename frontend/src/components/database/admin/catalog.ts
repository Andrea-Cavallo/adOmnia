import type { DbDriver } from '../dbShared'

export const redis = (command: string, ...args: string[]) => JSON.stringify({ command, args })
export const reports: Partial<Record<DbDriver, Record<string, string>>> = {
  postgres: {
    Sessions: "SELECT pid, usename, datname, state, wait_event, query_start, query FROM pg_stat_activity WHERE backend_type='client backend' AND pid <> pg_backend_pid() ORDER BY query_start DESC",
    Locks: 'SELECT pid, locktype, relation, mode, granted, pg_blocking_pids(pid) AS blockers FROM pg_locks ORDER BY granted',
    'Slow queries': 'SELECT calls, mean_exec_time, total_exec_time, query FROM pg_stat_statements ORDER BY mean_exec_time DESC LIMIT 100',
    Indexes: 'SELECT * FROM pg_stat_user_indexes ORDER BY idx_scan DESC',
    Server: 'SELECT * FROM pg_stat_database',
    Users: 'SELECT rolname, rolcanlogin, rolsuper, rolcreatedb, rolvaliduntil FROM pg_roles WHERE rolcanlogin',
    Roles: 'SELECT rolname, rolcanlogin, rolinherit FROM pg_roles',
    Privileges: 'SELECT * FROM information_schema.role_table_grants',
  },
  mysql: {
    Sessions: 'SELECT id, user, host, db, command, time, state, info FROM information_schema.processlist WHERE id <> CONNECTION_ID() ORDER BY time DESC',
    Locks: 'SELECT * FROM performance_schema.data_locks',
    'Slow queries': 'SELECT digest_text, count_star, avg_timer_wait / 1000000000 AS avg_ms FROM performance_schema.events_statements_summary_by_digest ORDER BY avg_timer_wait DESC LIMIT 100',
    Indexes: 'SELECT * FROM performance_schema.table_io_waits_summary_by_index_usage',
    Server: 'SHOW GLOBAL STATUS',
    Users: 'SELECT User, Host, account_locked FROM mysql.user',
    Roles: 'SELECT * FROM mysql.role_edges',
    Privileges: 'SELECT * FROM information_schema.table_privileges',
  },
  sqlserver: {
    Sessions: 'SELECT s.session_id, s.login_name, s.status, r.command, r.blocking_session_id, t.text FROM sys.dm_exec_sessions s LEFT JOIN sys.dm_exec_requests r ON s.session_id=r.session_id OUTER APPLY sys.dm_exec_sql_text(r.sql_handle) t WHERE s.is_user_process=1 AND s.session_id<>@@SPID',
    Locks: 'SELECT * FROM sys.dm_tran_locks',
    'Slow queries': 'SELECT TOP 100 q.total_elapsed_time/q.execution_count AS avg_us, q.execution_count, t.text FROM sys.dm_exec_query_stats q CROSS APPLY sys.dm_exec_sql_text(q.sql_handle) t ORDER BY avg_us DESC',
    Indexes: 'SELECT * FROM sys.dm_db_index_usage_stats WHERE database_id=DB_ID()',
    Server: 'SELECT * FROM sys.dm_os_sys_info',
    Users: "SELECT name, type_desc FROM sys.database_principals WHERE type <> 'R'",
    Roles: "SELECT name FROM sys.database_principals WHERE type='R'",
    Privileges: 'SELECT USER_NAME(grantee_principal_id) AS principal, permission_name, state_desc, OBJECT_NAME(major_id) AS object_name FROM sys.database_permissions',
  },
  oracle: {
    Sessions: "SELECT s.sid, s.serial#, s.username, s.status, s.sql_id, s.blocking_session, q.sql_text FROM v$session s LEFT JOIN v$sql q ON s.sql_id=q.sql_id AND s.sql_child_number=q.child_number WHERE s.type='USER' AND s.sid <> SYS_CONTEXT('USERENV','SID')",
    Locks: 'SELECT * FROM v$lock',
    'Slow queries': 'SELECT sql_id, sql_text, elapsed_time/executions AS avg_us FROM v$sql WHERE executions>0 ORDER BY avg_us DESC FETCH FIRST 100 ROWS ONLY',
    Indexes: 'SELECT index_name, table_name, num_rows, leaf_blocks, last_analyzed FROM user_indexes',
    Server: 'SELECT name, value FROM v$sysstat',
    Users: 'SELECT username, account_status FROM dba_users',
    Roles: 'SELECT role FROM dba_roles',
    Privileges: 'SELECT * FROM all_tab_privs',
  },
  redis: {
    Sessions: redis('CLIENT','LIST'), 'Slow queries': redis('SLOWLOG','GET','100'),
    Server: redis('INFO','server'), Commands: redis('INFO','commandstats'), Users: redis('ACL','USERS'),
  },
  sqlite: {
    Files: 'PRAGMA database_list', Locks: 'PRAGMA locking_mode',
    Indexes: "SELECT name, tbl_name, sql FROM sqlite_master WHERE type='index'",
    Statistics: 'SELECT * FROM sqlite_stat1', Pages: 'PRAGMA page_count',
  },
  duckdb: {
    Tables: 'SELECT * FROM duckdb_tables()',
    Views: 'SELECT * FROM duckdb_views()',
    Indexes: 'SELECT * FROM duckdb_indexes()',
    Schemas: 'SELECT * FROM duckdb_schemas()',
    Settings: 'SELECT * FROM duckdb_settings()',
    Functions: 'SELECT * FROM duckdb_functions()',
    Memory: "SELECT * FROM duckdb_memory()",
  },
}

export function sessionCommand(driver: DbDriver, row: Record<string, unknown>, cancel: boolean) {
  const values = Object.fromEntries(Object.entries(row).map(([k,v]) => [k.toLowerCase(), String(v)]))
  const id = values.pid ?? values.session_id ?? values.sid ?? values.id
  if (!/^[1-9]\d*$/.test(id ?? '')) return ''
  switch (driver) {
    case 'postgres': return 'SELECT pg_' + (cancel ? 'cancel' : 'terminate') + '_backend(' + id + ')'
    case 'mysql': return 'KILL ' + (cancel ? 'QUERY ' : 'CONNECTION ') + id
    case 'sqlserver': return cancel ? '' : 'KILL ' + id
    case 'redis': return cancel ? '' : redis('CLIENT','KILL','ID',id)
    case 'oracle': {
      const serial = values['serial#']
      if (!/^\d+$/.test(serial ?? '')) return ''
      if (cancel) return /^[a-z0-9]{13}$/i.test(values.sql_id ?? '') ? "ALTER SYSTEM CANCEL SQL '" + id + ',' + serial + ',' + values.sql_id + "'" : ''
      return "ALTER SYSTEM KILL SESSION '" + id + ',' + serial + "' IMMEDIATE"
    }
    default: return ''
  }
}
