import { useEffect, useState, type MouseEvent } from 'react'
import { createPortal } from 'react-dom'
import { GitBranch, RefreshCw, X, ArrowDownToLine, Check } from 'lucide-react'
import { DialogContent, DialogOverlay } from './ui/dialog'
import { applies, details, dismiss, interval, monitor, noticeID, pathKey, pollActivity, pull, severity, useLiveGit, type Notice } from '@/lib/git/liveActivity'
import './gitActivity.css'

const tones = { incoming: 'Incoming commits', branch: 'New branch', overlap: 'Also modified locally', diverged: 'Diverged branch' }
function who(n: Notice) { return n.actor ? '@' + n.actor : 'Author · ' + n.Author }
function age(at: number) {
  const m = Math.max(0, Math.floor((Date.now() - at) / 60000))
  return m < 1 ? 'now' : m < 60 ? m + 'm' : m < 1440 ? Math.floor(m / 60) + 'h' : Math.floor(m / 1440) + 'd'
}

function Detail({ item, path }: { item: Notice; path: string }) {
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const [confirm, setConfirm] = useState(false)
  const [error, setError] = useState('')
  const tone = severity(item, path)
  const load = async () => {
    if (busy || text) return
    setBusy(true)
    try { setText(await details(item) || 'No file changes') } catch (e) { setError(String(e)) } finally { setBusy(false) }
  }
  return <article data-git-tone={tone}>
    <div><i />{tones[tone]} · {item.Branch} · {item.Head.slice(0, 8)} · {age(item.at)}</div>
    <strong>{item.Subject}</strong>
    <p>{item.actor ? 'Pushed by @' + item.actor + ' · ' : ''}Commit author · {item.Author}</p>
    <code>{item.repo}</code>
    {!!item.Overlap?.length && <p className="text-warning">Local edits · {item.Overlap.join(', ')}</p>}
    <details onToggle={event => { if (event.currentTarget.open) void load() }}>
      <summary>Commits &amp; diff · {item.Files?.length ?? 0} files</summary>
      <pre>{item.Files?.join('\n')}{'\n\n'}{text || (busy ? 'Loading…' : '')}</pre>
    </details>
    <footer>
      <button disabled={busy} onClick={() => dismiss(item)}><Check size={14} />Mark read</button>
      {item.Current && !item.Diverged && <button disabled={busy} onClick={() => setConfirm(!confirm)}><ArrowDownToLine size={14} />{confirm ? 'Cancel' : 'Pull'}</button>}
    </footer>
    {confirm && <footer>Fast-forward the entire repository to {item.Head.slice(0, 8)}?
      <button disabled={busy} onClick={async () => {
        setBusy(true)
        try { await pull(item) } catch (e) { setError(String(e)) } finally { setBusy(false); setConfirm(false) }
      }}>Confirm Pull</button>
    </footer>}
    {error && <p role="alert">{error}</p>}
  </article>
}

export function GitWatch({ path }: { path: string }) {
  useEffect(() => path ? monitor(path) : undefined, [path])
  return null
}

interface Props { path: string; watch?: boolean; compact?: boolean; embedded?: boolean }
export function GitActivity({ path, watch, compact, embedded }: Props) {
  const [open, setOpen] = useState(false)
  const notices = useLiveGit(s => s.notices)
  const busy = useLiveGit(s => open && s.busy)
  const seconds = useLiveGit(s => open ? s.seconds : 0)
  const errors = useLiveGit(s => open ? s.errors : null)
  useEffect(() => watch && path ? monitor(path) : undefined, [watch, path])
  if (!path) return null
  const hits = notices.filter(n => applies(n, path)).sort((a, b) => b.at - a.at)
  const latest = hits[0]
  if (!latest && (!watch || embedded) && !open) return null
  const tone = latest && severity(latest, path)
  const label = latest ? [tones[tone], latest.Branch, who(latest), age(latest.at), latest.Subject].join(' · ') : 'Git Live Activity'
  const trigger = (e: MouseEvent) => { e.stopPropagation(); setOpen(true) }
  const Tag = embedded ? 'span' : 'button'
  return <>
    <Tag className="git-pulse" role="button" tabIndex={0} title={label} aria-label={label} data-git-tone={tone}
      onClick={trigger} onMouseDown={e => e.stopPropagation()} onKeyDown={e => {
        e.stopPropagation()
        if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); setOpen(true) }
      }}>
      {latest ? <><i />{compact ? hits.length : <span>{who(latest)} · {age(latest.at)}{hits.length > 1 ? ' +' + (hits.length - 1) : ''}</span>}</> : <GitBranch size={13} />}
    </Tag>
    {open && createPortal(<div onClick={e => e.stopPropagation()} onKeyDown={e => e.stopPropagation()}>
      <DialogOverlay open onClose={() => setOpen(false)}>
        <DialogContent size="lg">
          <div className="git-activity">
            <header><strong>Git Live Activity</strong>
              <select aria-label="Git polling interval" value={seconds} onChange={e => interval(Number(e.target.value))}>
                {[0, 30, 60, 120, 300].map(s => <option key={s} value={s}>{s ? s + ' s' : 'Manual'}</option>)}
              </select>
              <button disabled={busy} title="Fetch now" aria-label="Fetch now" onClick={() => void pollActivity()}><RefreshCw size={15} className={busy ? 'animate-spin' : ''} /></button>
              <button aria-label="Close activity" onClick={() => setOpen(false)}><X size={17} /></button>
            </header>
            <code>{path}</code>
            {Object.entries(errors ?? {}).filter(([repo]) => pathKey(repo) === pathKey(path) || pathKey(repo).startsWith(pathKey(path) + '/')).map(([repo, error]) => <p role="alert" key={repo}>{repo} · {error}</p>)}
            {!hits.length && <p>{busy ? 'Checking origin…' : 'No unread changes from origin.'}</p>}
            {hits.map(n => <Detail key={noticeID(n)} item={n} path={path} />)}
          </div>
        </DialogContent>
      </DialogOverlay>
    </div>, document.body)}
  </>
}

export function servicePath(session: { workingDirectory?: string; projectRoot: string; service: string }) {
  const { projectRoot: root, workingDirectory: dir, service } = session
  if (!root) return ''
  return dir && pathKey(dir).startsWith(pathKey(root) + '/') ? dir : root + '/' + service
}
