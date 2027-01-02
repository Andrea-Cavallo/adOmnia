import { loadSkinStyles } from '@/lib/skinStyleLoader'
import { jsonColorTokens } from '@/lib/jsonColors'
import { personalColors } from '@/lib/personalAppearance'
import { accentHue, validAccent, luminance } from '@/lib/accentPalette'
import { createContext, useCallback, useContext, useEffect, useMemo } from 'react'
import type { Theme } from '@/stores/themes'
import { useThemesStore } from '@/stores/themes'
import { useSettingsStore } from '@/stores/settings'
import { usePluginsStore } from '@/stores/plugins'
import { getActiveThemeId, setActiveThemeId } from '@/lib/themes-api'
import { getAppIconForTheme } from '@/lib/brandAssets'
import { inferThemeMode, loadAvailableThemes } from '@/lib/themeCatalog'
import { syncNativeIcon } from '@/lib/native-icon-api'

interface ThemeContextValue {
  applyTheme: (theme: Theme) => void
}

const ThemeContext = createContext<ThemeContextValue>({
  applyTheme: () => undefined,
})

export function useThemeContext() {
  return useContext(ThemeContext)
}

let injectedProperties = new Set<string>()

function injectThemeVariables(theme: Theme) {
  const root = document.documentElement.style
  root.removeProperty('--font-sans')
  root.removeProperty('--font-serif')

  const store = useSettingsStore.getState()
  const chosen = store.appearancePreview ?? store.settings.appearance
  const customAccent = chosen.accentColor
  document.documentElement.toggleAttribute('data-custom-accent', validAccent(customAccent))
  root.setProperty('--brand-palette-filter', validAccent(customAccent) ? `hue-rotate(${accentHue(customAccent) - 190}deg)` : 'none')
  const syntax = jsonColorTokens(store.settings.appearance.jsonColors?.[effectiveMode(theme)])
  // A theme can opt out of the personal accent/base derivation
  // (meta.personalOverride = "false"): its own colors win, which is what a
  // full-look skin expects. Without the opt-out the personal colors override
  // the theme's surfaces, text and borders.
  const personal = theme.meta?.personalOverride === 'false' ? {} : chosen
  const colors = { ...personalColors(theme.colors, personal, inferThemeMode(theme)), ...syntax }
  document.documentElement.toggleAttribute('data-custom-base', validAccent(chosen.baseColor))
  // API Core has its own defaults. Explicit token choices still take precedence.
  for (const [token, value] of Object.entries(syntax)) colors[`api-${token}`] = value

  // Remove tokens owned by the previous theme so missing values fall back
  // to the current mode instead of retaining the previous palette.
  for (const property of injectedProperties) root.removeProperty(property)
  injectedProperties = new Set([
    ...Object.keys(colors).map(key => `--color-${key}`),
    ...Object.keys(theme.spacing).map(key => `--spacing-${key}`),
    ...Object.keys(theme.radii).map(key => `--radius-${key}`),
    ...Object.keys(theme.shadows).map(key => `--shadow-${key}`),
  ])

  // Themes own their accent. This used to be skipped and overwritten with a
  // fixed accent, which silently gutted every accent-defined theme (obsidian
  // -neon is *only* its neon-mint accent) and made the accent fields in the
  // advanced editor decorative. The default accent lives in the theme.
  Object.entries(colors).forEach(([key, value]) => {
    root.setProperty(`--color-${key}`, value)
  })

  if (theme.fonts.sans) root.setProperty('--font-sans', theme.fonts.sans)
  if (theme.fonts.serif) root.setProperty('--font-serif', theme.fonts.serif)

  // Typography ownership:
  //   normal theme -> the user's "UI Font" setting wins (--font-ui).
  //   skin         -> the skin wins, because dictating the whole look is what
  //                   a skin is for; a handwriting skin in IBM Plex Mono is
  //                   not the skin.
  // Skins publish --skin-font-*, which globals.css and Tailwind read ahead of
  // --font-ui. useAppearance keeps writing --font-ui untouched, so leaving the
  // skin restores the user's choice with no extra bookkeeping.
  if (theme.meta?.skin) {
    if (theme.fonts.sans) root.setProperty('--skin-font-ui', theme.fonts.sans)
    if (theme.fonts.mono) root.setProperty('--skin-font-mono', theme.fonts.mono)
  } else {
    root.removeProperty('--skin-font-ui')
    root.removeProperty('--skin-font-mono')
  }

  Object.entries(theme.spacing).forEach(([key, value]) => {
    root.setProperty(`--spacing-${key}`, value)
  })

  Object.entries(theme.radii).forEach(([key, value]) => {
    root.setProperty(`--radius-${key}`, value)
  })

  Object.entries(theme.shadows).forEach(([key, value]) => {
    root.setProperty(`--shadow-${key}`, value)
  })
}

