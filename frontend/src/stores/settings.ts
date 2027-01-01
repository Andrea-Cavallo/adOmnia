import type { TerminalAppearance } from '@/lib/code-studio/terminalAppearance'
import type { Lang } from '@/lib/i18n'
import { normalizeJsonColors, type JsonColors } from '@/lib/jsonColors'
import { normalizeProfiles, type AppearanceProfile, type PersonalColors } from '@/lib/personalAppearance'
import { validAccent } from '@/lib/accentPalette'
import { create } from 'zustand'
import { LoadSettings, SaveSettings } from '../wailsjs/go/main/App'
import { immediateSave, setAutoSaveDelay } from '@/lib/storeSave'
import { DEFAULT_UI_FONT_ID, type UIFontId } from '@/lib/uiFonts'
import { normalizeRailItem } from '@/lib/navigation'
import { updateUiSessionStartupPreference, type StartupBehavior } from '@/lib/uiSessionMemento'
import { decodePersistedJSON } from '@/lib/persistedJson'

export type AIProvider = 'anthropic' | 'amazon-bedrock' | 'openai' | 'gemini' | 'deepseek' | 'ollama' | 'huggingface' | 'openai-compatible'
export type AIUsageProfile = 'recommended' | 'quality' | 'efficient' | 'local'

export interface AIModelSummary {
  id: string
  name: string
  owner?: string
  source: string
  context?: number
  outputLimit?: number
  capabilities?: string[]
  supportsThinking?: boolean
  local: boolean
}

export interface AIModelCatalog {
  checkedAt: string
  models: AIModelSummary[]
}

export interface AppSettings {
  version: number
  general: {
    autoCheckUpdates?: boolean
    autoDownloadUpdates?: boolean
    installUpdatesOnExit?: boolean
    updateChannel?: 'auto' | 'stable' | 'beta'
    confirmBeforeClosingDirtyTabs: boolean
    restoreTabsOnStartup: boolean
    showWelcomeOnEmptyWorkspace: boolean
    startupBehavior: StartupBehavior
    defaultStartupRail: string
    autoSaveIntervalMs: number
    backupWorkspaceOnStartup: boolean
    maxConcurrentRequests: number
  }
  appearance: {
    theme: 'dark' | 'light'
    windowChrome: 'app' | 'app-xwayland' | 'system'
    themeId: string
    density: 'compact' | 'comfortable' | 'spacious'
    uiFont: UIFontId
    fontSize: 'small' | 'medium' | 'large'
    monoFontSize: 'small' | 'medium' | 'large'
    language: Lang
    sidebarWidth: number
    showRailIconsOnly: boolean
    baseColor?: string
    /** Base color remembered per quick mode (status bar Dark/White), restored when switching back. */
    modeBases?: { dark?: string; light?: string }
    /** Optional per-mode JSON syntax overrides. Absent keys inherit the theme. */
    terminal?: Partial<TerminalAppearance>
    jsonColors?: JsonColors
    profiles?: AppearanceProfile[]
    accentColor?: string
    /** Second custom color: the Hub's signal (markers, active item, activity bars). Absent = the default green. */
    signalColor?: string
    accentColorPreset: string
    sidebarCollapsed: boolean
  }
  requests: {
    defaultTimeoutMs: number
    followRedirects: boolean
    saveResponsesToHistory: boolean
    maxResponseHistoryPerTab: number
    /** Budget in MB della history risposte: si taglia anche per peso, non solo per numero. */
    maxResponseHistoryMB: number
    defaultHttpMethod: string
    skipCertVerify: boolean
    clientCertPem: string
    clientCertPassphrase: string
    sendCookiesAutomatically: boolean
    preserveCookiesBetweenTabs: boolean
    encodeUrlAutomatically: boolean
    trimWhitespaceInHeaders: boolean
    maxRedirects: number
    stripAuthOnRedirect: boolean
    autoValidateSchema: boolean
  }
  proxy: {
    defaultProxyPort: number
    maxTrafficEntries: number
    reqBodyLimitKB: number
    respBodyLimitKB: number
    upstreamProxy: string
    noProxyHosts: string
    enableHttps: boolean
  }
  mock: {
    defaultMockPort: number
    defaultResponseDelayMs: number
    mockServerPassword: string
    corsHeadersAuto: boolean
    logHitsToFile: boolean
  }
  vault: {
    autoLockTimeoutMin: number
    lockVaultOnMinimize: boolean
    showVaultInAutocomplete: boolean
  }
  editor: {
    tabSize: 2 | 4 | 8
    softTabs: boolean
    wordWrap: boolean
    lineNumbers: boolean
    autoCloseBrackets: boolean
    formatResponseAuto: boolean
    responseMaxRenderSizeKB: number
  }
  ai: {
    provider: AIProvider
    model: string
    apiKey: string
    baseURL: string
    /** Optional Bedrock region override; otherwise the AWS SDK chain resolves it. */
    awsRegion: string
    /** Optional shared AWS profile, including IAM Identity Center/SSO profiles. */
    awsProfile: string
    enabled: boolean
    /** `auto` prefers machine-local environment credentials before the Vault fallback. */
    credentialMode: 'auto' | 'vault' | 'environment'
    /** Guides sensible model choices without hiding the exact model control. */
    usageProfile: AIUsageProfile
    /** Explicit opt-in: a provider is contacted only when this screen is opened. */
    modelUpdatePolicy: 'manual' | 'when-open'
    /** Last successful connection test. The companion stays hidden until this matches the current model. */
    connectionVerifiedAt: string
    connectionProvider: AIProvider | ''
    connectionModel: string
    /** Last verified metadata, persisted locally and safe to export/redact. */
    modelCatalogs: Partial<Record<AIProvider, AIModelCatalog>>
    /** Exposes the selected compatible provider to local coding agents only. */
    gatewayEnabled: boolean
    /** Stable loopback port used by OpenCode, Pi, and other local clients. */
    gatewayPort: number
    /** Explicit permission for a0 to apply supported mutations to the local workspace. */
    workspaceActionsEnabled: boolean
  }
  features: {
    pluginsEnabled: boolean
    dailyScenariosEnabled: boolean
    showAdvancedFeatures: boolean
    showLabFeatures: boolean
    /**
     * Focused sidebar: Code Studio, API Core and Agents up front, every other module under Tools.
     * On for new installs; settings saved before it existed keep the full sidebar.
     */
    focusMode: boolean
  }
  markdown: {
    templatesFolder: string
  }
  /**
   * Scorciatoie Code Studio come JSON, allo stesso livello di `.adomnia/settings.json` del
   * progetto: preset base e personalizzazioni (con condizione `when`). Migrato dalla chiave
   * localStorage `adomnia.codestudio.keymap` alla versione 15 delle impostazioni.
   */
  keymap: {
    preset: 'goland' | 'vscode'
    bindings: Record<string, { key: string; mod?: boolean; shift?: boolean; alt?: boolean; when?: string } | null>
  }
}

