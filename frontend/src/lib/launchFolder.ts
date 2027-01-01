import { Events } from '@wailsio/runtime'
import { ConsumeLaunchTarget } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/app'
import { detachedPanelOfThisWindow } from '@/lib/panel-windows-api'
import { useAppStore } from '@/stores/app'

/** Emitted by the Go side when a second `adomnia <folder>` or `adomnia <file>` launch switches the running window. */
export const OPEN_FOLDER_EVENT = 'adomnia:open-folder'

/**
 * Opens folder as a Code Studio project, then file (a path inside it) when there is one, and
 * switches the window to Code Studio — what `adomnia <folder>` is for. Detached module windows never take the folder:
 * it belongs to the main window, whose Code Studio owns the project.
 */
export async function openLaunchFolder(folder: string, file = ''): Promise<void> {
  if (!folder || detachedPanelOfThisWindow() !== null) return
  // Loaded only when there is a folder: the store stays out of the startup bundle (check:startup budget).
  const { useCodeStudioStore } = await import('@/stores/codeStudio')
  const studio = useCodeStudioStore.getState()
  if (!studio.initialized) await studio.initialize()
  useAppStore.getState().setActiveRail('codestudio')
  await studio.openProject(folder)
  // openProject reports a failure in the store: the file must not open in the project that was active before.
  if (file && !useCodeStudioStore.getState().error) await studio.openDocument(file)
}

/**
 * First launch: pull the folder or file the process was given (adomnia <folder>) from
 * the backend. The backend keeps it until this call, so the folder cannot be
 * lost to the gap between launch and first frame.
 */
export async function consumeLaunchFolder(): Promise<void> {
  if (detachedPanelOfThisWindow() !== null) return
  const { folder, file } = await ConsumeLaunchTarget()
  await openLaunchFolder(folder, file)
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
