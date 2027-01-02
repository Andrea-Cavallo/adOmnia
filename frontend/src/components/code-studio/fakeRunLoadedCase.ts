/** Caricare un caso salvato, e ricordare da quale descrizione vengono i suoi valori. */
import { create } from 'zustand'
import { keepValues, signatureInputs } from '@/lib/code-studio/fakeRunSignature'
import type { FakeRunCase } from '@/lib/code-studio/fakeRunTypes'
import { prepareInputs, setDescription, setHttp, setInputs, useFakeRunStore, type FakeRunState } from '@/stores/codeStudioFakeRun'

/** Per sessione, il caso da cui vengono gli input. Vive fuori dal pannello, che si smonta quando si apre un altro strumento. */
export const useLoadedCase = create<Readonly<Record<string, { functionKey: string; description: string } | undefined>>>(() => ({}))

const forget = (sessionId: string) => useLoadedCase.setState({ [sessionId]: undefined })

/** Aperta un'altra funzione: tornando alla prima gli input sono di nuovo vuoti. */
export function forgetOtherCase(sessionId: string, functionKey: string): void {
  const loaded = useLoadedCase.getState()[sessionId]
  if (loaded && loaded.functionKey !== functionKey) forget(sessionId)
}

/** Mette il caso al posto degli input. Restituisce quanti valori non valgono più, perché nel frattempo i parametri sono cambiati. */
export function loadCase({ sessionId, functionKey, target, language }: FakeRunState, { description, inputs, http }: FakeRunCase): number {
  setDescription(sessionId, description)
  useLoadedCase.setState({ [sessionId]: { functionKey, description } })
  if (http || !inputs) {
    setHttp(sessionId, http)
    return 0
  }
  setHttp(sessionId, null)
  const fields = signatureInputs(target, language)
  setInputs(sessionId, fields ? keepValues(fields, inputs) : inputs)
  return fields ? inputs.filter((input) => input.value !== '' && !fields.some(({ name, type }) => name === input.name && type === input.type)).length : 0
}

/** Prepara gli input; se ne arrivano di nuovi, non vengono più dal caso caricato. */
export async function prepareFromDescription(sessionId: string): Promise<void> {
  const loaded = useLoadedCase.getState()[sessionId]
  const before = useFakeRunStore.getState().runs[sessionId]
  await prepareInputs(sessionId)
  const now = useFakeRunStore.getState().runs[sessionId]
  const replaced = now?.inputs !== before?.inputs || now?.http !== before?.http
  if (loaded && replaced && useLoadedCase.getState()[sessionId] === loaded) forget(sessionId)
}
