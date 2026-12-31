import { useState, type ReactNode } from 'react'
import { FolderOpen, X } from 'lucide-react'
import { pickFile, pickFolder } from '@/lib/fileDialogs'
import { isVaultRef } from '@/lib/vaultRefs'
import { cn } from '@/lib/utils'
import type { DbConnection, DbSshTunnel } from './dbShared'

interface Props {
  active: DbConnection
  /** Safe Mode as it applies now (explicit value or the Production default). */
  safeMode: boolean
  production: boolean
  onUpdate: (patch: Partial<DbConnection>) => void
}

/** Permissions, TLS files and SSH tunnel of one connection. The backend enforces all of them. */
export function ConnectionSecurity({ active, safeMode, production, onUpdate }: Props) {
  const ssh = active.ssh ?? {}
  const setSsh = (patch: Partial<DbSshTunnel>) => onUpdate({ ssh: { ...ssh, ...patch } })
  const local = active.driver === 'sqlite' || active.driver === 'duckdb'
  return (
    <>
      <label className="dbc-check" title="The backend refuses every statement that changes data or structure">
        <input type="checkbox" checked={!!active.readOnly} onChange={(e) => onUpdate({ readOnly: e.target.checked })} />Read-only (block every write)
      </label>
      <label className="dbc-check" title="Every write asks for confirmation, from the console, scripts and AI suggestions">
        <input type="checkbox" checked={safeMode} onChange={(e) => onUpdate({ safeMode: e.target.checked })} />
        Safe Mode{active.safeMode === undefined && production ? ' (on for Production)' : ''}
      </label>

      <Section title="Agent access (MCP)">
        <Field label="Project root">
          <div className="flex gap-1">
            <input
              aria-label="Project root for agent access"
              className={cn('dbc-input', 'min-w-0 flex-1 font-mono text-[11px]')}
              value={active.projectRoot ?? ''}
              onChange={(e) => onUpdate({ projectRoot: e.target.value || undefined })}
              placeholder="empty = personal, not shared with agents"
            />
            <button
              type="button"
              className="dbc-btn"
              aria-label="Browse project root"
              onClick={() => void pickFolder('Project root shared with the agent').then((path) => { if (path) onUpdate({ projectRoot: path }) }).catch(() => undefined)}
            >
              <FolderOpen size={13} />
            </button>
            {active.projectRoot && (
              <button
                type="button"
                className="dbc-btn"
                aria-label="Clear project root"
                onClick={() => onUpdate({ projectRoot: undefined })}
              >
                <X size={13} />
              </button>
            )}
          </div>
        </Field>
        <p className="dbc-note">
          {active.projectRoot
            ? 'Shared with the MCP agent only when a Code Studio session has this project root. Read-only queries via ide_database_* tools.'
            : 'Personal connection: not visible to MCP agents. Set a project root to share it read-only with the agent of that project.'}
        </p>
      </Section>

      {!local && (
        <Section title="TLS certificates">
          <FileField label="CA file" value={active.tlsCaFile} onChange={(tlsCaFile) => onUpdate({ tlsCaFile })} />
          {active.driver !== 'sqlserver' && <>
            <FileField label="Client cert" value={active.tlsCertFile} onChange={(tlsCertFile) => onUpdate({ tlsCertFile })} />
            <FileField label="Client key" value={active.tlsKeyFile} onChange={(tlsKeyFile) => onUpdate({ tlsKeyFile })} />
          </>}
          <p className="dbc-note">{active.driver === 'oracle'
            ? 'Oracle uses a wallet: add WALLET=<folder> in Options.'
            : active.driver === 'sqlserver' ? 'The CA verifies the server; SQL Server has no client certificates.' : 'PEM files. The CA verifies the server, the certificate and key authenticate adOmnia (mutual TLS).'}</p>
        </Section>
      )}

      {!local && (
        <Section title="SSH tunnel">
          <label className="dbc-check"><input type="checkbox" checked={!!ssh.enabled} onChange={(e) => setSsh({ enabled: e.target.checked })} />Connect through SSH</label>
          {ssh.enabled && <>
            <Field label="SSH host"><input className="dbc-input" value={ssh.host ?? ''} onChange={(e) => setSsh({ host: e.target.value })} placeholder="bastion or ~/.ssh/config alias" /></Field>
            <Field label="SSH port"><input className="dbc-input" type="number" value={ssh.port ?? ''} onChange={(e) => setSsh({ port: Number(e.target.value) || undefined })} placeholder="22" /></Field>
            <Field label="SSH user"><input className="dbc-input" value={ssh.user ?? ''} onChange={(e) => setSsh({ user: e.target.value })} placeholder="from ~/.ssh/config" /></Field>
            <SecretField label="SSH password" value={ssh.password} onCommit={(password) => setSsh({ password })} />
            <FileField label="Private key" value={ssh.keyFile} onChange={(keyFile) => setSsh({ keyFile })} placeholder="~/.ssh/id_ed25519" />
            <SecretField label="Passphrase" value={ssh.passphrase} onCommit={(passphrase) => setSsh({ passphrase })} />
            <Field label="Host key"><input className={cn('dbc-input', 'font-mono text-[11px]')} value={ssh.hostKey ?? ''} onChange={(e) => setSsh({ hostKey: e.target.value.trim() })} placeholder="SHA256:… if not in known_hosts" /></Field>
            <p className="dbc-note">The server key must be in ~/.ssh/known_hosts or match Host key. Password and passphrase are encrypted like the database password.</p>
          </>}
        </Section>
      )}
    </>
  )
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return <div className="dbc-subsection"><div className="dbc-label">{title}</div>{children}</div>
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return <div className="dbc-field"><span>{label}</span>{children}</div>
}

function FileField({ label, value, onChange, placeholder }: { label: string; value?: string; onChange: (path: string) => void; placeholder?: string }) {
  return (
    <Field label={label}>
      <div className="flex gap-1">
        <input aria-label={label} className={cn('dbc-input', 'min-w-0 flex-1 font-mono text-[11px]')} value={value ?? ''} onChange={(e) => onChange(e.target.value)} placeholder={placeholder ?? 'path to .pem'} />
        <button type="button" className="dbc-btn" aria-label={`Browse ${label}`} onClick={() => void pickFile(label, 'Key or certificate', '*.pem;*.crt;*.cer;*.key;*').then((path) => { if (path) onChange(path) }).catch(() => undefined)}><FolderOpen size={13} /></button>
      </div>
    </Field>
  )
}

/** Typed secrets are committed on blur, so they are sealed once and not per keystroke. */
function SecretField({ label, value, onCommit }: { label: string; value?: string; onCommit: (secret: string) => void }) {
  const [draft, setDraft] = useState('')
  const saved = isVaultRef(value ?? '')
  return (
    <Field label={label}>
      <div className="flex gap-1">
        <input type="password" aria-label={label} className="dbc-input min-w-0 flex-1" value={draft} placeholder={saved ? '•••••••• saved' : ''}
          onChange={(e) => setDraft(e.target.value)} onBlur={() => { if (draft) { onCommit(draft); setDraft('') } }} />
        {saved && <button type="button" className="dbc-link" data-tone="danger" onClick={() => onCommit('')}>Remove</button>}
      </div>
    </Field>
  )
}
