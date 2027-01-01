import type { Theme } from '@/stores/themes'
import { getPluginContributions, readPluginAssetText } from '@/lib/pluginAssets'
import { validateTheme } from '@/lib/themes-api'

/**
 * Loads the data-only skins declared by enabled plugins (contributes.skins).
 *
 * Each skin is annotated through meta keys so ThemeProvider can load its
 * stylesheet from the plugin package and apply precedence rules:
 *   meta.skin             contribution id: the [data-skin] selector the package CSS keys off
 *   meta.pluginId         owning plugin, used with ReadPluginAsset
 *   meta.pluginStyles     stylesheet path inside the plugin package
 *   meta.personalOverride "false" (from the theme JSON) keeps the skin's own
 *                         colors over the personal accent/base derivation
 *
 * The catalog id is namespaced by plugin so two plugins can ship the same
 * skin id without colliding. Invalid themes are skipped with a console error:
 * a plugin author sees the reason in the devtools / PluginDevTools log.
 */
export async function loadPluginSkins(): Promise<Theme[]> {
  const contributions = await getPluginContributions()
  const skins = contributions.filter(c => c.kind === 'skin' && c.theme)
  const themes = await Promise.all(
    skins.map(async c => {
      try {
        const text = await readPluginAssetText(c.pluginId, c.theme as string)
        const theme = JSON.parse(text) as Theme
        const result = await validateTheme(theme)
        if (!result.valid) {
          console.error(`[plugin-skins] ${c.pluginId}/${c.id} skipped: ${result.errors.join('; ')}`)
          return null
        }
        theme.id = `plugin:${c.pluginId}:${c.id}`
        theme.name = theme.name || c.title || c.id
        theme.meta = {
          ...(theme.meta ?? {}),
          skin: c.id,
          pluginId: c.pluginId,
          ...(c.styles ? { pluginStyles: c.styles } : {}),
        }
        return theme
      } catch (error) {
        console.error(`[plugin-skins] failed to load ${c.pluginId}/${c.id}:`, error)
        return null
      }
    }),
  )
  return themes.filter((t): t is Theme => t !== null)
}
