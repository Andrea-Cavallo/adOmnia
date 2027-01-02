import { monaco, type Monaco } from '@/lib/monacoRef'
import { listGoIDEAIExcludedPaths } from '@/lib/code-studio-api'
import { getGoIDEFileAtRevision } from '@/lib/code-studio-vcs-api'
import { createAIRedactor } from '@/lib/aiRedaction'
import { useCopilotStore } from '@/stores/copilot'
import { useCodeStudioStore, type GoIDEEditorDocument } from '@/stores/codeStudio'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { useCodeStudioTestsStore } from '@/stores/codeStudioTests'
import { isChatPane, type CodeStudioChatPane, useCodeStudioAssistantStore } from '@/stores/codeStudioAssistant'
import { usePiAgentStore } from '@/stores/piAgent'
import { useMilkStore } from '@/stores/milk'
import { useClaudeCodeStore } from '@/stores/claudeCode'
import { blockedByPolicy, pathForAI } from './aiPolicyGate'
import { documentForModel, documentServerReady } from './codeStudioLanguageFeatures'
import { openInlineAssistant } from './codeStudioInlineAssistantSession'
import { findLocations } from './codeStudioLocationSearch'
import type { GoIDEArchitecture } from '@/lib/code-studio-api'
import { architectureFor, cachedArchitecture } from '@/lib/code-studio/architectureCache'
import { mergedReports } from '@/stores/codeStudioLsp'
import { liveDatabaseSchema, liveKafkaMetadata } from './codeStudioAILiveContext'
import { testFailurePaths } from '@/lib/code-studio/testFailureAI'
import {
  CODE_STUDIO_AI_ACTIONS, architectureBrief, architectureBriefPaths, buildAIActionPrompt, enclosingTopLevelBlock, unifiedDiff,
  type CodeStudioAIAction, type CodeStudioAIBrief, type CodeStudioAIContext,
} from './codeStudioAIActions'

const MAX_REFERENCES = 25
const MAX_FAILING_TESTS = 5
const MAX_WORKSPACE_ERRORS = 20

function notify(message: string | null): void {
  useCodeStudioLspStore.setState({ message })
}

/** La chat già aperta vince; altrimenti quella pronta: milk, Claude Code, Copilot. */
export function targetAssistant(): CodeStudioChatPane {
  const pane = useCodeStudioAssistantStore.getState().pane
  if (isChatPane(pane)) return pane
  if (usePiAgentStore.getState().status?.state === 'ready' && useCodeStudioAssistantStore.getState().lastProvider === 'pi') return 'pi'
  if (useMilkStore.getState().status?.state === 'ready') return 'milk'
  if (useClaudeCodeStore.getState().status?.state === 'ready') return 'claude'
  if (useCopilotStore.getState().status?.state === 'ready') return 'copilot'
  return useCopilotStore.getState().settings?.enabled && !useMilkStore.getState().settings?.enabled ? 'copilot' : 'milk'
}

/** Funzione scelta dal chiamante, al posto di selezione e cursore. */
export interface CodeStudioAIActionTarget { startLine: number; endLine: number; line: number; column: number }

function focusOf(editor: Monaco.editor.ICodeEditor, model: Monaco.editor.ITextModel, target?: CodeStudioAIActionTarget): CodeStudioAIContext['focus'] {
  if (target) {
    const { startLine, endLine } = target
    return { startLine, endLine, code: model.getLinesContent().slice(startLine - 1, endLine).join('\n'), kind: 'function' }
  }
  const selection = editor.getSelection()
  if (selection && !selection.isEmpty()) {
    return { startLine: selection.startLineNumber, endLine: selection.endLineNumber, code: model.getValueInRange(selection), kind: 'selection' }
  }
  const lines = model.getLinesContent()
  const block = enclosingTopLevelBlock(lines, editor.getPosition()?.lineNumber ?? 1)
  if (block) return { ...block, code: lines.slice(block.startLine - 1, block.endLine).join('\n'), kind: 'function' }
  return { startLine: 1, endLine: lines.length, code: model.getValue(), kind: 'file' }
}

