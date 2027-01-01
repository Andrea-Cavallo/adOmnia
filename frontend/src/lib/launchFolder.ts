import { Events } from '@wailsio/runtime'
import { ConsumeLaunchFolder } from '@/wailsjs/go/main/App'
import { detachedPanelOfThisWindow } from '@/lib/panel-windows-api'
import { useAppStore } from '@/stores/app'

/** Emitted by the Go side when a second `adomnia <folder>` launch switches the running window. */
export const OPEN_FOLDER_EVENT = 'adomnia:open-folder'

/**
 * Opens path as a Code Studio project and switches the window to Code Studio —
 * what `adomnia <folder>` is for. Detached module windows never take the folder:
 * it belongs to the main window, whose Code Studio owns the project.
 */
export async function openLaunchFolder(path: string): Promise<void> {
  if (!path || detachedPanelOfThisWindow() !== null) return
  // Loaded only when there is a folder: the store stays out of the startup bundle (check:startup budget).
  const { useCodeStudioStore } = await import('@/stores/codeStudio')
  const studio = useCodeStudioStore.getState()
  if (!studio.initialized) await studio.initialize()
  useAppStore.getState().setActiveRail('codestudio')
  await studio.openProject(path)
}

/**
 * First launch: pull the folder the process was given (adomnia <folder>) from
 * the backend. The backend keeps it until this call, so the folder cannot be
 * lost to the gap between launch and first frame.
 */
export async function consumeLaunchFolder(): Promise<void> {
  if (detachedPanelOfThisWindow() !== null) return
  await openLaunchFolder(await ConsumeLaunchFolder())
}

/**
 * Later launches: adomnia is single instance, so a second `adomnia <folder>`
 * switches the running window to its folder instead of opening a second one.
 */
export function listenForLaunchFolder(): () => void {
  return Events.On(OPEN_FOLDER_EVENT, () => {
    void consumeLaunchFolder() // takes it from the backend, so a reload does not open it again
  })
}
