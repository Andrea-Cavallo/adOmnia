import { useEffect, useState } from 'react'
import '@fontsource/doto/latin-800.css'
import { AlertCircle, Folder, FolderOpen, Home, ShieldAlert, Trash2 } from 'lucide-react'
import { CodeStudioAlert, CodeStudioButton, CodeStudioField, CodeStudioModal } from './CodeStudioModal'
import './codeStudioNothingDialogs.css'
import { UnsavedChangesDialog } from './CodeStudioDialogs'
import { confirm } from '@/lib/confirmDialog'
import { connectionOfSession, subscribeRemoteSSHEvents, useRemoteSSHStore } from '@/stores/codeStudioRemoteSSH'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { CodeStudioRemoteTools } from './CodeStudioRemoteTools'
import { CodeStudioRemotePrompt } from './CodeStudioRemotePrompt'
import { Profile } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/remotessh/client/models'

const STATE_LABEL: Record<string, string> = {
  connecting: 'Connecting…', authenticating: 'Authenticating…', installing: 'Installing the helper…',
  negotiating: 'Starting the helper…', ready: 'Connected', reconnecting: 'Reconnecting…', failed: 'Failed', closed: 'Closed',
}

/** Remote SSH: connect, confirm the host key, pick a remote folder, manage the connection. */
export function CodeStudioRemoteSSHDialog() {
  const store = useRemoteSSHStore()
  useEffect(() => { subscribeRemoteSSHEvents() }, [])
  if (store.unsaved) return <UnsavedChangesDialog open documents={store.unsaved.documents} onSave={() => store.settleUnsaved(true)} onDiscard={() => store.settleUnsaved(false)} onCancel={() => useRemoteSSHStore.setState({ unsaved: null })} />
  const ask = store.asks[0]
  const prompt = ask && <CodeStudioRemotePrompt key={ask.id} ask={ask} onAnswer={(answer) => void store.answerAsk(ask.id, answer)} />
  if (!store.open) return prompt ?? null
  const status = store.connectionId ? store.statuses[store.connectionId] : undefined
  const progress = store.busy && status ? STATE_LABEL[status.state] : null
  const titles = { connect: 'Connect to Host', hostkey: 'Verify the host key', browse: 'Open Remote Folder', manage: 'Remote SSH connection' }
  return (<>
    <CodeStudioModal open onClose={store.close} size="md" tall={store.step === 'browse'} className="gs-nothing-soft"
      title={titles[store.step]} subtitle={status ? <span className="gs-mono">SSH · {status.label}{status.platform?.arch ? ` · linux/${status.platform.arch}` : ''}</span> : 'Uses the OpenSSH client, keys and ~/.ssh/config already on this machine.'}
      footerStart={progress ?? (store.step === 'browse' ? 'Files stay on the server: nothing is mounted, synced or copied.' : undefined)}
      footer={<Footer />}>
      <div className={store.step === 'browse' ? 'flex min-h-0 flex-1 flex-col gap-5' : 'flex flex-col gap-5'}>
        {store.step === 'connect' && <ConnectForm />}
        {store.step === 'hostkey' && <HostKeyPrompt />}
        {store.step === 'browse' && <FolderPicker />}
        {store.step === 'manage' && <Manage />}
        {store.error && <CodeStudioAlert icon={AlertCircle}><span className="whitespace-pre-wrap break-words">{store.error}</span></CodeStudioAlert>}
      </div>
    </CodeStudioModal>
    {prompt}
  </>)
}

