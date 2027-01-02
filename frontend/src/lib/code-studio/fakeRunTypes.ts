/** Tipi della simulazione "Fake Run": dati soltanto, nessuna logica. */

export interface FakeRunSource { path: string; name: string; startLine: number; code: string }

/** `value` è un'espressione nel linguaggio della funzione, '' quando non è nota. */
export interface FakeRunInput { name: string; type: string; value: string }

export interface FakeRunStep {
  path: string
  line: number
  function: string
  note: string
  stack: { function: string; path: string; line: number }[]
  variables: { name: string; value: string }[]
}

export interface FakeRunTrace { steps: FakeRunStep[]; returns: string[]; panic: string | null; assumptions: string[] }

export interface FakeRunContext { language: string; target: FakeRunSource; called: FakeRunSource[]; unread: string[] }

export interface HttpInput { method: string; path: string; headers: Record<string, string>; body: string }

export interface FakeRunCase { id: string; name: string; description: string; inputs: FakeRunInput[] | null; http: HttpInput | null }
