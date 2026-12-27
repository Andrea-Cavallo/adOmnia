import { useEffect, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { ArrowRightToLine, ChevronLeft, ChevronRight, Columns2, GitCommitHorizontal, Globe, Lock, Pin, RotateCcw, Rows2, SquareDashed, Trash2, X } from 'lucide-react'
import { ContextMenu, type ContextMenuItem } from '@/components/ui/ContextMenu'
import { useCodeStudioStore, type GoIDEEditorDocument } from '@/stores/codeStudio'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { CodeStudioFileIcon } from './CodeStudioFileIcon'
import { CodeStudioOpenFilesSwitcher } from './CodeStudioOpenFilesSwitcher'

interface CodeStudioEditorTabsProps {
  documents: GoIDEEditorDocument[]
  activeId: string
  onRequestClose: (documents: GoIDEEditorDocument[]) => void
  /** Azioni fisse a destra della riga: restano visibili anche quando le tab scorrono. */
  actions?: ReactNode
  /** Tab virtuale della Live Preview accanto ai file; assente se la preview non è in una tab. */
  previewTab?: { kind?: 'commit'; active: boolean; label: string; onSelect: () => void; onClose: () => void }
  /** Chiamata quando si seleziona un file: la tab della preview smette di essere quella attiva. */
  onSelectDocument?: () => void
}

type TabAction = 'pin' | 'close' | 'closeOthers' | 'closeRight' | 'closeAll' | 'reopen' | 'splitRight' | 'splitDown'

/** Ordina le tab con quelle fissate in testa, mantenendo l'ordine di apertura. */
export function orderTabs(documents: GoIDEEditorDocument[], pinned: Record<string, boolean>): GoIDEEditorDocument[] {
  return [...documents.filter((item) => pinned[item.document.id]), ...documents.filter((item) => !pinned[item.document.id])]
}

/** Per i nomi ripetuti (es. due main.go) restituisce la cartella che li distingue. */
export function tabQualifiers(documents: GoIDEEditorDocument[]): Record<string, string> {
  const counts = new Map<string, number>()
  for (const item of documents) counts.set(item.document.name, (counts.get(item.document.name) ?? 0) + 1)
  const qualifiers: Record<string, string> = {}
  for (const item of documents) {
    if ((counts.get(item.document.name) ?? 0) < 2) continue
    const parts = (item.document.relativePath || item.document.path).split('/')
    qualifiers[item.document.id] = parts.length > 1 ? parts[parts.length - 2] : '/'
  }
  return qualifiers
}

const TAB_NAME_MAX = 24

/** Nome breve della tab: i nomi lunghi perdono il centro, mai l'estensione (`CodeStudioEdi…Tabs.tsx`). */
export function shortTabName(name: string, max = TAB_NAME_MAX): string {
  if (name.length <= max) return name
  const dot = name.lastIndexOf('.')
  const ext = dot > 0 && name.length - dot <= 8 ? name.slice(dot) : ''
  const stem = name.slice(0, name.length - ext.length)
  const keep = max - ext.length - 1
  const head = Math.ceil(keep * 0.6)
  return `${stem.slice(0, head)}…${stem.slice(stem.length - (keep - head))}${ext}`
}

/** Documenti interessati da un'azione di chiusura multipla: le tab fissate restano aperte. */
export function documentsToClose(action: TabAction, ordered: GoIDEEditorDocument[], target: GoIDEEditorDocument, pinned: Record<string, boolean>): GoIDEEditorDocument[] {
  const closable = (item: GoIDEEditorDocument) => !pinned[item.document.id]
  switch (action) {
    case 'close': return [target]
    case 'closeOthers': return ordered.filter((item) => item.document.id !== target.document.id && closable(item))
    case 'closeRight': return ordered.slice(ordered.findIndex((item) => item.document.id === target.document.id) + 1).filter(closable)
    case 'closeAll': return ordered.filter(closable)
    default: return []
  }
}

/** Slot di chiusura a larghezza fissa: a riposo mostra il punto di modifica, al passaggio del mouse la X. */
function TabCloseButton({ label, dirty = false, onClose }: { label: string; dirty?: boolean; onClose: () => void }) {
  return (
    <span role="button" tabIndex={-1} aria-label={label} onClick={(event) => { event.stopPropagation(); onClose() }} onKeyDown={(event) => { if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); event.stopPropagation(); onClose() } }} className="code-studio-tab-close">
      {dirty && <span className="code-studio-tab-dirty" title="Unsaved changes" />}
      <X size={12} className="code-studio-tab-x" />
    </span>
  )
}