function mergeBlock<T extends Record<string, unknown>>(defaults: T, saved: Partial<T> | undefined): T {
  const merged = { ...defaults, ...(saved ?? {}) }
  for (const key of Object.keys(defaults)) {
    const k = key as keyof T
    if (Array.isArray(defaults[k]) && !Array.isArray(merged[k])) {
      ;(merged as Record<string, unknown>)[key] = defaults[k]
    }
  }
  return merged
}

import { LEGACY_KEYMAP_STORAGE_KEY, legacyCodeStudioKeymap } from '@/lib/legacyKeymap'

export { LEGACY_KEYMAP_STORAGE_KEY, legacyCodeStudioKeymap }

function readLegacyKeymap(): string | null {
  try { return localStorage.getItem(LEGACY_KEYMAP_STORAGE_KEY) } catch { return null }
}


const IS_LINUX = typeof navigator !== 'undefined' && /linux/i.test(navigator.userAgent) && !/android/i.test(navigator.userAgent)
const RETIRED_AI_MODELS: Partial<Record<AppSettings['ai']['provider'], Record<string, string>>> = {
  openai: {
    'gpt-5.6-sol': 'gpt-6-astra',
    'gpt-5.6-terra': 'gpt-6-sol',
    'gpt-5.6-luna': 'gpt-6-luna',
  },
  anthropic: {
    'claude-fable-5': 'claude-fable-5-1',
    'claude-opus-5': 'claude-opus-5-5',
    'claude-opus-4-8': 'claude-opus-5-5',
    'claude-sonnet-4-6': 'claude-sonnet-5',
  },
  gemini: {
    'gemini-3-flash': 'gemini-3.6-flash',
    'gemini-3.1-flash-lite': 'gemini-3.5-flash-lite',
  },
  huggingface: {
    'deepseek-ai/DeepSeek-R1:preferred': 'deepseek-ai/DeepSeek-V3-0324:preferred',
  },
  ollama: {
    'qwen3-coder': 'qwen3.5',
    gemma3: 'gemma4',
  },
}

