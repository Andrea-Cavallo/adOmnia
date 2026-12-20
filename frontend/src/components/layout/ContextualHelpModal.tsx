import { useEffect, useMemo, useRef, useState, type ElementType } from 'react'
import {
  Activity,
  BookOpen,
  Box,
  Code2,
  Database,
  Home,
  Keyboard,
  Lightbulb,
  ListChecks,
  Radio,
  Send,
  Workflow,
  X,
} from 'lucide-react'
import { useAppStore } from '@/stores/app'
import { useTabsStore } from '@/stores/tabs'
import { useTranslationLanguage } from '@/lib/lazyTranslations'
import {
  getAllHelpGuides,
  getHelpGuide,
  resolveHelpSectionId,
  type HelpSectionId,
} from '@/lib/contextualHelpGuides'
import { cn } from '@/lib/utils'

export interface ContextualHelpModalProps {
  open: boolean
  onClose: () => void
  initialSection?: HelpSectionId
}

const SECTION_ICONS: Record<HelpSectionId, ElementType> = {
  hub: Home,
  'code-studio': Code2,
  'performance-lab': Activity,
  'diagram-studio': Workflow,
  'api-workspace': Send,
  'database-studio': Database,
  'broker-studio': Radio,
  'docker-lab': Box,
}

export function openContextualHelp(section?: HelpSectionId): void {
  document.dispatchEvent(new CustomEvent('adomnia:open-help', { detail: section }))
}

