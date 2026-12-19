import { create } from 'zustand'
import { useSettingsStore } from '@/stores/settings'
import type { RoutedToolFile } from '@/lib/globalFileRouter'
import { normalizeRailItem, type RailItem } from '@/lib/navigation'
import { initialRailFromMemento, saveUiSessionMemento } from '@/lib/uiSessionMemento'
import { markStartup } from '@/lib/startupPerformance'

export type { RailItem } from '@/lib/navigation'

// Canonical Cmd/Ctrl+1..7 quick-navigation targets, ordered by expected daily
// use — core tools first, advanced-only tools last. This is deliberately NOT a
// 1:1 mapping of the rail categories in components/layout/Rail.tsx: categories
// without a frequently-used entry point (Diagram Studio) have no shortcut.
// Entries gated behind "Show advanced features" are marked below.
export const RAIL_QUICK_NAV: RailItem[] = [
  'collections', // 1 - API Core
  'websocket',   // 2 - Protocols
  'jsonviewer',  // 3 - Power Tools · JSON Studio
  'powertools',  // 4 - Power Tools · Utilities
  'browser',     // 5 - Browser Debug   (advanced)
  'database',    // 6 - Local Data      (advanced)
  'codestudio',       // 7 - Project tools
]

interface AppState {
  activeRail: RailItem
  railHistory: RailItem[]
  devToolsVisible: boolean
  mockRunning: boolean
  proxyRunning: boolean
  websocketRunning: boolean
  sseRunning: boolean
  browserRunning: boolean
  pendingFileImport: RoutedToolFile | null
  /** Code Studio a tutta finestra: nasconde rail, intestazione e status bar di adOmnia (solo mentre Code Studio è attivo). */
  codeStudioMaximized: boolean
  /** Finestra principale senza barra di sistema: Code Studio massimizzato usa la sua toolbar come barra del titolo. */
  appWindowChrome: boolean
  setAppWindowChrome: (enabled: boolean) => void
  toggleCodeStudioMaximized: () => void
  /** Zen Mode: solo il codice. Implica Code Studio a tutta finestra; vale solo mentre Code Studio è attivo. */
  codeStudioZen: boolean
  /** Rail di adOmnia nascosta mentre Code Studio è attivo (tasto nella toolbar di Code Studio). */
  codeStudioRailHidden: boolean
  toggleCodeStudioRail: () => void
  setCodeStudioZen: (zen: boolean) => void
  setActiveRail: (rail: RailItem) => void
  /** Panels kept mounted (hidden) once visited, so switching tools never loses their state. */
  keptPanels: RailItem[]
  keepPanel: (rail: RailItem) => void
  /** Split Debug View: Code Studio and the API workspace side by side. */
  splitView: boolean
  setSplitView: (split: boolean) => void
  /** Third pane of the split (Database, Broker, Logs): shown next to code and request, null when absent. */
  splitAuxiliary: RailItem | null
  setSplitAuxiliary: (rail: RailItem | null) => void
  /** Which pair the split shows: the API request beside code, or Diagram Studio beside code. */
  splitPair: 'api' | 'diagram'
  setSplitPair: (pair: 'api' | 'diagram') => void
  queueFileImport: (file: RoutedToolFile) => void
  consumeFileImport: (kind: RoutedToolFile['kind']) => RoutedToolFile | null
  goBack: () => void
  toggleSidebar: () => void
  toggleDevTools: () => void
  setMockRunning: (v: boolean) => void
  setProxyRunning: (v: boolean) => void
  setWebsocketRunning: (v: boolean) => void
  setSseRunning: (v: boolean) => void
  setBrowserRunning: (v: boolean) => void
}

const initialRail = initialRailFromMemento()
markStartup('startup:memento-restored')

function rememberActiveRail(rail: RailItem): void {
  // Only the main window decides where adOmnia reopens: module and project windows share this storage.
  if (typeof window !== 'undefined' && new URLSearchParams(window.location?.search ?? '').get('window')) return
  const general = useSettingsStore.getState().settings.general
  saveUiSessionMemento(
    rail,
    general.startupBehavior,
    normalizeRailItem(general.defaultStartupRail) ?? 'collections',
  )
}

export const useAppStore = create<AppState>((set, get) => ({
  activeRail: initialRail,
  railHistory: [],
  devToolsVisible: false,
  mockRunning: false,
  proxyRunning: false,
  websocketRunning: false,
  sseRunning: false,
  browserRunning: false,
  pendingFileImport: null,
  // Code Studio si apre a tutto schermo come un IDE; il logo aO o il tasto restore riportano la rail.
  codeStudioMaximized: true,
  appWindowChrome: false,
  setAppWindowChrome: (enabled) => set({ appWindowChrome: enabled }),
  toggleCodeStudioMaximized: () => set((s) => ({ codeStudioMaximized: !s.codeStudioMaximized })),
  codeStudioZen: false,
  codeStudioRailHidden: false,
  toggleCodeStudioRail: () => set((s) => ({ codeStudioRailHidden: !s.codeStudioRailHidden })),
  setCodeStudioZen: (zen) => set({ codeStudioZen: zen }),
  setActiveRail: (rail) => {
    rememberActiveRail(rail)
    set((s) => ({
      activeRail: rail,
      railHistory: s.activeRail !== rail ? [...s.railHistory.slice(-19), s.activeRail] : s.railHistory,
    }))
  },
  keptPanels: [],
  splitView: false,
  // Closing the split drops its third pane too: it only exists beside code and request.
  setSplitView: (split) => set(split ? { splitView: true } : { splitView: false, splitAuxiliary: null }),
  splitAuxiliary: null,
  setSplitAuxiliary: (rail) => set({ splitAuxiliary: rail }),
  splitPair: 'api',
  setSplitPair: (splitPair) => set((s) => (s.splitPair === splitPair ? s : { splitPair, ...(splitPair === 'api' ? {} : { splitAuxiliary: null }) })),
  keepPanel: (rail) => set((s) => (s.keptPanels.includes(rail) ? s : { keptPanels: [...s.keptPanels, rail] })),
  queueFileImport: (file) => set({ pendingFileImport: file }),
  consumeFileImport: (kind) => {
    const file = get().pendingFileImport
    if (!file || file.kind !== kind) return null
    set({ pendingFileImport: null })
    return file
  },
  goBack: () => set((s) => {
    if (s.railHistory.length === 0) return s
    const prev = s.railHistory[s.railHistory.length - 1]
    rememberActiveRail(prev)
    return { activeRail: prev, railHistory: s.railHistory.slice(0, -1) }
  }),
  toggleSidebar: () => {
    const current = useSettingsStore.getState().settings.appearance.sidebarCollapsed
    useSettingsStore.getState().updateAppearance({ sidebarCollapsed: !current })
  },
  toggleDevTools: () => set((s) => ({ devToolsVisible: !s.devToolsVisible })),
  setMockRunning: (v) => set({ mockRunning: v }),
  setProxyRunning: (v) => set({ proxyRunning: v }),
  setWebsocketRunning: (v) => set({ websocketRunning: v }),
  setSseRunning: (v) => set({ sseRunning: v }),
  setBrowserRunning: (v) => set({ browserRunning: v }),
}))
