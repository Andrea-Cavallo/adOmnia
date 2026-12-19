import { useEffect, useState } from 'react'
import { getGoIDEBlame, type GoIDEVCSBlameLine } from '@/lib/code-studio-vcs-api'
import { useCodeStudioVCSStore } from '@/stores/codeStudioVcs'
import { useCodeStudioStore, type GoIDEEditorDocument } from '@/stores/codeStudio'

export function avatarUrl(identity?: string) {
  if (identity && /^id:[1-9]\d{0,19}$/.test(identity)) return 'https://avatars.githubusercontent.com/u/' + identity.slice(3) + '?s=80'
  if (identity && /^login:[a-z0-9][a-z0-9-]{0,38}$/i.test(identity)) return 'https://github.com/' + identity.slice(6) + '.png?size=80'
  return ''
}

export function AuthorCard({ entry }: { entry: GoIDEVCSBlameLine }) {
  const url = avatarUrl(entry.githubAuthor)
  const [failed, setFailed] = useState('')
  if (!entry.hash || /^0+$/.test(entry.hash)) return <div className="cs-docs-author">Uncommitted changes</div>
  const initials = entry.author.trim().split(/\s+/).slice(0, 2).map(word => word[0]).join('').toUpperCase()
  return <div className="cs-docs-author" title={'Git · line ' + entry.line + ' · ' + entry.hash}>
    <span aria-hidden="true">{url && url !== failed
      ? <img key={url} alt="" width={32} height={32} referrerPolicy="no-referrer" src={url} onError={() => setFailed(url)} />
      : initials}</span>
    <div><strong>{entry.author}</strong><small>Git · L{entry.line} · {entry.date} · {entry.hash.slice(0, 7)}</small></div>
  </div>
}

export function DocsAuthor({ active, line, visible }: { active: GoIDEEditorDocument; line: number; visible: boolean }) {
  const { sessionId, relativePath, id } = active.document
  const trusted = useCodeStudioStore(s => s.sessions.some(session => session.id === sessionId && session.project.authorization === 'tooling-permitted'))
  const status = useCodeStudioVCSStore(s => s.status[sessionId])
  const existing = useCodeStudioVCSStore(s => s.blame[id])
  const enabled = visible && trusted && status?.available && !active.dirty && !active.externalState
  const key = JSON.stringify([sessionId, relativePath, status?.repoRoot, status?.head, active.diskToken])
  const [file, setFile] = useState<{ key: string; rows: GoIDEVCSBlameLine[] }>()
  const rows = file?.key === key ? file.rows : undefined
  useEffect(() => {
    if (!enabled || existing || rows) return
    let stale = false
    const timer = setTimeout(() => {
      void getGoIDEBlame(sessionId, relativePath).then(data => {
        if (!stale) setFile({ key, rows: data ?? [] })
      }).catch(() => { /* An untracked file has no history. */ })
    }, 180)
    return () => { stale = true; clearTimeout(timer) }
  }, [enabled, existing, rows, key, sessionId, relativePath])
  if (!enabled) return null
  const entry = (existing ?? rows)?.[line - 1]
  return entry?.line === line ? <AuthorCard entry={entry} /> : null
}