export function CodeStudioEditorTabs({ documents, activeId, onRequestClose, actions, previewTab, onSelectDocument }: CodeStudioEditorTabsProps) {
  const pinned = useCodeStudioStore((state) => state.pinnedDocuments)
  const multiline = useCodeStudioLspStore((state) => state.preferences.multilineTabs)
  const hasClosed = useCodeStudioStore((state) => (state.activeSessionId ? (state.closedDocuments[state.activeSessionId]?.length ?? 0) > 0 : false))
  const selectDocument = useCodeStudioStore((state) => state.selectDocument)
  const [menu, setMenu] = useState<{ x: number; y: number; document: GoIDEEditorDocument } | null>(null)
  const ordered = useMemo(() => orderTabs(documents, pinned), [documents, pinned])
  const listRef = useRef<HTMLDivElement>(null)
  const [scrollState, setScrollState] = useState<{ left: boolean; right: boolean }>({ left: false, right: false })
  useEffect(() => {
    const list = listRef.current
    if (!list || multiline) {
      setScrollState({ left: false, right: false })
      return
    }
    const update = () => {
      const left = list.scrollLeft > 4
      const right = list.scrollLeft + list.clientWidth < list.scrollWidth - 4
      setScrollState((prev) => (prev.left === left && prev.right === right ? prev : { left, right }))
    }
    update()
    list.addEventListener('scroll', update, { passive: true })
    const ro = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(update) : null
    ro?.observe(list)
    return () => {
      list.removeEventListener('scroll', update)
      ro?.disconnect()
    }
  }, [ordered.length, multiline, previewTab?.active])
  const scrollTabs = (delta: number) => {
    listRef.current?.scrollBy?.({ left: delta, behavior: 'smooth' })
  }
  // Keep keyboard navigation and resized editor groups centered on the selected file.
  useEffect(() => {
    const reveal = () => {
      const strip = listRef.current
      const selected = strip?.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]')
      if (!strip || !selected) return
      if (multiline) return selected.scrollIntoView?.({ inline: 'nearest', block: 'nearest' })
      const bounds = strip.getBoundingClientRect()
      const tab = selected.getBoundingClientRect()
      if (tab.left < bounds.left || tab.right > bounds.right) {
        const first = Array.from(strip.querySelectorAll<HTMLElement>('[role="tab"]')).find(item =>
          item.getBoundingClientRect().left >= tab.right - strip.clientWidth + 4)
        strip.scrollLeft += (tab.left < bounds.left ? tab.left : (first ?? selected).getBoundingClientRect().left) - bounds.left - 4
      }
    }
    reveal()
    const list = listRef.current
    if (!list || typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(reveal)
    observer.observe(list)
    return () => observer.disconnect()
  }, [activeId, previewTab?.active, multiline])
  useEffect(() => {
    const list = listRef.current
    if (!list || multiline) return
    const wheel = (event: WheelEvent) => {
      if (event.ctrlKey || event.metaKey || Math.abs(event.deltaX) >= Math.abs(event.deltaY) || list.scrollWidth <= list.clientWidth) return
      const scale = event.deltaMode === 1 ? 24 : event.deltaMode === 2 ? list.clientWidth : 1
      const next = Math.max(0, Math.min(list.scrollWidth - list.clientWidth, list.scrollLeft + event.deltaY * scale))
      if (next === list.scrollLeft) return
      event.preventDefault()
      list.scrollLeft = next
    }
    list.addEventListener('wheel', wheel, { passive: false })
    return () => list.removeEventListener('wheel', wheel)
  }, [multiline])
  const moveFocus = (event: KeyboardEvent<HTMLDivElement>) => {
    const keys: Record<string, number | undefined> = { ArrowRight: 1, ArrowLeft: -1 }
    const current = ordered.findIndex((item) => item.document.id === activeId)
    const next = event.key === 'Home' ? 0 : event.key === 'End' ? ordered.length - 1 : keys[event.key] === undefined ? -1 : current + (keys[event.key] as number)
    if (next < 0 || next >= ordered.length || current < 0) return
    event.preventDefault()
    selectDocument(ordered[next].document.id)
    onSelectDocument?.()
    requestAnimationFrame(() => listRef.current?.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]')?.focus())
  }
  const previewId = useCodeStudioStore((state) => (ordered[0] ? state.previewDocumentBySession[ordered[0].document.sessionId] ?? null : null))
  const qualifiers = useMemo(() => tabQualifiers(documents), [documents])

  const items = (target: GoIDEEditorDocument): ContextMenuItem[] => {
    const index = ordered.findIndex((item) => item.document.id === target.document.id)
    return [
      { id: 'pin', label: pinned[target.document.id] ? 'Unpin Tab' : 'Pin Tab', icon: Pin },
      { id: 'close', label: 'Close', shortcut: 'Ctrl+W', icon: X, separatorBefore: true },
      { id: 'closeOthers', label: 'Close Other Tabs', icon: SquareDashed, disabled: ordered.length < 2 },
      { id: 'closeRight', label: 'Close Tabs to the Right', icon: ArrowRightToLine, disabled: index === ordered.length - 1 },
      { id: 'closeAll', label: 'Close All Tabs', icon: Trash2 },
      { id: 'reopen', label: 'Reopen Closed Tab', icon: RotateCcw, shortcut: 'Ctrl+Shift+T', disabled: !hasClosed, disabledReason: 'No recently closed tabs', separatorBefore: true },
      { id: 'splitRight', label: 'Split Right', icon: Columns2, separatorBefore: true },
      { id: 'splitDown', label: 'Split Down', icon: Rows2 },
    ]
  }

  const run = (action: TabAction, target: GoIDEEditorDocument) => {
    setMenu(null)
    const store = useCodeStudioStore.getState()
    if (action === 'pin') return store.togglePinned(target.document.id)
    if (action === 'reopen') return void store.reopenClosedDocument()
    if (action === 'splitRight' || action === 'splitDown') {
      store.selectDocument(target.document.id)
      return store.setSplit(action === 'splitRight' ? 'right' : 'down')
    }
    const targets = documentsToClose(action, ordered, target, pinned)
    if (targets.length) onRequestClose(targets)
  }

  return (
    <div className={`code-studio-editor-tabbar flex min-w-0 shrink-0 items-stretch border-b border-border-1 ${multiline ? 'code-studio-editor-tabbar--multiline' : 'h-[32px]'}`}>
    {!multiline && scrollState.left && (
      <button type="button" onClick={() => scrollTabs(-180)} aria-label="Scroll tabs left" title="Scroll tabs left" className="grid w-6 shrink-0 place-items-center border-r border-border-1/70 text-text-3 hover:bg-surface-2 hover:text-text-1">
        <ChevronLeft size={13} />
      </button>
    )}
    <div ref={listRef} role="tablist" tabIndex={0} aria-label="Open files" onKeyDown={moveFocus} data-fade-left={scrollState.left || undefined} data-fade-right={scrollState.right || undefined} className="code-studio-editor-tablist flex min-w-0 flex-1 items-stretch overflow-x-auto px-1">
      {ordered.map((item) => {
        const active = item.document.id === activeId && !previewTab?.active
        const isPinned = !!pinned[item.document.id]
        const label = shortTabName(item.document.name, 36)
        const dot = item.document.name.lastIndexOf('.')
        const extension = dot > 0 && item.document.name.length - dot <= 8 ? item.document.name.slice(dot) : ''
        return (
          <button
            key={item.document.id}
            type="button"
            role="tab"
            aria-selected={active && !previewTab?.active}
            tabIndex={active ? 0 : -1}
            onClick={() => { selectDocument(item.document.id); onSelectDocument?.() }}
            onDoubleClick={() => {
              if (item.document.id === previewId) {
                useCodeStudioStore.setState((state) => ({ previewDocumentBySession: { ...state.previewDocumentBySession, [item.document.sessionId]: null } }))
              } else useCodeStudioStore.getState().toggleEditorMaximized()
            }}
            onAuxClick={(event) => { if (event.button === 1 && !isPinned) onRequestClose([item]) }}
            onContextMenu={(event) => { event.preventDefault(); setMenu({ x: event.clientX, y: event.clientY, document: item }) }}
            className="code-studio-tab group"
            title={`${item.document.relativePath}${item.document.id === previewId ? ' · Preview: double-click this tab to keep it open' : ' · Double-click to maximize editor'}`}
          >
            <CodeStudioFileIcon name={item.document.name} relativePath={item.document.relativePath} size={13} />
            {item.document.readOnly && <Lock size={11} className="shrink-0 text-text-4" />}
            <span className={`code-studio-tab-name ${item.document.id === previewId ? 'italic' : ''}`}><span className="code-studio-tab-stem">{extension ? label.slice(0, -extension.length) : label}</span>{extension && <span className="shrink-0">{extension}</span>}</span>
            {qualifiers[item.document.id] && <span className="shrink-0 text-[11px] text-text-4">{qualifiers[item.document.id]}</span>}
            {isPinned
              ? <span className="code-studio-tab-close" aria-label="Pinned">{item.dirty ? <span className="code-studio-tab-dirty" title="Unsaved changes" /> : <Pin size={11} className="rotate-45 text-text-3" />}</span>
              : <TabCloseButton label={`Close ${item.document.name}`} dirty={item.dirty} onClose={() => onRequestClose([item])} />}
          </button>
        )
      })}
      {previewTab && (
        <button type="button" role="tab" aria-selected={previewTab.active} onClick={previewTab.onSelect} className="code-studio-tab group" title={previewTab.label}>
          {previewTab.kind === 'commit' ? <GitCommitHorizontal size={15} aria-hidden /> : <Globe size={13} className="shrink-0 text-text-3" aria-hidden="true" />}
          <span className="truncate">{previewTab.label}</span>
          <TabCloseButton label={`Close ${previewTab.label}`} onClose={previewTab.onClose} />
        </button>
      )}
      {menu && <ContextMenu appearance="studio" x={menu.x} y={menu.y} items={items(menu.document)} onSelect={(id) => run(id as TabAction, menu.document)} onClose={() => setMenu(null)} />}
    </div>
    {!multiline && scrollState.right && (
      <button type="button" onClick={() => scrollTabs(180)} aria-label="Scroll tabs right" title="Scroll tabs right" className="grid w-6 shrink-0 place-items-center border-l border-border-1/70 text-text-3 hover:bg-surface-2 hover:text-text-1">
        <ChevronRight size={13} />
      </button>
    )}
    <CodeStudioOpenFilesSwitcher documents={ordered} activeId={previewTab?.active ? '' : activeId} onSelect={(id) => { selectDocument(id); onSelectDocument?.() }} />
    {actions}
    </div>
  )
}