function Footer() {
  const store = useRemoteSSHStore()
  const cancel = store.busy
    ? <CodeStudioButton variant="ghost" onClick={store.cancel}>Cancel connection</CodeStudioButton>
    : <CodeStudioButton variant="ghost" onClick={store.close}>Close</CodeStudioButton>
  if (store.step === 'connect') return <>{cancel}<CodeStudioButton variant="primary" type="submit" form="remote-ssh-connect" loading={store.busy}>Connect</CodeStudioButton></>
  if (store.step === 'hostkey') return <>{cancel}<CodeStudioButton variant="primary" onClick={() => void store.acceptHostKey()} loading={store.busy}>Trust and connect</CodeStudioButton></>
  if (store.step === 'browse') return <>{cancel}<CodeStudioButton variant="primary" icon={FolderOpen} onClick={() => store.listing && void store.openFolder(store.listing.path)} loading={store.busy} disabled={!store.listing}>Open this folder</CodeStudioButton></>
  return cancel
}

function ConnectForm() {
  const store = useRemoteSSHStore()
  const [alias, setAlias] = useState('')
  const [host, setHost] = useState('')
  const [user, setUser] = useState('')
  const [port, setPort] = useState('')
  const [identityFile, setIdentityFile] = useState('')
  const submit = () => {
    const profile = alias ? new Profile({ alias, name: alias }) : new Profile({ host: host.trim(), user: user.trim(), port: Number(port) || 0, identityFile: identityFile.trim() })
    void store.connect(profile)
  }
  const forget = async (profile: Profile) => {
    const approved = await confirm({
      title: 'Remove this saved host?',
      message: `${profile.name}\n\nOnly the saved entry is removed. Files on the server, open connections and known_hosts are not changed.`,
      confirmLabel: 'Remove',
      variant: 'danger',
    })
    if (approved) await store.deleteProfile(profile.id)
  }
  return (
    <form id="remote-ssh-connect" className="flex flex-col gap-5" onSubmit={(event) => { event.preventDefault(); if (!store.busy) submit() }}>
      {/* Not a CodeStudioField: its <label> would send a click on the empty space to the first host. */}
      {store.profiles.length > 0 && <div className="gs-field" role="group" aria-label="Saved hosts">
        <span className="gs-label">Saved hosts</span>
        <div className="flex flex-wrap gap-2">{store.profiles.map((profile) => (
          <span key={profile.id} className="gs-chip-group inline-flex items-center gap-1">
            <CodeStudioButton small className="gs-chip" disabled={store.busy} onClick={() => void store.connect(profile)}>{profile.name}</CodeStudioButton>
            <CodeStudioButton small variant="danger-ghost" icon={Trash2} className="gs-btn-icon gs-chip-remove" disabled={store.busy} title="Remove saved host" aria-label={`Remove saved host ${profile.name}`} onClick={() => void forget(profile)} />
          </span>
        ))}</div>
      </div>}
      {store.aliases.length > 0 && <CodeStudioField label="~/.ssh/config host">
        <select value={alias} onChange={(event) => setAlias(event.target.value)} className="gs-input gs-mono">
          <option value="">— enter a host below —</option>
          {store.aliases.map((name) => <option key={name} value={name}>{name}</option>)}
        </select>
      </CodeStudioField>}
      {!alias && <>
        <div className="grid grid-cols-[1fr_8rem_6rem] gap-3">
          <CodeStudioField label="Host"><input data-autofocus value={host} onChange={(event) => setHost(event.target.value)} placeholder="raspberrypi.local" className="gs-input gs-mono" /></CodeStudioField>
          <CodeStudioField label="User"><input value={user} onChange={(event) => setUser(event.target.value)} placeholder="pi" className="gs-input gs-mono" /></CodeStudioField>
          <CodeStudioField label="Port"><input value={port} onChange={(event) => setPort(event.target.value.replace(/\D/g, ''))} placeholder="22" inputMode="numeric" className="gs-input gs-mono" /></CodeStudioField>
        </div>
        <CodeStudioField label="Identity file" hint="Optional: leave empty to use ssh-agent and your ssh config. A passphrase or password is asked when needed and never saved.">
          <input value={identityFile} onChange={(event) => setIdentityFile(event.target.value)} placeholder="~/.ssh/id_ed25519" className="gs-input gs-mono" />
        </CodeStudioField>
      </>}
    </form>
  )
}

