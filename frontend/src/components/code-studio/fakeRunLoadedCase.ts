/** Caricare un caso salvato, e ricordare da quale descrizione vengono i suoi valori. */
import { create } from 'zustand'
import { keepValues, signatureInputs } from '@/lib/code-studio/fakeRunSignature'
import type { FakeRunCase } from '@/lib/code-studio/fakeRunTypes'
import { prepareInputs, setDescription, setHttp, setInputs, useFakeRunStore, type FakeRunState } from '@/stores/codeStudioFakeRun'

type Loaded = Readonly<Record<string, { description: string } | undefined>>

/** Per funzione di una sessione, il caso da cui vengono gli input. Vive fuori dal pannello, che si smonta quando si apre un altro strumento. */
export const useLoadedCase = create<Loaded>(() => ({}))

export const loadedCaseKey = ({ sessionId, functionKey }: Pick<FakeRunState, 'sessionId' | 'functionKey'>): string => `${sessionId}\u0000${functionKey}`

/** Mette il caso al posto degli input. Restituisce quanti valori non valgono più, perché nel frattempo i parametri sono cambiati. */
export function loadCase(run: FakeRunState, { description, inputs, http }: FakeRunCase): number {
  const { sessionId, target, language } = run
  setDescription(sessionId, description)
  useLoadedCase.setState({ [loadedCaseKey(run)]: { description } })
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
  const before = useFakeRunStore.getState().runs[sessionId]
  if (!before) return
  const key = loadedCaseKey(before)
  const loaded = useLoadedCase.getState()[key]
  await prepareInputs(sessionId)
  const now = useFakeRunStore.getState().runs[sessionId]
  const replaced = now?.functionKey === before.functionKey && (now.inputs !== before.inputs || now.http !== before.http)
  if (loaded && replaced && useLoadedCase.getState()[key] === loaded) useLoadedCase.setState({ [key]: undefined })
}

useFakeRunStore.subscribe(({ runs }, previous) => {
  // Un progetto chiuso porta via i suoi casi.
  const closed = Object.keys(previous.runs).filter((id) => !runs[id])
  if (closed.length === 0) return
  const kept = Object.entries(useLoadedCase.getState()).filter(([key]) => !closed.some((id) => key.startsWith(`${id}\u0000`)))
  useLoadedCase.setState(Object.fromEntries(kept), true)
})
