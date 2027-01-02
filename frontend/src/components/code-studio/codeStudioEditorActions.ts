import { monaco, type Monaco } from '@/lib/monacoRef'
import { DATABASE_PENDING_QUERY_KEY, handOff } from '@/lib/moduleHandoff'
import { showModule } from '@/lib/moduleRouting'
import { sqlStatementAt } from '@/lib/code-studio/sqlStatement'
import { requestOrganizeImports, type GoIDELocationKind } from '@/lib/code-studio-lsp-api'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { isRemoteSessionId } from '@/lib/code-studio/remoteSession'
import { REMOTE_UNAVAILABLE } from './codeStudioCommands'
import { documentForModel, navigateToLocation, prepareDocument } from './codeStudioLanguageFeatures'
import { findLocations } from './codeStudioLocationSearch'
import { applyCodeStudioWorkspaceChange } from './codeStudioWorkspaceEdits'
import { caretAnchor, showHierarchy, showQuickDefinition, showTypeInfo, showUsagesPopup } from './codeStudioSemanticFeatures'
import { goToTest } from './codeStudioCodeGen'
import { requestImplementInterface } from './codeStudioImplementInterface'
import { runCodeStudioRefactoring, type CodeStudioRefactoring } from './codeStudioRefactorings'
import { goToSuperMethod } from './codeStudioImplementationMarkers'
import { openChangeSignature } from './CodeStudioChangeSignatureDialog'
import { openMoveSymbol } from './CodeStudioMoveSymbolDialog'
import { installCodeStudioBlameAction } from './codeStudioBlameAction'
import { insertLiveTemplate } from './codeStudioLiveTemplates'

export const CODE_STUDIO_ACTIONS = {
  findUsages: 'codeStudio.findUsages',
  gotoImplementation: 'codeStudio.gotoImplementation',
  gotoDeclaration: 'codeStudio.gotoDeclaration',
  rename: 'codeStudio.rename',
  organizeImports: 'codeStudio.organizeImports',
  reformat: 'codeStudio.reformat',
  quickFix: 'codeStudio.quickFix',
  fileStructure: 'codeStudio.fileStructure',
  quickDocumentation: 'codeStudio.quickDocumentation',
  quickDefinition: 'codeStudio.quickDefinition',
  callHierarchy: 'codeStudio.callHierarchy',
  gotoTest: 'codeStudio.gotoTest',
  generate: 'codeStudio.generate',
  typeHierarchy: 'codeStudio.typeHierarchy',
  showUsages: 'codeStudio.showUsages',
  typeInfo: 'codeStudio.typeInfo',
  implementInterface: 'codeStudio.implementInterface',
  superMethod: 'codeStudio.superMethod',
  refactorThis: 'codeStudio.refactorThis',
  extractVariable: 'codeStudio.extractVariable',
  extractConstant: 'codeStudio.extractConstant',
  extractFunction: 'codeStudio.extractFunction',
  inline: 'codeStudio.inline',
  moveToNewFile: 'codeStudio.moveToNewFile',
  changeSignature: 'codeStudio.changeSignature',
  moveSymbol: 'codeStudio.moveSymbol',
  showInDiagram: 'codeStudio.showInDiagram',
} as const

function report(message: string): void {
  useCodeStudioLspStore.setState({ message })
}

/** Actions that analyze the project on this computer do not run on a Remote SSH server yet: say so. */
function localOnly<E extends Monaco.editor.ICodeEditor>(run: (editor: E) => unknown): (editor: E) => void {
  return (editor) => {
    const model = editor.getModel()
    if (model && isRemoteSessionId(documentForModel(model)?.document.sessionId)) return report(REMOTE_UNAVAILABLE)
    void run(editor)
  }
}

function wordAt(editor: Monaco.editor.ICodeEditor): string {
  const model = editor.getModel()
  const position = editor.getPosition()
  if (!model || !position) return 'symbol'
  return model.getWordAtPosition(position)?.word ?? 'symbol'
}

async function showLocations(editor: Monaco.editor.ICodeEditor, kind: GoIDELocationKind, title: string): Promise<void> {
  const model = editor.getModel()
  const position = editor.getPosition()
  if (!model || !position) return
  const prepared = await prepareDocument(model)
  if (!prepared) return report('The language server is not ready for this file yet.')
  try {
    const locations = await findLocations({ sessionId: prepared.sessionId, documentId: prepared.documentId, kind, line: position.lineNumber, column: position.column })
    if (!locations) return
    if (locations.length === 0) return report(`${title}: nothing found.`)
    if (kind === 'implementation' && locations.length === 1) return navigateToLocation(locations[0])
    useCodeStudioLspStore.getState().showReferences(prepared.sessionId, { title, locations })
  } catch (error) {
    report(error instanceof Error ? error.message : String(error))
  }
}

