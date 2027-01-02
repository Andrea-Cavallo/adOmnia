import { useCallback } from 'react'
import { luminance, validAccent } from '@/lib/accentPalette'
import { ANTHRACITE_THEME_ID } from '@/lib/anthracitePalette'
import { inferThemeMode } from '@/lib/themeCatalog'
import { useSettingsStore } from '@/stores/settings'
import { useThemesStore } from '@/stores/themes'
import { useThemeContext } from './ThemeProvider'

export type QuickMode = 'dark' | 'light'
export type QuickLook = QuickMode | 'anthracite'

/** The quick looks of the app, shared by the status bar and the Code Studio View menu. */
export function useQuickLook() {
  const themes = useThemesStore((s) => s.themes)
  const activeThemeId = useThemesStore((s) => s.activeThemeId)
  const updateAppearance = useSettingsStore((s) => s.updateAppearance)
  const { applyTheme } = useThemeContext()
  const activeTheme = themes.find((t) => t.id === activeThemeId)
  const mode: QuickMode = activeTheme ? inferThemeMode(activeTheme) : 'dark'
  // Dark and Anthracite share the dark mode: only one of them is the active look.
  const look: QuickLook = activeThemeId === ANTHRACITE_THEME_ID ? 'anthracite' : mode

  // Each quick mode keeps its own base color: switching saves the current one and
  // restores the other, instead of falling back to the adOmnia default.
  const applyMode = useCallback((nextMode: QuickMode, base?: string | null) => {
    const next = themes.find((t) => t.id === `builtin-${nextMode}`)
      ?? themes.find((t) => !['builtin-sketch', 'builtin-terminal-green'].includes(t.id) && inferThemeMode(t) === nextMode)
    if (!next) return
    const appearance = useSettingsStore.getState().settings.appearance
    const bases = { ...appearance.modeBases, [mode]: appearance.baseColor }
    if (base !== undefined) bases[nextMode] = base ?? undefined
    applyTheme(next)
    const baseColor = validAccent(bases[nextMode]) ? bases[nextMode] : undefined
    updateAppearance({ modeBases: bases, baseColor, theme: baseColor ? (luminance(baseColor) > 0.179 ? 'light' : 'dark') : nextMode })
  }, [themes, applyTheme, mode, updateAppearance])

  /** One of the three looks with its default colors: custom base, accent and signal come off. */
  const applyLook = useCallback((nextLook: QuickLook) => {
    if (nextLook !== 'anthracite') {
      applyMode(nextLook, null)
      updateAppearance({ accentColor: undefined, signalColor: undefined })
      return
    }
    // Anthracite is a complete theme: base and accent come off, or they would repaint the measured palette.
    const anthracite = themes.find((t) => t.id === ANTHRACITE_THEME_ID)
    if (!anthracite) return
    applyTheme(anthracite)
    updateAppearance({ accentColor: undefined })
  }, [themes, applyTheme, applyMode, updateAppearance])

  return { mode, look, applyMode, applyLook }
}
