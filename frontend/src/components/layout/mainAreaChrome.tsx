import { useState, useEffect, useRef } from 'react'
import { ArrowLeft, Plus, X } from 'lucide-react'
import { useAppStore } from '@/stores/app'
import { useCollectionsStore } from '@/stores/collections'
import { useT } from '@/lib/i18n'
import { useNavigationTranslation, useUiTranslation } from '@/lib/uiI18n'

export function PanelSkeleton() {
  const tr = useUiTranslation()
  return (
    <div className="flex-1 flex items-center justify-center text-text-3">
      <div className="flex flex-col items-center gap-2">
        <div className="w-5 h-5 border-2 border-text-3 border-t-transparent rounded-full animate-spin" />
        <span className="text-xs">{tr('Loading…')}</span>
      </div>
    </div>
  )
}

export function PanelHeader({ titleKey }: { titleKey?: string }) {
  const tr = useUiTranslation()
  const nav = useNavigationTranslation()
  const goBack = useAppStore((s) => s.goBack)
  const setActiveRail = useAppStore((s) => s.setActiveRail)
  const activeRail = useAppStore((s) => s.activeRail)
  const hasHistory = useAppStore((s) => s.railHistory.length > 0)
  const workspaces = useCollectionsStore((s) => s.workspaces)
  const activeWorkspaceId = useCollectionsStore((s) => s.activeWorkspaceId)
  const t = useT()
  const [workspaceMenu, setWorkspaceMenu] = useState<{ x: number; y: number } | null>(null)
  const workspaceMenuRef = useRef<HTMLDivElement>(null)
  // The API Workspace home shows the live workspace name; other panels use their i18n title.
  const label = activeRail === 'collections'
    ? (workspaces.find((w) => w.id === activeWorkspaceId)?.name ?? tr('Workspace'))
    : titleKey && titleKey in t.rail
      ? t.rail[titleKey as keyof typeof t.rail]
      : nav(titleKey || '')

  useEffect(() => {
    if (!workspaceMenu) return
    const close = (event: MouseEvent) => {
      if (!workspaceMenuRef.current?.contains(event.target as Node)) setWorkspaceMenu(null)
    }
    document.addEventListener('mousedown', close)
    return () => document.removeEventListener('mousedown', close)
  }, [workspaceMenu])

  return (
    <div
      data-workspace-panel-header="true"
      data-workspace-panel-kind={activeRail}
      role="toolbar"
      tabIndex={0}
      onContextMenu={(event) => {
        if (activeRail !== 'collections') return
        event.preventDefault()
        setWorkspaceMenu({ x: event.clientX, y: event.clientY })
      }}
      onKeyDown={(event) => {
        if (activeRail !== 'collections' || (event.key !== 'ContextMenu' && !(event.shiftKey && event.key === 'F10'))) return
        event.preventDefault()
        const rect = event.currentTarget.getBoundingClientRect()
        setWorkspaceMenu({ x: rect.left + 16, y: rect.bottom - 4 })
      }}
      className="h-10 flex items-center gap-2 px-3 border-b border-border-1 bg-surface-1 flex-shrink-0"
    >
      <button
        onClick={goBack}
        disabled={!hasHistory}
        title={tr('Back (Alt + ←)')}
        className="h-6 w-6 flex items-center justify-center rounded text-text-3 hover:text-text-1 hover:bg-surface-3 transition-colors disabled:opacity-30 disabled:cursor-not-allowed"
      >
        <ArrowLeft size={13} />
      </button>
      <span className="flex-1 px-1 text-[11px] font-semibold uppercase tracking-[0.12em] text-text-2">{label}</span>
      <button
        onClick={() => {
          if (hasHistory) goBack()
          // The API Workspace is the default home, so close it to the Welcome
          // screen; every other panel closes back to the API Workspace.
          else setActiveRail(activeRail === 'collections' ? 'welcome' : 'collections')
        }}
        title={tr('Close panel')}
        className="h-6 w-6 flex items-center justify-center rounded text-text-3 hover:text-text-1 hover:bg-surface-3 transition-colors"
      >
        <X size={12} />
      </button>
      {workspaceMenu && (
        <div
          ref={workspaceMenuRef}
          role="menu"
          className="fixed z-50 w-52 overflow-hidden rounded-md border border-border-1 bg-surface-1 py-1 shadow-xl"
          style={{ left: workspaceMenu.x, top: workspaceMenu.y }}
        >
          <button
            type="button"
            role="menuitem"
            onClick={() => {
              document.dispatchEvent(new CustomEvent('adomnia:new-quick-request'))
              setWorkspaceMenu(null)
            }}
            className="flex w-full items-center gap-2 px-3 py-1.5 text-left text-xs text-text-3 transition-colors hover:bg-surface-2 hover:text-text-1"
          >
            <Plus size={12} /> {tr('New Request')}
          </button>
        </div>
      )}
    </div>
  )
}
