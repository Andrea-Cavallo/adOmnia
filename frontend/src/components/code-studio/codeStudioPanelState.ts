import { activeGoIDEDocument, useCodeStudioStore, type GoIDEState } from '@/stores/codeStudio'

export const PANEL_STATE_KEYS = [
  'activeSessionId', 'capabilities', 'activeWorkspaceId', 'layout', 'sessions', 'error', 'recentProjects', 'loading', 'initialized', 'toolchains', 'splitBySession', 'showIgnoredBySession',
  'runConfigsBySession', 'executions', 'closedDocuments', 'activeRunBySession', 'activeConfigBySession',
  'updateLayout', 'toggleEditorMaximized', 'openProject', 'startRun', 'startConfiguredRun', 'startConfiguredBuild', 'saveRunConfiguration', 'setSplit', 'detectToolchain', 'stopRun', 'initialize', 'clearError',
  'toggleShowIgnored', 'togglePinned', 'setToolAuthorization', 'setQuickOpen', 'selectSession', 'selectRunConfiguration', 'restartRun',
  'reopenClosedDocument', 'removeRecentProject',
] as const satisfies ReadonlyArray<keyof GoIDEState>

export type PanelState = Pick<GoIDEState, (typeof PANEL_STATE_KEYS)[number]>

/** Solo i campi usati dal pannello: buffer, console e ricerche non devono ridisegnare l'intero IDE. */
export function selectPanelState(state: GoIDEState): PanelState {
  return Object.fromEntries(PANEL_STATE_KEYS.map((key) => [key, state[key]])) as PanelState
}

export function currentSessionDocuments(sessionId: string | undefined) {
  return useCodeStudioStore.getState().documents.filter((item) => item.document.sessionId === sessionId)
}

export function currentActiveDocument() {
  return activeGoIDEDocument(useCodeStudioStore.getState())
}