async function referencesAt(editor: Monaco.editor.ICodeEditor, document: GoIDEEditorDocument, target?: CodeStudioAIActionTarget): Promise<{ symbol?: string; references: string[]; paths: string[] }> {
  const model = editor.getModel()
  const position = target ? { lineNumber: target.line, column: target.column } : editor.getPosition()
  const symbol = model && position ? model.getWordAtPosition(position)?.word : undefined
  if (!symbol || !position || !await documentServerReady(document)) return { references: [], paths: [] }
  try {
    const { sessionId, id: documentId } = document.document
    const locations = await findLocations({ sessionId, documentId, kind: 'plainReferences', line: position.lineNumber, column: position.column }) ?? []
    const internal = locations.filter((location) => !location.external && location.relativePath).slice(0, MAX_REFERENCES)
    const references = internal.map((location) => `${location.relativePath}:${location.range.startLine}${location.preview ? ` ${location.preview.trim()}` : ''}`)
    return { symbol, references, paths: internal.map((location) => location.relativePath!) }
  } catch {
    return { symbol, references: [], paths: [] }
  }
}

/** Latest test context, with every source path used by failing output kept for policy validation. */
function testContext(sessionId: string, relativePath: string, projectRoot: string): Pick<CodeStudioAIContext, 'failingTests' | 'coverage'> & { paths: string[] } {
  const runs = useCodeStudioTestsStore.getState().runs[sessionId] ?? []
  const latest = runs[runs.length - 1]
  const covered = [...runs].reverse().find((run) => run.coverage)?.coverage?.files.find((file) => file.relativePath === relativePath)
  const coverage = covered ? { percent: covered.percent, uncovered: covered.functions.filter((fn) => fn.percent < 100).map((fn) => `${fn.name} (${fn.percent.toFixed(0)}%)`).slice(0, 20) } : undefined
  if (!latest) return { failingTests: [], coverage, paths: [] }
  const failed = latest.results.filter((result) => result.status === 'fail' && result.name).slice(0, MAX_FAILING_TESTS)
  const paths = [...new Set(failed.flatMap((result) => [
    ...(result.directory ? [result.directory] : []),
    ...testFailurePaths(latest, result, result.output ?? '', projectRoot),
  ]).map((path) => path.replace(/\\/g, '/')))]
  const safe = paths.every((path) => path && !path.startsWith('/') && !/^[A-Za-z]:\//.test(path) && !path.split('/').includes('..'))
  return {
    failingTests: safe ? failed.map((result) => ({ name: `${result.package}.${result.name}`, output: result.output ?? '' })) : [],
    coverage,
    paths: safe ? paths : [],
  }
}

async function diffAgainstHead(sessionId: string, relativePath: string, buffer: string): Promise<string | undefined> {
  try {
    return unifiedDiff(await getGoIDEFileAtRevision(sessionId, relativePath, 'HEAD'), buffer) || undefined
  } catch {
    return undefined // file nuovo o progetto senza Git
  }
}

type ProjectBrief = Pick<CodeStudioAIContext, 'architecture' | 'databaseSchema' | 'brokerMetadata'> & { paths?: string[] }

/** Analisi dell'Architecture Explorer (in cache se già fatta); senza analisi l'azione parte col solo codice. */
async function briefFor(sessionId: string, brief: CodeStudioAIBrief): Promise<ProjectBrief> {
  let report: GoIDEArchitecture
  try {
    if (!cachedArchitecture(sessionId)) notify('Analysing the project architecture for the AI…')
    report = (await architectureFor(sessionId)).report
  } catch {
    return {} // progetto non autorizzato o go/packages non disponibile
  }
  const paths = architectureBriefPaths(report, brief)
  if (!paths) return {} // A section without verifiable source paths is omitted.
  const architecture = architectureBrief(report, brief) || undefined
  // I servizi veri del progetto, quando ci sono: un database o un broker spento non blocca l'azione.
  if (brief === 'data') {
    const tables = report.queries.flatMap((query) => query.tables)
    return { architecture, paths, databaseSchema: await liveDatabaseSchema(sessionId, tables).catch(() => undefined) }
  }
  if (brief === 'events') {
    const topics = [...new Set(report.entries.flatMap((entry) => entry.topics ?? []))]
    return { architecture, paths, brokerMetadata: await liveKafkaMetadata(sessionId, topics).catch(() => undefined) }
  }
  return { architecture, paths }
}

/** Errori di compilazione degli altri file del workspace (gopls e linter): spesso la causa sta lì. */
function workspaceErrors(sessionId: string, relativePath: string): CodeStudioAIContext['workspaceErrors'] {
  const state = useCodeStudioLspStore.getState()
  return Object.values(mergedReports(state.diagnostics[sessionId], state.lint[sessionId]?.reports))
    .filter((report) => report.relativePath && report.relativePath !== relativePath)
    .flatMap((report) => report.diagnostics.filter((diagnostic) => diagnostic.severity === 1).map((diagnostic) => ({ path: report.relativePath!, line: diagnostic.range.startLine, message: diagnostic.message })))
    .slice(0, MAX_WORKSPACE_ERRORS)
}

/** Raccoglie il contesto e apre la chat con il prompt pronto: niente parte senza l'invio dell'utente. */
export async function runCodeStudioAIAction(editor: Monaco.editor.ICodeEditor, action: CodeStudioAIAction, target?: CodeStudioAIActionTarget): Promise<void> {
  const model = editor.getModel()
  const document = model ? documentForModel(model) : null
  if (!model || !document) return
  const { sessionId, relativePath, language } = document.document
  // Subito: durante le attese le righe possono spostarsi.
  const focus = focusOf(editor, model, target)
  const problems = monaco.editor.getModelMarkers({ resource: model.uri })
    .filter((marker) => marker.severity >= monaco.MarkerSeverity.Warning)
    .sort((a, b) => b.severity - a.severity || a.startLineNumber - b.startLineNumber)
    .map((marker) => ({ line: marker.startLineNumber, message: marker.message, source: typeof marker.source === 'string' ? marker.source : undefined }))
  if (action.id === 'explain-error' && problems.length === 0) {
    notify('Explain Error: this file has no errors or warnings.')
    return
  }
  try {
    const assistant = targetAssistant()
    // ponytail: milk e Copilot sono trattati come provider remoti (milk può avere agenti cloud).
    const localProvider = assistant === 'local'
    const blocked = await blockedByPolicy(sessionId, relativePath, localProvider)
    if (blocked) {
      notify(`${action.label}: ${blocked}.`)
      return
    }
    notify(`${action.label}: collecting context…`)
    const buffer = model.getValue()
    const projectRoot = useCodeStudioStore.getState().sessions.find((session) => session.id === sessionId)?.project.realPath ?? ''
    const [references, diff, project] = await Promise.all([
      referencesAt(editor, document, target),
      diffAgainstHead(sessionId, relativePath, buffer),
      action.brief ? briefFor(sessionId, action.brief) : Promise.resolve<ProjectBrief>({}),
    ])
    const errors = workspaceErrors(sessionId, relativePath) ?? []
    const tests = testContext(sessionId, relativePath, projectRoot)
    const { paths: referencePaths, ...referenceContext } = references
    const { paths: projectPaths = [], ...projectContext } = project
    const { paths: testPaths, ...testContextValue } = tests
    const paths = [...new Set([
      ...referencePaths,
      ...projectPaths,
      ...errors.map((error) => error.path),
      ...testPaths,
    ])].filter(Boolean)
    const excluded = await listGoIDEAIExcludedPaths(sessionId, paths, localProvider)
    if (excluded.length) {
      notify(`${action.label}: context excluded by project AI rules: ${excluded.slice(0, 3).join(', ')}.`)
      return
    }
    const context: CodeStudioAIContext = {
      relativePath: pathForAI(relativePath), language, focus, problems, diff, workspaceErrors: errors,
      ...projectContext, ...referenceContext, ...testContextValue,
    }
    // I segreti nel codice restano sulla macchina anche quando il prompt si rilegge prima dell'invio.
    const prompt = createAIRedactor().redact(buildAIActionPrompt(action, context))
    notify(null)
    useCodeStudioAssistantStore.getState().openWithDraft(assistant, prompt)
  } catch (error) {
    notify(`${action.label} failed: ${error instanceof Error ? error.message : String(error)}`)
  }
}

/** Registra le azioni AI sull'editor: le principali nel menu contestuale, tutte nella palette (F1). */
export function installCodeStudioAIActions(editor: Monaco.editor.IStandaloneCodeEditor): void {
  CODE_STUDIO_AI_ACTIONS.forEach((action, index) => {
    editor.addAction({
      id: `codeStudio.ai.${action.id}`,
      label: `AI: ${action.label}`,
      contextMenuGroupId: action.contextMenu ? '9_ai' : undefined,
      contextMenuOrder: index,
      run: (target) => { void runCodeStudioAIAction(target, action) },
    })
  })
  // Ctrl+Enter sulla selezione: l'istruzione diventa un diff inline da accettare o scartare,
  // senza passare dalla chat (le azioni sopra continuano a preparare lì il loro prompt).
  editor.addAction({
    id: 'codeStudio.ai.inlineAssistant',
    label: 'AI: Inline Assistant…',
    keybindings: [monaco.KeyMod.CtrlCmd | monaco.KeyCode.Enter],
    contextMenuGroupId: '9_ai',
    contextMenuOrder: CODE_STUDIO_AI_ACTIONS.length,
    run: (target) => { openInlineAssistant(target) },
  })
}