async function organizeImports(editor: Monaco.editor.ICodeEditor): Promise<void> {
  const model = editor.getModel()
  if (!model) return
  const prepared = await prepareDocument(model)
  if (!prepared) return report('gopls is not ready for this file yet.')
  try {
    await applyCodeStudioWorkspaceChange(await requestOrganizeImports(prepared.sessionId, prepared.documentId))
  } catch (error) {
    report(error instanceof Error ? error.message : String(error))
  }
}

/** Code Studio → Diagram Studio: highlight the entity declared at the caret. */
async function showInDiagramStudio(editor: Monaco.editor.ICodeEditor): Promise<void> {
  const model = editor.getModel()
  const position = editor.getPosition()
  const document = model ? documentForModel(model) : null
  if (!document || document.document.external || !position) return report('Open a project file to show it in Diagram Studio.')
  const line = position.lineNumber
  const { useCodeStudioStore } = await import('@/stores/codeStudio')
  const session = useCodeStudioStore.getState().sessions.find((candidate) => candidate.id === document.document.sessionId)
  const { useDiagramCodeGraph } = await import('@/stores/diagramCodeGraph')
  const outcome = await useDiagramCodeGraph.getState().revealLocation(document.document.sessionId, session?.workspaceId, document.document.relativePath, line)
  if (outcome === 'missing') report('No diagram entity is indexed at this position: generate a diagram from the workspace first.')
  if (outcome === 'error') report(useDiagramCodeGraph.getState().error || 'The workspace analysis failed.')
}

function requestRename(editor: Monaco.editor.ICodeEditor): void {
  const model = editor.getModel()
  const position = editor.getPosition()
  if (!model || !position) return
  void prepareDocument(model).then((prepared) => {
    if (!prepared) return report('The language server is not ready to rename symbols in this file yet.')
    useCodeStudioLspStore.setState({ renameRequest: { sessionId: prepared.sessionId, documentId: prepared.documentId, line: position.lineNumber, column: position.column } })
  })
}

