import { useEffect, useRef } from 'react'
import { cn } from '@/lib/utils'
import { useKnownUiTranslation } from '@/lib/uiI18n'
import { useAiStudioStore, type AiStudioSection } from '@/stores/aiStudio'
import { AiConnectionsSection } from '@/components/ai/AiConnectionsSection'
import { AiRequestsSection } from '@/components/ai/AiRequestsSection'
import { AiAgentSection } from '@/components/ai/AiAgentSection'
import { AiStressSection } from '@/components/ai/AiStressSection'

const SECTIONS: { id: AiStudioSection; label: string }[] = [
  { id: 'requests', label: 'AI Requests' },
  { id: 'connections', label: 'Connections' },
  { id: 'agent', label: 'Agent' },
  { id: 'stress', label: 'Stress Test' },
]

/**
 * AI Studio tool tab: saved AI requests, their connections, the agent mode
 * chat and the AI stress runner, one section at a time.
 */
export function AiStudioPanel() {
  const tr = useKnownUiTranslation()
  const section = useAiStudioStore((s) => s.section)
  const setSection = useAiStudioStore((s) => s.setSection)
  const loadConnections = useAiStudioStore((s) => s.loadConnections)
  const loadRequests = useAiStudioStore((s) => s.loadRequests)
  const tabRefs = useRef<Record<string, HTMLButtonElement | null>>({})

  useEffect(() => {
    void loadConnections()
    void loadRequests()
  }, [loadConnections, loadRequests])

  useEffect(() => {
    // Polling lives only while the panel is mounted: unmounting the tab mid-run
    // stops the interval, remounting resumes it while the run is still active.
    const store = useAiStudioStore.getState()
    store.resumeStressPolling()
    return () => store.stopStressPolling()
  }, [])

  const onTabListKeyDown = (event: React.KeyboardEvent<HTMLElement>) => {
    if (event.key !== 'ArrowRight' && event.key !== 'ArrowLeft') return
    event.preventDefault()
    const index = SECTIONS.findIndex((item) => item.id === section)
    const step = event.key === 'ArrowRight' ? 1 : -1
    const next = SECTIONS[(index + step + SECTIONS.length) % SECTIONS.length]
    setSection(next.id)
    tabRefs.current[next.id]?.focus()
  }

  return (
    <div className="flex h-full min-h-0 flex-col bg-surface-0 text-text-1">
      <header className="flex items-center gap-4 border-b border-border-1 px-4 py-2">
        <h2 className="text-sm font-semibold">{tr('AI Studio')}</h2>
        <nav
          className="flex items-center gap-1"
          role="tablist"
          aria-label={tr('AI Studio sections')}
          onKeyDown={onTabListKeyDown}
        >
          {SECTIONS.map((item) => (
            <button
              key={item.id}
              ref={(element) => { tabRefs.current[item.id] = element }}
              role="tab"
              aria-selected={section === item.id}
              tabIndex={section === item.id ? 0 : -1}
              onClick={() => setSection(item.id)}
              className={cn(
                'rounded-md px-3 py-1.5 text-xs transition-colors',
                section === item.id
                  ? 'bg-accent text-accent-foreground'
                  : 'text-text-3 hover:bg-surface-2 hover:text-text-1',
              )}
            >
              {tr(item.label)}
            </button>
          ))}
        </nav>
      </header>
      <div className="min-h-0 flex-1 overflow-hidden">
        {section === 'requests' && <AiRequestsSection />}
        {section === 'connections' && <AiConnectionsSection />}
        {section === 'agent' && <AiAgentSection />}
        {section === 'stress' && <AiStressSection />}
      </div>
    </div>
  )
}