function HostKeyPrompt() {
  const prompt = useRemoteSSHStore((state) => state.prompt)
  if (!prompt) return null
  return (
    <>
      <CodeStudioAlert tone="warning" icon={ShieldAlert}>This is the first connection to <b className="gs-mono">{prompt.label}</b>. Compare the fingerprint with the one the server administrator gives you (<span className="gs-mono">ssh-keygen -lf /etc/ssh/ssh_host_{prompt.key.algorithm.toLowerCase()}_key.pub</span> on the server).</CodeStudioAlert>
      <dl className="grid grid-cols-[7rem_1fr] gap-x-3 gap-y-1 text-[12px]">
        <dt className="text-[var(--color-text-muted)]">Host</dt><dd className="gs-mono">{prompt.key.host}</dd>
        <dt className="text-[var(--color-text-muted)]">Port</dt><dd className="gs-mono">{prompt.key.port}</dd>
        <dt className="text-[var(--color-text-muted)]">Algorithm</dt><dd className="gs-mono">{prompt.key.algorithm}</dd>
        <dt className="text-[var(--color-text-muted)]">Fingerprint</dt><dd className="gs-mono select-all break-all">{prompt.key.fingerprint}</dd>
      </dl>
      <p className="text-[12px] text-[var(--color-text-muted)]">Trusting adds exactly this key to your known_hosts. Nothing has been sent to the server yet.</p>
    </>
  )
}

function FolderPicker() {
  const store = useRemoteSSHStore()
  const [manual, setManual] = useState('')
  const listing = store.listing
  const crumbs = listing ? listing.path.split('/').filter(Boolean) : []
  const recents = store.recents.filter((recent) => store.statuses[store.connectionId ?? '']?.profileId === recent.profileId)
  return (
    <>
      <form className="flex gap-2" onSubmit={(event) => { event.preventDefault(); if (manual.trim()) void store.browse(manual.trim()) }}>
        <CodeStudioButton small icon={Home} onClick={() => void store.browse('')} aria-label="Remote home" />
        <input value={manual} onChange={(event) => setManual(event.target.value)} placeholder="/srv/app or ~/projects" className="gs-input gs-mono flex-1" />
        <CodeStudioButton small type="submit">Go</CodeStudioButton>
      </form>
      {recents.length > 0 && <div className="flex flex-wrap gap-2">{recents.map((recent) => (
        <CodeStudioButton key={recent.root} small icon={FolderOpen} className="gs-chip" onClick={() => void store.openFolder(recent.root)}>{recent.root}</CodeStudioButton>
      ))}</div>}
      {listing && <nav aria-label="Remote path" className="gs-ssh-crumbs gs-mono flex flex-wrap items-center gap-0.5 text-[12px]">
        <button type="button" className="hover:underline" onClick={() => void store.browse('/')}>/</button>
        {crumbs.map((part, index) => (
          <span key={index} className="flex items-center gap-0.5">
            <button type="button" className="hover:underline" onClick={() => void store.browse('/' + crumbs.slice(0, index + 1).join('/'))}>{part}</button>
            {index < crumbs.length - 1 && <span className="text-[var(--color-text-muted)]">/</span>}
          </span>
        ))}
      </nav>}
      <ul className="gs-ssh-list" role="listbox" aria-label="Remote folders">
        {listing?.entries.filter((entry) => entry.dir).map((entry) => (
          <li key={entry.name}>
            <button type="button" onDoubleClick={() => void store.openFolder(listing.path.replace(/\/$/, '') + '/' + entry.name)} onClick={() => void store.browse(listing.path.replace(/\/$/, '') + '/' + entry.name)}
              className={`gs-ssh-list-row ${entry.hidden ? 'is-hidden' : ''}`}>
              <Folder size={13} /> <span className="gs-mono truncate">{entry.name}</span>
            </button>
          </li>
        ))}
        {listing && listing.nextOffset > 0 && <li><button type="button" className="gs-ssh-load-more" onClick={() => void store.browse(listing.path, true)}>Load more ({listing.total - listing.entries.length} left)</button></li>}
      </ul>
    </>
  )
}