function syncDocumentIcon(themeId: string, mode?: 'dark' | 'light') {
  const href = getAppIconForTheme(themeId, mode)
  let link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
  if (!link) {
    link = document.createElement('link')
    link.rel = 'icon'
    document.head.appendChild(link)
  }
  link.href = href
}

function effectiveMode(theme: Theme): 'dark' | 'light' {
  const store = useSettingsStore.getState()
  const base = (store.appearancePreview ?? store.settings.appearance).baseColor
  return validAccent(base) ? (luminance(base) > .179 ? 'light' : 'dark') : inferThemeMode(theme)
}

let pluginSkinStyleEl: HTMLStyleElement | null = null
let pluginSkinToken = 0

// Plugin skins ship their stylesheet inside the plugin package: load it through
// ReadPluginAsset and keep exactly one <style> in the document, the active
// skin's. The package CSS keys off [data-skin='<contribution id>'], like the
// built-in skin stylesheets. The token drops late responses when the theme
// changed while the asset was in flight.
async function applyPluginSkinStyles(theme: Theme) {
  const token = ++pluginSkinToken
  pluginSkinStyleEl?.remove()
  pluginSkinStyleEl = null
  const pluginId = theme.meta?.pluginId
  const styles = theme.meta?.pluginStyles
  if (!pluginId || !styles) return
  try {
    const { readPluginAssetText } = await import('@/lib/pluginAssets')
    const css = await readPluginAssetText(pluginId, styles)
    if (token !== pluginSkinToken) return
    const el = document.createElement('style')
    el.setAttribute('data-plugin-skin', `${pluginId}:${theme.meta?.skin ?? ''}`)
    el.textContent = css
    document.head.appendChild(el)
    pluginSkinStyleEl = el
  } catch (error) {
    console.error('[ThemeProvider] Plugin skin styles failed to load', error)
  }
}

function syncDocumentMode(theme: Theme) {
  const html = document.documentElement
  html.setAttribute('data-theme', theme.id)
  const mode = effectiveMode(theme)
  syncNativeIcon(mode)
  html.classList.toggle('light', mode === 'light')
  html.classList.toggle('dark', mode === 'dark')

  // A skin is a theme that also needs surface treatment tokens cannot carry —
  // ruled paper, a spiral binding, a drawn border. Themes declare `meta.skin`
  // and the matching stylesheet keys off this attribute. Themes without one
  // clear it, so switching away removes the treatment.
  const skin = theme.meta?.skin
  void loadSkinStyles(skin).catch(error => console.error('[ThemeProvider] Skin styles failed to load', error))
  if (skin) html.setAttribute('data-skin', skin)
  else html.removeAttribute('data-skin')
  void applyPluginSkinStyles(theme)
  // Canvas-based consumers (Monaco) cannot read CSS variables: tell them to re-sample.
  window.dispatchEvent(new Event('adomnia:theme-tokens'))
}

