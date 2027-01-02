import { confirm, type ConfirmOptions } from '@/lib/confirmDialog'
import { isRemoteSessionId } from '@/lib/code-studio/remoteSession'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'

/** Permette o revoca gli strumenti del progetto attivo; se li permette, cerca la toolchain e avvia il language server. */
export async function authorizeProjectTools(allowed: boolean): Promise<void> {
  const { activeSessionId, setToolAuthorization, detectToolchain } = useCodeStudioStore.getState()
  await setToolAuthorization(allowed)
  if (!allowed || !activeSessionId || isRemoteSessionId(activeSessionId)) return
  await detectToolchain()
  await useCodeStudioLspStore.getState().ensureStarted(activeSessionId)
}

/** La domanda prima di fidarsi di una cartella locale: che cosa permette, dove vale e per quanto. */
export const trustFolderQuestion = (rootPath: string): ConfirmOptions => ({
  title: 'Trust this folder?',
  message: `${rootPath}\n\nTrusting lets Code Studio run language servers, build tools, tests, debuggers and terminals for this project. It covers the whole folder and is remembered until you revoke it. Only trust code you know. You can still browse and edit files without trusting it.`,
  confirmLabel: 'Trust Folder',
  cancelLabel: 'Browse Only',
})

/** Chiede, e solo con un sì permette gli strumenti del progetto. */
export async function requestProjectTools(sessionId: string): Promise<void> {
  const { sessions } = useCodeStudioStore.getState()
  const project = sessions.find(({ id }) => id === sessionId)?.project
  if (!project || !await confirm(trustFolderQuestion(project.rootPath))) return
  // Il permesso va al progetto attivo: se intanto è cambiato, non è quello della domanda.
  if (useCodeStudioStore.getState().activeSessionId === sessionId) await authorizeProjectTools(true)
}
