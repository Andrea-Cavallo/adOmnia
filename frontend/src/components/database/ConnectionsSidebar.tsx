import { useEffect, useRef, useState, type MouseEvent, type ReactNode } from 'react'
import { useSessionViewState } from '@/lib/sessionViewState'
import { EnvironmentBadge, environmentStyle } from '../environment/EnvironmentBadge'
import { environments, environmentOf, safeModeOf, type DbPreference } from './dbNavigation'
import { ConnectionSecurity } from './ConnectionSecurity'
import { Star, ChevronDown, ChevronsLeft, ChevronsRight, Database, Eye, EyeOff, FolderOpen, Archive, MoreVertical, Pencil, Search, Shield, Trash2, Wand2 } from 'lucide-react'
import { cn } from '@/lib/utils'
import { ContextMenu } from '../ui/ContextMenu'
import { pickFile } from '@/lib/fileDialogs'
import './connectionsSidebar.css'
import {
  DRIVER_META, DbDriverIcon, SELECTABLE_DRIVERS,
  type DbConnection, type DbDriver, type SelectableDbDriver,
} from './dbShared'
import { databaseCredentialState } from './dbSecrets'
import { isVaultRef } from '@/lib/vaultRefs'

interface ConnectionsSidebarProps {
  preferences: Record<string, DbPreference>
  onPreference: (id: string, patch: DbPreference) => void
  width: number
  collapsed: boolean
  onToggleCollapsed: () => void
  connections: DbConnection[]
  active: DbConnection
  running: boolean
  onSelect: (id: string) => void
  onDelete: (id: string) => void
  onRename: (id: string, name: string) => void
  onUpdate: (patch: Partial<DbConnection>) => void
  onSetDriver: (driver: SelectableDbDriver) => void
  onTest: () => void
  onConnect: () => void
  onDisconnect: () => void
  statuses: Record<string, { state: string; latencyMs: number; error?: string }>
  onVault: (passphrase: string) => Promise<void>
  onCreateLocalSQLite: () => void
  onBackupSQLite?: () => void
}

// ── labeled field (label on the left, input on the right) ───────────────────
function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="dbc-field">
      <span>{label}</span>
      {children}
    </div>
  )
}

const inputCls = 'dbc-input'

const REDIS_COMPATIBILITY = 'Also compatible with Valkey and KiviDB.'
const DATABASE_LABEL: Partial<Record<DbDriver, string>> = { redis: 'DB index', oracle: 'Service name', cassandra: 'Keyspace' }

