import type { ComponentType, ReactNode } from 'react'
import { Bug, Check, ChevronRight, FolderClock, Languages, Layers, Pin, Settings2 } from 'lucide-react'
import { BrandIcon } from '@/components/ui/BrandIcon'
import type { IdeLanguageContribution } from '@/components/ide/languages'
import type { GoIDERecentProject } from '@/lib/code-studio-api'
import { commandShortcut, type CodeStudioCommand, type CodeStudioMenuId } from './codeStudioCommands'
import { CODE_STUDIO_COMMAND_ICONS, CODE_STUDIO_MENU_ICONS } from './codeStudioCommandIcons'
import { ALL_LANGUAGES_ID, highlightRanges, type MenuCategory, type MenuEntry } from './codeStudioMenuModel'

type IconComponent = ComponentType<{ size?: number; className?: string; strokeWidth?: number }>

export type MenuRow =
  | { kind: 'command'; key: string; command: CodeStudioCommand; where?: string; language?: IdeLanguageContribution }
  | { kind: 'subgroup'; key: string; entry: Extract<MenuEntry, { kind: 'subgroup' }> }
  | { kind: 'language'; key: string; language: IdeLanguageContribution }
  | { kind: 'project'; key: string; project: GoIDERecentProject; open: boolean }

export interface MenuRowState {
  availability: true | string
  checked: boolean
  pinned: boolean
}

const EXTRA_CATEGORY_ICONS: Record<string, IconComponent> = { debug: Bug, settings: Settings2, [ALL_LANGUAGES_ID]: Languages }

export function CategoryIcon({ category, size = 15 }: { category: MenuCategory; size?: number }) {
  if (category.language) return <BrandIcon slug={category.language.icon} size={size} />
  const core = CODE_STUDIO_MENU_ICONS[category.id as CodeStudioMenuId]
  const Icon = (core?.icon ?? EXTRA_CATEGORY_ICONS[category.id] ?? Layers) as IconComponent
  return <Icon size={size} strokeWidth={1.75} className={`csm-icon ${core?.tone ?? ''}`} />
}

export function CommandIcon({ command, size = 15 }: { command: CodeStudioCommand; size?: number }) {
  const entry = CODE_STUDIO_COMMAND_ICONS[command.id] ?? CODE_STUDIO_MENU_ICONS[command.menu]
  const Icon = (entry?.icon ?? Layers) as IconComponent
  return <Icon size={size} strokeWidth={1.75} className={`csm-icon ${entry?.tone ?? ''}`} />
}

/** Label with the query words marked. */
export function Highlight({ text, query }: { text: string; query: string }) {
  const ranges = query ? highlightRanges(query, text) : []
  if (ranges.length === 0) return <>{text}</>
  const parts: ReactNode[] = []
  let cursor = 0
  for (const [start, end] of ranges) {
    if (start > cursor) parts.push(text.slice(cursor, start))
    parts.push(<mark key={start}>{text.slice(start, end)}</mark>)
    cursor = end
  }
  parts.push(text.slice(cursor))
  return <>{parts}</>
}

interface RowViewProps {
  row: MenuRow
  index: number
  active: boolean
  query: string
  state?: MenuRowState
  onHover: (index: number) => void
  onActivate: (row: MenuRow) => void
  onTogglePin: (id: string) => void
}

export function RowView({ row, index, active, query, state, onHover, onActivate, onTogglePin }: RowViewProps) {
  const disabled = row.kind === 'command' ? state?.availability !== true : row.kind === 'project' ? !row.project.available : false
  const reason = row.kind === 'command' && typeof state?.availability === 'string' ? state.availability : row.kind === 'project' && disabled ? 'Folder no longer available' : undefined
  return (
    <div
      id={`csm-opt-${index}`}
      role="option"
      aria-selected={active}
      aria-disabled={disabled || undefined}
      title={reason}
      data-kind={row.kind}
      className={`csm-row ${active ? 'is-active' : ''} ${disabled ? 'is-disabled' : ''}`}
      onMouseMove={() => { if (!active) onHover(index) }}
      onClick={() => onActivate(row)}
      data-a11y-click-exempt
    >
      <RowBody row={row} query={query} state={state} onTogglePin={onTogglePin} />
    </div>
  )
}

function RowBody({ row, query, state, onTogglePin }: { row: MenuRow; query: string; state?: MenuRowState; onTogglePin: (id: string) => void }) {
  switch (row.kind) {
    case 'command': {
      const shortcut = commandShortcut(row.command)
      return <>
        {row.language && row.where ? <BrandIcon slug={row.language.icon} size={15} /> : <CommandIcon command={row.command} />}
        <span className="csm-label"><Highlight text={row.command.label} query={query} /></span>
        {row.where && <span className="csm-where">{row.where}</span>}
        {state?.checked && <Check size={14} strokeWidth={2} className="csm-check" aria-label="On" />}
        {shortcut && <kbd className="csm-kbd">{shortcut}</kbd>}
        <button
          type="button"
          tabIndex={-1}
          className={`csm-pin ${state?.pinned ? 'is-pinned' : ''}`}
          aria-label={state?.pinned ? `Unpin ${row.command.label}` : `Pin ${row.command.label}`}
          aria-pressed={state?.pinned}
          title={state?.pinned ? 'Unpin' : 'Pin to the top of the menu'}
          onClick={(event) => { event.stopPropagation(); onTogglePin(row.command.id) }}
        >
          <Pin size={12} strokeWidth={1.9} />
        </button>
      </>
    }
    case 'subgroup':
      return <>
        {row.entry.commands[0] ? <CommandIcon command={row.entry.commands[0]} /> : <Layers size={15} className="csm-icon" />}
        <span className="csm-label">{row.entry.label}</span>
        <span className="csm-count">{row.entry.commands.length}</span>
        <ChevronRight size={14} strokeWidth={1.9} className="csm-chevron" aria-hidden="true" />
      </>
    case 'language':
      return <>
        <BrandIcon slug={row.language.icon} size={15} />
        <span className="csm-label"><Highlight text={row.language.name} query={query} /></span>
        {row.language.languageServer && <span className="csm-where">{row.language.languageServer}</span>}
        <ChevronRight size={14} strokeWidth={1.9} className="csm-chevron" aria-hidden="true" />
      </>
    case 'project':
      return <>
        <FolderClock size={15} strokeWidth={1.75} className="csm-icon" />
        <span className="csm-label">{row.project.name}</span>
        {row.open && <span className="csm-where">open</span>}
      </>
  }
}

export function SectionHeading({ title }: { title: string }) {
  return <div className="csm-heading" role="presentation">{title}</div>
}
