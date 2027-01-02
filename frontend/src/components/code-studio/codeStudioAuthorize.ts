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