export function ConnectionsSidebar(props: ConnectionsSidebarProps) {
  const { width, collapsed, onToggleCollapsed, connections, active, running, onSelect, onDelete, onUpdate, onSetDriver, onTest, onVault, onCreateLocalSQLite, onConnect, onDisconnect, statuses } = props
  const [passwordDraft, setPasswordDraft] = useState('')
  const [dsnDraft, setDsnDraft] = useState('')
  const [editingPassword, setEditingPassword] = useState(false)
  const [editingDsn, setEditingDsn] = useState(false)
  const secretSaveTimer = useRef<{ connectionId: string; handle: ReturnType<typeof setTimeout> } | null>(null)
  const cancelSecretSave = () => { if (secretSaveTimer.current) clearTimeout(secretSaveTimer.current.handle); secretSaveTimer.current = null }
  const scheduleSecretSave = (patch: Partial<DbConnection>) => {
    cancelSecretSave()
    secretSaveTimer.current = { connectionId: active.id, handle: setTimeout(() => { secretSaveTimer.current = null; onUpdate(patch) }, 250) }
  }
  // Switching connection drops a pending (debounced) secret save of the previous one.
  useEffect(() => {
    const connectionId = active.id
    return () => { if (secretSaveTimer.current?.connectionId === connectionId) { clearTimeout(secretSaveTimer.current.handle); secretSaveTimer.current = null } }
  }, [active.id])
  const [draftsFor, setDraftsFor] = useState(active.id)
  if (draftsFor !== active.id) {
    setDraftsFor(active.id)
    setPasswordDraft(''); setDsnDraft(''); setEditingPassword(false); setEditingDsn(false)
  }
  const status = statuses[active.id]
  const [search, setSearch] = useSessionViewState('database.connectionSearch', '')
  // Settings stay folded: the sidebar shows connections and engines first, details on demand.
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [showPassword, setShowPassword] = useState(false)
  const [vaultPassphrase, setVaultPassphrase] = useState('')
  const [menu, setMenu] = useState<{ id: string; x: number; y: number } | null>(null)
  const [renameId, setRenameId] = useState('')
  const [renameDraft, setRenameDraft] = useState('')
  const beginRename = (id: string, name: string) => { setRenameDraft(name); setRenameId(id) }
  const finishRename = () => { if (renameDraft.trim() && renameId) props.onRename(renameId, renameDraft.trim()); setRenameId('') }
  const credentialState = databaseCredentialState(active)

  const openMenu = (event: MouseEvent, id: string) => { event.preventDefault(); event.stopPropagation(); setMenu({ id, x: event.clientX, y: event.clientY }) }
  const target = menu && connections.find((c) => c.id === menu.id)
  const pinned = !!target && !!props.preferences[target.id]?.favorite
  const deleteBlocked = running ? 'Wait for the running query to finish' : connections.length <= 1 ? 'The last connection cannot be deleted' : undefined
  const runMenu = (id: string) => {
    if (!target) return
    if (id === 'pin') props.onPreference(target.id, { favorite: !pinned })
    else if (id === 'delete') onDelete(target.id)
    else {
      if (collapsed) onToggleCollapsed() // the name is edited in the full list
      setSearch('')
      beginRename(target.id, target.name)
    }
  }
  // A portal: inside the scrolling list the menu was cut off and its backdrop blocked the scrollbar.
  const connectionMenu = menu && target && (
    <ContextMenu x={menu.x} y={menu.y} onClose={() => setMenu(null)} onSelect={(id) => { setMenu(null); runMenu(id) }} items={[
      { id: 'pin', label: pinned ? 'Unpin' : 'Pin favorite', icon: Star },
      { id: 'rename', label: 'Rename', icon: Pencil, shortcut: 'F2' },
      { id: 'delete', label: 'Delete connection', icon: Trash2, danger: true, separatorBefore: true, disabled: !!deleteBlocked, disabledReason: deleteBlocked },
    ]} />
  )

  const filtered = connections.filter((c) =>
    !search.trim() ||
    c.name.toLowerCase().includes(search.toLowerCase()) ||
    DRIVER_META[c.driver]?.label.toLowerCase().includes(search.toLowerCase())
  ).sort((a, b) => Number(!!props.preferences[b.id]?.favorite) - Number(!!props.preferences[a.id]?.favorite))

  const collapseButton = (
    <button type="button" className="dbc-icon-btn" onClick={onToggleCollapsed} aria-label={collapsed ? 'Show connections' : 'Hide connections'} title={collapsed ? 'Show connections' : 'Hide connections'}>
      {collapsed ? <ChevronsRight size={14} /> : <ChevronsLeft size={14} />}
    </button>
  )

  if (collapsed) {
    return (
      <aside className="dbc" data-collapsed="true" aria-label="Connections (collapsed)">
        <div className="pt-3">{collapseButton}</div>
        <div className="dbc-rail">
          {[...connections].sort((a, b) => Number(!!props.preferences[b.id]?.favorite) - Number(!!props.preferences[a.id]?.favorite)).map(c => <button key={c.id} type="button" className="db-rail-engine environment-context" style={environmentStyle(environmentOf(c, props.preferences[c.id]))} disabled={running}
            title={c.name + ' · ' + environmentOf(c, props.preferences[c.id])} aria-label={c.name} aria-pressed={active.id === c.id} onClick={() => onSelect(c.id)} onContextMenu={(event) => openMenu(event, c.id)}>
            <DbDriverIcon driver={c.driver} size={17} />
            <span className="dbc-dot" data-state={statuses[c.id]?.state ?? 'disconnected'} />
          </button>)}
        </div>
        {connectionMenu}
      </aside>
    )
  }

  return (
    <aside className="dbc" style={{ width }}>
      <div className="dbc-head">
        <h2 className="dbc-title">Connections</h2>
        <div className="flex items-center gap-1">
          {collapseButton}
        </div>
      </div>

      <div className="dbc-search">
        <Search size={13} />
        <input value={search} onChange={(e) => setSearch(e.target.value)} placeholder="Search connections" className="dbc-input" />
      </div>

      <div className="dbc-list">
        {filtered.map((conn) => {
          const isActive = conn.id === active.id
          const meta = DRIVER_META[conn.driver]
          const state = statuses[conn.id]?.state ?? 'disconnected'
          const sub = (conn.driver === 'sqlite' || conn.driver === 'duckdb') ? `${meta.short} · local` : `${meta.short} · ${conn.host || '—'}`
          return (
            <div key={conn.id} className="dbc-item" data-active={isActive} data-a11y-click-exempt onContextMenu={(event) => openMenu(event, conn.id)} onKeyDown={(event) => { if (event.key === 'F2' && !renameId) { event.preventDefault(); beginRename(conn.id, conn.name) } if (event.key === 'Escape') setMenu(null) }}>
              {renameId === conn.id ? <input className="dbc-input m-2" aria-label={`Rename connection ${conn.name}`} ref={(element) => { if (element && document.activeElement !== element) { element.focus(); element.select() } }} value={renameDraft} onChange={(event) => setRenameDraft(event.target.value)} onBlur={finishRename} onKeyDown={(event) => { if (event.key === 'Enter') { event.preventDefault(); finishRename() } if (event.key === 'Escape') { event.stopPropagation(); setRenameId('') } }} /> : <button type="button" aria-pressed={isActive} onClick={() => onSelect(conn.id)} onDoubleClick={() => beginRename(conn.id, conn.name)} className="dbc-item-main">
                <DbDriverIcon driver={conn.driver} size={16} />
                <span className="min-w-0 flex-1">
                  <span className="dbc-item-name">{props.preferences[conn.id]?.favorite && <Star className="mr-1 inline text-warning" size={11} fill="currentColor" />}{conn.name}</span>
                  <span className="dbc-item-sub"><EnvironmentBadge name={environmentOf(conn, props.preferences[conn.id])} /></span>
                  <span className="dbc-item-sub">{sub}{state === 'connected' ? ` · ${statuses[conn.id].latencyMs} ms` : ''}</span>
                </span>
                <span className="dbc-dot" data-state={state} title={state} />
              </button>}
              <button
                aria-label={`Connection actions for ${conn.name}`}
                aria-haspopup="menu"
                aria-expanded={menu?.id === conn.id}
                onClick={(event) => { event.stopPropagation(); const box = event.currentTarget.getBoundingClientRect(); setMenu({ id: conn.id, x: box.left, y: box.bottom + 2 }) }}
                className="dbc-icon-btn dbc-item-more"
              >
                <MoreVertical size={13} />
              </button>
            </div>
          )
        })}
      </div>

      <div className="dbc-form">
        <div className="dbc-label">Database type <span className="dbc-label-value">{DRIVER_META[active.driver].label}</span></div>
        <div className="dbc-drivers" role="group" aria-label="Database type">
          {SELECTABLE_DRIVERS.map((driver: SelectableDbDriver) => (
            <button key={driver} type="button" aria-pressed={active.driver === driver} aria-label={DRIVER_META[driver].label} title={driver === 'redis' ? `Redis — ${REDIS_COMPATIBILITY}` : DRIVER_META[driver].label}
              onClick={() => { onSetDriver(driver); setSettingsOpen(true) }} className="dbc-driver">
              <DbDriverIcon driver={driver} size={22} />
            </button>
          ))}
        </div>

        {active.driver === 'redis' && <p className="dbc-note">{REDIS_COMPATIBILITY}</p>}

        <div className="dbc-actions">
          <button type="button" data-primary="true" disabled={running} onClick={status?.state === 'connected' ? onDisconnect : onConnect} className="dbc-btn">{running ? 'Working…' : status?.state === 'connected' ? 'Disconnect' : 'Connect'}</button>
          <button type="button" onClick={onTest} disabled={running} className="dbc-btn"><Wand2 size={13} /> Test</button>
          <p className="dbc-state" data-state={status?.state ?? 'disconnected'} title={status?.error}>{status?.state ?? 'disconnected'}{status?.state === 'connected' ? ` · ${status.latencyMs} ms` : ''}</p>
        </div>

        <button type="button" className="dbc-section" aria-expanded={settingsOpen} aria-controls="dbc-settings" onClick={() => setSettingsOpen((open) => !open)}>
          <ChevronDown size={14} className="dbc-section-chevron" />
          <span className="dbc-section-title">Connection settings</span>
          <span className="dbc-section-summary">{(active.driver === 'sqlite' || active.driver === 'duckdb') ? (active.sqlitePath || 'no file') : `${active.host || '—'}${active.port ? ':' + active.port : ''}${active.database ? ' / ' + active.database : ''}`}</span>
        </button>
        {settingsOpen && <div id="dbc-settings" className="dbc-settings">
        <Field label="Environment">
          <EnvironmentBadge name={environmentOf(active, props.preferences[active.id])} />
          <select className={inputCls} value={active.environment || props.preferences[active.id]?.environment || 'Automatic'} onChange={event => onUpdate({ environment: event.target.value === 'Automatic' ? '' : event.target.value })}>
            {environments.map(env => <option value={env} key={env}>{env === 'Automatic' ? 'Automatic · ' + environmentOf({ ...active, environment: '' }) : env}</option>)}
          </select>
        </Field>
        <Field label="Name">
          <input value={active.name} onChange={(e) => onUpdate({ name: e.target.value })} className={inputCls} placeholder="Connection name" />
        </Field>
        {active.driver === 'sqlite' || active.driver === 'duckdb' ? (
          <>
            <Field label="File path">
              <input value={active.sqlitePath} onChange={(e) => onUpdate({ sqlitePath: e.target.value })} className={cn(inputCls, 'font-mono text-[11px]')} placeholder={active.driver === 'duckdb' ? 'C:\\data\\analytics.duckdb' : 'C:\\data\\app.db'} />
            </Field>
            <div className="dbc-indent mb-2 flex flex-wrap gap-1.5">
              <button type="button" disabled={running} className="dbc-btn" onClick={() => void pickFile(active.driver === 'duckdb' ? 'Open DuckDB database' : 'Open SQLite database', active.driver === 'duckdb' ? 'DuckDB database' : 'SQLite database', active.driver === 'duckdb' ? '*.duckdb;*.db;*.ddb' : '*.db;*.sqlite;*.sqlite3').then((path) => { if (path) onUpdate({ sqlitePath: path }) }).catch(() => undefined)}>
                <FolderOpen size={13} /> Browse
              </button>
              <button type="button" onClick={onCreateLocalSQLite} disabled={running} className="dbc-btn" title={active.driver === 'duckdb' ? 'Creates the typed .duckdb/.db/.ddb path, or a new file in adOmnia\'s folder when the path is empty' : 'Creates the typed .db/.sqlite/.sqlite3 path, or a new file in adOmnia\'s folder when the path is empty'}>
                <Database size={13} /> Create
              </button>
              {props.onBackupSQLite && (
                <button type="button" onClick={props.onBackupSQLite} disabled={running || !active.sqlitePath.trim()} className="dbc-btn" title="Consistent copy next to the file, safe while the database is in use">
                  <Archive size={13} /> Backup
                </button>
              )}
            </div>
          </>
        ) : (
          <>
            <Field label="Host">
              <input value={active.host} onChange={(e) => onUpdate({ host: e.target.value })} className={inputCls} placeholder={active.driver === 'cassandra' ? 'node1,node2,node3' : '127.0.0.1'} title={active.driver === 'cassandra' ? 'Contact points, comma-separated: the driver discovers the other nodes' : undefined} />
            </Field>
            <Field label="Port">
              <input type="number" value={active.port} onChange={(e) => onUpdate({ port: Number(e.target.value) })} className={inputCls} />
            </Field>
            <Field label={DATABASE_LABEL[active.driver] ?? 'Database'}>
              <input value={active.database} onChange={(e) => onUpdate({ database: e.target.value })} className={inputCls} placeholder={active.driver === 'redis' ? '0' : active.driver === 'oracle' ? 'FREEPDB1' : 'adomnia'} />
            </Field>
            {(active.driver === 'oracle' || active.driver === 'cassandra' || active.driver === 'sqlserver') && (
              <Field label="TLS">
                <select aria-label="TLS mode" value={active.sslMode || 'disable'} onChange={(e) => onUpdate({ sslMode: e.target.value })} className={inputCls}>
                  <option value="disable">Off</option>
                  <option value="require">On, trust any certificate (dev)</option>
                  <option value="verify-full">On, verify certificate</option>
                </select>
              </Field>
            )}
            {(active.driver === 'oracle' || active.driver === 'cassandra') && (
              <Field label="Options">
                <input value={active.options ?? ''} onChange={(e) => onUpdate({ options: e.target.value })} className={cn(inputCls, 'font-mono text-[11px]')}
                  placeholder={active.driver === 'oracle' ? 'sid=ORCL' : 'datacenter=dc1&consistency=LOCAL_QUORUM'}
                  title={active.driver === 'oracle' ? 'sid=… connects to a SID instead of the service name; other go-ora options (TIMEOUT, WALLET…) pass through' : 'datacenter keeps requests in the local datacenter; consistency is the default level (CONSISTENCY in the console overrides it)'} />
              </Field>
            )}
            {active.driver === 'redis' && (
              <label className="dbc-check dbc-indent mb-2">
                <input type="checkbox" checked={active.sslMode !== 'disable' && !!active.sslMode} onChange={(e) => onUpdate({ sslMode: e.target.checked ? 'require' : 'disable' })} />
                TLS (verify server certificate)
              </label>
            )}
            {active.driver === 'mongodb' && (
              <>
                <Field label="Collection">
                  <input value={active.collection ?? ''} onChange={(e) => onUpdate({ collection: e.target.value })} className={inputCls} placeholder="users" />
                </Field>
                <Field label="Options">
                  <input value={active.options ?? ''} onChange={(e) => onUpdate({ options: e.target.value })} className={cn(inputCls, 'font-mono text-[11px]')} placeholder="authSource=admin&tls=true" title="URI options, e.g. authSource, authMechanism, tls, replicaSet, directConnection" />
                </Field>
                <label className="dbc-check dbc-indent mb-2">
                  <input type="checkbox" checked={!!active.srv} onChange={(e) => onUpdate({ srv: e.target.checked })} />
                  SRV record (mongodb+srv, e.g. Atlas)
                </label>
              </>
            )}
            <Field label="User">
              <input value={active.user} onChange={(e) => onUpdate({ user: e.target.value })} className={inputCls} />
            </Field>
            <Field label="Password">
              <div className="relative">
                <input
                  type={showPassword ? 'text' : 'password'}
                  aria-label="Database password"
                  value={passwordDraft}
                  placeholder={isVaultRef(active.password) ? '•••••••• saved' : active.driver === 'elasticsearch' ? 'Password, or API key with no user' : active.driver === 'sqlserver' ? 'Empty user = Windows authentication' : 'Password'}
                  onChange={(e) => { setPasswordDraft(e.target.value); setEditingPassword(true); if (e.target.value) scheduleSecretSave({ password: e.target.value }) }}
                  onBlur={() => { cancelSecretSave(); if (editingPassword && passwordDraft) { onUpdate({ password: passwordDraft }); setPasswordDraft(''); setEditingPassword(false) } }}
                  className={cn(inputCls, 'pr-8')}
                />
                <button type="button" onClick={() => setShowPassword((v) => !v)} className="absolute right-2 top-1/2 -translate-y-1/2 text-text-4 hover:text-text-2" aria-label={showPassword ? 'Hide password' : 'Show password'}>
                  {showPassword ? <EyeOff size={13} /> : <Eye size={13} />}
                </button>
              </div>
            </Field>
            {isVaultRef(active.password) && <div className="dbc-indent mb-2 flex gap-3"><button type="button" onClick={() => setEditingPassword(true)} className="dbc-link">Change password</button><button type="button" onClick={() => onUpdate({ password: '' })} className="dbc-link" data-tone="danger">Remove password</button></div>}
          </>
        )}
        <Field label="Raw DSN">
          <input
            aria-label="Database DSN"
            value={editingDsn ? dsnDraft : isVaultRef(active.dsn) ? '' : active.dsn}
            onChange={(e) => { setDsnDraft(e.target.value); setEditingDsn(true); if (e.target.value) scheduleSecretSave({ dsn: e.target.value }) }}
            onBlur={() => { cancelSecretSave(); if (editingDsn && dsnDraft) { onUpdate({ dsn: dsnDraft }); setDsnDraft(''); setEditingDsn(false) } }}
            className={cn(inputCls, 'font-mono text-[11px]')}
            placeholder={isVaultRef(active.dsn) ? 'Encrypted DSN saved' : active.driver === 'redis' ? 'redis://127.0.0.1:6379/0' : 'optional connection string'}
          />
        </Field>
        {isVaultRef(active.dsn) && <button type="button" onClick={() => onUpdate({ dsn: '' })} className="dbc-link dbc-indent mb-2" data-tone="danger">Remove DSN</button>}
        <Field label="Idle (min)"><input aria-label="Idle timeout minutes" type="number" min={1} max={120} value={active.idleTimeoutMinutes ?? 15} onChange={(e) => onUpdate({ idleTimeoutMinutes: Math.max(1, Math.min(120, Number(e.target.value))) })} className={inputCls} /></Field>
        <Field label="Pool size"><input aria-label="Connection pool size" type="number" min={1} max={32} value={active.maxOpenConns ?? 4} onChange={(e) => onUpdate({ maxOpenConns: Math.max(1, Math.min(32, Number(e.target.value) || 4)) })} className={inputCls} /></Field>
        <Field label="Connect (s)"><input aria-label="Connect timeout seconds" type="number" min={1} max={60} value={Math.round((active.connectTimeoutMs ?? 5000) / 1000)} onChange={(e) => onUpdate({ connectTimeoutMs: Math.max(1, Math.min(60, Number(e.target.value) || 5)) * 1000 })} className={inputCls} /></Field>
        <label className="dbc-check"><input type="checkbox" checked={!!active.autoConnect} onChange={(e) => onUpdate({ autoConnect: e.target.checked })} />Auto-connect on selection</label>
        <ConnectionSecurity active={active} safeMode={safeModeOf(active, props.preferences[active.id])} production={environmentOf(active, props.preferences[active.id]) === 'Production'} onUpdate={onUpdate} />

        {credentialState !== 'none' && (
          <div className="dbc-note" data-tone="warn">
            <p className="mb-2">Credentials save automatically with local encryption. Optional extra passphrase protection requires unlocking the Vault after restart.</p>
            <div className="flex gap-2">
              <input type="password" value={vaultPassphrase} onChange={(event) => setVaultPassphrase(event.target.value)} placeholder="Vault passphrase" className={inputCls} />
              <button type="button" onClick={() => void onVault(vaultPassphrase).then(() => setVaultPassphrase('')).catch(() => undefined)} disabled={!vaultPassphrase} className="dbc-btn"><Shield size={13} /> Protect</button>
            </div>
          </div>
        )}

        {active.driver === 'redis' && (
          <div className="dbc-note">Run JSON commands: {`{"command":"GET","args":["key"]}`}. Browse keys in the explorer; writes require confirmation. Use rediss:// for TLS.</div>
        )}
        {active.driver === 'mongodb' && (
          <div className="dbc-note" data-tone="ok">
            <b>MongoDB runner is enabled.</b> JSON operations: find, aggregate, insertOne/Many, updateOne/Many, deleteOne/Many, count, listCollections
          </div>
        )}
        {credentialState === 'vault' && <div className="dbc-note" data-tone="ok">Credentials are encrypted at rest and resolved only while this connection is used.</div>}
        {active.credentialWarning && <div className="dbc-note" data-tone="warn">{active.credentialWarning}</div>}
        {active.user && !active.password && !active.dsn && <div className="dbc-note" data-tone="warn">If this connection previously had a password, enter it once again. Older session-only credentials cannot be recovered.</div>}
        {active.driver === 'oracle' && (
          <div className="dbc-note">Pure-Go driver, no Instant Client needed. Scripts run in one transaction: end PL/SQL blocks with a <code>/</code> line; <code>:name</code> binds take console variables.</div>
        )}
        {active.driver === 'cassandra' && (
          <div className="dbc-note">CQL console: <code>CONSISTENCY QUORUM;</code> sets the level for the next statements, <code>:name</code> markers take console variables, results are paged up to the row limit.</div>
        )}
        {active.driver === 'db2' && <div className="dbc-note" data-tone="warn">This Db2 preset is retained for compatibility, but Db2 is unavailable in this portable build. Select a supported driver.</div>}
        </div>}
      </div>
      {connectionMenu}
    </aside>
  )
}
