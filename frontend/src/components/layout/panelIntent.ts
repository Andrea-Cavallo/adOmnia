import type { RailItem } from '@/stores/app'
import { markStartup } from '@/lib/startupPerformance'

// Share the in-flight import with React.lazy. A failed speculative fetch must be retryable.
export function cachedImport<T>(load: () => Promise<T>) {
  let pending: Promise<T> | undefined
  return () => pending ??= load().catch(error => {
    pending = undefined
    throw error
  })
}

export const panelLoaders = {
  collections: cachedImport(() => {
    markStartup('startup:workspace-bundle-requested')
    return import('./optionalPanels').then(m => m.workspace()).then(module => {
      markStartup('startup:workspace-bundle-loaded')
      return { default: module.RequestWorkspace }
    })
  }),
  welcome: cachedImport(() => import('@/components/layout/WelcomePanel').then(m => ({ default: m.WelcomePanel }))),
  broker: cachedImport(() => import('./optionalPanels').then(m => m.broker())),
  database: cachedImport(() => import('./optionalPanels').then(m => m.database())),
  codestudio: cachedImport(() => import('./optionalPanels').then(m => m.codestudio())),
  history: cachedImport(() => import('./optionalPanels').then(m => m.history())),
}

const timers = new WeakMap<EventTarget, ReturnType<typeof setTimeout>>()

function cancel({ currentTarget }: { currentTarget: EventTarget }) {
  clearTimeout(timers.get(currentTarget))
  timers.delete(currentTarget)
}

// Ignore pointer travel across the rail and rapid keyboard traversal.
export function panelIntent(rail?: RailItem) {
  if (!rail || !Object.prototype.hasOwnProperty.call(panelLoaders, rail)) return {}
  const load = panelLoaders[rail as keyof typeof panelLoaders]
  function schedule({ currentTarget }: { currentTarget: HTMLElement }) {
    cancel({ currentTarget })
    timers.set(currentTarget, setTimeout(() => {
      timers.delete(currentTarget)
      if (currentTarget.isConnected) void load().catch(() => undefined)
    }, 90))
  }
  return { onPointerEnter: schedule, onPointerLeave: cancel, onFocus: schedule, onBlur: cancel, onPointerDown: cancel }
}
