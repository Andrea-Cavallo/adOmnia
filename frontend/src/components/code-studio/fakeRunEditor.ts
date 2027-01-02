/** Fake Run e l'editor: la funzione al cursore e la riga del passo, senza toccare cursore e focus. */
import { create } from 'zustand'
import type { Monaco } from '@/lib/monacoRef'
import { requestDocumentSymbols } from '@/lib/code-studio-lsp-api'
import { flushBufferSync } from '@/lib/code-studio/codeStudioBufferSync'
import type { ScopedExplainTarget } from '@/lib/code-studio/explainTarget'
import type { FakeRunTrace } from '@/lib/code-studio/fakeRunTypes'
import { isRemoteSessionId } from '@/lib/code-studio/remoteSession'
import { useCodeStudioStore, type GoIDEEditorDocument } from '@/stores/codeStudio'
import { fakeRunStepLine, openFakeRun, useFakeRunStore } from '@/stores/codeStudioFakeRun'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { documentForModel } from './codeStudioLanguageFeatures'
import { activeCodeStudioEditor, mountedCodeStudioEditors, subscribeCodeStudioEditor } from './codeStudioEditorRegistry'
import { flushCodeStudioDocument } from './codeStudioLspSync'
import { editorModelUri } from './codeStudioModelUri'
import { isTrusted, NEEDS_TRUST } from './fakeRunTrust'
import { scopedTargetAt } from './useExplainTarget'

export const NO_FUNCTION = 'Put the caret inside a function, then try again.'

/** Per sessione: si sta cercando la funzione al cursore, oppure perché non si è trovata. */
type Lookup = { searching: true } | { searching: false; problem: string }

/** focus: il pannello della sessione prende il focus appena si vede; vale una volta. */
export const useFakeRunLookup = create<{ lookups: Readonly<Record<string, Lookup | undefined>>; focus: string | null }>(() => ({ lookups: {}, focus: null }))

const setLookup = (sessionId: string, lookup?: Lookup) => useFakeRunLookup.setState(({ lookups }) => ({ lookups: { ...lookups, [sessionId]: lookup } }))

/** Toglie il problema dell'ultima ricerca; una ancora in corso non cambierà più la funzione mostrata. */
export const clearFakeRunLookup = (sessionId: string): void => setLookup(sessionId)

function showPanel(sessionId: string): void {
  useFakeRunLookup.setState({ focus: sessionId })
  useCodeStudioLspStore.getState().showToolWindow('fakerun')
}

/** Dalla scheda della funzione, che la conosce già. */
export function showFakeRun({ document: { id, sessionId, relativePath, language } }: GoIDEEditorDocument, target: ScopedExplainTarget): void {
  setLookup(sessionId)
  openFakeRun(sessionId, id, relativePath, language, target)
  showPanel(sessionId)
}

async function targetAtCaret(sessionId: string): Promise<{ document: GoIDEEditorDocument; target: ScopedExplainTarget }> {
  if (!isTrusted(sessionId)) throw new Error(NEEDS_TRUST)
  const editor = activeCodeStudioEditor()
  const model = editor?.getModel()
  const position = editor?.getPosition()
  const shown = model ? documentForModel(model) : null
  if (!position || shown?.document.sessionId !== sessionId) throw new Error(NO_FUNCTION)
  const { id, language } = shown.document
  const current = () => useCodeStudioStore.getState().documents.find(({ document }) => document.id === id)
  flushBufferSync(id)
  const before = current()
  if (!before) throw new Error(NO_FUNCTION)
  await flushCodeStudioDocument(id)
  const { symbols } = await requestDocumentSymbols(sessionId, id).catch(() => { throw new Error('The language server could not read this file. Wait until it is ready, then try again.') })
  flushBufferSync(id)
  const document = current()
  if (document?.buffer !== before.buffer) throw new Error('The code changed meanwhile. Try again.')
  const target = scopedTargetAt(symbols, position.lineNumber, position.column, document.buffer, language)
  if (!target) throw new Error(NO_FUNCTION)
  return { document, target }
}

/** Apre il pannello sulla funzione al cursore; se non c'è, il pannello dice perché e tiene ciò che mostrava. */
export async function openFakeRunAtCaret(sessionId: string): Promise<void> {
  showPanel(sessionId)
  if (isRemoteSessionId(sessionId)) return
  const searching: Lookup = { searching: true }
  setLookup(sessionId, searching)
  // Una ricerca più recente o una funzione scelta nel frattempo vincono su questa.
  const superseded = () => useFakeRunLookup.getState().lookups[sessionId] !== searching
  try {
    const { document, target } = await targetAtCaret(sessionId)
    if (superseded()) return
    setLookup(sessionId)
    openFakeRun(sessionId, document.document.id, document.document.relativePath, document.document.language, target)
  } catch (error) {
    if (!superseded()) setLookup(sessionId, { searching: false, problem: error instanceof Error ? error.message : String(error) })
  }
}

