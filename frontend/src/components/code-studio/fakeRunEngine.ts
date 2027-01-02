/** Le due richieste di Fake Run: gli input proposti e la simulazione. */
import { requestDocumentSymbols } from '@/lib/code-studio-lsp-api'
import type { ScopedExplainTarget } from '@/lib/code-studio/explainTarget'
import { parseHttpInput, parseInputs, parseTrace } from '@/lib/code-studio/fakeRunParse'
import { buildInputsPrompt, buildTracePrompt } from '@/lib/code-studio/fakeRunPrompt'
import { redactContext, redactHttp, redactInputs, redactKnown, redactText, restoreHttp, restoreTrace, secretsIn, type FakeRunRedact } from '@/lib/code-studio/fakeRunRedact'
import { alignInputs, sameSignature, signatureInputs } from '@/lib/code-studio/fakeRunSignature'
import { relocateTarget, targetByScope } from '@/lib/code-studio/fakeRunSource'
import type { FakeRunContext, FakeRunInput, FakeRunSource, FakeRunTrace, HttpInput } from '@/lib/code-studio/fakeRunTypes'
import type { GoIDEEditorDocument } from '@/stores/codeStudio'
import { freshDocuments } from '@/stores/codeStudioFreshDocuments'
import { pathForAI } from './aiPolicyGate'
import { askAboutCode } from './askAI'
import { flushCodeStudioDocument } from './codeStudioLspSync'
import { collectFakeRunContext } from './fakeRunContext'
import { routeOfRun } from './fakeRunRoutes'

const INPUTS_MAX_TOKENS = 2048
const TRACE_MAX_TOKENS = 8192
const HIDDEN_ASSUMPTION = 'Some values were hidden from the AI'
const UNREADABLE = 'The AI answer was not readable. Try again.'

export interface FakeRunRequest {
  sessionId: string
  relativePath: string
  language: string
  target: ScopedExplainTarget
  description: string
  inputs: FakeRunInput[]
  /** Diverso da null quando la funzione è un handler: gli input sono una richiesta. */
  http: HttpInput | null
  /** Segreti già rimessi negli input: da nascondere di nuovo. */
  secrets: string[]
  signal: AbortSignal
}

function openDocument({ sessionId, relativePath }: FakeRunRequest): GoIDEEditorDocument {
  const open = freshDocuments(sessionId).find(({ document }) => document.relativePath === relativePath)
  if (!open) throw new Error('Open the file of the function again, then retry.')
  return open
}

/** La funzione come è scritta adesso nell'editor, anche se è stata spostata o modificata. */
async function currentTarget(request: FakeRunRequest): Promise<{ documentId: string; target: ScopedExplainTarget }> {
  const { buffer, document } = openDocument(request)
  const moved = relocateTarget(request.target, buffer)
  if (moved) return { documentId: document.id, target: moved }
  await flushCodeStudioDocument(document.id)
  const symbols = await requestDocumentSymbols(request.sessionId, document.id).then((result) => result.symbols, () => [])
  const edited = openDocument(request).buffer === buffer ? targetByScope(symbols, request.target.scope, buffer, request.language) : null
  if (!edited) throw new Error('The function changed. Open Fake Run on it again.')
  return { documentId: document.id, target: edited }
}

/** Ciò che ha scritto l'utente, senza oscurare. */
const writtenBy = ({ description, inputs, http }: FakeRunRequest): string =>
  [description, ...inputs.map(({ value }) => value), ...(http ? [http.path, ...Object.values(http.headers), http.body] : [])].join('\n')

interface Reading { context: FakeRunContext; sources: FakeRunSource[]; hidden: boolean }

/**
 * Fa una domanda sulla funzione. Restituisce anche il contesto inviato e il codice vero da cui viene; remember
 * aggiunge i segreti di un testo della risposta a quelli da nascondere la prossima volta. I segreti già noti si
 * cercano solo in ciò che scrive l'utente: il codice si oscura sempre allo stesso modo.
 */