/** Registra sull'editor le azioni semantiche Code Studio; le keybinding aggiunte hanno precedenza su quelle native. */
export function installCodeStudioEditorActions(editor: Monaco.editor.IStandaloneCodeEditor): void {
  const { KeyMod, KeyCode } = monaco
  installCodeStudioBlameAction(editor)
  editor.addAction({ id: 'codeStudio.insertLiveTemplate', label: 'Insert Live Template…', precondition: '!editorReadonly', keybindings: [KeyMod.CtrlCmd | KeyCode.KeyJ], contextMenuGroupId: '1_modification', run: target => insertLiveTemplate(target, false) })
  editor.addAction({ id: 'codeStudio.surroundWith', label: 'Surround With…', precondition: '!editorReadonly && editorHasSelection', keybindings: [KeyMod.CtrlCmd | KeyMod.Alt | KeyCode.KeyT], contextMenuGroupId: '1_modification', run: target => insertLiveTemplate(target, true) })
  const semantic = (id: string, label: string, keybindings: number[], run: (target: Monaco.editor.ICodeEditor) => void | Promise<void>) => {
    editor.addAction({ id, label, keybindings, contextMenuGroupId: 'navigation', run: (target) => { void run(target) } })
  }
  editor.addAction({ id: CODE_STUDIO_ACTIONS.showInDiagram, label: 'Show in Diagram Studio', contextMenuGroupId: 'navigation', contextMenuOrder: -5, run: localOnly(showInDiagramStudio) })
  semantic(CODE_STUDIO_ACTIONS.gotoDeclaration, 'Go to Declaration', [KeyMod.CtrlCmd | KeyCode.KeyB], (target) => target.trigger('code-studio', 'editor.action.revealDefinition', null))
  semantic(CODE_STUDIO_ACTIONS.gotoImplementation, 'Go to Implementation', [KeyMod.CtrlCmd | KeyMod.Alt | KeyCode.KeyB], (target) => showLocations(target, 'implementation', `Implementations of ${wordAt(target)}`))
  semantic(CODE_STUDIO_ACTIONS.findUsages, 'Find Usages', [KeyMod.Alt | KeyCode.F7, KeyMod.Shift | KeyCode.F12], (target) => showLocations(target, 'references', `Usages of ${wordAt(target)}`))
  editor.addAction({ id: CODE_STUDIO_ACTIONS.rename, label: 'Rename Symbol…', precondition: '!editorReadonly', keybindings: [KeyCode.F2, KeyMod.Shift | KeyCode.F6], contextMenuGroupId: 'navigation', contextMenuOrder: -20, run: requestRename })
  editor.addAction({ id: CODE_STUDIO_ACTIONS.organizeImports, label: 'Optimize Imports', keybindings: [KeyMod.CtrlCmd | KeyMod.Alt | KeyCode.KeyO], contextMenuGroupId: '1_modification', run: (target) => { void organizeImports(target) } })
  editor.addAction({ id: CODE_STUDIO_ACTIONS.reformat, label: 'Reformat Code', keybindings: [KeyMod.CtrlCmd | KeyMod.Alt | KeyCode.KeyL], contextMenuGroupId: '1_modification', run: (target) => { target.trigger('code-studio', 'editor.action.formatDocument', null) } })
  editor.addAction({ id: CODE_STUDIO_ACTIONS.quickFix, label: 'Show Context Actions', keybindings: [KeyMod.Alt | KeyCode.Enter], run: (target) => { target.trigger('code-studio', 'editor.action.quickFix', null) } })
  editor.addAction({ id: CODE_STUDIO_ACTIONS.quickDocumentation, label: 'Quick Documentation', keybindings: [KeyMod.CtrlCmd | KeyCode.KeyQ], run: (target) => { target.trigger('code-studio', 'editor.action.showHover', { focus: true }) } })
  semantic(CODE_STUDIO_ACTIONS.quickDefinition, 'Quick Definition', [KeyMod.CtrlCmd | KeyMod.Shift | KeyCode.KeyI], showQuickDefinition)
  semantic(CODE_STUDIO_ACTIONS.showUsages, 'Show Usages', [KeyMod.CtrlCmd | KeyMod.Alt | KeyCode.F7], showUsagesPopup)
  editor.addAction({ id: CODE_STUDIO_ACTIONS.typeInfo, label: 'Type Info', keybindings: [KeyMod.CtrlCmd | KeyMod.Shift | KeyCode.KeyP], run: (target) => { void showTypeInfo(target) } })
  editor.addAction({ id: CODE_STUDIO_ACTIONS.implementInterface, label: 'Implement Interface…', keybindings: [KeyMod.CtrlCmd | KeyCode.KeyI], contextMenuGroupId: '1_modification', run: (target) => { void requestImplementInterface(target) } })
  semantic(CODE_STUDIO_ACTIONS.superMethod, 'Go to Super Method', [KeyMod.CtrlCmd | KeyCode.KeyU], goToSuperMethod)
  semantic(CODE_STUDIO_ACTIONS.gotoTest, 'Go to Test', [KeyMod.Alt | KeyMod.Shift | KeyCode.KeyT], goToTest)
  semantic(CODE_STUDIO_ACTIONS.generate, 'Generate…', [KeyMod.Alt | KeyCode.Insert], (target) => {
    const anchor = caretAnchor(target)
    if (anchor) useCodeStudioLspStore.setState({ generateMenu: anchor })
  })
  semantic(CODE_STUDIO_ACTIONS.callHierarchy, 'Function Explorer (Call Hierarchy)', [KeyMod.CtrlCmd | KeyMod.Alt | KeyCode.KeyH], (target) => showHierarchy(target, 'call'))
  semantic(CODE_STUDIO_ACTIONS.typeHierarchy, 'Type Hierarchy', [], (target) => showHierarchy(target, 'type'))
  // SQL: la selezione (o l'istruzione sotto il cursore) passa al modulo Database, che ha già connessioni e credenziali sigillate.
  editor.addAction({
    id: 'codeStudio.runSql', label: 'Run SQL in Database', precondition: "editorLangId == 'sql'", keybindings: [KeyMod.CtrlCmd | KeyCode.Enter], contextMenuGroupId: 'navigation',
    run: (target) => {
      const model = target.getModel()
      const selection = target.getSelection()
      if (!model || !selection) return
      const text = selection.isEmpty() ? sqlStatementAt(model.getValue(), model.getOffsetAt(selection.getPosition())) : model.getValueInRange(selection).trim()
      if (!text) return
      handOff(DATABASE_PENDING_QUERY_KEY, text)
      showModule('database')
    },
  })
  // Keymap predefinita per le azioni di editing di Monaco: stesse azioni native, tasti che lo sviluppatore già conosce.
  const native = (id: string, label: string, keybindings: number[], nativeId: string) => {
    editor.addAction({ id, label, keybindings, run: (target) => { target.trigger('code-studio', nativeId, null) } })
  }
  native('codeStudio.duplicateLine', 'Duplicate Line or Selection', [KeyMod.CtrlCmd | KeyCode.KeyD], 'editor.action.copyLinesDownAction')
  native('codeStudio.deleteLine', 'Delete Line', [KeyMod.CtrlCmd | KeyCode.KeyY], 'editor.action.deleteLines')
  native('codeStudio.moveLineUp', 'Move Line Up', [KeyMod.CtrlCmd | KeyMod.Shift | KeyCode.UpArrow], 'editor.action.moveLinesUpAction')
  native('codeStudio.moveLineDown', 'Move Line Down', [KeyMod.CtrlCmd | KeyMod.Shift | KeyCode.DownArrow], 'editor.action.moveLinesDownAction')
  native('codeStudio.nextOccurrence', 'Add Caret at Next Occurrence', [KeyMod.Alt | KeyCode.KeyJ], 'editor.action.addSelectionToNextFindMatch')
  native('codeStudio.allOccurrences', 'Select All Occurrences', [KeyMod.CtrlCmd | KeyMod.Alt | KeyMod.Shift | KeyCode.KeyJ], 'editor.action.selectHighlights')
  native('codeStudio.columnSelection', 'Column Selection Mode', [KeyMod.Alt | KeyMod.Shift | KeyCode.Insert], 'editor.action.toggleColumnSelection')
  // Refactoring: solo ciò che gopls offre per la selezione; le scorciatoie sono quelle predefinite.
  editor.addAction({ id: CODE_STUDIO_ACTIONS.refactorThis, label: 'Refactor This…', precondition: '!editorReadonly', keybindings: [KeyMod.CtrlCmd | KeyMod.Alt | KeyMod.Shift | KeyCode.KeyT], contextMenuGroupId: 'navigation', contextMenuOrder: -19, run: (target) => { target.trigger('code-studio', 'editor.action.refactor', null) } })
  const refactoring = (id: string, label: string, keybinding: number, kind: CodeStudioRefactoring) => {
    editor.addAction({ id, label, keybindings: [keybinding], run: (target) => { void runCodeStudioRefactoring(target, kind) } })
  }
  refactoring(CODE_STUDIO_ACTIONS.extractVariable, 'Extract Variable', KeyMod.CtrlCmd | KeyMod.Alt | KeyCode.KeyV, 'extractVariable')
  refactoring(CODE_STUDIO_ACTIONS.extractConstant, 'Extract Constant', KeyMod.CtrlCmd | KeyMod.Alt | KeyCode.KeyC, 'extractConstant')
  refactoring(CODE_STUDIO_ACTIONS.extractFunction, 'Extract Function/Method', KeyMod.CtrlCmd | KeyMod.Alt | KeyCode.KeyM, 'extractFunction')
  refactoring(CODE_STUDIO_ACTIONS.inline, 'Inline', KeyMod.CtrlCmd | KeyMod.Alt | KeyCode.KeyN, 'inline')
  refactoring(CODE_STUDIO_ACTIONS.moveToNewFile, 'Move to New File', KeyCode.F6, 'moveToNewFile')
  editor.addAction({ id: CODE_STUDIO_ACTIONS.changeSignature, label: 'Change Signature…', keybindings: [KeyMod.CtrlCmd | KeyCode.F6], contextMenuGroupId: '1_modification', run: (target) => { void openChangeSignature(target) } })
  editor.addAction({ id: CODE_STUDIO_ACTIONS.moveSymbol, label: 'Move Symbol to Package…', contextMenuGroupId: '1_modification', run: (target) => { openMoveSymbol(target) } })
  editor.addAction({ id: CODE_STUDIO_ACTIONS.fileStructure, label: 'File Structure', keybindings: [KeyMod.CtrlCmd | KeyCode.F12], run: (target) => { target.trigger('code-studio', 'editor.action.quickOutline', null) } })
}