function migrateAIModel(ai: AppSettings['ai']): AppSettings['ai'] {
  const replacement = RETIRED_AI_MODELS[ai.provider]?.[ai.model]
  return replacement ? { ...ai, model: replacement } : ai
}

const defaultSettings: AppSettings = {
  version: 16,
  general: {
    autoCheckUpdates: true,
    autoDownloadUpdates: true,
    installUpdatesOnExit: false,
    updateChannel: 'auto',
    confirmBeforeClosingDirtyTabs: true,
    restoreTabsOnStartup: true,
    showWelcomeOnEmptyWorkspace: true,
    startupBehavior: 'resume',
    defaultStartupRail: 'collections',
    autoSaveIntervalMs: 5000,
    backupWorkspaceOnStartup: true,
    maxConcurrentRequests: 6,
  },
  appearance: {
    theme: 'dark',
    // Toolbar nella barra della finestra; su Linux (Wayland) resta la barra di sistema.
    windowChrome: IS_LINUX ? 'system' : 'app',
    themeId: 'builtin-dark',
    density: 'comfortable',
    uiFont: DEFAULT_UI_FONT_ID,
    fontSize: 'medium',
    monoFontSize: 'medium',
    language: 'en',
    sidebarWidth: 280,
    showRailIconsOnly: false,
    accentColorPreset: 'monochrome',
    sidebarCollapsed: false,
  },
  requests: {
    defaultTimeoutMs: 30000,
    followRedirects: true,
    saveResponsesToHistory: true,
    maxResponseHistoryPerTab: 20,
    maxResponseHistoryMB: 16,
    defaultHttpMethod: 'GET',
    skipCertVerify: false,
    clientCertPem: '',
    clientCertPassphrase: '',
    sendCookiesAutomatically: true,
    preserveCookiesBetweenTabs: true,
    encodeUrlAutomatically: true,
    trimWhitespaceInHeaders: true,
    maxRedirects: 10,
    stripAuthOnRedirect: true,
    autoValidateSchema: true,
  },
  proxy: {
    defaultProxyPort: 8080,
    maxTrafficEntries: 500,
    reqBodyLimitKB: 1024,
    respBodyLimitKB: 1024,
    upstreamProxy: '',
    noProxyHosts: '',
    enableHttps: false,
  },
  mock: {
    defaultMockPort: 3000,
    defaultResponseDelayMs: 0,
    mockServerPassword: '',
    corsHeadersAuto: true,
    logHitsToFile: false,
  },
  vault: {
    autoLockTimeoutMin: 30,
    lockVaultOnMinimize: true,
    showVaultInAutocomplete: true,
  },
  editor: {
    tabSize: 2,
    softTabs: true,
    wordWrap: true,
    lineNumbers: true,
    autoCloseBrackets: true,
    formatResponseAuto: true,
    responseMaxRenderSizeKB: 2048,
  },
  ai: {
    provider: 'ollama' as const,
    model: '',
    apiKey: '',
    baseURL: 'http://localhost:11434',
    awsRegion: 'us-east-1',
    awsProfile: '',
    enabled: false,
    credentialMode: 'auto',
    usageProfile: 'recommended',
    modelUpdatePolicy: 'manual',
    connectionVerifiedAt: '',
    connectionProvider: '',
    connectionModel: '',
    modelCatalogs: {},
    gatewayEnabled: false,
    gatewayPort: 11435,
    workspaceActionsEnabled: false,
  },
  features: {
    pluginsEnabled: false,
    dailyScenariosEnabled: false,
    showAdvancedFeatures: true,
    showLabFeatures: false,
    focusMode: true,
  },
  markdown: {
    templatesFolder: '',
  },
  keymap: { preset: 'goland', bindings: {} },
}

interface SettingsState {
  appearancePreview: PersonalColors | null
  previewAppearance: (colors: PersonalColors | null) => void
  settings: AppSettings
  loaded: boolean
  load: (rawOverride?: unknown) => Promise<void>
  save: () => void
  update: (patch: Partial<AppSettings>) => void
  updateGeneral: (patch: Partial<AppSettings['general']>) => void
  updateAppearance: (patch: Partial<AppSettings['appearance']>) => void
  updateRequests: (patch: Partial<AppSettings['requests']>) => void
  updateProxy: (patch: Partial<AppSettings['proxy']>) => void
  updateMock: (patch: Partial<AppSettings['mock']>) => void
  updateVault: (patch: Partial<AppSettings['vault']>) => void
  updateEditor: (patch: Partial<AppSettings['editor']>) => void
  updateAi: (patch: Partial<AppSettings['ai']>) => void
  updateFeatures: (patch: Partial<AppSettings['features']>) => void
  updateMarkdown: (patch: Partial<AppSettings['markdown']>) => void
  updateKeymap: (patch: Partial<AppSettings['keymap']>) => void
}

