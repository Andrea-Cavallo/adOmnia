import { useEffect, useState } from 'react'
import type { Contribution } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/plugins/models'
import { ExecuteAction } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/pluginmanager'
import { getPluginContributions } from '@/lib/pluginAssets'
import { usePluginsStore } from '@/stores/plugins'

/**
 * Status bar items contributed by enabled plugins (contributes.statusBar).
 * Clicking an item runs its declared action through the sandboxed runtime.
 */
export function PluginStatusItems() {
  const [items, setItems] = useState<Contribution[]>([])

  useEffect(() => {
    let cancelled = false
    const load = () => {
      void getPluginContributions().then(all => {
        if (!cancelled) setItems(all.filter(c => c.kind === 'statusBar' && c.action))
      })
    }
    load()
    const unsubscribe = usePluginsStore.subscribe((state, previous) => {
      if (state.plugins !== previous.plugins) load()
    })
    return () => {
      cancelled = true
      unsubscribe()
    }
  }, [])

  if (items.length === 0) return null

  return (
    <>
      <span className="h-3 w-px bg-border-2" />
      {items.map(item => (
        <button
          key={`${item.pluginId}:${item.id}`}
          title={item.tooltip || item.title}
          onClick={() => {
            void ExecuteAction(item.pluginId, item.action ?? '', {})
              .then(result => {
                if (!result.success) console.error(`[plugin-status] ${item.pluginId}/${item.id}:`, result.error)
              })
              .catch(error => console.error(`[plugin-status] ${item.pluginId}/${item.id}:`, error))
          }}
          className="flex items-center gap-1 text-[10px] text-text-3 hover:text-text-1 transition-colors"
        >
          {item.title}
        </button>
      ))}
    </>
  )
}
