import { useRef, useState } from 'react'
import { showModule } from '@/lib/moduleRouting'
import { AppLogo } from '@/components/ui/AppLogo'
import { useAppStore } from '@/stores/app'
import { Menu } from 'lucide-react'
import type { GoIDERecentProject } from '@/lib/code-studio-api'
import type { CodeStudioCommandId } from './codeStudioCommands'
import { activeCodeStudioEditor } from './codeStudioEditorRegistry'
import { CodeStudioCommandMenu, type CodeStudioCommandState } from './CodeStudioCommandMenu'
import type { MenuLanguageContext } from './codeStudioMenuModel'

export type { CodeStudioCommandState }

interface CodeStudioMenuBarProps {
  state: CodeStudioCommandState
  /** Active editor language and detected units: read when the menu opens. */
  languageContext: () => MenuLanguageContext
  recentProjects: GoIDERecentProject[]
  openProjectPaths: string[]
  onCommand: (id: CodeStudioCommandId) => void
  onOpenRecent: (path: string) => void
}

export function CodeStudioMenuBar({ state, languageContext, recentProjects, openProjectPaths, onCommand, onOpenRecent }: CodeStudioMenuBarProps) {
  const railHidden = useAppStore((store) => store.codeStudioRailHidden)
  const [open, setOpen] = useState<{ x: number; y: number; context: MenuLanguageContext } | null>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const close = (restoreFocus: boolean) => {
    setOpen(null)
    // Back where the user was typing; the ☰ button only without an editor.
    if (restoreFocus) (activeCodeStudioEditor() ?? trigger.current)?.focus()
  }

  return (
    <>
      {/* Con la rail di adOmnia nascosta il logo resta l'unica via per tornare all'hub. */}
      {railHidden && (
        <button type="button" onClick={() => showModule('welcome')} title="Back to the adOmnia hub" aria-label="Back to the adOmnia hub" className="code-studio-icon-button code-studio-brand-button h-9 w-9">
          <AppLogo decorative className="h-8 w-8 object-contain" />
        </button>
      )}
      <button
        type="button"
        ref={trigger}
        data-csm-trigger
        aria-label="Main menu"
        title="Main menu: commands, languages and search"
        aria-haspopup="dialog"
        aria-expanded={!!open}
        onClick={(event) => {
          if (open) return close(false)
          const rect = event.currentTarget.getBoundingClientRect()
          setOpen({ x: rect.left, y: rect.bottom + 6, context: languageContext() })
        }}
        className={`code-studio-icon-button h-8 w-8 ${open ? 'is-active' : ''}`}
      >
        <Menu size={17} strokeWidth={1.8} />
      </button>
      {open && (
        <CodeStudioCommandMenu
          anchor={open}
          state={state}
          context={open.context}
          recentProjects={recentProjects}
          openProjectPaths={openProjectPaths}
          onCommand={onCommand}
          onOpenRecent={onOpenRecent}
          onClose={close}
        />
      )}
    </>
  )
}