export function ThemeProvider({ children }: { children: React.ReactNode }) {
  const { themes, activeThemeId, setThemes, setActiveThemeId: setStoreActiveId } = useThemesStore()
  const settingsThemeId = useSettingsStore((s) => s.settings.appearance.themeId)
  const accentColor = useSettingsStore(s => s.settings.appearance.accentColor)
  const jsonColors = useSettingsStore(s => s.settings.appearance.jsonColors)
  const baseColor = useSettingsStore(s => s.settings.appearance.baseColor)
  const preview = useSettingsStore(s => s.appearancePreview)
  const settingsLoaded = useSettingsStore((s) => s.loaded)
  const updateAppearance = useSettingsStore((s) => s.updateAppearance)

  const applyTheme = useCallback((theme: Theme) => {
    injectThemeVariables(theme)
    syncDocumentMode(theme)
    syncDocumentIcon(theme.id, effectiveMode(theme))
    void setActiveThemeId(theme.id)
    setStoreActiveId(theme.id)
    updateAppearance({ themeId: theme.id, theme: inferThemeMode(theme), baseColor: undefined })
  }, [setStoreActiveId, updateAppearance])

  useEffect(() => {
    if (!settingsLoaded) return
    // Two quick changes: an older load that ends later must not put its look back.
    let cancelled = false
    async function loadInitial() {
      const [allThemes, activeId] = await Promise.all([
        loadAvailableThemes(),
        getActiveThemeId(),
      ])
      if (cancelled) return
      setThemes(allThemes)

      const preferredId = settingsThemeId || activeId || 'builtin-dark'
      const active = allThemes.find((t) => t.id === preferredId)
        ?? allThemes.find((t) => t.id === activeId)
        ?? allThemes.find((t) => t.id === 'builtin-dark')
        ?? allThemes[0]
      if (active) {
        injectThemeVariables(active)
        syncDocumentMode(active)
        syncDocumentIcon(active.id, effectiveMode(active))
        setStoreActiveId(active.id)
        if (active.id !== activeId) void setActiveThemeId(active.id)
        if (active.id !== settingsThemeId) {
          updateAppearance({ themeId: active.id, theme: inferThemeMode(active) })
        }
      }
    }
    // If the theme list cannot be read the built-in look from the stylesheet stays in place.
    void loadInitial().catch(() => undefined)
    return () => { cancelled = true }
  }, [setThemes, setStoreActiveId, settingsLoaded, settingsThemeId, updateAppearance])

  // A look chosen in one window reaches the others through the settings store.
  useEffect(() => {
    let cancelled = false
    let stop: (() => void) | undefined
    // Loaded after the first paint, to stay out of the startup bundle.
    void import('@/lib/appearanceSync')
      .then((module) => { if (!cancelled) stop = module.startAppearanceSync() })
      .catch((error) => console.error('[appearance-sync] looks will not follow between windows', error))
    return () => { cancelled = true; stop?.() }
  }, [])

  // Plugin skins join and leave the catalog when plugins are enabled, disabled
  // or reinstalled (the plugins store is refreshed by the Plugin Manager).
  useEffect(() => {
    return usePluginsStore.subscribe((state, previous) => {
      if (state.plugins !== previous.plugins) void loadAvailableThemes().then(setThemes)
    })
  }, [setThemes])

  useEffect(() => {
    if (!activeThemeId) return
    const active = themes.find((t) => t.id === (preview?.themeId ?? activeThemeId))
    if (active) {
      injectThemeVariables(active)
      syncDocumentMode(active)
      syncDocumentIcon(active.id, effectiveMode(active))
      return
    }
    syncDocumentIcon(activeThemeId)
  // accentColor/baseColor/jsonColors are not read here: injectThemeVariables reads them from the store, they only retrigger the effect.
  // oxlint-disable-next-line react/exhaustive-effect-dependencies -- intentional re-apply when the personal appearance changes
  }, [activeThemeId, themes, accentColor, baseColor, jsonColors, preview])

  const contextValue = useMemo(() => ({ applyTheme }), [applyTheme])

  return (
    <ThemeContext.Provider value={contextValue}>
      {children}
    </ThemeContext.Provider>
  )
}
