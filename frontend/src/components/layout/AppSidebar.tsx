import { lazy, Suspense, useMemo, useState, type CSSProperties } from 'react'
import { Home, Hexagon, Puzzle, Info, Search, Settings, Wrench } from 'lucide-react'
import { validAccent } from '@/lib/accentPalette'
import { DEFAULT_SIGNAL_COLOR } from '@/components/settings/AccentColorSetting'
import { getFeatureLabel, visibleRailCategories } from '@/lib/featureRegistry'
import { useAppStore, type RailItem } from '@/stores/app'
import { useSettingsStore } from '@/stores/settings'
import { useNavigationTranslation, useUiTranslation, type UiMessage } from '@/lib/uiI18n'
import { useTranslationLanguage } from '@/lib/lazyTranslations'
import { CATEGORY_ICONS, FEATURE_ICONS } from './Rail'
import { HubBranchedMenu, type BranchSection } from './HubBranchedMenu'
import './AppSidebar.css'

const Extensions = lazy(() => import('@/components/code-studio/CodeStudioExtensionsDialog').then(m => ({ default: m.CodeStudioExtensionsDialog })))

const PRIMARY = ['development', 'api', 'data', 'protocols']
const SECTION_LABELS: Record<string, string> = { data: 'Database', protocols: 'Messaging', api: 'API Core' }

function openSettings(section?: 'about') {
  // La sezione richiesta sopravvive al montaggio lazy del pannello Settings.
  if (section) try { sessionStorage.setItem('adomnia.settings.requested-section', section) } catch { /* solo navigazione */ }
  useAppStore.getState().setActiveRail('settings')
  if (section) window.requestAnimationFrame(() => document.dispatchEvent(new CustomEvent('adomnia:open-settings-section', { detail: section })))
}

/** Which categories run a background service, so the closed rail still shows it with a dot. */
function useRunningSections(): Record<string, boolean> {
  const mock = useAppStore((s) => s.mockRunning)
  const proxy = useAppStore((s) => s.proxyRunning)
  const ws = useAppStore((s) => s.websocketRunning)
  const sse = useAppStore((s) => s.sseRunning)
  const browser = useAppStore((s) => s.browserRunning)
  return { api: mock || proxy, protocols: ws || sse, tools: browser }
}

/**
 * The one navigation of the app, on every screen (Hub, API Core, Code Studio…): a 64 px rail
 * on the left. The logo opens it and the page slides aside; the logo again, or choosing a
 * destination, closes it back to the rail.
 */
export function AppSidebar() {
  const tr = useUiTranslation()
  const t = (text: string) => tr(text as UiMessage) || text
  const nav = useNavigationTranslation()
  const extensionsLabel = useTranslationLanguage() === 'it' ? 'Estensioni' : t('Extensions')
  const activeRail = useAppStore((state) => state.activeRail)
  const setActiveRail = useAppStore((state) => state.setActiveRail)
  const flags = useSettingsStore((state) => state.settings.features)
  const signal = useSettingsStore((state) => state.settings.appearance.signalColor)
  const running = useRunningSections()
  const [expanded, setExpanded] = useState(false)
  const [extensionSession, setExtensionSession] = useState<string | null>(null)

  const categories = useMemo(() => {
    const visible = visibleRailCategories(flags)
    const tools = visible.filter(cat => !PRIMARY.includes(cat.key))
    return [
      ...PRIMARY.flatMap(key => visible.filter(cat => cat.key === key)),
      ...(tools.length ? [{ key: 'tools', label: 'Tools', directItem: undefined, groups: tools.flatMap(cat => cat.groups) }] : []),
    ]
  }, [flags])

  // Choosing a destination puts the rail back to the side.
  const go = (id: RailItem) => { setActiveRail(id); setExpanded(false) }
  const sections: BranchSection[] = [
    { key: 'hub', label: 'Hub', icon: Home, current: activeRail === 'welcome', onSelect: () => go('welcome') },
    ...categories.map((cat): BranchSection => {
      const icon = cat.key === 'tools' ? Hexagon : CATEGORY_ICONS[cat.key] ?? Wrench
      const label = cat.key === 'tools' ? t('Tools') : SECTION_LABELS[cat.key] ?? nav(cat.label)
      const items = cat.groups.flatMap((group) => group.items)
      const current = items.some((item) => item.id === activeRail)
      const direct = cat.directItem ?? (items.length === 1 ? items[0].id : undefined)
      const base = { key: cat.key, label, icon, current, running: running[cat.key] }
      if (direct) return { ...base, onSelect: () => go(direct) }
      return {
        ...base,
        children: items.map((item) => ({ id: item.id, label: nav(item.label ?? getFeatureLabel(item.id)), icon: FEATURE_ICONS[item.id] ?? Wrench, current: item.id === activeRail, onSelect: () => go(item.id) })),
      }
    }),
    { key: 'extensions', label: extensionsLabel, icon: Puzzle, onSelect: async () => {
      setExpanded(false)
      const { useCodeStudioStore } = await import('@/stores/codeStudio')
      setExtensionSession(useCodeStudioStore.getState().activeSessionId ?? '')
    } },
  ]

  return (
    <aside className="hub-side" data-app-rail data-expanded={expanded || undefined} style={{ '--hub-signal': validAccent(signal) ? signal : DEFAULT_SIGNAL_COLOR } as CSSProperties}>
      <button type="button" className="hub-brand" aria-label={t('Primary navigation')} aria-expanded={expanded} title={t('adOmnia')} onClick={() => setExpanded(value => !value)} />
      <HubBranchedMenu sections={sections} label={t('Primary navigation')} onExpand={() => setExpanded(true)} />
      {extensionSession !== null && <Suspense fallback={null}><Extensions open sessionId={extensionSession} onClose={() => setExtensionSession(null)} /></Suspense>}
      <nav className="hub-nav hub-nav-foot" aria-label={t('Settings')}>
        <button type="button" onClick={() => { setExpanded(false); document.dispatchEvent(new CustomEvent('adomnia:open-palette')) }} title={nav('Search all tools')}><Search size={20} strokeWidth={1.6} /><span>{nav('Search all tools')}</span></button>
        <button type="button" aria-current={activeRail === 'settings' ? 'page' : undefined} onClick={() => { setExpanded(false); openSettings() }} title={t('Settings')}><Settings size={20} strokeWidth={1.6} /><span>{t('Settings')}</span></button>
        <button type="button" onClick={() => { setExpanded(false); openSettings('about') }} title={t('About')}><Info size={20} strokeWidth={1.6} /><span>{t('About')}</span></button>
      </nav>
    </aside>
  )
}
