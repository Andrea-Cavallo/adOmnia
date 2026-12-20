import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'

/** Run with Race Detector: la configurazione attiva più -race, una volta sola. I segreti non vengono richiesti. */
export function withRaceDetector<T extends { goArguments?: string[] }>(request: T): T {
  const goArguments = request.goArguments ?? []
  return goArguments.includes('-race') ? request : { ...request, goArguments: [...goArguments, '-race'] }
}

export const LINT_ON_SAVE_DEBOUNCE_MS = 800

let lintOnSaveTimer: ReturnType<typeof setTimeout> | null = null

/** Salvataggi ravvicinati producono un solo lint; quello in corso viene annullato dal successivo. */
export function scheduleLintOnSave(sessionId: string): void {
  if (lintOnSaveTimer) clearTimeout(lintOnSaveTimer)
  lintOnSaveTimer = setTimeout(() => void useCodeStudioLspStore.getState().runLint(sessionId), LINT_ON_SAVE_DEBOUNCE_MS)
}
