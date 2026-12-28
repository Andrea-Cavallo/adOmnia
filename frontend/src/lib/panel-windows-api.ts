import * as AppBindings from '../../bindings/github.com/Andrea-Cavallo/adOmnia/app'
import { Events } from '@wailsio/runtime'
import { normalizeRailItem, type RailItem } from '@/lib/navigation'
import { flushPendingSaves } from '@/lib/storeSave'

/** Emitted by internal/panelwindow after every open or close, with the sorted list of detached modules. */
const PANEL_WINDOWS_CHANGED = 'panelwindow:changed'
/** Emitted when a module window is about to close: it writes its pending saves, then confirms. */
const PANEL_WINDOW_CLOSE_REQUESTED = 'panelwindow:close-requested'

/**
 * Modules that cannot live in their own window: the Hub, the settings pages (one shared settings
 * model) and Code Studio, whose projects already move to their own windows (File → Open Project in New Window).
 */
const NOT_DETACHABLE: ReadonlySet<RailItem> = new Set<RailItem>(['welcome', 'settings', 'workspace', 'themes', 'templates', 'plugins', 'codestudio', 'agents'])

export function canDetachPanel(rail: RailItem): boolean {
  return !NOT_DETACHABLE.has(rail)
}

/** This window's query string; empty outside a browser window. */
export function windowSearch(): string {
  return typeof window === 'undefined' ? '' : window.location?.search ?? ''
}

/** The module shown by this window when it was opened with ?window=panel&panel=…; null in the main window. */
export function detachedPanelOfThisWindow(search: string = windowSearch()): RailItem | null {
  const params = new URLSearchParams(search)
  if (params.get('window') !== 'panel') return null
  const rail = normalizeRailItem(params.get('panel'))
  return rail && canDetachPanel(rail) ? rail : null
}

function toRails(value: unknown): RailItem[] {
  if (!Array.isArray(value)) return []
  return value.flatMap((item) => {
    const rail = normalizeRailItem(item)
    return rail ? [rail] : []
  })
}

/** Saves what is still queued, then opens the module in its own window (or focuses it). */
export async function openPanelWindow(rail: RailItem, title: string): Promise<void> {
  if (!canDetachPanel(rail)) throw new Error(`${title} cannot open in its own window`)
  await flushPendingSaves()
  await AppBindings.OpenPanelWindow(rail, title)
}

export async function focusPanelWindow(rail: RailItem): Promise<boolean> {
  return AppBindings.FocusPanelWindow(rail)
}

/** Closes the module's window (it saves first): the module comes back to the main window. */
export async function closePanelWindow(rail: RailItem): Promise<void> {
  await AppBindings.ClosePanelWindow(rail)
}

export async function listPanelWindows(): Promise<RailItem[]> {
  return toRails(await AppBindings.ListPanelWindows())
}

/** In a module window: save what is queued, then let the window close. */
export function closeAfterSavingOnRequest(rail: RailItem): () => void {
  return Events.On(PANEL_WINDOW_CLOSE_REQUESTED, (event) => {
    if (event.data !== rail) return
    void flushPendingSaves().finally(() => AppBindings.ConfirmPanelWindowClose(rail))
  })
}

export function subscribePanelWindows(callback: (detached: RailItem[]) => void): () => void {
  return Events.On(PANEL_WINDOWS_CHANGED, (event) => callback(toRails(event.data)))
}
