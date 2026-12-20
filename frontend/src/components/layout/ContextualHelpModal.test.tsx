// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useAppStore } from '@/stores/app'
import { useTabsStore } from '@/stores/tabs'
import { blankRequest } from '@/lib/types'
import {
  HELP_SECTION_IDS,
  getHelpGuide,
  resolveHelpSectionId,
} from '@/lib/contextualHelpGuides'
import { ContextualHelpModal } from './ContextualHelpModal'
import { AppSidebar } from './AppSidebar'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

let container: HTMLDivElement | null = null

afterEach(() => {
  container?.remove()
  container = null
  useTabsStore.setState({ tabs: [], activeTabId: null })
  useAppStore.setState({ activeRail: 'welcome' })
})

describe('contextualHelpGuides', () => {
  it('provides complete guides for all 8 core sections in English and Italian', () => {
    expect(HELP_SECTION_IDS).toEqual([
      'hub',
      'code-studio',
      'performance-lab',
      'diagram-studio',
      'api-workspace',
      'database-studio',
      'broker-studio',
      'docker-lab',
    ])

    for (const lang of ['en', 'it']) {
      for (const id of HELP_SECTION_IDS) {
        const guide = getHelpGuide(id, lang)
        expect(guide.id).toBe(id)
        expect(guide.title.length).toBeGreaterThan(2)
        expect(guide.purpose.length).toBeGreaterThan(20)
        expect(guide.steps.length).toBeGreaterThanOrEqual(4)
        expect(guide.shortcuts.length).toBeGreaterThanOrEqual(3)
        expect(guide.tips.length).toBeGreaterThanOrEqual(3)
      }
    }
  })

  it('documents warm-up, SLO, baseline, scripts, pprof, and MCP in Performance Lab', () => {
    for (const lang of ['en', 'it']) {
      const guide = getHelpGuide('performance-lab', lang)
      const joined = [
        guide.purpose,
        ...guide.steps.flatMap((s) => [s.title, s.detail]),
        ...guide.tips,
      ].join(' ').toLowerCase()
      expect(joined).toContain('warm-up')
      expect(joined).toContain('slo')
      expect(joined).toContain('baseline')
      expect(joined).toContain('script')
      expect(joined).toContain('pprof')
      expect(joined).toContain('mcp')
    }
  })

  it('resolves every primary rail and detects Performance Lab tabs inside collections', () => {
    expect(resolveHelpSectionId('welcome')).toBe('hub')
    expect(resolveHelpSectionId('codestudio')).toBe('code-studio')
    expect(resolveHelpSectionId('collections')).toBe('api-workspace')
    expect(resolveHelpSectionId('collections', 'performance')).toBe('performance-lab')
    expect(resolveHelpSectionId('diagrams')).toBe('diagram-studio')
    expect(resolveHelpSectionId('database')).toBe('database-studio')
    expect(resolveHelpSectionId('broker')).toBe('broker-studio')
    expect(resolveHelpSectionId('dockerlab')).toBe('docker-lab')
    expect(resolveHelpSectionId('settings')).toBe('hub')
  })
})

describe('ContextualHelpModal', () => {
  it('opens on Performance Lab when the active tab is a performance tool tab, allows switching sections, and closes on Escape', () => {
    useAppStore.setState({ activeRail: 'collections' })
    useTabsStore.setState({
      tabs: [{ id: 'perf-1', request: blankRequest(), response: null, loading: false, dirty: false, tool: 'performance' }],
      activeTabId: 'perf-1',
    })

    const onClose = vi.fn()
    container = document.createElement('div')
    document.body.append(container)
    const root = createRoot(container)
    act(() => root.render(<ContextualHelpModal open onClose={onClose} />))

    const modal = container.querySelector('[data-testid="contextual-help-modal"]')
    expect(modal).not.toBeNull()
    expect(modal?.getAttribute('data-active-section')).toBe('performance-lab')
    expect(container.textContent).toContain('Performance Lab')
    expect(container.textContent).toContain('SLO')

    const dockerButton = [...container.querySelectorAll('button')].find((btn) =>
      btn.textContent?.includes('Docker Lab'),
    )
    expect(dockerButton).toBeDefined()
    act(() => dockerButton!.click())
    expect(modal?.getAttribute('data-active-section')).toBe('docker-lab')

    act(() => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    })
    expect(onClose).toHaveBeenCalledTimes(1)

    act(() => root.unmount())
  })

  it('AppSidebar exposes a ? help button that dispatches adomnia:open-help', () => {
    container = document.createElement('div')
    document.body.append(container)
    const root = createRoot(container)
    act(() => root.render(<AppSidebar />))

    const listener = vi.fn()
    document.addEventListener('adomnia:open-help', listener)

    const helpButton = container.querySelector<HTMLButtonElement>('[data-testid="sidebar-help-button"]')
    expect(helpButton).not.toBeNull()
    act(() => helpButton!.click())
    expect(listener).toHaveBeenCalledTimes(1)

    document.removeEventListener('adomnia:open-help', listener)
    act(() => root.unmount())
  })
})