function Manage() {
  const store = useRemoteSSHStore()
  const id = store.connectionId
  const status = id ? store.statuses[id] : undefined
  const sessions = useCodeStudioStore((state) => state.sessions)
  const activeId = useCodeStudioStore((state) => state.activeSessionId)
  const folders = sessions.filter((item) => connectionOfSession(item.id) === id)
  const session = folders.find((item) => item.id === activeId) ?? folders[0]
  if (!id || !status) return <p className="text-[12px]">No connection selected.</p>
  return (
    <>
      <dl className="grid grid-cols-[7rem_1fr] gap-x-3 gap-y-1 text-[12px]">
        <dt className="text-[var(--color-text-muted)]">State</dt><dd>{STATE_LABEL[status.state] ?? status.state}{status.error ? ` — ${status.error.phase ? `${status.error.phase}: ` : ''}${status.error.message} ${status.error.action ?? ''}` : ''}</dd>
        <dt className="text-[var(--color-text-muted)]">Host key</dt><dd className="gs-mono break-all">{status.hostKey.algorithm} {status.hostKey.fingerprint}</dd>
        <dt className="text-[var(--color-text-muted)]">Helper</dt><dd className="gs-mono">{status.helper || '—'}</dd>
        <dt className="text-[var(--color-text-muted)]">Folders</dt><dd className="gs-mono">{status.roots?.join(', ') || '—'}</dd>
      </dl>
      <div className="flex flex-wrap gap-2">
        <CodeStudioButton small onClick={() => void store.reconnect(id)} loading={store.busy}>Reconnect</CodeStudioButton>
        <CodeStudioButton small onClick={() => void store.show('browse', id)} disabled={status.state !== 'ready'}>Open Remote Folder…</CodeStudioButton>
        <CodeStudioButton small onClick={() => void store.loadLogs(id)}>Refresh logs</CodeStudioButton>
        <CodeStudioButton small onClick={() => void store.saveLogs(id)}>Save logs…</CodeStudioButton>
        <CodeStudioButton small onClick={() => void confirm({
          title: 'Remove inactive helpers?',
          message: `Old helper versions on ${status.label} that no connection uses are deleted. The active connection and the current version are kept.`,
          confirmLabel: 'Remove',
        }).then((ok) => { if (ok) void store.removeInactiveHelpers(id) })}>Remove inactive helpers</CodeStudioButton>
        <CodeStudioButton small variant="danger" onClick={() => void confirm({
          title: 'Disconnect from the server?', message: 'The remote folders close and the helper stops. You are asked first about unsaved files.',
          details: [{ label: 'Host', value: status.label, mono: true }, { label: 'Remote folders', value: status.roots?.join(', ') || 'none', mono: true }],
          confirmLabel: 'Disconnect', variant: 'danger',
        }).then((ok) => { if (ok) void store.disconnect(id) })}>Disconnect</CodeStudioButton>
      </div>
      {/* Reconnect reports ready before the folders are open again on the new helper: wait for it to finish. */}
      {status.state === 'ready' && !store.busy && session && <CodeStudioRemoteTools sessionId={session.id} host={status.label} trusted={session.project.authorization === 'tooling-permitted'} />}
      {store.notice && <p className="text-[12px] text-[var(--color-text-muted)]">{store.notice}</p>}
      <CodeStudioField label="Remote logs (ssh and helper diagnostics, this connection only)">
        <pre className="gs-mono max-h-56 overflow-auto whitespace-pre-wrap rounded border border-[var(--color-border)] p-2 text-[11px]">{store.logs || 'No log lines yet.'}</pre>
      </CodeStudioField>
    </>
  )
}