async function askAboutRun(request: FakeRunRequest, documentId: string, target: ScopedExplainTarget, maxTokens: number, prompt: (context: FakeRunContext, redactWritten: FakeRunRedact) => { system: string; user: string }) {
  const { sessionId, relativePath, language, signal } = request
  let reading: Reading | null = null
  const { answer, restore } = await askAboutCode({
    sessionId, relativePath, maxTokens, signal,
    build: async (redact, local) => {
      const plain = await collectFakeRunContext({ sessionId, documentId, relativePath, language, target, local })
      const context = redactContext(redact, plain)
      const question = prompt(context, redactKnown(redact, request.secrets))
      reading = {
        context,
        sources: [{ ...plain.target, path: relativePath }, ...plain.called, ...plain.declared],
        hidden: /ADOMNIA_REDACTED_\d/.test(redact(question.user)),
      }
      return question
    },
  })
  if (!reading) throw new Error(UNREADABLE)
  const read = reading as Reading
  const code = read.sources.map((source) => source.code).join('\n')
  const remember = (shown: string) => [...new Set([...request.secrets, ...secretsIn(shown, restore, { code, written: writtenBy(request) })])]
  return { answer, restore, remember, ...read }
}

/** Propone gli input dalla descrizione. */
export async function prepareFakeRun(request: FakeRunRequest): Promise<{ target: ScopedExplainTarget; inputs: FakeRunInput[]; http: HttpInput | null; secrets: string[] }> {
  const { documentId, target } = await currentTarget(request)
  const { answer, restore, remember } = await askAboutRun(request, documentId, target, INPUTS_MAX_TOKENS,
    (context, redact) => buildInputsPrompt(context, redactText(redact, request.description), request.http !== null, redactText(redact, routeOfRun(request.sessionId))))
  if (request.http) {
    const http = parseHttpInput(answer)
    if (!http) throw new Error(UNREADABLE)
    return { target, inputs: request.inputs, http: restoreHttp(restore, http), secrets: remember(JSON.stringify(http)) }
  }
  const parsed = parseInputs(answer)
  if (!parsed) throw new Error(UNREADABLE)
  const proposed = parsed.map(({ name, type, value }) => ({ name, type: restore(type), value: restore(value) }))
  const secrets = remember(parsed.map(({ type, value }) => `${type}\n${value}`).join('\n'))
  const signature = signatureInputs(target, request.language)
  return { target, inputs: signature ? alignInputs(signature, proposed) : proposed, http: null, secrets }
}

/** Un file di libreria parte con il solo nome: i passi tornano al percorso che si può aprire. */
function withRealPaths(trace: FakeRunTrace, relativePath: string): FakeRunTrace {
  const sent = pathForAI(relativePath)
  if (sent === relativePath) return trace
  const real = <T extends { path: string }>(item: T): T => (item.path === sent ? { ...item, path: relativePath } : item)
  return { ...trace, steps: trace.steps.map((step) => ({ ...real(step), stack: step.stack.map((frame) => real(frame)) })) }
}

/** Simula la funzione; result è null, e nulla è partito, se i parametri sono cambiati rispetto agli input. */
export async function simulateFakeRun(request: FakeRunRequest): Promise<{ target: ScopedExplainTarget; result: { trace: FakeRunTrace; sources: FakeRunSource[]; secrets: string[] } | null }> {
  const { http, inputs, language, relativePath } = request
  const { documentId, target } = await currentTarget(request)
  if (!http && !sameSignature(signatureInputs(request.target, language), signatureInputs(target, language))) return { target, result: null }
  const { answer, restore, context, sources, hidden, remember } = await askAboutRun(request, documentId, target, TRACE_MAX_TOKENS,
    (sent, redact) => buildTracePrompt(sent, http ? redactHttp(redact, http) : redactInputs(redact, inputs)))
  const trace = parseTrace(answer, context, http !== null)
  if (!trace) throw new Error(UNREADABLE)
  const shown = withRealPaths(restoreTrace(restore, trace), relativePath)
  const assumptions = hidden ? [...shown.assumptions, HIDDEN_ASSUMPTION] : shown.assumptions
  return { target, result: { trace: { ...shown, assumptions }, sources, secrets: remember(JSON.stringify(trace)) } }
}
