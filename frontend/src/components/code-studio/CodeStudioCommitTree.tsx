import { useMemo, useState } from 'react'
import { ChevronDown, ChevronRight, Folder } from 'lucide-react'
import type { GoIDEVCSFileChange as Change } from '@/lib/code-studio-vcs-api'
import { CodeStudioFileIcon } from './CodeStudioFileIcon'

interface Group {
  name: string
  children: Map<string, Group>
  files: Change[]
  all: Change[]
}

function group(name: string): Group {
  return { name, children: new Map(), files: [], all: [] }
}

export function groupChanges(changes: Change[]) {
  const tracked = group('Changes')
  const untracked = group('Unversioned Files')
  for (const change of changes) {
    let node = change.untracked ? untracked : tracked
    node.all.push(change)
    for (const part of change.relativePath.split('/').slice(0, -1)) {
      if (!node.children.has(part)) node.children.set(part, group(part))
      node = node.children.get(part)!
      node.all.push(change)
    }
    node.files.push(change)
  }
  return [tracked, untracked]
}

interface Props {
  selected: Set<string>
  focused: string | null
  include: (paths: string[], checked: boolean) => void
  preview: (path: string) => void
  resolve?: () => void
}

export function CodeStudioCommitTree({ changes, ...props }: Props & { changes: Change[] }) {
  const groups = useMemo(() => groupChanges(changes), [changes])
  return groups.map(node => node.all.length > 0 && <Branch key={node.name} node={node} {...props} />)
}

function Branch({ node, ...props }: Props & { node: Group }) {
  const [collapsed, setCollapsed] = useState(false)
  const paths = node.all.filter(file => !file.conflicted).map(file => file.relativePath)
  const count = paths.filter(path => props.selected.has(path)).length
  const Arrow = collapsed ? ChevronRight : ChevronDown
  return <>
    <div className="gs-review-row">
      <button type="button" aria-expanded={!collapsed} aria-label={node.name} onClick={() => setCollapsed(!collapsed)}><Arrow size={14} /></button>
      <input type="checkbox" aria-label={`Include group ${node.name}`} disabled={!paths.length} checked={count > 0 && count === paths.length}
        ref={el => { if (el) el.indeterminate = count > 0 && count < paths.length }} onChange={event => props.include(paths, event.target.checked)} />
      <button type="button" className="min-w-0 flex-1" onClick={() => setCollapsed(!collapsed)} aria-expanded={!collapsed}>
        <Folder size={14} /><span className="truncate">{node.name}</span><small>{node.all.length}</small>
      </button>
    </div>
    {!collapsed && <div className="pl-3">
      {[...node.children.values()].map(child => <Branch key={child.name} node={child} {...props} />)}
      {node.files.map(file => {
        const path = file.relativePath
        const name = path.split('/').pop()!
        const mark = file.conflicted ? '!' : file.untracked ? 'U' : file.status.trim()[0]
        return <div key={path} className="gs-review-row pl-4" data-current={props.focused === path}>
          <input type="checkbox" aria-label={`Include ${path}`} checked={props.selected.has(path)} disabled={file.conflicted} onChange={event => props.include([path], event.target.checked)} />
          <button type="button" className="min-w-0 flex-1" title={path} aria-pressed={props.focused === path} onClick={() => props.preview(path)}>
            <CodeStudioFileIcon name={name} relativePath={path} /><span className="truncate">{name}</span>
            <small data-mark={mark}>{mark}</small>
          </button>
          {file.conflicted && props.resolve && <button type="button" onClick={props.resolve}>Resolve</button>}
        </div>
      })}
    </div>}
  </>
}