export function ContextualHelpModal({ open, onClose, initialSection }: ContextualHelpModalProps) {
  const activeRail = useAppStore((s) => s.activeRail)
  const activeTabTool = useTabsStore((s) => {
    const active = s.tabs.find((tab) => tab.id === s.activeTabId)
    return active?.tool
  })
  const lang = useTranslationLanguage()
  const isItalian = lang === 'it'

  const detectedSection = useMemo(
    () => initialSection ?? resolveHelpSectionId(activeRail, activeTabTool),
    [initialSection, activeRail, activeTabTool],
  )

  const [selectedId, setSelectedId] = useState<HelpSectionId>(detectedSection)
  const [wasOpen, setWasOpen] = useState(open)
  const closeButtonRef = useRef<HTMLButtonElement>(null)

  if (open !== wasOpen) {
    setWasOpen(open)
    if (open) setSelectedId(detectedSection)
  }

  useEffect(() => {
    if (!open) return
    closeButtonRef.current?.focus()
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault()
        event.stopPropagation()
        onClose()
      }
    }
    window.addEventListener('keydown', onKeyDown, true)
    return () => window.removeEventListener('keydown', onKeyDown, true)
  }, [open, onClose])

  const guides = useMemo(() => getAllHelpGuides(lang), [lang])
  const guide = useMemo(() => getHelpGuide(selectedId, lang), [selectedId, lang])

  if (!open) return null

  const ActiveIcon = SECTION_ICONS[guide.id] ?? BookOpen

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4 backdrop-blur-[2px]"
      data-testid="contextual-help-backdrop"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose()
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="contextual-help-title"
        data-testid="contextual-help-modal"
        data-active-section={guide.id}
        className="flex h-[min(82vh,680px)] w-full max-w-4xl overflow-hidden rounded-xl border border-border-1 bg-surface-1 text-text-1 shadow-2xl"
      >
        <aside
          aria-label={isItalian ? 'Sezioni guida' : 'Guide sections'}
          className="hidden w-56 shrink-0 flex-col border-r border-border-1 bg-surface-0/70 sm:flex"
        >
          <div className="flex items-center gap-2 border-b border-border-1 px-4 py-3.5">
            <BookOpen size={15} className="text-accent" />
            <span className="text-xs font-semibold uppercase tracking-[0.12em] text-text-2">
              {isItalian ? 'Guida How-To' : 'How-To Guide'}
            </span>
          </div>
          <nav className="flex-1 overflow-y-auto p-2 space-y-0.5">
            {guides.map((item) => {
              const Icon = SECTION_ICONS[item.id] ?? BookOpen
              const isSelected = item.id === guide.id
              const isCurrent = item.id === detectedSection
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => setSelectedId(item.id)}
                  aria-current={isSelected ? 'page' : undefined}
                  className={cn(
                    'flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left text-xs transition-colors',
                    isSelected
                      ? 'bg-surface-2 font-medium text-text-1 ring-1 ring-border-2'
                      : 'text-text-3 hover:bg-surface-2/60 hover:text-text-1',
                  )}
                >
                  <Icon size={14} className={isSelected ? 'shrink-0 text-accent' : 'shrink-0 text-text-3'} />
                  <span className="flex-1 truncate">{item.title}</span>
                  {isCurrent && (
                    <span className="rounded bg-accent/15 px-1.5 py-0.5 text-[10px] font-medium text-accent">
                      {isItalian ? 'Attiva' : 'Current'}
                    </span>
                  )}
                </button>
              )
            })}
          </nav>
          <div className="border-t border-border-1 px-4 py-2.5 text-[11px] text-text-3">
            <kbd className="rounded border border-border-2 bg-surface-2 px-1.5 py-0.5 font-mono text-[10px] text-text-2">
              Shift+?
            </kbd>{' '}
            {isItalian ? 'per aprire ovunque' : 'to open anywhere'}
          </div>
        </aside>

        <div className="flex min-w-0 flex-1 flex-col">
          <header className="flex items-start justify-between gap-3 border-b border-border-1 px-5 py-4">
            <div className="flex min-w-0 items-start gap-3">
              <div className="mt-0.5 flex h-9 w-9 shrink-0 items-center justify-center rounded-lg border border-border-2 bg-surface-2 text-accent">
                <ActiveIcon size={18} />
              </div>
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  <h2 id="contextual-help-title" className="text-base font-semibold text-text-1">
                    {guide.title}
                  </h2>
                  {guide.id === detectedSection && (
                    <span className="rounded-full bg-accent/15 px-2 py-0.5 text-[10px] font-medium text-accent">
                      {isItalian ? 'Sezione attiva' : 'Active section'}
                    </span>
                  )}
                </div>
                <p className="mt-0.5 text-xs text-text-3">{guide.tagline}</p>
              </div>
            </div>
            <button
              ref={closeButtonRef}
              type="button"
              onClick={onClose}
              aria-label={isItalian ? 'Chiudi guida' : 'Close guide'}
              title={isItalian ? 'Chiudi (Esc)' : 'Close (Esc)'}
              className="flex h-7 w-7 shrink-0 items-center justify-center rounded-md text-text-3 transition-colors hover:bg-surface-2 hover:text-text-1"
            >
              <X size={15} />
            </button>
          </header>

          <div className="flex gap-1.5 overflow-x-auto border-b border-border-1 bg-surface-0/60 px-4 py-2 sm:hidden">
            {guides.map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => setSelectedId(item.id)}
                className={cn(
                  'shrink-0 rounded-md px-2.5 py-1 text-xs transition-colors',
                  item.id === guide.id
                    ? 'bg-accent/15 font-medium text-accent'
                    : 'bg-surface-2 text-text-3 hover:text-text-1',
                )}
              >
                {item.title}
              </button>
            ))}
          </div>

          <div className="flex-1 overflow-y-auto px-5 py-4 space-y-5">
            <section className="rounded-lg border border-border-1 bg-surface-2/50 px-4 py-3">
              <div className="text-[11px] font-semibold uppercase tracking-[0.1em] text-text-3">
                {isItalian ? 'Scopo della sezione' : 'What this section is for'}
              </div>
              <p className="mt-1.5 text-xs leading-relaxed text-text-1">{guide.purpose}</p>
            </section>

            <section>
              <div className="mb-2.5 flex items-center gap-2 text-xs font-semibold uppercase tracking-[0.1em] text-text-2">
                <ListChecks size={14} className="text-accent" />
                <span>{isItalian ? 'Flusso passo-passo' : 'Step-by-step workflow'}</span>
              </div>
              <ol className="space-y-2.5">
                {guide.steps.map((step, index) => (
                  <li
                    key={step.title}
                    className="flex items-start gap-3 rounded-lg border border-border-1 bg-surface-0/40 px-3.5 py-2.5"
                  >
                    <span className="mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-accent/15 font-mono text-[11px] font-semibold text-accent">
                      {index + 1}
                    </span>
                    <div className="min-w-0">
                      <div className="text-xs font-semibold text-text-1">{step.title}</div>
                      <p className="mt-0.5 text-xs leading-relaxed text-text-3">{step.detail}</p>
                    </div>
                  </li>
                ))}
              </ol>
            </section>

            <section>
              <div className="mb-2.5 flex items-center gap-2 text-xs font-semibold uppercase tracking-[0.1em] text-text-2">
                <Keyboard size={14} className="text-accent" />
                <span>{isItalian ? 'Scorciatoie da tastiera principali' : 'Main keyboard shortcuts'}</span>
              </div>
              <div className="grid grid-cols-1 gap-2 md:grid-cols-2">
                {guide.shortcuts.map((shortcut) => (
                  <div
                    key={shortcut.keys + '-' + shortcut.label}
                    className="flex items-center justify-between gap-3 rounded-lg border border-border-1 bg-surface-0/40 px-3 py-2"
                  >
                    <span className="text-xs text-text-2">{shortcut.label}</span>
                    <kbd className="shrink-0 rounded border border-border-2 bg-surface-2 px-1.5 py-0.5 font-mono text-[11px] text-text-1">
                      {shortcut.keys}
                    </kbd>
                  </div>
                ))}
              </div>
            </section>

            <section>
              <div className="mb-2.5 flex items-center gap-2 text-xs font-semibold uppercase tracking-[0.1em] text-text-2">
                <Lightbulb size={14} className="text-accent" />
                <span>{isItalian ? 'Consigli pratici' : 'Practical tips'}</span>
              </div>
              <ul className="space-y-2">
                {guide.tips.map((tip) => (
                  <li
                    key={tip}
                    className="flex items-start gap-2.5 rounded-lg border border-border-1 bg-surface-2/35 px-3.5 py-2.5 text-xs leading-relaxed text-text-2"
                  >
                    <span className="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full bg-accent" />
                    <span>{tip}</span>
                  </li>
                ))}
              </ul>
            </section>
          </div>
        </div>
      </div>
    </div>
  )
}
