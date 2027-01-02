import { useAppStore } from '@/stores/app'

/** The slogan shown on the first Hub and in the README. */
export const HUB_SLOGAN = {
  en: { title: 'Your agent writes the code.', subtitle: 'adOmnia proves it works.' },
  it: { title: "L'agente scrive il codice.", subtitle: 'adOmnia ti dimostra che funziona.' },
} as const

/**
 * The first-run path: open a project in Code Studio, then show its route map straight away,
 * so the next click is Debug Request on a route. A cancelled picker leaves everything as it was.
 */
type ProjectOpener = (store: { openProject: () => Promise<void>; openDemoProject: () => Promise<boolean> }) => Promise<unknown>

async function openThenShowRoutes(open: ProjectOpener, alwaysShow: boolean): Promise<void> {
  useAppStore.getState().setActiveRail('codestudio')
  const { useCodeStudioStore } = await import('@/stores/codeStudio')
  const before = useCodeStudioStore.getState().activeSessionId
  await open(useCodeStudioStore.getState())
  const after = useCodeStudioStore.getState().activeSessionId
  // The folder picker, cancelled, keeps the session that was already active.
  if (!after || (!alwaysShow && after === before) || useCodeStudioStore.getState().error) return
  const { useCodeStudioLspStore } = await import('@/stores/codeStudioLsp')
  useCodeStudioLspStore.getState().showToolWindow('routes')
}

/** "Open a folder": the folder picker, then the route map. */
export function openFolderWithRoutes(): Promise<void> {
  return openThenShowRoutes((store) => store.openProject(), false)
}

/** "Try the demo": the bundled Go orders API, then the route map. */
export function openDemoWithRoutes(): Promise<void> {
  return openThenShowRoutes((store) => store.openDemoProject(), true)
}