/** Il passo mostrato adesso, se il risultato è ancora trace. */
function shownStep(sessionId: string, trace: FakeRunTrace) {
  const run = useFakeRunStore.getState().runs[sessionId]
  return run?.trace === trace ? { run, step: trace.steps[run.step] } : null
}

/** Il file del passo diventa quello attivo, come anteprima: scorrere i passi non riempie la barra dei tab. */
export async function openFakeRunStepFile(sessionId: string, trace: FakeRunTrace): Promise<void> {
  const shown = shownStep(sessionId, trace)
  const { activeSessionId, activeDocumentBySession, documents, openDocument, previewDocumentBySession } = useCodeStudioStore.getState()
  if (!shown || activeSessionId !== sessionId) return
  const { run, step: { path } } = shown
  const open = documents.find(({ document }) => document.sessionId === sessionId && document.relativePath === path)
  if (open && activeDocumentBySession[sessionId] === open.document.id) return
  // Un file di libreria già chiuso non è del progetto.
  if (!open && /^(?:\/|[A-Za-z]:)/.test(path)) return
  // Il file della funzione serve per simulare di nuovo: un'altra anteprima non lo deve chiudere.
  if (previewDocumentBySession[sessionId] === run.documentId) {
    useCodeStudioStore.setState((state) => ({ previewDocumentBySession: { ...state.previewDocumentBySession, [sessionId]: null } }))
  }
  await openDocument(path, { preview: true })
  // Aperto tardi, dopo un altro passo: vale quello di adesso.
  const now = shownStep(sessionId, trace)
  if (now && now.step.path !== path) await openFakeRunStepFile(sessionId, trace)
}

function stepDecoration(line: number): Monaco.editor.IModelDeltaDecoration {
  return {
    range: { startLineNumber: line, startColumn: 1, endLineNumber: line, endColumn: 1 },
    options: { isWholeLine: true, className: 'fake-run-line', linesDecorationsClassName: 'fake-run-line-mark' },
  }
}

/**
 * Evidenzia la riga del passo in ogni editor che ne mostra il file e la segue se il testo si sposta; niente
 * riga se quel codice è cambiato. Con reveal la porta in vista. Restituisce la funzione che toglie tutto.
 */
export function highlightFakeRunStep(sessionId: string, trace: FakeRunTrace, step: number, reveal: boolean): () => void {
  const { path, line } = trace.steps[step]
  const editors = new Map<Monaco.editor.IStandaloneCodeEditor, { marks: Monaco.editor.IEditorDecorationsCollection; model: Monaco.IDisposable; revealed: boolean }>()
  const frames: number[] = []

  const apply = () => {
    const run = useFakeRunStore.getState().runs[sessionId]
    const document = useCodeStudioStore.getState().documents.find((item) => item.document.sessionId === sessionId && item.document.relativePath === path)
    const now = run?.trace === trace && document ? fakeRunStepLine(run, path, line) : null
    const uri = document && editorModelUri(document.document)
    for (const [editor, state] of editors) {
      if (now === null || editor.getModel()?.uri.toString() !== uri) { state.marks.clear(); continue }
      state.marks.set([stepDecoration(now)])
      if (!reveal || state.revealed) continue
      state.revealed = true
      // Al fotogramma dopo: cambiando file, l'editor rimette prima la sua vecchia posizione.
      frames.push(requestAnimationFrame(() => editor.revealLineInCenterIfOutsideViewport(now)))
    }
  }
  const watchEditors = () => {
    for (const editor of mountedCodeStudioEditors()) {
      if (!editors.has(editor)) editors.set(editor, { marks: editor.createDecorationsCollection(), model: editor.onDidChangeModel(apply), revealed: false })
    }
    apply()
  }

  watchEditors()
  const stopEditors = subscribeCodeStudioEditor(watchEditors)
  const stopDocuments = useCodeStudioStore.subscribe((state, previous) => { if (state.documents !== previous.documents) apply() })
  return () => {
    stopEditors()
    stopDocuments()
    frames.forEach((frame) => cancelAnimationFrame(frame))
    for (const { marks, model } of editors.values()) { model.dispose(); marks.clear() }
  }
}
