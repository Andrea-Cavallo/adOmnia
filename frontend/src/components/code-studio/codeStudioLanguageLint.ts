import type { CancellablePromise } from '@wailsio/runtime'
import { create } from 'zustand'
import { ideLanguage, ideLanguageForEditor } from '@/components/ide/languages'
import { applyLanguageLintFix, discardLanguageLintFix, languageLintFixCommands, lintLanguageProject, previewLanguageLintFix, type GoIDEWorkspaceChange, type LanguageLintCommand } from '@/lib/code-studio-lsp-api'
import { logBackgroundError } from '@/lib/code-studio/backgroundError'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { studioToast } from '@/stores/codeStudioToast'
import { lineEditsFor } from './codeStudioAIFix'

/** What the Problems panel says about the linter of one language. */
export interface LanguageLintStatus {
  running: 'lint' | 'fix' | null
  /** When the running command started, in milliseconds of the system clock. */
  startedAt: number | null
  error: string | null
  notice: string | null
}

interface LanguageLintState {
  /** session → language → status. */
  status: Record<string, Record<string, LanguageLintStatus>>
}

const IDLE: LanguageLintStatus = { running: null, startedAt: null, error: null, notice: null }
const MODIFIED = 2
/** For the tools that compile the project. */
const LINT_AGAIN = 'The lint runs again after you apply the fixes: one that breaks the build shows up in Problems.'

export const useLanguageLintStore = create<LanguageLintState>(() => ({ status: {} }))

const requests = new Map<string, CancellablePromise<unknown>>()
const requestKey = (sessionId: string, language: string) => `${sessionId}|${language}`
const languageName = (language: string) => ideLanguage(language)?.name ?? language

function setStatus(sessionId: string, language: string, status: Partial<LanguageLintStatus>): void {
  useLanguageLintStore.setState((state) => ({ status: { ...state.status, [sessionId]: { ...state.status[sessionId], [language]: { ...IDLE, ...status } } } }))
}

/** Also brings Problems forward: the message is there. */
function fail(sessionId: string, language: string, error: string): void {
  setStatus(sessionId, language, { error })
  useCodeStudioLspStore.getState().showToolWindow('problems')
}

export function dismissLanguageLintStatus(sessionId: string, language: string): void {
  setStatus(sessionId, language, {})
}

/** Stops the lint, or the preparation of the fixes, of a language. Its late answer is ignored. */
export function cancelLanguageLint(sessionId: string, language: string): void {
  const key = requestKey(sessionId, language)
  const request = requests.get(key)
  if (!request) return
  requests.delete(key)
  void request.cancel()
  setStatus(sessionId, language, {})
}

/** Waits for request: null when it failed (the panel shows why) or was stopped. One run at a time per language. */
async function track<T>(sessionId: string, language: string, running: 'lint' | 'fix', start: () => CancellablePromise<T>): Promise<T | null> {
  cancelLanguageLint(sessionId, language)
  const key = requestKey(sessionId, language)
  const request = start()
  requests.set(key, request)
  setStatus(sessionId, language, { running, startedAt: Date.now() })
  useCodeStudioLspStore.getState().showToolWindow('problems')
  const unsubscribe = useCodeStudioStore.subscribe((state) => {
    if (state.sessions.some((session) => session.id === sessionId)) return
    cancelLanguageLint(sessionId, language)
    useLanguageLintStore.setState(({ status }) => ({ status: Object.fromEntries(Object.entries(status).filter(([id]) => id !== sessionId)) }))
  })
  try {
    const result = await request
    return requests.get(key) === request ? result : null
  } catch (error) {
    if (requests.get(key) === request) fail(sessionId, language, error instanceof Error ? error.message : String(error))
    return null
  } finally {
    unsubscribe()
    if (requests.get(key) === request) requests.delete(key)
  }
}

function isReadBy(language: string, document: { language: string; relativePath: string }): boolean {
  if (ideLanguageForEditor(document.language)?.id === language) return true
  return !!ideLanguage(language)?.manifests?.includes(document.relativePath.split('/').pop() ?? '')
}

/** The files of the language with changes that the tool does not see. */
function unsavedFiles(sessionId: string, language: string): string[] {
  return useCodeStudioStore.getState().documents
    .filter((item) => item.dirty && item.document.sessionId === sessionId && isReadBy(language, item.document))
    .map((item) => item.document.relativePath)
}

