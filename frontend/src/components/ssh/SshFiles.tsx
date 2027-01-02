import { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react'
import { ArrowUp, Download, File as FileIcon, Folder, FolderPlus, FolderSync, Home, RefreshCw, RotateCw, Square, Upload, X } from 'lucide-react'
import type { File, Listing, TextFile } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/sshstudio/models'
import { Button } from '@/components/ui/button'
import { Prompt } from '@/components/ui/prompt'
import { confirm } from '@/lib/confirmDialog'
import { pickFolder } from '@/lib/fileDialogs'
import { SSH, errorText, formatBytes, joinPath, parentFolder, useSshStudio, type Transfer } from '@/lib/ssh-studio-api'
import { useUiTranslation } from '@/lib/uiI18n'
import { cn } from '@/lib/utils'
import { FIELD } from './HostForm'

const Editor = lazy(() => import('./SshEditor'))
type Ask = { title: string; value: string; done: (value: string) => Promise<unknown> }

const FOLLOW = 'adomnia.ssh.follow-terminal'

export function SshFiles({ host, online, terminal }: { host: string; online: boolean; terminal?: string }) {
  const tr = useUiTranslation()
  const [listing, setListing] = useState<Listing | null>(null)
  const [path, setPath] = useState('')
  const [picked, setPicked] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [ask, setAsk] = useState<Ask | null>(null)
  const [editing, setEditing] = useState<TextFile | null>(null)
  const [follow, setFollow] = useState(() => localStorage.getItem(FOLLOW) === '1')
  const latest = useRef(0) // a slow answer to an older folder is dropped
  const transfers = useSshStudio((state) => state.transfers).filter((transfer) => transfer.connectionId === host)
  const finished = transfers.filter((transfer) => transfer.state === 'done' && transfer.upload).length

  const open = useCallback(async (folder: string) => {
    const request = ++latest.current
    setBusy(true)
    setError('')
    try {
      const next = await SSH.ListFiles(host, folder)
      if (request !== latest.current) return
      setListing(next)
      setPath(next.path)
      setPicked([])
    } catch (reason) { if (request === latest.current) setError(errorText(reason)) }
    finally { if (request === latest.current) setBusy(false) }
  }, [host])

  const openTerminalFolder = useCallback(async () => {
    if (!terminal) return open('')
    try { await open(await SSH.TerminalFolder(host, terminal)) } catch (reason) { await open(''); setError(errorText(reason)) }
  }, [host, terminal, open])

  // Opens the folder of the terminal, or the home folder, at the first connection; reads the folder again after a reconnection or an upload.
  const current = useRef('')
  useEffect(() => { current.current = listing?.path ?? '' }, [listing])
  useEffect(() => {
    if (!online) return
    const timer = setTimeout(() => void (follow && !current.current ? openTerminalFolder() : open(current.current)), 0)
    return () => clearTimeout(timer)
  }, [online, finished, open, openTerminalFolder, follow])

  const files = listing?.files ?? []
  const change = async (work: () => Promise<unknown>) => {
    setError('')
    try { await work(); await open(current.current) } catch (reason) { setError(errorText(reason)) }
  }
  const names = (paths: string[]) => paths.map((item) => item.replace(/^.*[\\/]/, ''))
  const upload = async (sources: string[]) => {
    if (!listing || !sources.length) return
    const taken = names(sources).filter((name) => files.some((file) => file.name === name))
    if (taken.length && !await confirm({ title: tr('Replace the files on the server?'), message: taken.join('\n'), confirmLabel: tr('Replace'), variant: 'danger' })) return
    await SSH.Upload(host, sources, listing.path)
  }
  const download = () => change(async () => {
    const folder = await pickFolder(tr('Download to'))
    if (!folder) return
    if (!await confirm({ title: tr('Download to this folder?'), message: `${folder}\n\n${names(picked).join('\n')}\n\n${tr('Files with the same name are replaced.')}`, confirmLabel: tr('Download') })) return
    await SSH.Download(host, picked, folder)
  })
  const remove = async () => {
    if (await confirm({ title: tr('Delete from the server?'), message: `${picked.join('\n')}\n\n${tr('Folders are deleted with everything inside. This cannot be undone.')}`, confirmLabel: tr('Delete'), variant: 'danger' })) await change(() => SSH.Remove(host, picked))
  }
  const openFile = async (file: File) => {
    if (file.dir) return open(file.path)
    setError('')
    try { setEditing(await SSH.ReadText(host, file.path)) } catch (reason) { setError(errorText(reason)) }
  }
  const one = picked.length === 1 ? files.find((file) => file.path === picked[0]) : undefined

  if (!listing && !online) return <p className="p-4 text-xs text-text-3">{tr('Connect to see the files of the server.')}</p>
  return (
    <div className="relative flex min-h-0 flex-1 flex-col text-xs">
      <form className="flex flex-wrap items-center gap-1 border-b border-border-1 p-2" onSubmit={(event) => { event.preventDefault(); void open(path) }}>
        <Button type="button" size="icon" variant="ghost" disabled={!online} title={tr('Home folder')} aria-label={tr('Home folder')} onClick={() => void open('')}><Home size={13} /></Button>
        <Button type="button" size="icon" variant="ghost" disabled={!online || !listing} title={tr('Parent folder')} aria-label={tr('Parent folder')} onClick={() => void open(parentFolder(listing?.path ?? '/'))}><ArrowUp size={13} /></Button>
        <Button type="button" size="icon" variant="ghost" disabled={!online || !terminal} aria-pressed={follow} className={cn(follow && 'text-accent')} title={tr('Open the folder of the terminal every time')} aria-label={tr('Open the folder of the terminal every time')}
          onClick={() => { localStorage.setItem(FOLLOW, follow ? '0' : '1'); if (!follow) { current.current = ''; setListing(null) } setFollow(!follow) }}><FolderSync size={13} /></Button>
        <Button type="button" size="icon" variant="ghost" disabled={!online} title={tr('Refresh')} aria-label={tr('Refresh')} onClick={() => void open(current.current)}><RefreshCw size={13} className={busy ? 'animate-spin' : ''} /></Button>
        <input value={path} onChange={(event) => setPath(event.target.value)} aria-label={tr('Folder on the server')} spellCheck={false} className={cn(FIELD, 'min-w-40 flex-1 font-mono')} />
        <Button type="button" size="sm" variant="ghost" disabled={!online || !listing} onClick={() => void change(async () => upload((await SSH.SelectUploads()) ?? []))}><Upload size={13} className="mr-1" />{tr('Upload files')}</Button>
        <Button type="button" size="sm" variant="ghost" disabled={!online || !listing} onClick={() => void change(async () => { const folder = await pickFolder(tr('Upload folder')); if (folder) await upload([folder]) })}>{tr('Upload folder')}</Button>
        <Button type="button" size="sm" variant="ghost" disabled={!online || !picked.length} onClick={() => void download()}><Download size={13} className="mr-1" />{tr('Download')}</Button>
        <Button type="button" size="icon" variant="ghost" disabled={!online || !listing} title={tr('New folder')} aria-label={tr('New folder')} onClick={() => setAsk({ title: tr('New folder'), value: '', done: (name) => SSH.MakeFolder(host, joinPath(listing?.path ?? '/', name)) })}><FolderPlus size={13} /></Button>
        <Button type="button" size="sm" variant="ghost" disabled={!online || !one} onClick={() => one && setAsk({ title: tr('Rename'), value: one.name, done: (name) => SSH.Rename(host, one.path, joinPath(parentFolder(one.path), name)) })}>{tr('Rename')}</Button>
        <Button type="button" size="sm" variant="ghost" disabled={!online || !one} onClick={() => one && setAsk({ title: tr('Permissions (octal, like 644)'), value: one.octal, done: (mode) => /^[0-7]{3}$/.test(mode) ? SSH.SetMode(host, one.path, Number.parseInt(mode, 8)) : Promise.reject(new Error(tr('Enter three octal digits, like 644.'))) })}>{tr('Permissions')}</Button>
        <Button type="button" size="sm" variant="ghost" disabled={!online || !picked.length} onClick={() => void remove()}>{tr('Delete')}</Button>
      </form>
      {error && <p role="alert" className="border-b border-error/30 bg-error/10 px-3 py-2 text-error">{error}</p>}
      <div className="min-h-0 flex-1 overflow-auto">
        <table className="w-full">
          <thead className="sticky top-0 bg-surface-1 text-left text-[11px] text-text-3"><tr><th className="w-8" /><th className="py-1 font-medium">{tr('Name')}</th><th className="px-2 text-right font-medium">{tr('Size')}</th><th className="px-2 font-medium">{tr('Modified')}</th><th className="px-2 font-medium">{tr('Permissions')}</th></tr></thead>
          <tbody>{files.map((file) => (
            <tr key={file.path} className={picked.includes(file.path) ? 'bg-accent/10' : 'hover:bg-surface-1'}>
              <td className="pl-2"><input type="checkbox" aria-label={file.name} checked={picked.includes(file.path)} onChange={(event) => setPicked((items) => event.target.checked ? [...items, file.path] : items.filter((item) => item !== file.path))} /></td>
              <td><button type="button" disabled={!online} onClick={() => void openFile(file)} className="flex w-full items-center gap-2 py-1 text-left font-mono hover:underline">
                {file.dir ? <Folder size={13} className="shrink-0 text-accent" /> : <FileIcon size={13} className="shrink-0 text-text-3" />}<span className="break-all">{file.name}{file.link && ' ↗'}</span></button></td>
              <td className="whitespace-nowrap px-2 text-right text-text-3">{file.dir ? '' : formatBytes(file.size)}</td>
              <td className="whitespace-nowrap px-2 text-text-3">{new Date(String(file.modified)).toLocaleString()}</td>
              <td className="px-2 font-mono text-text-3">{file.mode}</td>
            </tr>
          ))}</tbody>
        </table>
        {listing && !files.length && !busy && <p className="p-4 text-text-3">{tr('This folder is empty.')}</p>}
      </div>
      {transfers.length > 0 && <ul aria-label={tr('Transfers')} className="max-h-40 shrink-0 overflow-auto border-t border-border-1 bg-surface-1">{transfers.map((transfer) => <TransferRow key={transfer.id} transfer={transfer} online={online} onError={setError} />)}</ul>}
      {ask && <Prompt open title={ask.title} defaultValue={ask.value} onCancel={() => setAsk(null)} onConfirm={(value) => { const { done } = ask; setAsk(null); if (value.trim()) void change(() => done(value.trim())) }} />}
      {editing && <Suspense fallback={null}><Editor host={host} file={editing} onClose={() => { setEditing(null); if (online) void open(current.current) }} /></Suspense>}
    </div>
  )
}

const STATES: Record<string, 'Queued' | 'Copying' | 'Completed' | 'Failed' | 'Stopped'> = { queued: 'Queued', running: 'Copying', done: 'Completed', failed: 'Failed', cancelled: 'Stopped' }

function TransferRow({ transfer, online, onError }: { transfer: Transfer; online: boolean; onError: (text: string) => void }) {
  const tr = useUiTranslation()
  const moving = transfer.state === 'queued' || transfer.state === 'running'
  const percent = transfer.size ? Math.min(100, Math.round(transfer.copied / transfer.size * 100)) : 0
  return (
    <li className="flex items-center gap-2 px-3 py-1.5">
      {transfer.upload ? <Upload size={12} className="shrink-0 text-text-3" /> : <Download size={12} className="shrink-0 text-text-3" />}
      <span className="min-w-0 flex-1"><span className="block truncate" title={transfer.to}>{transfer.name}</span>
        {transfer.error && <span className="block break-words text-error">{transfer.error}</span>}
        {!!transfer.skipped && <span className="block text-warning">{transfer.skipped} {tr('links or special files not copied')}</span>}</span>
      {transfer.state === 'running' && <progress max={100} value={percent} className="h-1.5 w-32 accent-[var(--color-accent)]" />}
      <span className="whitespace-nowrap text-text-3">{transfer.state === 'running' ? `${percent}% · ${formatBytes(transfer.copied)}` : tr(STATES[transfer.state] ?? 'Failed')}</span>
      {moving ? <button type="button" title={tr('Stop')} aria-label={`${tr('Stop')} ${transfer.name}`} onClick={() => void SSH.StopTransfer(transfer.id)}><Square size={12} /></button> : <>
        {transfer.state !== 'done' && <button type="button" disabled={!online} title={tr('Resume')} aria-label={`${tr('Resume')} ${transfer.name}`} onClick={() => void SSH.ResumeTransfer(transfer.id).catch((reason) => onError(errorText(reason)))} className="disabled:opacity-40"><RotateCw size={12} /></button>}
        <button type="button" title={tr('Remove')} aria-label={`${tr('Remove')} ${transfer.name}`} onClick={() => void SSH.DismissTransfer(transfer.id)}><X size={12} /></button></>}
    </li>
  )
}
