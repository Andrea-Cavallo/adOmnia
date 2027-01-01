import { useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { createPortal } from 'react-dom'
import { ArrowLeft, ChevronRight, History, Pin, Search } from 'lucide-react'
import { BrandIcon } from '@/components/ui/BrandIcon'
import type { GoIDERecentProject } from '@/lib/code-studio-api'
import type { CodeStudioCommand, CodeStudioCommandId } from './codeStudioCommands'
import { readPinnedCommands, readRecentCommands, togglePinnedCommand } from './codeStudioSearchExtras'
import {
  ALL_LANGUAGES_ID, categorySections, detectedLanguages, entryKey, knownCommands, languageCategory, menuCategories,
  registeredLanguages, searchCommands, searchLanguages, splitColumns, type MenuCategory, type MenuLanguageContext, type MenuZone,
} from './codeStudioMenuModel'
import { CategoryIcon, CommandIcon, RowView, SectionHeading, type MenuRow } from './CodeStudioCommandMenuParts'
import './codeStudioCommandMenu.css'

export interface CodeStudioCommandState {
  /** `true` se eseguibile, altrimenti il motivo mostrato come tooltip. */
  availability: (id: CodeStudioCommandId) => true | string
  checked: (id: CodeStudioCommandId) => boolean
}

interface CodeStudioCommandMenuProps {
  anchor: { x: number; y: number }
  state: CodeStudioCommandState
  context: MenuLanguageContext
  recentProjects: GoIDERecentProject[]
  openProjectPaths: string[]
  onCommand: (id: CodeStudioCommandId) => void
  onOpenRecent: (path: string) => void
  /** `restoreFocus` false when a command runs: it decides where the focus goes. */
  onClose: (restoreFocus: boolean) => void
}

type Zone = 'sidebar' | 'content' | 'strip'
interface Drill { label: string; commands: CodeStudioCommand[] }
interface ViewSection { title: string; rows: MenuRow[] }

const MENU_WIDTH = 900
const MENU_MIN_HEIGHT = 320
const MENU_MAX_HEIGHT = 640
const RECENT_LIMIT = 5
const PINNED_LIMIT = 6
const RECENT_PROJECTS = 5
const ZONE_ORDER: MenuZone[] = ['general', 'languages', 'development', 'system']

const commandRow = (command: CodeStudioCommand, prefix = ''): MenuRow => ({ kind: 'command', key: `${prefix}${command.id}`, command })

/** Floating main menu: categories on the left, the selected page (or the search results) on the right. */
export function CodeStudioCommandMenu({ anchor, state, context, recentProjects, openProjectPaths, onCommand, onOpenRecent, onClose }: CodeStudioCommandMenuProps) {
  // Snapshot at open: the sidebar does not reshuffle while the menu is open.
  const [categories] = useState(() => menuCategories(context))
  const [categoryId, setCategoryId] = useState(() => {
    const active = context.activeLanguageId ? categories.find((category) => category.language?.id === context.activeLanguageId) : undefined
    return active?.id ?? 'file'
  })
  const [extraCategory, setExtraCategory] = useState<MenuCategory | null>(null)
  const [drill, setDrill] = useState<Drill[]>([])
  const [query, setQuery] = useState('')
  const [zone, setZone] = useState<Zone>('content')
  const [cursor, setCursor] = useState(0)
  const [keyboard, setKeyboard] = useState(false)
  const [pinned, setPinned] = useState(readPinnedCommands)
  const [recent] = useState(readRecentCommands)
  const rootRef = useRef<HTMLDivElement>(null)
  const inputRef = useRef<HTMLInputElement>(null)
  const viewport = useViewport()

  const category = extraCategory ?? categories.find((item) => item.id === categoryId) ?? categories[0]
  const trimmed = query.trim()

  const view = useMemo(() => buildView({ category, context, drill, query: trimmed, recent, pinned, recentProjects, openProjectPaths }), [category, context, drill, trimmed, recent, pinned, recentProjects, openProjectPaths])
  const rows = useMemo(() => [...(view.header ? [view.header] : []), ...view.columns.flat().flatMap((section) => section.rows)], [view])
  const strip = useMemo(() => [
    ...knownCommands(pinned, context.registered, PINNED_LIMIT).map((command) => ({ command, pinned: true })),
    ...knownCommands(recent.filter((id) => !pinned.includes(id)), context.registered, RECENT_LIMIT).map((command) => ({ command, pinned: false })),
  ], [pinned, recent, context.registered])
  const rowIndex = useMemo(() => new Map(rows.map((row, index) => [row.key, index])), [rows])
  const activeRow = zone === 'content' ? rows[Math.min(cursor, rows.length - 1)] : undefined

  useEffect(() => { inputRef.current?.focus() }, [])
  useEffect(() => {
    const onPointer = (event: PointerEvent) => {
      const target = event.target as Element | null
      // The ☰ trigger toggles the menu itself.
      if (!rootRef.current?.contains(target) && !target?.closest?.('[data-csm-trigger]')) onClose(false)
    }
    document.addEventListener('pointerdown', onPointer, true)
    return () => document.removeEventListener('pointerdown', onPointer, true)
  }, [onClose])
  useEffect(() => {
    const id = zone === 'content' ? `csm-opt-${cursor}` : zone === 'strip' ? `csm-strip-${cursor}` : `csm-cat-${category.id}`
    document.getElementById(id)?.scrollIntoView({ block: 'nearest' })
  }, [zone, cursor, category.id])

  const selectCategory = (next: MenuCategory) => {
    setExtraCategory(categories.some((item) => item.id === next.id) ? null : next)
    setCategoryId(next.id)
    setDrill([])
    setCursor(0)
  }
  const run = (command: CodeStudioCommand) => {
    if (state.availability(command.id) !== true) return
    onClose(false)
    onCommand(command.id)
  }
  const activate = (row: MenuRow | undefined) => {
    if (!row) return
    if (row.kind === 'command') return run(row.command)
    if (row.kind === 'subgroup') { setDrill((stack) => [...stack, { label: row.entry.label, commands: row.entry.commands }]); setCursor(0); setQuery(''); return }
    if (row.kind === 'language') { selectCategory(languageCategory(row.language)); setQuery(''); return }
    if (row.project.available) { onClose(false); onOpenRecent(row.project.rootPath) }
  }
  const back = () => { setDrill((stack) => stack.slice(0, -1)); setCursor(0) }
  const togglePin = (id: string) => setPinned(togglePinnedCommand(id))

  const zones: Zone[] = ['sidebar', 'content', ...(strip.length ? ['strip' as const] : [])]
  const cycleZone = (direction: 1 | -1) => {
    const next = zones[(zones.indexOf(zone) + direction + zones.length) % zones.length]
    setZone(next)
    setCursor(0)
  }
  const moveCategory = (direction: 1 | -1) => {
    const index = categories.findIndex((item) => item.id === category.id)
    selectCategory(categories[(Math.max(0, index) + direction + categories.length) % categories.length])
  }

  const onKeyDown = (event: KeyboardEvent) => {
    const typing = trimmed.length > 0
    const handled = () => { event.preventDefault(); setKeyboard(true) }
    switch (event.key) {
      case 'Escape':
        handled()
        if (query) setQuery('')
        else if (drill.length) back()
        else onClose(true)
        return
      case 'Tab': handled(); cycleZone(event.shiftKey ? -1 : 1); return
      case 'ArrowDown':
      case 'ArrowUp': {
        handled()
        const direction = event.key === 'ArrowDown' ? 1 : -1
        if (zone === 'sidebar' && !typing) moveCategory(direction)
        else if (zone === 'strip') setZone('content')
        else { setZone('content'); setCursor((current) => rows.length ? (current + direction + rows.length) % rows.length : 0) }
        return
      }
      case 'ArrowRight':
        if (typing && activeRow?.kind !== 'language') return
        handled()
        if (zone === 'sidebar') { setZone('content'); setCursor(0) } else if (zone === 'strip') setCursor((current) => Math.min(strip.length - 1, current + 1))
        else if (activeRow?.kind === 'subgroup' || activeRow?.kind === 'language') activate(activeRow)
        return
      case 'ArrowLeft':
        if (typing) return
        handled()
        if (zone === 'strip') setCursor((current) => Math.max(0, current - 1))
        else if (drill.length) back()
        else if (extraCategory) selectCategory(categories.find((item) => item.id === ALL_LANGUAGES_ID) ?? categories[0])
        else setZone('sidebar')
        return
      case 'Enter':
        handled()
        if (zone === 'sidebar') { setZone('content'); setCursor(0) } else if (zone === 'strip') { if (strip[cursor]) run(strip[cursor].command) } else activate(activeRow ?? rows[0])
        return
      case 'Home':
      case 'End':
        if (typing || zone !== 'content') return
        handled()
        setCursor(event.key === 'Home' ? 0 : rows.length - 1)
    }
  }

  const width = Math.min(MENU_WIDTH, viewport.width - 16)
  const left = Math.max(8, Math.min(anchor.x, viewport.width - width - 8))
  const top = Math.max(8, Math.min(anchor.y, viewport.height - MENU_MIN_HEIGHT - 8))
  const height = Math.max(MENU_MIN_HEIGHT, Math.min(MENU_MAX_HEIGHT, viewport.height - top - 12))
  const optionId = zone === 'sidebar' ? `csm-cat-${category.id}` : zone === 'strip' ? `csm-strip-${cursor}` : activeRow ? `csm-opt-${rowIndex.get(activeRow.key)}` : undefined
  const zoneLabel: Record<MenuZone, string> = { general: 'General', languages: 'Workspace languages', development: 'Development', system: 'System' }

  return createPortal(
    <div
      ref={rootRef}
      role="dialog"
      aria-label="Main menu"
      className={`csm-root ${keyboard ? 'is-keyboard' : ''}`}
      style={{ left, top, width, maxHeight: height, height }}
      onKeyDown={onKeyDown}
      onMouseMove={() => { if (keyboard) setKeyboard(false) }}
      // The search field keeps the focus: typing always searches, arrows always navigate.
      onMouseDown={(event) => { if (event.target !== inputRef.current) event.preventDefault() }}
    >
      <div className="csm-search">
        <Search size={16} strokeWidth={1.8} className="csm-icon" aria-hidden="true" />
        <input
          ref={inputRef}
          role="combobox"
          aria-expanded="true"
          aria-controls="csm-list"
          aria-activedescendant={optionId}
          aria-label="Search all commands"
          placeholder="Search all commands…"
          value={query}
          spellCheck={false}
          onChange={(event) => { setQuery(event.target.value); setZone('content'); setCursor(0) }}
        />
        <kbd className="csm-kbd csm-kbd-box">Esc</kbd>
      </div>
      {strip.length > 0 && (
        <div className="csm-strip" aria-label="Pinned and recent commands">
          {strip.map(({ command, pinned: isPinned }, index) => {
            const available = state.availability(command.id)
            const label = index === 0 || strip[index - 1].pinned !== isPinned ? (isPinned ? <><Pin size={13} className="csm-icon" aria-hidden="true" />Pinned</> : <><History size={14} className="csm-icon" aria-hidden="true" />Recent</>) : null
            return (
              <span key={`${isPinned ? 'p' : 'r'}:${command.id}`} className="csm-strip-item">
                {label ? <span className="csm-strip-label">{label}</span> : <span className="csm-dot" aria-hidden="true">·</span>}
                <button
                  id={`csm-strip-${index}`}
                  type="button"
                  tabIndex={-1}
                  disabled={available !== true}
                  title={available === true ? command.label : available}
                  className={`csm-chip ${zone === 'strip' && cursor === index ? 'is-active' : ''}`}
                  onClick={() => run(command)}
                >
                  {command.label}
                </button>
              </span>
            )
          })}
        </div>
      )}
      <div className="csm-body">
        <nav className="csm-nav" role="tablist" aria-orientation="vertical" aria-label="Menu categories">
          {ZONE_ORDER.map((menuZone) => {
            const items = categories.filter((item) => item.zone === menuZone)
            return items.length === 0 ? null : (
              <div key={menuZone} role="group" aria-label={zoneLabel[menuZone]} className="csm-nav-group">
                {items.map((item) => {
                  const selected = !trimmed && (item.id === category.id || (item.id === ALL_LANGUAGES_ID && !!extraCategory))
                  return (
                    <button
                      key={item.id}
                      id={`csm-cat-${item.id}`}
                      type="button"
                      role="tab"
                      tabIndex={-1}
                      aria-selected={selected}
                      className={`csm-nav-item ${selected ? 'is-selected' : ''} ${zone === 'sidebar' && item.id === category.id ? 'is-cursor' : ''}`}
                      onClick={() => { setQuery(''); selectCategory(item); setZone('sidebar') }}
                    >
                      <CategoryIcon category={item} />
                      <span className="csm-label">{item.label}</span>
                      {item.zone === 'languages' && <ChevronRight size={14} strokeWidth={1.9} className="csm-chevron" aria-hidden="true" />}
                    </button>
                  )
                })}
              </div>
            )
          })}
        </nav>
        <div className="csm-panel" key={`${trimmed ? 'search' : category.id}:${drill.length}`}>
          <PanelHeader category={category} drill={drill} searching={!!trimmed} resultCount={rows.length} onBack={back} onRoot={() => setDrill([])} header={view.header} headerIndex={0} active={!!view.header && activeRow?.key === view.header.key} state={state} onActivate={activate} />
          <div id="csm-list" role="listbox" aria-label={trimmed ? 'Search results' : category.label} className={`csm-columns ${view.columns.length > 1 ? 'is-split' : ''} ${view.grid ? 'is-grid' : ''}`}>
            {rows.length === 0 && <div className="csm-empty">{trimmed ? `No command matches “${trimmed}”` : 'Nothing here for this project yet'}</div>}
            {view.columns.map((column, columnIndex) => (
              <div key={columnIndex} className="csm-column">
                {column.map((section) => (
                  <div key={section.title || 'commands'} role="group" className="csm-section" aria-label={section.title || undefined}>
                    {section.title && <SectionHeading title={section.title} />}
                    <div className={view.grid ? 'csm-lang-grid' : undefined}>
                      {section.rows.map((row) => {
                        const index = rowIndex.get(row.key) ?? 0
                        return <RowView
                          key={row.key}
                          row={row}
                          index={index}
                          active={zone === 'content' && activeRow?.key === row.key}
                          query={trimmed}
                          state={row.kind === 'command' ? { availability: state.availability(row.command.id), checked: state.checked(row.command.id), pinned: pinned.includes(row.command.id) } : undefined}
                          onHover={(next) => { setZone('content'); setCursor(next) }}
                          onActivate={activate}
                          onTogglePin={togglePin}
                        />
                      })}
                    </div>
                  </div>
                ))}
              </div>
            ))}
          </div>
        </div>
      </div>
      <footer className="csm-footer" aria-hidden="true">
        <span><kbd className="csm-kbd-box">↑</kbd><kbd className="csm-kbd-box">↓</kbd>Navigate</span>
        <span><kbd className="csm-kbd-box">↵</kbd>Run</span>
        <span><kbd className="csm-kbd-box">→</kbd>Open</span>
        <span><kbd className="csm-kbd-box">Tab</kbd>Switch panel</span>
        <span className="csm-footer-end"><kbd className="csm-kbd-box">Esc</kbd>{drill.length ? 'Back' : 'Close'}</span>
      </footer>
    </div>,
    document.body,
  )
}

interface PanelHeaderProps {
  category: MenuCategory
  drill: Drill[]
  searching: boolean
  resultCount: number
  header?: MenuRow
  headerIndex: number
  active: boolean
  state: CodeStudioCommandState
  onBack: () => void
  onRoot: () => void
  onActivate: (row: MenuRow) => void
}

function PanelHeader({ category, drill, searching, resultCount, header, headerIndex, active, state, onBack, onRoot, onActivate }: PanelHeaderProps) {
  if (searching) return <div className="csm-header is-compact"><span className="csm-header-sub">{resultCount === 1 ? '1 result' : `${resultCount} results`}</span></div>
  if (drill.length) {
    return (
      <div className="csm-header is-compact">
        <button type="button" tabIndex={-1} className="csm-back" aria-label="Back" onClick={onBack}><ArrowLeft size={15} strokeWidth={1.9} /></button>
        <nav className="csm-crumbs" aria-label="Breadcrumb">
          <button type="button" tabIndex={-1} onClick={onRoot}>{category.label}</button>
          {drill.map((item, index) => <span key={`${item.label}:${index}`}><ChevronRight size={13} aria-hidden="true" /><span aria-current={index === drill.length - 1 ? 'page' : undefined}>{item.label}</span></span>)}
        </nav>
      </div>
    )
  }
  const language = category.language
  const headerCommand = header?.kind === 'command' ? header.command : undefined
  const headerAvailable = headerCommand ? state.availability(headerCommand.id) : true
  return (
    <div className="csm-header">
      {language ? <BrandIcon slug={language.icon} size={24} /> : <CategoryIcon category={category} size={20} />}
      <div className="csm-header-text">
        <h2>{category.label}</h2>
        {language?.languageServer && <span className="csm-header-sub">language server · {language.languageServer}</span>}
      </div>
      {header && headerCommand && (
        <div
          id={`csm-opt-${headerIndex}`}
          role="option"
          aria-selected={active}
          aria-disabled={headerAvailable !== true || undefined}
          title={headerAvailable === true ? undefined : headerAvailable}
          className={`csm-header-action ${active ? 'is-active' : ''} ${headerAvailable === true ? '' : 'is-disabled'}`}
          onClick={() => onActivate(header)}
          data-a11y-click-exempt
        >
          <CommandIcon command={headerCommand} />
          {headerCommand.label}
        </div>
      )}
    </div>
  )
}

interface ViewInput {
  category: MenuCategory
  context: MenuLanguageContext
  drill: Drill[]
  query: string
  recent: readonly string[]
  pinned: readonly string[]
  recentProjects: GoIDERecentProject[]
  openProjectPaths: string[]
}

interface PanelView {
  header?: MenuRow
  columns: ViewSection[][]
  grid?: boolean
}

function buildView({ category, context, drill, query, recent, pinned, recentProjects, openProjectPaths }: ViewInput): PanelView {
  if (query) {
    const languages = searchLanguages(query, context).map((language): MenuRow => ({ kind: 'language', key: `lang:${language.id}`, language }))
    const commands = searchCommands(query, context, { recent, pinned }).map(({ command, where, language }): MenuRow => ({ kind: 'command', key: command.id, command, where, language }))
    return { columns: [[...(languages.length ? [{ title: 'Languages', rows: languages }] : []), ...(commands.length ? [{ title: 'Commands', rows: commands }] : [])]] }
  }
  const top = drill[drill.length - 1]
  if (top) return { columns: [[{ title: '', rows: top.commands.map((command) => commandRow(command, 'drill:')) }]] }
  if (category.id === ALL_LANGUAGES_ID) {
    const detected = new Set(detectedLanguages(context, Number.POSITIVE_INFINITY).map((language) => language.id))
    const all = registeredLanguages(context.registered)
    const row = (language: (typeof all)[number]): MenuRow => ({ kind: 'language', key: `lang:${language.id}`, language })
    const inWorkspace = all.filter((language) => detected.has(language.id))
    return {
      grid: true,
      columns: [[
        ...(inWorkspace.length ? [{ title: 'In this workspace', rows: inWorkspace.map(row) }] : []),
        { title: inWorkspace.length ? 'Other languages' : 'Languages', rows: all.filter((language) => !detected.has(language.id)).map(row) },
      ].filter((section) => section.rows.length > 0)],
    }
  }
  const sections = categorySections(category, context)
  const columns = splitColumns(sections).map((column) => column.map((section): ViewSection => ({
    title: section.title,
    rows: section.entries.map((entry): MenuRow => entry.kind === 'command' ? commandRow(entry.command) : { kind: 'subgroup', key: entryKey(entry), entry }),
  })))
  if (category.id === 'file' && recentProjects.length) {
    const projects = recentProjects.slice(0, RECENT_PROJECTS).map((project): MenuRow => ({ kind: 'project', key: `project:${project.rootPath}`, project, open: openProjectPaths.includes(project.realPath) }))
    columns[columns.length - 1] = [...columns[columns.length - 1], { title: 'Recent Projects', rows: projects }]
  }
  const headerId = category.language?.menuHeaderCommand
  const headerCommand = headerId ? knownCommands([headerId], context.registered, 1)[0] : undefined
  return { header: headerCommand ? commandRow(headerCommand, 'header:') : undefined, columns }
}

function useViewport(): { width: number; height: number } {
  const [size, setSize] = useState(() => ({ width: window.innerWidth, height: window.innerHeight }))
  useLayoutEffect(() => {
    const update = () => setSize({ width: window.innerWidth, height: window.innerHeight })
    window.addEventListener('resize', update)
    return () => window.removeEventListener('resize', update)
  }, [])
  return size
}