export const useSettingsStore = create<SettingsState>((set, get) => ({
  appearancePreview: null,
  previewAppearance: appearancePreview => set({ appearancePreview }),
  settings: defaultSettings,
  loaded: false,

  load: async (rawOverride) => {
    try {
      const raw = rawOverride ?? await LoadSettings()
      const parsed = decodePersistedJSON<Partial<AppSettings>>(raw)
      const appearance = mergeBlock(defaultSettings.appearance, parsed.appearance)
      appearance.baseColor = validAccent(appearance.baseColor) ? appearance.baseColor : undefined
      appearance.signalColor = validAccent(appearance.signalColor) ? appearance.signalColor : undefined
      appearance.jsonColors = normalizeJsonColors(appearance.jsonColors)
      appearance.profiles = normalizeProfiles(appearance.profiles)
      // Ctrl+B hides the collections tree for the session only: a persisted "collapsed"
      // made the API collections look lost after a restart.
      appearance.sidebarCollapsed = false
      appearance.modeBases = Object.fromEntries(Object.entries(appearance.modeBases ?? {}).filter(([k, v]) => (k === 'dark' || k === 'light') && validAccent(v)))
      if (!appearance.themeId) {
        appearance.themeId = appearance.theme === 'light' ? 'builtin-light' : 'builtin-dark'
      }
      // v3 migration: the system titlebar is now the default. Flip the legacy
      // 'app' default to 'system' once; explicit Linux ('app-xwayland') choices
      // and deliberate 'system' picks are left untouched.
      const migratedToV3 = (parsed.version ?? 0) < 3 && appearance.windowChrome === 'app'
      if (migratedToV3) appearance.windowChrome = 'system'
      // Legacy XWayland mode now means app chrome on the native session backend.
      if (appearance.windowChrome === 'app-xwayland') appearance.windowChrome = 'app'
      // v12: barra unita alla toolbar, una volta sola; chi poi sceglie System lo mantiene.
      // v13: la barra di sistema torna nascosta di default (anche per chi l'aveva scelta dopo la v12).
      if ((parsed.version ?? 0) < 13 && appearance.windowChrome === 'system' && !IS_LINUX) appearance.windowChrome = 'app'
      const savedAI = mergeBlock(defaultSettings.ai, parsed.ai)
      const migratedAI = (parsed.version ?? 0) < 9 ? migrateAIModel(savedAI) : savedAI
      // Existing Vault-based profiles gain the environment-first flow without
      // losing their encrypted key: it remains the fallback when no system key
      // is set. Users can still select Vault-only mode in AI Settings.
      const migratedCredentials = (parsed.version ?? 0) < 6 && migratedAI.credentialMode === 'vault'
        ? { ...migratedAI, credentialMode: 'auto' as const }
        : migratedAI
      const migratedAiModels = migratedCredentials.model !== savedAI.model
      const migratedAiCredentials = migratedCredentials.credentialMode !== savedAI.credentialMode
      const migratedStartupBehavior = (parsed.version ?? 0) < 7
      const migratedSettingsVersion = (parsed.version ?? 0) < defaultSettings.version
      const general = mergeBlock(defaultSettings.general, parsed.general)
      general.startupBehavior = general.startupBehavior === 'fixed' ? 'fixed' : 'resume'
      // v16: verified updates download in the background by default. The old `false` was the
      // default, not a choice, so it is switched once; installing still waits for the user.
      if ((parsed.version ?? 0) < 16 && general.autoDownloadUpdates === false) general.autoDownloadUpdates = true
      // v15: le scorciatoie Code Studio passano dalla chiave localStorage alla sezione JSON
      // `keymap`; la vecchia chiave resta scritta per il rollback, ma non è più la fonte.
      const keymap = mergeBlock(defaultSettings.keymap, parsed.keymap)
      let migratedKeymap = false
      if ((parsed.version ?? 0) < 15 && keymap.preset === 'goland' && Object.keys(keymap.bindings).length === 0) {
        const legacy = legacyCodeStudioKeymap(readLegacyKeymap())
        if (legacy && (legacy.preset !== 'goland' || Object.keys(legacy.bindings).length > 0)) {
          keymap.preset = legacy.preset
          keymap.bindings = legacy.bindings
          migratedKeymap = true
        }
      }
      const merged: AppSettings = {
        ...defaultSettings,
        ...parsed,
        version: defaultSettings.version,
        general,
        appearance,
        requests: mergeBlock(defaultSettings.requests, parsed.requests),
        proxy: mergeBlock(defaultSettings.proxy, parsed.proxy),
        mock: mergeBlock(defaultSettings.mock, parsed.mock),
        vault: mergeBlock(defaultSettings.vault, parsed.vault),
        editor: mergeBlock(defaultSettings.editor, parsed.editor),
        ai: migratedCredentials,
        // A settings file from before focusMode keeps the full sidebar; only a fresh install starts focused.
        features: { ...mergeBlock(defaultSettings.features, parsed.features), focusMode: parsed.features?.focusMode ?? parsed.version === undefined },
        markdown: mergeBlock(defaultSettings.markdown, parsed.markdown),
        keymap,
      }
      setAutoSaveDelay(merged.general.autoSaveIntervalMs)
      set({ settings: merged, loaded: true })
      updateUiSessionStartupPreference(
        merged.general.startupBehavior,
        normalizeRailItem(merged.general.defaultStartupRail) ?? 'collections',
      )
      // Persist one-time migrations so the change survives without a manual edit.
      if (migratedToV3 || migratedAiModels || migratedAiCredentials || migratedStartupBehavior || migratedKeymap || migratedSettingsVersion) get().save()
    } catch {
      set({ settings: defaultSettings, loaded: true })
    }
  },

  save: () => {
    const s = get().settings
    const snapshot = JSON.stringify(s)
    immediateSave('settings', () => SaveSettings(snapshot))
  },

  update: (patch) => {
    set((s) => ({ settings: { ...s.settings, ...patch } }))
    get().save()
  },

  updateGeneral: (patch) => {
    set((s) => ({
      settings: { ...s.settings, general: { ...s.settings.general, ...patch } },
    }))
    if (patch.autoSaveIntervalMs !== undefined) setAutoSaveDelay(patch.autoSaveIntervalMs)
    if (patch.startupBehavior !== undefined || patch.defaultStartupRail !== undefined) {
      const general = get().settings.general
      updateUiSessionStartupPreference(
        general.startupBehavior,
        normalizeRailItem(general.defaultStartupRail) ?? 'collections',
      )
    }
    get().save()
  },

  updateAppearance: (patch) => {
    set((s) => ({
      settings: {
        ...s.settings,
        appearance: { ...s.settings.appearance, ...patch },
      },
    }))
    get().save()
  },

  updateRequests: (patch) => {
    set((s) => ({
      settings: { ...s.settings, requests: { ...s.settings.requests, ...patch } },
    }))
    get().save()
  },

  updateProxy: (patch) => {
    set((s) => ({
      settings: { ...s.settings, proxy: { ...s.settings.proxy, ...patch } },
    }))
    get().save()
  },

  updateMock: (patch) => {
    set((s) => ({
      settings: { ...s.settings, mock: { ...s.settings.mock, ...patch } },
    }))
    get().save()
  },

  updateVault: (patch) => {
    set((s) => ({
      settings: { ...s.settings, vault: { ...s.settings.vault, ...patch } },
    }))
    get().save()
  },

  updateEditor: (patch) => {
    set((s) => ({
      settings: { ...s.settings, editor: { ...s.settings.editor, ...patch } },
    }))
    get().save()
  },

  updateAi: (patch) => {
    set((s) => ({
      settings: { ...s.settings, ai: { ...s.settings.ai, ...patch } },
    }))
    get().save()
  },

  updateFeatures: (patch) => {
    set((s) => ({
      settings: { ...s.settings, features: { ...s.settings.features, ...patch } },
    }))
    get().save()
  },

  updateMarkdown: (patch) => {
    set((s) => ({
      settings: { ...s.settings, markdown: { ...s.settings.markdown, ...patch } },
    }))
    get().save()
  },

  updateKeymap: (patch) => {
    set((s) => ({
      settings: { ...s.settings, keymap: { ...s.settings.keymap, ...patch } },
    }))
    get().save()
  },
}))
