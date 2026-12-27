import { Bookmark, Minus, RefreshCw, GitCommitHorizontal, GitBranch, History, MoreHorizontal, Search } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { ContextMenu } from '@/components/ui/ContextMenu'
import type { CodeStudioCommandId } from './codeStudioCommands'

const LINKS = [
  { title: 'Find in files', command: 'nav.findInFiles', icon: Search },
  { title: 'Open Project Git', command: 'vcs.gitStudio', icon: GitBranch },
  { title: 'Recent locations', command: 'nav.recentLocations', icon: History },
] as const

export function CodeStudioProjectNavigation({ onCommand, onBookmarks, changes, onReview, children, project, reveal, refresh, refreshing, hide }: { project?: string; reveal?: () => void; refresh?: () => void; refreshing?: boolean; hide?: () => void; changes?: number; onReview?: () => void; onBookmarks?: () => void; onCommand: (id: CodeStudioCommandId) => void; children: ReactNode }) {
  const [menu, setMenu] = useState<{x: number; y: number} | null>(null)
  return (
    <nav className="code-studio-project-navigation" aria-label="Project navigation">
      <span aria-current="page">Files</span>
      {project && <button type="button" className="gs-project-name" title={`Reveal active file in ${project}`} onClick={reveal} disabled={!reveal}>
        <span aria-hidden="true">/</span><span className="truncate">{project}</span>
      </button>}
      {changes !== undefined && onReview && <button type="button" title={`Commit · ${changes} changed files`} aria-label={`Commit, ${changes} changed files`} onClick={onReview}>
        <GitCommitHorizontal size={17} /><span className={`font-mono text-[11px] tabular-nums ${changes ? 'text-accent' : 'text-text-3'}`}>{changes}</span>
      </button>}
      <button type="button" aria-label="File navigation actions" title="Search, Git and recent locations" aria-haspopup="menu" aria-expanded={!!menu} onClick={event => {
        const rect = event.currentTarget.getBoundingClientRect()
        setMenu(menu ? null : {x:rect.left,y:rect.bottom+4})
      }}><MoreHorizontal size={15} /></button>
      {children}
      {menu && <ContextMenu appearance="studio" x={menu.x} y={menu.y} items={[
        { id: 'nav.bookmarks', label: 'Bookmarks', icon: Bookmark },
        ...LINKS.map(({title,command,icon})=>({id:command,label:title,icon})),
        ...(refresh ? [{ id: 'refresh', label: 'Refresh project from disk', icon: RefreshCw, disabled: refreshing }] : []),
        ...(hide ? [{ id: 'hide', label: 'Hide Project pane', icon: Minus }] : []),
      ]} onSelect={id => {
        setMenu(null)
        if (id === 'refresh') return refresh?.()
        if (id === 'hide') return hide?.()
        if (id === 'nav.bookmarks' && onBookmarks) return onBookmarks()
        onCommand(id as CodeStudioCommandId)
      }} onClose={()=>setMenu(null)}/>}
    </nav>
  )
}
