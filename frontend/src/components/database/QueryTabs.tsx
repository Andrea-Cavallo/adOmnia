import { useEffect, useRef, useState } from 'react'
import { Check, ChevronDown, Plus, SaveAll, Terminal, X } from 'lucide-react'
import { ContextMenu, type ContextMenuItem } from '@/components/ui/ContextMenu'
import { cn } from '@/lib/utils'
import type { QueryTab } from './dbShared'

interface QueryTabsProps {
  tabs: QueryTab[]
  activeTabId: string
  connectionNames?: Record<string, string>
  savedTabIds?: readonly string[]
  disabled?: boolean
  onSelect: (id: string) => void
  onAdd: () => void
  onClose: (id: string) => void
  onMove?: (from: string, to: string) => void
  onCloseOthers?: (id: string) => void
  onCloseAll?: () => void
  onSaveAll?: () => void
  onRename?: (id: string, name: string) => void
}

/** A dedicated tab row: query names stay readable even when the action toolbar wraps. */
export function QueryTabs(props: QueryTabsProps) {
  const { tabs, activeTabId, disabled, connectionNames, savedTabIds = [] } = props
  const stripRef = useRef<HTMLDivElement>(null)
  const [menu, setMenu] = useState<{ x: number; y: number; tabId: string } | null>(null)
  const [renaming, setRenaming] = useState<string | null>(null)
  const [name, setName] = useState('')
  const finishRename = () => {
    if (renaming && name.trim()) props.onRename?.(renaming, name.trim())
    setRenaming(null)
  }
  useEffect(() => {
    const strip = stripRef.current
    if (!strip) return
    const reveal = () => {
      const tab = strip.querySelector('[aria-selected="true"]')?.closest('[data-query-tab]')
      if (!tab) return
      const bounds = strip.getBoundingClientRect()
      const rect = tab.getBoundingClientRect()
      if (rect.left < bounds.left) strip.scrollLeft += rect.left - bounds.left
      else if (rect.right > bounds.right) strip.scrollLeft += rect.right - bounds.right
    }
    reveal()
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(reveal)
    observer.observe(strip)
    return () => observer.disconnect()
  }, [activeTabId, tabs.length])

  const items: ContextMenuItem[] = [
    ...tabs.map((tab) => ({ id: `select:${tab.id}`, label: tab.name, description: connectionNames?.[tab.connectionId ?? ''], checked: tab.id === activeTabId, disabled })),
    { id: 'save-all', label: 'Save all queries', icon: SaveAll, separatorBefore: true, disabled: disabled || !props.onSaveAll || !tabs.some((tab) => tab.query.trim()), shortcut: 'Ctrl+Shift+S' },
    { id: 'rename', label: 'Rename query', disabled: disabled || !props.onRename },
    { id: 'close', label: 'Close query', icon: X, disabled, shortcut: 'Ctrl+W' },
    { id: 'close-others', label: 'Close other queries', disabled: disabled || tabs.length < 2 || !props.onCloseOthers },
    { id: 'close-all', label: 'Close all queries', disabled: disabled || !props.onCloseAll, shortcut: 'Ctrl+Shift+W' },
  ]
  return (
    <div className="db-tabs-row">
      <div ref={stripRef} role="tablist" aria-label="Query tabs" className="db-query-tabs">
        {tabs.map((tab, index) => {
          const active = tab.id === activeTabId
          const connection = connectionNames?.[tab.connectionId ?? '']
          const saved = savedTabIds.includes(tab.id)
          return (
            <div key={tab.id} data-query-tab={tab.id} role="presentation" data-a11y-click-exempt="context-menu" className={cn('db-query-tab', active && 'is-active')}
              draggable={!disabled && !!props.onMove && renaming !== tab.id}
              onDragStart={(event) => event.dataTransfer.setData('application/x-adomnia-query', tab.id)}
              onDragOver={(event) => { if (!disabled && event.dataTransfer.types.includes('application/x-adomnia-query')) event.preventDefault() }}
              onDrop={(event) => { const from = event.dataTransfer.getData('application/x-adomnia-query'); if (from && !disabled) { event.preventDefault(); props.onMove?.(from, tab.id) } }}
              onAuxClick={(event) => { if (event.button === 1 && !disabled) { event.preventDefault(); props.onClose(tab.id) } }}
              onMouseDown={(event) => { if (event.button === 1) event.preventDefault() }}
              onContextMenu={(event) => { event.preventDefault(); setMenu({ x: event.clientX, y: event.clientY, tabId: tab.id }) }}
            >
              {renaming === tab.id ? (
                <input aria-label="Query name" value={name} autoFocus maxLength={120} className="db-tab-name-input"
                  onFocus={(event) => event.currentTarget.select()} onChange={(event) => setName(event.target.value)} onBlur={finishRename}
                  onKeyDown={(event) => { if (event.key === 'Enter') { event.preventDefault(); finishRename() } else if (event.key === 'Escape') { event.preventDefault(); setRenaming(null) } }} />
              ) : (
                <button type="button" role="tab" aria-selected={active} tabIndex={active ? 0 : -1} disabled={disabled}
                  aria-label={`${tab.name}${connection ? ` · ${connection}` : ''}`}
                  title={`${tab.name}${connection ? ` · ${connection}` : ''} — ${saved ? 'Saved in query console' : 'Draft; Save keeps it in query console'}`}
                  onClick={() => props.onSelect(tab.id)}
                  onDoubleClick={() => { if (props.onRename && !disabled) { setName(tab.name); setRenaming(tab.id) } }}
                  onKeyDown={(event) => {
                    const direction = event.key === 'ArrowLeft' ? -1 : event.key === 'ArrowRight' ? 1 : 0
                    const target = direction ? tabs[(index + direction + tabs.length) % tabs.length] : event.key === 'Home' ? tabs[0] : event.key === 'End' ? tabs[tabs.length - 1] : null
                    if (!target) return
                    event.preventDefault()
                    if (event.altKey) props.onMove?.(tab.id, target.id)
                    else { props.onSelect(target.id); stripRef.current?.querySelector<HTMLButtonElement>(`[data-query-tab="${CSS.escape(target.id)}"] [role="tab"]`)?.focus() }
                  }}>
                  <Terminal size={13} className="shrink-0" />
                  <span className="db-tab-caption"><strong>{tab.name}</strong>{connection && <small>{connection}</small>}</span>
                  {saved && <Check size={12} className="shrink-0 text-success" aria-label="Saved" />}
                </button>
              )}
              <button type="button" aria-label={`Close ${tab.name}`} title={`Close ${tab.name} (Ctrl+W)`} disabled={disabled}
                onClick={() => props.onClose(tab.id)} className="db-tab-close"><X size={13} /></button>
            </div>
          )
        })}
      </div>
      <button type="button" aria-label="Add query tab" title="New query" disabled={disabled} onClick={props.onAdd} className="db-tab-tool"><Plus size={15} /></button>
      {props.onCloseAll && <button type="button" disabled={disabled} onClick={props.onCloseAll}
        className="db-tab-tool db-tab-menu" aria-label="Close all queries" title="Close all queries (Ctrl+Shift+W)"><X size={13} /><span>Close all</span></button>}
      <button type="button" aria-label="Query tab actions" aria-haspopup="menu" aria-expanded={!!menu} className="db-tab-tool db-tab-menu"
        onClick={(event) => { const rect = event.currentTarget.getBoundingClientRect(); setMenu({ x: rect.right - 232, y: rect.bottom, tabId: activeTabId }) }}>
        Queries ({tabs.length})<ChevronDown size={13} />
      </button>
      {menu && <ContextMenu x={menu.x} y={menu.y} items={items} compact onClose={() => setMenu(null)}
        onSelect={(id) => {
          if (id.startsWith('select:')) props.onSelect(id.slice(7))
          else if (id === 'save-all') props.onSaveAll?.()
          else if (id === 'close') props.onClose(menu.tabId)
          else if (id === 'close-others') props.onCloseOthers?.(menu.tabId)
          else if (id === 'close-all') props.onCloseAll?.()
          else if (id === 'rename') { const tab = tabs.find((entry) => entry.id === menu.tabId); if (tab) { setName(tab.name); setRenaming(tab.id) } }
          setMenu(null)
        }} />}
    </div>
  )
}