/** Lints the saved files of every project of the language and shows the findings in Problems. */
export async function lintLanguage(sessionId: string, language: string): Promise<void> {
  const unsaved = unsavedFiles(sessionId, language).length
  const result = await track(sessionId, language, 'lint', () => lintLanguageProject(sessionId, language))
  const { setLanguageLintReports } = useCodeStudioLspStore.getState()
  if (!result) {
    // A failed run says nothing about the project: old findings beside its error would look current.
    if (useLanguageLintStore.getState().status[sessionId]?.[language]?.error) setLanguageLintReports(sessionId, language, [])
    return
  }
  setLanguageLintReports(sessionId, language, result.reports)
  const notices = [
    unsaved > 0 && `${unsaved} unsaved ${languageName(language)} ${unsaved === 1 ? 'file was' : 'files were'} linted as last saved.`,
    result.truncated && `Only the first ${result.issueCount} problems are shown.`,
  ].filter(Boolean)
  setStatus(sessionId, language, { error: result.error || null, notice: notices.join(' ') || null })
  if (result.issueCount === 0 && !result.error) studioToast('No lint problems')
}

function refuseUnsaved(sessionId: string, language: string): boolean {
  const unsaved = unsavedFiles(sessionId, language)
  if (unsaved.length === 0) return false
  fail(sessionId, language, `Save ${unsaved.join(', ')} first: fixes change the saved files.`)
  return true
}

function discardFix(sessionId: string, language: string, previewId: string): void {
  void discardLanguageLintFix(sessionId, language, previewId).catch(logBackgroundError('discard the lint fixes'))
}

/** Another preview has its own cancel action, which replacing it would lose. */
function refuseOpenPreview(sessionId: string, language: string): boolean {
  if (!useCodeStudioLspStore.getState().pendingChange) return false
  fail(sessionId, language, 'Apply or close the open preview first, then ask for the fixes again.')
  return true
}

/**
 * Prepares the automatic fixes and shows them. They are written only when the user confirms the preview.
 * mayRun shows the commands and asks first, for a tool that runs code of the project.
 */
export async function previewLintFix(sessionId: string, language: string, mayRun?: (commands: readonly LanguageLintCommand[]) => Promise<boolean>): Promise<void> {
  if (refuseOpenPreview(sessionId, language) || refuseUnsaved(sessionId, language)) return
  if (mayRun) {
    const commands = await track(sessionId, language, 'fix', () => languageLintFixCommands(sessionId, language))
    if (!commands) return
    setStatus(sessionId, language, {})
    if (!(await mayRun(commands))) return
  }
  const preview = await track(sessionId, language, 'fix', () => previewLanguageLintFix(sessionId, language))
  if (!preview) return
  setStatus(sessionId, language, {})
  const notes = preview.notes ?? []
  if (!preview.id) {
    const nothing = `No lint problems that ${languageName(language)} can fix`
    if (notes.length > 0) setStatus(sessionId, language, { notice: [`${nothing}.`, ...notes].join('\n') })
    else studioToast(nothing, 'info')
    return
  }
  const discard = () => discardFix(sessionId, language, preview.id)
  if (refuseOpenPreview(sessionId, language)) {
    discard()
    return
  }
  const change: GoIDEWorkspaceChange = {
    ...preview.change, sessionId,
    files: preview.change.files.map((file) => ({ ...file, edits: lineEditsFor(file.originalContent ?? '', file.newContent).edits })),
  }
  const apply = () => applyFix(sessionId, language, preview.id, change)
  useCodeStudioLspStore.setState({ pendingChange: change, pendingChangeOnCancel: discard, pendingChangeApply: { change, apply, notes: mayRun ? [...notes, LINT_AGAIN] : notes } })
}

async function applyFix(sessionId: string, language: string, previewId: string, change: GoIDEWorkspaceChange): Promise<void> {
  if (refuseUnsaved(sessionId, language)) {
    discardFix(sessionId, language, previewId)
    return
  }
  let fixed
  try {
    fixed = await applyLanguageLintFix(sessionId, language, previewId)
  } catch (error) {
    fail(sessionId, language, error instanceof Error ? error.message : String(error))
    return
  }
  if (fixed.withoutHistory.length > 0) {
    useCodeStudioLspStore.setState({ message: `The fixes are written, but Local History does not have the previous version of ${fixed.withoutHistory.join(', ')}.` })
  }
  const changes = change.files.map((file) => ({ path: file.path, relativePath: file.relativePath, kind: MODIFIED } as const))
  await useCodeStudioStore.getState().handleFilesChanged(sessionId, { changes, overflow: false, limited: false })
  studioToast(`Fixed lint problems in ${changes.length} ${changes.length === 1 ? 'file' : 'files'}`)
  await lintLanguage(sessionId, language)
}
