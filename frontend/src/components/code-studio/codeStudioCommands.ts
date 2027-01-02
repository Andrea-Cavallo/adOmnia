import { effectiveAltBindings, effectiveBinding, isRemapped, useCodeStudioKeymap, type CodeStudioKeymapLayers } from './codeStudioKeymap'
import type { QuickLook } from '@/components/themes/useQuickLook'
import type { ServerState } from '@/stores/ideLanguageServers'
import type { CodeStudioWhenContext } from '@/lib/code-studio/when'
import { IDE_LANGUAGES, languageRequirement, type IdeRegisteredLanguage } from '@/components/ide/languages'
import { GO_LANGUAGE_COMMANDS, type GoLanguageCommandId } from '@/components/ide/languages/go/commands'
import { WEB_LANGUAGE_COMMANDS, type WebLanguageCommandId } from '@/components/ide/languages/web/commands'
import { JAVA_LANGUAGE_COMMANDS, type JavaLanguageCommandId } from '@/components/ide/languages/java/commands'
import { PYTHON_LANGUAGE_COMMANDS, type PythonLanguageCommandId } from '@/components/ide/languages/python/commands'
import { BLOOD_LANGUAGE_COMMANDS, type BloodLanguageCommandId } from '@/components/ide/languages/blood/commands'
import { RUST_LANGUAGE_COMMANDS, type RustLanguageCommandId } from '@/components/ide/languages/rust/commands'
import { DECLARED_LANGUAGE_COMMANDS, type DeclaredLanguageCommandId } from '@/components/ide/languages/declared/commands'

export type CodeStudioCommandId =
  | GoLanguageCommandId
  | WebLanguageCommandId
  | JavaLanguageCommandId
  | PythonLanguageCommandId
  | RustLanguageCommandId
  | BloodLanguageCommandId
  | DeclaredLanguageCommandId
  | 'file.openProject' | 'file.newProject' | 'file.clone' | 'file.save' | 'file.saveAll' | 'file.closeEditor' | 'file.closeProject' | 'file.settings'
  | 'window.openInNewWindow' | 'window.moveBack'
  | 'remote.connect' | 'remote.openFolder' | 'remote.reconnect' | 'remote.disconnect' | 'remote.logs' | 'remote.ports'
  | 'file.closeOthers' | 'file.closeAll' | 'file.pinTab' | 'file.reopenClosed' | 'file.autoSave' | 'file.trimWhitespace'
  | 'edit.undo' | 'edit.redo' | 'edit.find' | 'edit.replace' | 'edit.gotoLine' | 'edit.toggleComment'
  | 'edit.undoWorkspace' | 'edit.redoWorkspace'
  | 'code.insertLiveTemplate' | 'code.surroundWith' | 'code.importLiveTemplates' | 'code.exportLiveTemplates'
  | 'edit.duplicateLine' | 'edit.deleteLine' | 'edit.nextOccurrence' | 'edit.allOccurrences' | 'edit.moveLineUp' | 'edit.moveLineDown' | 'edit.columnSelection'
  | 'file.localHistory' | 'view.todo'
  | 'view.splitRight' | 'view.splitDown' | 'view.unsplit' | 'view.terminal'
  | 'view.zoomIn' | 'view.zoomOut' | 'view.zoomReset' | 'view.zenMode' | 'view.stickyScroll' | 'view.explainCard' | 'view.fontLigatures' | 'view.previewTab' | 'view.multilineTabs' | 'view.lowResourceMode' | 'view.lowResourceOnBattery' | 'view.vimMode' | 'view.emacsMode'
  | 'view.themeDark' | 'view.themeAnthracite' | 'view.themeWhite' | 'view.themeMore'
  | 'view.quickOpen' | 'view.maximize' | 'view.maximizeEditor' | 'view.toggleProject' | 'view.toggleStructure' | 'view.toggleBottom' | 'view.toggleIgnored' | 'view.problems' | 'view.contextInspector' | 'view.profile' | 'view.trace' | 'view.sonar' | 'view.vulnerabilities' | 'view.fuzz' | 'view.errorHandling' | 'view.architecture' | 'view.interfaces' | 'view.routes' | 'view.goroutines' | 'view.documentation' | 'view.config' | 'view.runtimeLens' | 'view.apiWorkspaceSplit' | 'code.changeImpact' | 'code.fakeRun'
  | 'nav.declaration' | 'nav.typeDeclaration' | 'nav.implementation' | 'nav.usages' | 'nav.fileStructure' | 'nav.symbol' | 'nav.findInFiles'
  | 'nav.recentLocations' | 'nav.lastEdit' | 'nav.gotoTest' | 'code.generate' | 'nav.callHierarchy' | 'nav.typeHierarchy' | 'nav.nextProblem' | 'nav.previousProblem'
  | 'nav.superMethod' | 'nav.back' | 'nav.forward' | 'nav.toggleBookmark' | 'nav.bookmarks'
  | 'nav.quickDefinition' | 'nav.showUsages' | 'nav.searchEverywhere' | 'code.quickDocumentation' | 'code.typeInfo' | 'code.semanticHighlighting' | 'code.inlayHints' | 'code.typeHints' | 'code.implementInterface'
  | 'code.refactorThis' | 'code.extractVariable' | 'code.extractConstant' | 'code.extractFunction' | 'code.inline' | 'code.moveToNewFile' | 'code.moveSymbol' | 'code.changeSignature'
  | 'code.completion' | 'code.parameterInfo' | 'code.quickFix' | 'code.rename' | 'code.reformat' | 'code.organizeImports'
  | 'code.formatOnSave' | 'code.importsOnSave' | 'code.gofumpt' | 'code.staticcheck' | 'code.vulncheck' | 'tools.exportSettings' | 'tools.installer' | 'tools.installLanguageServers' | 'tools.aiPolicyAllowed' | 'tools.aiPolicyLocal' | 'tools.aiPolicyOff' | 'code.lintConfig' | 'code.quality' | 'code.lint' | 'code.lintChanged' | 'code.lintBaseline' | 'code.lintBaselineClear' | 'code.lintOnSave'
  | 'run.run' | 'run.build' | 'run.startWorkspace' | 'run.stopWorkspace' | 'run.cleanWorkspace' | 'run.openWorkspaceApi' | 'run.openWorkspaceLogs' | 'run.runtimeSnapshots' | 'run.analyzeStartup' | 'run.stop' | 'run.restart' | 'run.configure'
  | 'run.rerunFailedTests' | 'run.testChanged' | 'run.testCoverage' | 'run.testRace' | 'run.runRace' | 'run.benchPackage' | 'view.tests'
  | 'run.context' | 'run.buildPackage' | 'run.testPackage' | 'run.vetPackage' | 'run.buildAll' | 'run.testAll' | 'run.vetAll' | 'run.generateAll' | 'run.install'
  | 'debug.debug' | 'debug.toggleBreakpoint' | 'debug.resume' | 'debug.pause' | 'debug.stepOver' | 'debug.stepInto' | 'debug.stepOut'
  | 'debug.stop' | 'debug.restart' | 'view.debug' | 'debug.attach' | 'debug.remote'
  | 'debug.viewBreakpoints' | 'debug.runToCursor' | 'debug.muteBreakpoints'
  | 'vcs.pull' | 'vcs.push' | 'vcs.fetch' | 'vcs.commit' | 'vcs.history' | 'vcs.lineHistory' | 'vcs.annotate' | 'vcs.resolveConflicts' | 'vcs.gitStudio'
  | 'tools.services' | 'tools.httpRequest' | 'tools.openInApiWorkspace' | 'tools.plugins' | 'tools.extensions' | 'tools.aiHub' | 'tools.copilot' | 'tools.copilotChat' | 'tools.milkChat' | 'tools.claudeChat' | 'tools.reviewAgentChanges' | 'tools.copilotCompletions' | 'tools.dependencyGraph' | 'tools.adrLinks' | 'tools.runtimeEnrichment'
  | 'help.shortcuts'

export type CodeStudioMenuId = 'file' | 'edit' | 'view' | 'navigate' | 'code' | 'go' | 'java' | 'python' | 'rust' | 'blood' | 'run' | 'tools' | 'git' | 'help'

export interface CodeStudioKeyBinding {
  key: string
  mod?: boolean
  shift?: boolean
  alt?: boolean
  /** Condizione sul contesto (es. `editor && vim.normal`, `!input`): senza `when` il tasto vale sempre. */
  when?: string
}

export interface CodeStudioCommand {
  id: CodeStudioCommandId
  menu: CodeStudioMenuId
  label: string
  binding?: CodeStudioKeyBinding
  /** Tasti alternativi (es. F6 e F10 per Step Over): funzionano ma i menu mostrano solo `binding`. */
  altBindings?: CodeStudioKeyBinding[]
  /** Il binding è gestito da Monaco o da un listener dedicato (doppio Shift): mostrato nei menu, non intercettato globalmente. */
  editorOwned?: boolean
  /** Se il comando non è disponibile il tasto torna a Monaco (es. F8 = problema successivo fuori dal debug). */
  passThroughWhenUnavailable?: boolean
  separatorBefore?: boolean
  /** Section of the main menu panel (e.g. "Remote SSH", "Run & Debug"): commands with the same group are listed together. */
  group?: string
  /** Second level inside the group (e.g. "OSGi Bundles"): one row in the panel that opens its commands in place. */
  subgroup?: string
  /** Linguaggio che deve essere registrato nel backend: lo dichiarano le contribuzioni di linguaggio. */
  requires?: { language: string }
  /** Funziona anche in una sessione Remote SSH: tutto ciò che chiama gira sul server (internal/remotessh, SessionMethods). */
  remote?: boolean
}

export const CODE_STUDIO_MENUS: ReadonlyArray<{ id: CodeStudioMenuId; label: string }> = [
  { id: 'file', label: 'File' },
  { id: 'edit', label: 'Edit' },
  { id: 'view', label: 'View' },
  { id: 'navigate', label: 'Navigate' },
  { id: 'code', label: 'Code' },
  // Menu dei linguaggi (oggi "Go"), dalle loro contribuzioni.
  ...IDE_LANGUAGES.flatMap((language) => language.menu ? [language.menu as { id: CodeStudioMenuId; label: string }] : []),
  { id: 'run', label: 'Run' },
  { id: 'tools', label: 'Tools' },
  { id: 'git', label: 'Git' },
  { id: 'help', label: 'Help' },
]

export const CODE_STUDIO_COMMANDS: ReadonlyArray<CodeStudioCommand> = [
  { id: 'code.insertLiveTemplate', menu: 'code', label: 'Insert Live Template…', group: 'Live Templates', binding: { key: 'j', mod: true }, editorOwned: true },
  { id: 'code.surroundWith', menu: 'code', label: 'Surround With…', group: 'Live Templates', binding: { key: 't', mod: true, alt: true }, editorOwned: true },
  { id: 'code.importLiveTemplates', menu: 'code', label: 'Import Live Templates…', group: 'Live Templates' },
  { id: 'code.exportLiveTemplates', menu: 'code', label: 'Export Live Templates…', group: 'Live Templates' },
  { id: 'file.openProject', menu: 'file', label: 'Open Project…', group: 'Project', binding: { key: 'o', mod: true } },
  { id: 'file.newProject', menu: 'file', label: 'New Project…', group: 'Project' },
  { id: 'file.clone', menu: 'file', label: 'Clone Repository…', group: 'Project' },
  { id: 'remote.connect', menu: 'file', label: 'Remote SSH: Connect to Host…', group: 'Remote SSH', separatorBefore: true },
  { id: 'remote.openFolder', menu: 'file', label: 'Remote SSH: Open Remote Folder…', group: 'Remote SSH' },
  { id: 'remote.reconnect', menu: 'file', label: 'Remote SSH: Reconnect', group: 'Remote SSH' },
  { id: 'remote.disconnect', menu: 'file', label: 'Remote SSH: Disconnect', group: 'Remote SSH' },
  { id: 'remote.logs', menu: 'file', label: 'Remote SSH: Show Remote Logs', group: 'Remote SSH' },
  { id: 'remote.ports', menu: 'file', label: 'Remote SSH: Forwarded Ports', group: 'Remote SSH' },
  { id: 'file.save', menu: 'file', label: 'Save', group: 'Save & History', binding: { key: 's', mod: true }, separatorBefore: true },
  { id: 'file.saveAll', menu: 'file', label: 'Save All', group: 'Save & History', binding: { key: 's', mod: true, shift: true } },
  { id: 'file.autoSave', menu: 'file', label: 'Save Files on Focus Change', group: 'Save Options' },
  { id: 'file.trimWhitespace', menu: 'file', label: 'Trim Trailing Whitespace on Save', group: 'Save Options' },
  { id: 'file.closeEditor', menu: 'file', label: 'Close Editor', group: 'Editor Tabs', binding: { key: 'w', mod: true }, separatorBefore: true },
  { id: 'file.closeOthers', menu: 'file', label: 'Close Other Tabs', group: 'Editor Tabs' },
  { id: 'file.closeAll', menu: 'file', label: 'Close All Tabs', group: 'Editor Tabs' },
  { id: 'file.pinTab', menu: 'file', label: 'Pin Tab', group: 'Editor Tabs' },
  { id: 'file.reopenClosed', menu: 'file', label: 'Reopen Closed Tab', group: 'Editor Tabs', binding: { key: 't', mod: true, shift: true } },
  { id: 'file.localHistory', menu: 'file', label: 'Local File History…', group: 'Save & History', separatorBefore: true },
  { id: 'file.closeProject', menu: 'file', label: 'Close Project', group: 'Project' },
  { id: 'file.settings', menu: 'file', label: 'Settings…', group: 'Settings', binding: { key: 's', mod: true, alt: true }, separatorBefore: true },
  { id: 'window.openInNewWindow', menu: 'file', label: 'Open Project in New Window', group: 'Windows', separatorBefore: true },
  { id: 'window.moveBack', menu: 'file', label: 'Move Project Back to Main Window', group: 'Windows' },
  { id: 'edit.undo', menu: 'edit', label: 'Undo', group: 'History', binding: { key: 'z', mod: true }, editorOwned: true },
  { id: 'edit.redo', menu: 'edit', label: 'Redo', group: 'History', binding: { key: 'z', mod: true, shift: true }, editorOwned: true },
  { id: 'edit.undoWorkspace', menu: 'edit', label: 'Undo Workspace Change', group: 'History' },
  { id: 'edit.redoWorkspace', menu: 'edit', label: 'Redo Workspace Change', group: 'History' },
  { id: 'edit.find', menu: 'edit', label: 'Find', group: 'Find', binding: { key: 'f', mod: true }, editorOwned: true, separatorBefore: true },
  { id: 'edit.replace', menu: 'edit', label: 'Replace', group: 'Find', binding: { key: 'h', mod: true }, editorOwned: true },
  { id: 'edit.gotoLine', menu: 'edit', label: 'Go to Line…', group: 'Find', binding: { key: 'g', mod: true }, editorOwned: true },
  { id: 'edit.toggleComment', menu: 'edit', label: 'Toggle Line Comment', group: 'Lines', binding: { key: '/', mod: true }, editorOwned: true, separatorBefore: true },
  { id: 'edit.duplicateLine', menu: 'edit', label: 'Duplicate Line or Selection', group: 'Lines', binding: { key: 'd', mod: true }, editorOwned: true },
  { id: 'edit.deleteLine', menu: 'edit', label: 'Delete Line', group: 'Lines', binding: { key: 'y', mod: true }, editorOwned: true },
  { id: 'edit.moveLineUp', menu: 'edit', label: 'Move Line Up', group: 'Lines', binding: { key: 'ArrowUp', mod: true, shift: true }, editorOwned: true },
  { id: 'edit.moveLineDown', menu: 'edit', label: 'Move Line Down', group: 'Lines', binding: { key: 'ArrowDown', mod: true, shift: true }, editorOwned: true },
  { id: 'edit.nextOccurrence', menu: 'edit', label: 'Add Caret at Next Occurrence', group: 'Multi-Caret', binding: { key: 'j', alt: true }, editorOwned: true, separatorBefore: true },
  { id: 'edit.allOccurrences', menu: 'edit', label: 'Select All Occurrences', group: 'Multi-Caret', binding: { key: 'j', mod: true, alt: true, shift: true }, editorOwned: true },
  { id: 'edit.columnSelection', menu: 'edit', label: 'Column Selection Mode', group: 'Multi-Caret', binding: { key: 'Insert', alt: true, shift: true }, editorOwned: true },
  { id: 'view.quickOpen', menu: 'view', label: 'Go to File…', group: 'Focus', binding: { key: 'p', mod: true } },
  { id: 'view.themeDark', menu: 'view', label: 'Dark', group: 'Theme', separatorBefore: true },
  { id: 'view.themeAnthracite', menu: 'view', label: 'Anthracite', group: 'Theme' },
  { id: 'view.themeWhite', menu: 'view', label: 'White', group: 'Theme' },
  { id: 'view.themeMore', menu: 'view', label: 'More Themes…', group: 'Theme' },
  { id: 'view.zoomIn', menu: 'view', label: 'Zoom In', group: 'Zoom', binding: { key: '=', mod: true }, separatorBefore: true },
  { id: 'view.zoomOut', menu: 'view', label: 'Zoom Out', group: 'Zoom', binding: { key: '-', mod: true } },
  { id: 'view.zoomReset', menu: 'view', label: 'Reset Zoom', group: 'Zoom', binding: { key: '0', mod: true } },
  { id: 'view.stickyScroll', menu: 'view', label: 'Sticky Scopes', group: 'Appearance', separatorBefore: true },
  { id: 'view.explainCard', menu: 'view', label: 'Explanation Card', group: 'Appearance' },
  { id: 'view.fontLigatures', menu: 'view', label: 'Font Ligatures', group: 'Appearance' },
  { id: 'view.previewTab', menu: 'view', label: 'Preview Tab (single click in Project)', group: 'Appearance' },
  { id: 'view.multilineTabs', menu: 'view', label: 'Multi-Row Editor Tabs', group: 'Appearance' },
  { id: 'view.lowResourceMode', menu: 'view', label: 'Low-Resource Mode', group: 'Appearance' },
  { id: 'view.lowResourceOnBattery', menu: 'view', label: 'Low-Resource Mode on Battery', group: 'Appearance' },
  { id: 'view.vimMode', menu: 'view', label: 'Vim Mode', group: 'Editor Mode', separatorBefore: true },
  { id: 'view.emacsMode', menu: 'view', label: 'Emacs Mode', group: 'Editor Mode' },
  { id: 'view.zenMode', menu: 'view', label: 'Zen Mode', group: 'Focus', binding: { key: 'z', alt: true, shift: true }, separatorBefore: true },
  { id: 'view.maximizeEditor', menu: 'view', label: 'Maximize Editor (Hide All Tool Windows)', group: 'Focus', binding: { key: 'F12', mod: true, shift: true }, separatorBefore: true },
  { id: 'view.maximize', menu: 'view', label: 'Maximize Code Studio', group: 'Focus', binding: { key: 'F11', mod: true, shift: true } },
  { id: 'view.toggleProject', menu: 'view', label: 'Project Pane', group: 'Tool Windows', binding: { key: '1', alt: true }, separatorBefore: true },
  { id: 'view.toggleStructure', menu: 'view', label: 'Project Overview Pane', group: 'Tool Windows', binding: { key: '7', alt: true } },
  { id: 'view.toggleBottom', menu: 'view', label: 'Run / Problems Pane', group: 'Tool Windows', binding: { key: '4', alt: true } },
  { id: 'view.problems', menu: 'view', label: 'Problems', group: 'Tool Windows', binding: { key: '6', alt: true } },
  { id: 'view.contextInspector', menu: 'view', label: 'Context Propagation Inspector', group: 'Analysis', binding: { key: '9', alt: true } },
  { id: 'view.terminal', menu: 'view', label: 'Terminal', group: 'Tool Windows', binding: { key: 'F12', alt: true } },
  { id: 'view.tests', menu: 'view', label: 'Tests', group: 'Tool Windows', binding: { key: '8', alt: true } },
  { id: 'view.todo', menu: 'view', label: 'TODO', group: 'Tool Windows' },
  { id: 'view.profile', menu: 'view', label: 'Go Optimization', group: 'Analysis', binding: { key: '0', alt: true } },
  { id: 'view.trace', menu: 'view', label: 'Go Trace', group: 'Analysis' },
  { id: 'view.sonar', menu: 'view', label: 'SonarQube', group: 'Analysis' },
  { id: 'view.fuzz', menu: 'view', label: 'Fuzzing Studio', group: 'Analysis' },
  { id: 'view.errorHandling', menu: 'view', label: 'Error Handling Intelligence', group: 'Analysis' },
  { id: 'view.architecture', menu: 'view', label: 'Architecture Explorer', group: 'Analysis' },
  { id: 'view.config', menu: 'view', label: 'Config & Environment', group: 'Analysis' },
  { id: 'view.runtimeLens', menu: 'view', label: 'Toggle Runtime Lens (OpenTelemetry)', group: 'Analysis' },
  { id: 'view.routes', menu: 'view', label: 'Routes', group: 'Analysis' },
  { id: 'view.interfaces', menu: 'view', label: 'Interface Explorer', group: 'Analysis' },
  { id: 'view.goroutines', menu: 'view', label: 'Goroutines', group: 'Analysis', requires: { language: 'go' } },
  { id: 'view.documentation', menu: 'view', label: 'Documentation', group: 'Tool Windows' },
  { id: 'view.vulnerabilities', menu: 'view', label: 'Security (Code and Dependencies)', group: 'Analysis' },
  { id: 'view.debug', menu: 'view', label: 'Debug', group: 'Tool Windows', binding: { key: '5', alt: true } },
  { id: 'view.splitRight', menu: 'view', label: 'Split Right', group: 'Layout', binding: { key: '\\', mod: true }, separatorBefore: true },
  { id: 'view.splitDown', menu: 'view', label: 'Split Down', group: 'Layout' },
  { id: 'view.unsplit', menu: 'view', label: 'Unsplit', group: 'Layout' },
  { id: 'view.apiWorkspaceSplit', menu: 'view', label: 'Show API Workspace Beside', group: 'Layout', separatorBefore: true },
  { id: 'view.toggleIgnored', menu: 'view', label: 'Show Ignored Folders', group: 'Tool Windows', separatorBefore: true },
  { id: 'nav.searchEverywhere', menu: 'navigate', label: 'Search Everywhere', group: 'Search', binding: { key: 'k', mod: true } },
  { id: 'nav.declaration', menu: 'navigate', label: 'Declaration', group: 'Go To', binding: { key: 'b', mod: true }, editorOwned: true },
  { id: 'nav.typeDeclaration', menu: 'navigate', label: 'Type Declaration', group: 'Go To' },
  { id: 'nav.implementation', menu: 'navigate', label: 'Implementation(s)', group: 'Go To', binding: { key: 'b', mod: true, alt: true }, editorOwned: true },
  { id: 'nav.superMethod', menu: 'navigate', label: 'Super Method', group: 'Go To', binding: { key: 'u', mod: true }, editorOwned: true },
  { id: 'nav.usages', menu: 'navigate', label: 'Find Usages', group: 'Go To', binding: { key: 'F7', alt: true }, editorOwned: true },
  { id: 'nav.recentLocations', menu: 'navigate', label: 'Recent Locations…', group: 'Search', binding: { key: 'e', mod: true, shift: true } },
  { id: 'nav.lastEdit', menu: 'navigate', label: 'Last Edit Location', group: 'Search', binding: { key: 'Backspace', mod: true, shift: true } },
  { id: 'nav.gotoTest', menu: 'navigate', label: 'Test', group: 'Go To', binding: { key: 't', alt: true, shift: true }, editorOwned: true },
  { id: 'nav.callHierarchy', menu: 'navigate', label: 'Function Explorer (Call Hierarchy)', group: 'Structure', binding: { key: 'h', mod: true, alt: true }, editorOwned: true },
  { id: 'nav.typeHierarchy', menu: 'navigate', label: 'Type Hierarchy', group: 'Structure' },
  { id: 'nav.nextProblem', menu: 'navigate', label: 'Next Problem', group: 'Problems', binding: { key: 'F8' }, editorOwned: true, separatorBefore: true },
  { id: 'nav.previousProblem', menu: 'navigate', label: 'Previous Problem', group: 'Problems', binding: { key: 'F8', shift: true }, editorOwned: true },
  { id: 'nav.showUsages', menu: 'navigate', label: 'Show Usages', group: 'Go To', binding: { key: 'F7', mod: true, alt: true }, editorOwned: true },
  { id: 'nav.quickDefinition', menu: 'navigate', label: 'Quick Definition', group: 'Go To', binding: { key: 'i', mod: true, shift: true }, editorOwned: true },
  { id: 'nav.fileStructure', menu: 'navigate', label: 'File Structure', group: 'Structure', binding: { key: 'F12', mod: true }, editorOwned: true, separatorBefore: true },
  { id: 'nav.back', menu: 'navigate', label: 'Back', group: 'Bookmarks', binding: { key: 'ArrowLeft', alt: true }, separatorBefore: true },
  { id: 'nav.forward', menu: 'navigate', label: 'Forward', group: 'Bookmarks', binding: { key: 'ArrowRight', alt: true } },
  { id: 'nav.toggleBookmark', menu: 'navigate', label: 'Toggle Bookmark', group: 'Bookmarks', binding: { key: 'F11' } },
  { id: 'nav.bookmarks', menu: 'navigate', label: 'Bookmarks…', group: 'Bookmarks', binding: { key: 'F11', shift: true } },
  { id: 'nav.symbol', menu: 'navigate', label: 'Symbol in Workspace…', group: 'Search', binding: { key: 't', mod: true } },
  { id: 'nav.findInFiles', menu: 'navigate', label: 'Find in Files…', group: 'Search', binding: { key: 'f', mod: true, shift: true }, separatorBefore: true },
  { id: 'code.completion', menu: 'code', label: 'Code Completion', group: 'Assist', binding: { key: 'Space', mod: true }, editorOwned: true },
  { id: 'code.parameterInfo', menu: 'code', label: 'Parameter Info', group: 'Assist', binding: { key: 'Space', mod: true, shift: true }, editorOwned: true },
  { id: 'code.quickDocumentation', menu: 'code', label: 'Quick Documentation', group: 'Assist', binding: { key: 'q', mod: true }, editorOwned: true },
  { id: 'code.typeInfo', menu: 'code', label: 'Type Info', group: 'Assist', binding: { key: 'p', mod: true, shift: true }, editorOwned: true },
  { id: 'code.quickFix', menu: 'code', label: 'Show Context Actions', group: 'Assist', binding: { key: 'Enter', alt: true }, editorOwned: true, separatorBefore: true },
  { id: 'code.implementInterface', menu: 'code', label: 'Implement Interface…', group: 'Generate', binding: { key: 'i', mod: true }, editorOwned: true },
  { id: 'code.generate', menu: 'code', label: 'Generate…', group: 'Generate', binding: { key: 'Insert', alt: true }, editorOwned: true, separatorBefore: true },
  { id: 'code.rename', menu: 'code', label: 'Rename…', group: 'Refactor', binding: { key: 'F6', shift: true }, editorOwned: true },
  { id: 'code.refactorThis', menu: 'code', label: 'Refactor This…', group: 'Refactor', binding: { key: 't', mod: true, alt: true, shift: true }, editorOwned: true, separatorBefore: true },
  { id: 'code.extractVariable', menu: 'code', label: 'Extract Variable', group: 'Refactor', binding: { key: 'v', mod: true, alt: true }, editorOwned: true },
  { id: 'code.extractConstant', menu: 'code', label: 'Extract Constant', group: 'Refactor', binding: { key: 'c', mod: true, alt: true }, editorOwned: true },
  { id: 'code.extractFunction', menu: 'code', label: 'Extract Function/Method', group: 'Refactor', binding: { key: 'm', mod: true, alt: true }, editorOwned: true },
  { id: 'code.changeImpact', menu: 'code', label: 'Analyze Change Impact', group: 'Analysis', separatorBefore: true },
  { id: 'code.fakeRun', menu: 'code', label: 'Fake Run: Simulate Function', group: 'Analysis' },
  { id: 'code.inline', menu: 'code', label: 'Inline', group: 'Refactor', binding: { key: 'n', mod: true, alt: true }, editorOwned: true },
  { id: 'code.moveToNewFile', menu: 'code', label: 'Move to New File', group: 'Refactor', binding: { key: 'F6' }, editorOwned: true },
  { id: 'code.moveSymbol', menu: 'code', label: 'Move Symbol to Package…', group: 'Refactor', editorOwned: true },
  { id: 'code.changeSignature', menu: 'code', label: 'Change Signature…', group: 'Refactor', binding: { key: 'F6', mod: true }, editorOwned: true },
  { id: 'code.reformat', menu: 'code', label: 'Reformat Code', group: 'Format', binding: { key: 'l', mod: true, alt: true }, editorOwned: true, separatorBefore: true },
  { id: 'code.organizeImports', menu: 'code', label: 'Optimize Imports', group: 'Format', binding: { key: 'o', mod: true, alt: true }, editorOwned: true },
  { id: 'code.lint', menu: 'code', label: 'Run Linter', group: 'Lint & Quality', binding: { key: 'l', mod: true, alt: true, shift: true }, separatorBefore: true },
  { id: 'code.lintChanged', menu: 'code', label: 'Run Linter on Changed Files', group: 'Lint & Quality' },
  { id: 'code.quality', menu: 'code', label: 'Code Quality…', group: 'Lint & Quality' },
  { id: 'code.lintConfig', menu: 'code', label: 'Linter Configuration for This Project…', group: 'Lint & Quality' },
  { id: 'tools.aiPolicyAllowed', menu: 'tools', label: 'AI for This Project: Any Configured Provider', group: 'AI Policy', separatorBefore: true },
  { id: 'tools.aiPolicyLocal', menu: 'tools', label: 'AI for This Project: Local Models Only', group: 'AI Policy' },
  { id: 'tools.aiPolicyOff', menu: 'tools', label: 'AI for This Project: Off', group: 'AI Policy' },
  { id: 'tools.installer', menu: 'tools', label: 'Installer: Tools (ripgrep), Language Servers, Linters, Debugger…', group: 'Install', separatorBefore: true },
  { id: 'tools.installLanguageServers', menu: 'tools', label: 'Install All Language Servers…', group: 'Install' },
  { id: 'tools.exportSettings', menu: 'tools', label: 'Export Settings Report (Privacy & Audit)…', group: 'Settings' },
  { id: 'code.lintBaseline', menu: 'code', label: 'Save Lint Baseline (Hide Current Findings)…', group: 'Lint & Quality' },
  { id: 'code.lintBaselineClear', menu: 'code', label: 'Remove Lint Baseline', group: 'Lint & Quality' },
  { id: 'code.formatOnSave', menu: 'code', label: 'Reformat on Save', group: 'Save Options', separatorBefore: true },
  { id: 'code.importsOnSave', menu: 'code', label: 'Optimize Imports on Save', group: 'Save Options' },
  { id: 'code.lintOnSave', menu: 'code', label: 'Run Linter on Save', group: 'Save Options' },
  { id: 'code.semanticHighlighting', menu: 'code', label: 'Semantic Highlighting', group: 'Editor Hints' },
  { id: 'code.inlayHints', menu: 'code', label: 'Inlay Hints', group: 'Editor Hints' },
  { id: 'code.typeHints', menu: 'code', label: 'Type Hints (:=, range, literals, constants)', group: 'Editor Hints' },
  { id: 'code.gofumpt', menu: 'code', label: 'Use gofumpt Style', group: 'gopls' },
  { id: 'code.staticcheck', menu: 'code', label: 'Staticcheck Analyses', group: 'gopls' },
  { id: 'code.vulncheck', menu: 'code', label: 'Vulnerability Diagnostics (vuln.go.dev)', group: 'gopls' },
  ...GO_LANGUAGE_COMMANDS,
  ...WEB_LANGUAGE_COMMANDS,
  { id: 'run.run', menu: 'run', label: 'Run', group: 'Run', binding: { key: 'F5', mod: true } },
  { id: 'run.startWorkspace', menu: 'run', label: 'Start Workspace', group: 'Workspace', separatorBefore: true },
  { id: 'run.stopWorkspace', menu: 'run', label: 'Stop Workspace', group: 'Workspace' },
  { id: 'run.cleanWorkspace', menu: 'run', label: 'Clean Workspace…', group: 'Workspace' },
  { id: 'run.openWorkspaceApi', menu: 'run', label: 'Open Workspace API', group: 'Workspace' },
  { id: 'run.openWorkspaceLogs', menu: 'run', label: 'Open Workspace Logs', group: 'Workspace' },
  { id: 'run.runtimeSnapshots', menu: 'run', label: 'Runtime Snapshots…', group: 'Workspace' },
  { id: 'run.analyzeStartup', menu: 'run', label: 'Analyze Startup…', group: 'Workspace' },
  { id: 'debug.debug', menu: 'run', label: 'Debug', group: 'Start', binding: { key: 'F9', shift: true } },
  { id: 'debug.attach', menu: 'run', label: 'Attach to Process…', group: 'Start' },
  { id: 'debug.remote', menu: 'run', label: 'Connect to Remote Delve…', group: 'Start' },
  { id: 'run.build', menu: 'run', label: 'Build', group: 'Run', binding: { key: 'b', mod: true, shift: true } },
  { id: 'run.buildPackage', menu: 'run', label: 'Build Current Package', group: 'Go Package', binding: { key: 'F9', mod: true }, separatorBefore: true },
  { id: 'run.context', menu: 'run', label: 'Run Current Context (test, main or package)', group: 'Run', binding: { key: 'F10', mod: true, shift: true } },
  { id: 'run.testPackage', menu: 'run', label: 'Test Current Package', group: 'Go Package' },
  { id: 'run.testChanged', menu: 'run', label: 'Test Changed and Dependent Packages', group: 'Go Package' },
  { id: 'run.benchPackage', menu: 'run', label: 'Run Current Package Benchmarks', group: 'Go Package' },
  { id: 'run.vetPackage', menu: 'run', label: 'Vet Current Package', group: 'Go Package' },
  { id: 'run.testCoverage', menu: 'run', label: 'Test Current Package with Coverage', group: 'Go Package' },
  { id: 'run.testRace', menu: 'run', label: 'Test Current Package with Race Detector', group: 'Go Package' },
  { id: 'run.runRace', menu: 'run', label: 'Run with Race Detector', group: 'Go Package' },
  { id: 'run.rerunFailedTests', menu: 'run', label: 'Rerun Failed Tests', group: 'Testing', binding: { key: 'F10', mod: true, shift: true, alt: true } },
  { id: 'run.buildAll', menu: 'run', label: 'Build All (go build ./...)', group: 'Go Project', binding: { key: 'F9', mod: true, shift: true }, separatorBefore: true },
  { id: 'run.testAll', menu: 'run', label: 'Test All (go test ./...)', group: 'Go Project', binding: { key: 'F10', mod: true, alt: true } },
  { id: 'run.vetAll', menu: 'run', label: 'Vet All (go vet ./...)', group: 'Go Project' },
  { id: 'run.generateAll', menu: 'run', label: 'Generate (go generate ./...)', group: 'Go Project' },
  { id: 'run.install', menu: 'run', label: 'Install (go install)', group: 'Go Project' },
  { id: 'run.stop', menu: 'run', label: 'Stop', group: 'Run', binding: { key: 'F5', shift: true }, separatorBefore: true },
  { id: 'run.restart', menu: 'run', label: 'Restart', group: 'Run', binding: { key: 'F5', mod: true, shift: true } },
  { id: 'debug.toggleBreakpoint', menu: 'run', label: 'Toggle Line Breakpoint', group: 'Breakpoints', binding: { key: 'F8', mod: true }, separatorBefore: true },
  { id: 'debug.viewBreakpoints', menu: 'run', label: 'View Breakpoints…', group: 'Breakpoints', binding: { key: 'F8', mod: true, shift: true } },
  { id: 'debug.muteBreakpoints', menu: 'run', label: 'Mute / Unmute Breakpoints', group: 'Breakpoints' },
  { id: 'debug.resume', menu: 'run', label: 'Resume Program', group: 'Session', binding: { key: 'F9' }, altBindings: [{ key: 'F5' }], passThroughWhenUnavailable: true },
  { id: 'debug.pause', menu: 'run', label: 'Pause Program', group: 'Session', passThroughWhenUnavailable: true },
  { id: 'debug.stepOver', menu: 'run', label: 'Step Over', group: 'Session', binding: { key: 'F6' }, altBindings: [{ key: 'F8' }, { key: 'F10' }], passThroughWhenUnavailable: true },
  { id: 'debug.stepInto', menu: 'run', label: 'Step Into', group: 'Session', binding: { key: 'F7' }, passThroughWhenUnavailable: true },
  { id: 'debug.stepOut', menu: 'run', label: 'Step Out', group: 'Session', binding: { key: 'F8', shift: true }, passThroughWhenUnavailable: true },
  { id: 'debug.runToCursor', menu: 'run', label: 'Run to Cursor', group: 'Session', binding: { key: 'F9', alt: true }, passThroughWhenUnavailable: true },
  { id: 'debug.stop', menu: 'run', label: 'Stop Debugging', group: 'Session', binding: { key: 'F2', mod: true }, passThroughWhenUnavailable: true },
  { id: 'debug.restart', menu: 'run', label: 'Restart Debugging', group: 'Session', binding: { key: 'F5', mod: true, alt: true }, passThroughWhenUnavailable: true },
  { id: 'run.configure', menu: 'run', label: 'Edit Run Configuration…', group: 'Run', separatorBefore: true },
  { id: 'tools.services', menu: 'tools', label: 'Project Services: Docker Lab, Database, Broker…', group: 'Integrations' },
  { id: 'tools.httpRequest', menu: 'tools', label: 'Open HTTP Route in API Client', group: 'Integrations' },
  { id: 'tools.openInApiWorkspace', menu: 'tools', label: 'Open Handler in API Workspace', group: 'Integrations' },
  { id: 'tools.plugins', menu: 'tools', label: 'Plugins Listening to Code Studio Events', group: 'Extensions', separatorBefore: true },
  { id: 'tools.extensions', menu: 'tools', label: 'IDE Extensions…', group: 'Extensions' },
  { id: 'tools.aiHub', menu: 'tools', label: 'Open AI Assistant', group: 'AI Assistants', binding: { key: '2', alt: true }, separatorBefore: true },
  { id: 'tools.copilot', menu: 'tools', label: 'GitHub Copilot…', group: 'AI Assistants' },
  { id: 'tools.copilotChat', menu: 'tools', label: 'Open Copilot Chat', group: 'AI Assistants' },
  { id: 'tools.milkChat', menu: 'tools', label: 'Open milk', group: 'AI Assistants' },
  { id: 'tools.claudeChat', menu: 'tools', label: 'Open Claude Code', group: 'AI Assistants' },
  { id: 'tools.reviewAgentChanges', menu: 'tools', label: 'Review Agent Changes…', group: 'AI Assistants' },
  { id: 'tools.copilotCompletions', menu: 'tools', label: 'Toggle Copilot Inline Completions', group: 'AI Assistants' },
  { id: 'tools.dependencyGraph', menu: 'tools', label: 'Dependency Graph…', group: 'Architecture' },
  { id: 'tools.adrLinks', menu: 'tools', label: 'Architecture Decisions…', group: 'Architecture' },
  { id: 'tools.runtimeEnrichment', menu: 'tools', label: 'Runtime Enrichment…', group: 'Architecture' },
  { id: 'vcs.commit', menu: 'git', label: 'Commit…', group: 'Changes', binding: { key: 'k', mod: true, shift: true } },
  { id: 'vcs.pull', menu: 'git', label: 'Pull', group: 'Sync' },
  { id: 'vcs.push', menu: 'git', label: 'Push…', group: 'Sync' },
  { id: 'vcs.fetch', menu: 'git', label: 'Fetch', group: 'Sync' },
  { id: 'vcs.history', menu: 'git', label: 'Show File History…', group: 'File History' },
  { id: 'vcs.lineHistory', menu: 'git', label: 'Show History for Selection…', group: 'File History' },
  { id: 'vcs.annotate', menu: 'git', label: 'Annotate with Git Blame', group: 'File History' },
  { id: 'vcs.resolveConflicts', menu: 'git', label: 'Resolve Conflicts…', group: 'Changes' },
  { id: 'vcs.gitStudio', menu: 'git', label: 'Open Project Git Tool Window', group: 'Changes', separatorBefore: true },
  { id: 'help.shortcuts', menu: 'help', label: 'Keyboard Shortcuts', group: 'Help' },
  ...JAVA_LANGUAGE_COMMANDS,
  ...PYTHON_LANGUAGE_COMMANDS,
  ...RUST_LANGUAGE_COMMANDS,
  ...BLOOD_LANGUAGE_COMMANDS,
  ...DECLARED_LANGUAGE_COMMANDS,
]

const IS_MAC = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)

/** Rende un binding leggibile e coerente con la piattaforma corrente. */
export function formatBinding(binding: CodeStudioKeyBinding | undefined, mac = IS_MAC): string {
  if (!binding) return ''
  const parts: string[] = []
  if (binding.mod) parts.push(mac ? '⌘' : 'Ctrl')
  if (binding.alt) parts.push(mac ? '⌥' : 'Alt')
  if (binding.shift) parts.push(mac ? '⇧' : 'Shift')
  parts.push(binding.key.length === 1 ? binding.key.toUpperCase() : binding.key)
  return parts.join(mac ? '' : '+')
}

interface KeyLike {
  key: string
  code?: string
  ctrlKey: boolean
  metaKey: boolean
  shiftKey: boolean
  altKey: boolean
}

/** Zoom: "=" e "+" (anche con Shift o dal tastierino) e "-" funzionano con layout US e italiano. */
const ZOOM_KEYS: Record<string, { keys: string[]; codes: string[] }> = {
  '=': { keys: ['=', '+'], codes: ['Equal', 'NumpadAdd'] },
  '-': { keys: ['-', '_'], codes: ['Minus', 'NumpadSubtract'] },
}

function keyMatches(binding: CodeStudioKeyBinding, event: KeyLike): boolean {
  const mod = event.ctrlKey || event.metaKey
  const zoom = ZOOM_KEYS[binding.key]
  if (zoom) return !!binding.mod === mod && !event.altKey && (zoom.keys.includes(event.key) || zoom.codes.includes(event.code ?? ''))
  if (!!binding.mod !== mod || !!binding.shift !== event.shiftKey || !!binding.alt !== event.altKey) return false
  if (binding.key.length > 1) return event.key === binding.key
  if (/^[0-9]$/.test(binding.key) && event.code === `Digit${binding.key}`) return true
  return event.key.toLowerCase() === binding.key
}

/**
 * Comandi Code Studio intercettabili per un evento tastiera, nell'ordine del registro, con la keymap
 * corrente. I comandi gestiti da Monaco si intercettano solo se l'utente o la keymap ne hanno
 * cambiato il tasto. Il contesto `when` (editor, input, vim.normal…) filtra i binding condizionati.
 */
export function commandsForKey(event: KeyLike, when?: CodeStudioWhenContext): CodeStudioCommand[] {
  const state: CodeStudioKeymapLayers = { ...useCodeStudioKeymap.getState(), when: when ?? {} }
  return CODE_STUDIO_COMMANDS.filter((command) => {
    if (command.editorOwned && !isRemapped(command, state)) return false
    return [effectiveBinding(command, state), ...effectiveAltBindings(command, state)].some((binding) => !!binding && keyMatches(binding, event))
  })
}

export function commandForKey(event: KeyLike, when?: CodeStudioWhenContext): CodeStudioCommand | null {
  return commandsForKey(event, when)[0] ?? null
}

/** Il tasto predefinito di un comando dell'editor che è stato rimappato: non deve più eseguire l'azione vecchia. */
export function isStaleEditorKey(event: KeyLike, when?: CodeStudioWhenContext): boolean {
  const state: CodeStudioKeymapLayers = { ...useCodeStudioKeymap.getState(), when: when ?? {} }
  return CODE_STUDIO_COMMANDS.some((command) => command.editorOwned && !!command.binding && isRemapped(command, state) && keyMatches(command.binding, event))
}

/** Scorciatoia mostrata in menu, palette e dialog: quella effettiva della keymap corrente. */
export function commandShortcut(command: CodeStudioCommand): string {
  return command.id === 'nav.searchEverywhere' ? formatBinding(command.binding) : formatBinding(effectiveBinding(command))
}

/** The looks of View → Theme: the same three as the status bar. */
export const THEME_LOOKS: ReadonlyMap<CodeStudioCommandId, QuickLook> = new Map([
  ['view.themeDark', 'dark'], ['view.themeAnthracite', 'anthracite'], ['view.themeWhite', 'light'],
])

export interface CodeStudioCommandContext {
  workspaceUndo?: boolean
  workspaceRedo?: boolean
  hasSession: boolean
  /** The active session lives on a Remote SSH server (id ssh~…). */
  remoteSession?: boolean
  documentCount: number
  hasClosedDocuments: boolean
  split: boolean
  /** State of gopls. */
  lspState: 'stopped' | 'starting' | 'ready' | 'crashed' | 'unavailable'
  /** State of the server that adOmnia manages for the open file; absent when the file has none, as in Go. */
  editorServerState?: ServerState
  goplsAvailable: boolean
  formatOnSave: boolean
  importsOnSave: boolean
  gofumpt: boolean
  staticcheck: boolean
  vulncheck?: boolean
  lintOnSave: boolean
  linterAvailable: boolean
  linting: boolean
  authorized: boolean
  toolchainReady: boolean
  running: boolean
  restartable: boolean
  hasEditor: boolean
  activeDocumentDirty: boolean
  sessionDirty: boolean
  structureOpen: boolean
  bottomOpen: boolean
  showIgnored: boolean
  maximized: boolean
  projectOpen: boolean
  semanticHighlighting: boolean
  inlayHints: boolean
  semanticTokensSupported: boolean
  inlayHintsSupported: boolean
  /** Stato del debug attivo della sessione: 'none' se non c'è un debugger vivo. */
  debugState: 'none' | 'starting' | 'running' | 'stopped'
  /** Il progetto è in un repository Git. */
  vcsAvailable: boolean
  vcsChanges: number
  /** File in conflitto (merge, rebase, cherry-pick in corso). */
  vcsConflicts: number
  canGoBack: boolean
  canGoForward: boolean
  bookmarkCount: number
  /** Preferenze dell'editor mostrate con spunta nei menu. */
  editorPrefs?: { resourceMode?: 'normal' | 'low' | 'auto'; editorMode?: 'default' | 'vim' | 'emacs'; previewTab?: boolean; multilineTabs?: boolean; stickyScroll: boolean; explainCard: boolean; bloodEffect?: boolean; fontLigatures: boolean; typeHints: boolean; autoSave: boolean; trimTrailingWhitespace: boolean }
  /** The quick look of the app, the one the status bar shows pressed. */
  look?: QuickLook
  /** Low-Resource Mode is on and pauses the optional work, the blood effect included. */
  lowResources?: boolean
  zen?: boolean
  /** Finestra Code Studio separata: mostra un solo progetto e non ha rail né pannelli adOmnia. */
  detached?: boolean
  /** Il progetto attivo è modificabile in un'altra finestra: i suoi buffer vivono là. */
  ownedElsewhere?: boolean
  /** Linguaggi registrati nel backend (`GetCapabilities().languages`); undefined finché non sono caricati. */
  languages?: readonly IdeRegisteredLanguage[]
  /** Il progetto ha solo unità web (nessun modulo Go): ▶ Run avvia la Live Preview. */
  webOnly?: boolean
  /** Il progetto ha almeno un modulo Go; false = i comandi `go build/test/vet` non hanno nulla da fare. */
  buildNeedsGo?: boolean
  hasGo?: boolean
}

/** Comandi Run che lanciano il toolchain Go: in un progetto senza Go restano spenti, con il motivo. */
const GO_ONLY_RUN_COMMANDS = new Set<CodeStudioCommandId>([
  'run.buildPackage', 'run.testPackage', 'run.vetPackage', 'run.buildAll', 'run.testAll', 'run.vetAll', 'run.generateAll', 'run.install',
  'run.benchPackage', 'run.testCoverage', 'run.testRace', 'run.runRace', 'run.testChanged',
])

const NO_PROJECT = 'Open a project first'
const NOT_TRUSTED = 'Trust this project to run project tools'
const GOPLS_MISSING = 'Install gopls first (Go → Install gopls…)'
const LSP_NOT_READY = 'Waiting for the language server'

/** Read adOmnia's own history and findings: no server is asked. */
const SERVERLESS_NAVIGATION = new Set<CodeStudioCommandId>(['nav.recentLocations', 'nav.lastEdit', 'nav.nextProblem', 'nav.previousProblem'])

function serverAvailability(state: CodeStudioCommandContext['lspState'] | ServerState): true | string {
  if (state === 'ready') return true
  if (state === 'missing') return 'The language server of this file is not installed'
  return state === 'crashed' ? 'The language server has stopped with an error: restart it from the status bar' : LSP_NOT_READY
}

function semanticAvailability(context: CodeStudioCommandContext): true | string {
  if (!context.hasEditor) return 'Open a file first'
  return serverAvailability(context.editorServerState ?? context.lspState)
}

function runAvailability(context: CodeStudioCommandContext): true | string {
  if (!context.hasSession) return NO_PROJECT
  if (!context.authorized) return NOT_TRUSTED
  if (context.remoteSession && !context.toolchainReady) return 'Go is not available on the server: click the SSH indicator in the status bar to install it or set its path'
  return context.toolchainReady ? true : 'Detect or install a Go SDK first'
}

/** Run and debug of any language: only a project with Go code needs the Go SDK for them. */
const ANY_LANGUAGE_RUN_COMMANDS = new Set<CodeStudioCommandId>(['run.run', 'run.context', 'run.rerunFailedTests', 'debug.debug'])

/** Calcola se un comando è eseguibile nello stato corrente e, se no, perché. */
const MAIN_WINDOW_ONLY = new Set<CodeStudioCommandId>(['file.openProject', 'file.newProject', 'tools.services', 'tools.httpRequest', 'tools.plugins', 'view.apiWorkspaceSplit'])

function windowAvailability(id: CodeStudioCommandId, context: CodeStudioCommandContext): true | string | null {
  if (context.detached && MAIN_WINDOW_ONLY.has(id)) return 'Available in the main adOmnia window'
  switch (id) {
    case 'window.openInNewWindow':
      if (context.detached) return 'This window already shows a single project'
      if (!context.hasSession) return NO_PROJECT
      return context.sessionDirty ? 'Save or discard the open files first: unsaved changes stay in this window' : true
    case 'window.moveBack': return context.detached ? true : 'The project is already in the main window'
    case 'file.closeProject':
      if (context.detached) return 'Move the project back to the main window to close it'
      return context.ownedElsewhere ? 'The project is open in a separate window: move it back first' : null
  }
  return null
}

const REQUIRED_LANGUAGE = new Map(CODE_STUDIO_COMMANDS.flatMap((command) => command.requires ? [[command.id, command.requires.language] as const] : []))

/** Families of commands of every project that work on a server too; a language declares its own with `remote`. */
const REMOTE_PREFIXES = ['file.', 'edit.', 'view.', 'remote.', 'help.', 'window.', 'run.', 'vcs.', 'nav.', 'code.', 'debug.']
const REMOTE_COMMANDS = new Set(CODE_STUDIO_COMMANDS.filter((command) => command.remote).map((command) => command.id))
/** Commands that work on this computer (Compose detection, snapshots, linters, its processes and debug servers). */
const REMOTE_BLOCKED = new Set<CodeStudioCommandId>([
  'run.startWorkspace', 'run.stopWorkspace', 'run.cleanWorkspace', 'run.openWorkspaceApi', 'run.openWorkspaceLogs', 'run.runtimeSnapshots', 'run.analyzeStartup',
  'code.changeImpact', 'code.quality', 'code.lint', 'code.lintChanged', 'code.lintConfig', 'code.lintOnSave', 'code.lintBaseline', 'code.lintBaselineClear',
  'debug.attach', 'debug.remote',
])
export const REMOTE_UNAVAILABLE = 'Not available in Remote SSH sessions: this works on the files and programs of this computer'
/** The languages without `remoteDebug`. */
export const REMOTE_NO_DEBUGGER = 'The debugger of this language does not run on a Remote SSH server'
/** Live Preview serves the files and opens the ports of this computer. */
export const REMOTE_NO_PREVIEW = 'Not available in Remote SSH sessions: Live Preview serves files of this computer. Run the dev server and forward its port from the Ports panel'
/** Fake Run sends the code to an AI provider, like the other AI features. */
export const REMOTE_NO_AI = 'Not available in Remote SSH sessions: the code of the server is not sent to an AI'
/** Privacy (P5.4): the versions of a file would be a copy of the server's source on this computer. */
const REMOTE_NO_LOCAL_COPY = 'Not available in Remote SSH sessions: adOmnia keeps no copy of the files of a server on this computer'

function remoteAvailability(id: CodeStudioCommandId, remoteSession: boolean, authorized: boolean): true | string | null {
  if (id.startsWith('remote.') && id !== 'remote.connect' && id !== 'remote.openFolder') return remoteSession ? true : 'Open a remote folder first'
  if (!remoteSession) return null
  if (id === 'file.localHistory') return REMOTE_NO_LOCAL_COPY
  if (id === 'code.fakeRun') return REMOTE_NO_AI
  if (REMOTE_BLOCKED.has(id)) return REMOTE_UNAVAILABLE
  if (id.startsWith('preview.')) return REMOTE_NO_PREVIEW
  if (id.startsWith('vcs.') && !authorized) return 'Trust this remote folder to use Git on the server'
  return REMOTE_COMMANDS.has(id) || REMOTE_PREFIXES.some((prefix) => id.startsWith(prefix)) ? null : REMOTE_UNAVAILABLE
}

export function commandAvailability(id: CodeStudioCommandId, context: CodeStudioCommandContext): true | string {
  const language = REQUIRED_LANGUAGE.get(id)
  const required = language ? languageRequirement(language, context.languages) : true
  if (required !== true) return required
  const windowed = windowAvailability(id, context)
  if (windowed !== null) return windowed
  if (id === 'view.maximize') return context.detached ? 'Already a separate window' : true
  if (id === 'view.zenMode') return context.detached ? 'Available in the main window' : true
  if (id === 'file.openProject' || id === 'file.newProject' || id === 'file.clone' || id === 'help.shortcuts') return true
  if (id === 'remote.connect' || id === 'remote.openFolder') return true
  if (id === 'view.themeMore' || THEME_LOOKS.has(id)) return true
  if (id === 'blood.effect') return context.lowResources ? 'Low-Resource Mode hides the effect (View → Low-Resource Mode)' : true
  // Files, actions and panels need no language server (Shift Shift already opens it without one).
  if (id === 'nav.searchEverywhere') return context.hasSession ? true : NO_PROJECT
  const remote = remoteAvailability(id, !!context.remoteSession, context.authorized)
  if (remote !== null) return remote
  if (!context.hasSession) return NO_PROJECT
  if (GO_ONLY_RUN_COMMANDS.has(id) && context.hasGo === false) return 'This command runs the Go toolchain; the project has no Go module (Java menu has Maven/Gradle builds)'
  if (id === 'run.build' && !(context.buildNeedsGo ?? context.hasGo ?? true)) return context.authorized ? true : NOT_TRUSTED
  if (context.hasGo === false && ANY_LANGUAGE_RUN_COMMANDS.has(id)) return context.authorized ? true : NOT_TRUSTED
  if (id === 'run.run' && context.webOnly) return context.authorized ? true : NOT_TRUSTED
  if (id === 'tools.installLanguageServers') return context.authorized ? true : NOT_TRUSTED
  if (id === 'tools.installer') return true
  // Il pannello spiega che il progetto va reso fidato, e offre di farlo: il language server non partirebbe da solo.
  if (id === 'code.fakeRun' && !context.authorized) return true
  if (id.startsWith('preview.') || id === 'web.installTools') {
    if (id !== 'preview.show' && !id.startsWith('preview.place') && !context.authorized) return NOT_TRUSTED
    return id === 'preview.openFile' && !context.hasEditor ? 'Open an HTML file first' : true
  }
  if (id === 'java.selectJdk' || id === 'java.jvmMonitor' || id === 'java.springEndpoints' || id === 'java.springBeanGraph' || id === 'java.camelRoutes') return true
  if (id === 'java.dependencyTree' || id === 'java.osgi' || id === 'java.osgiBuild' || id === 'java.osgiRun' || id === 'java.osgiDebug' || id === 'java.osgiExport' || id === 'java.osgiExportP2') return context.authorized ? true : NOT_TRUSTED
  if (id.startsWith('java.')) {
    if (/^java\.(run|debug|spring|mvn)/.test(id)) return context.authorized ? true : NOT_TRUSTED
    return context.hasEditor ? true : 'Open a Java file first'
  }
  if (id === 'python.selectInterpreter') return true
  if (id === 'python.installDebugpy') return context.authorized ? true : 'Trust this project to install Python tools'
  if (id === 'rust.installDebugger') return context.authorized ? true : 'Trust this project to install the Rust debugger'
  if (id === 'php.installDebugger' || id === 'cpp.installDebugger' || id === 'dotnet.installDebugger') return context.authorized ? true : 'Trust this project to install its debugger'
  if (id === 'web.installDebugger') return context.authorized ? true : 'Trust this project to install the JavaScript debugger'
  if (id.startsWith('blood.')) return context.authorized ? true : NOT_TRUSTED
  if (id === 'rust.addDependency' || id === 'rust.removeDependency' || id === 'rust.updateDependencies' || id === 'rust.doc' || id === 'rust.fixClippy') return context.authorized ? true : NOT_TRUSTED
  if (id === 'rust.selectToolchain' || id === 'rust.dependencyTree') return true
  if (id === 'python.attach' || id === 'rust.attach') return context.authorized ? true : 'Trust this project to attach the debugger'
  if (id === 'code.importLiveTemplates' || id === 'code.exportLiveTemplates') return true
  if (id === 'code.insertLiveTemplate' || id === 'code.surroundWith') return context.hasEditor ? true : 'Open an editable file first'
  if (id === 'edit.undoWorkspace') return context.workspaceUndo ? true : 'No workspace change to undo'
  if (id === 'edit.redoWorkspace') return context.workspaceRedo ? true : 'No workspace change to redo'
  if (id.startsWith('edit.')) return context.hasEditor ? true : 'Open a file first'
  switch (id) {
    case 'nav.back': return context.canGoBack ? true : 'No earlier location'
    case 'nav.forward': return context.canGoForward ? true : 'No later location'
    case 'nav.toggleBookmark': return context.hasEditor ? true : 'Open a file first'
    case 'nav.bookmarks': return context.bookmarkCount > 0 ? true : 'No bookmarks yet (F11 adds one)'
  }
  if (SERVERLESS_NAVIGATION.has(id)) return context.hasEditor ? true : 'Open a file first'
  // The impact is computed by gopls. Formatting also works without the server of the file, e.g. in TOML.
  if (id === 'code.changeImpact' || (id === 'code.reformat' && context.lspState === 'ready')) return semanticAvailability({ ...context, editorServerState: undefined })
  if (id.startsWith('nav.') && id !== 'nav.symbol' && id !== 'nav.findInFiles') return semanticAvailability(context)
  if (id === 'code.quality') return true
  if (id === 'code.lint' || id === 'code.lintConfig' || id === 'code.lintChanged' || id === 'code.lintBaseline' || id === 'code.lintBaselineClear') {
    if (!context.authorized) return NOT_TRUSTED
    return context.linterAvailable ? true : 'Install golangci-lint or staticcheck (Go menu)'
  }
  if (id === 'code.typeHints') return context.inlayHints ? true : 'Turn on Inlay Hints first'
  if (id === 'code.semanticHighlighting' || id === 'code.inlayHints') return context.lspState === 'ready' && !context[id === 'code.inlayHints' ? 'inlayHintsSupported' : 'semanticTokensSupported'] ? 'The active language server does not provide this feature' : true
  if (id.startsWith('code.') && ['code.formatOnSave', 'code.importsOnSave', 'code.gofumpt', 'code.staticcheck', 'code.vulncheck', 'code.lintOnSave'].indexOf(id) < 0) return semanticAvailability(context)
  switch (id) {
    case 'file.save': return context.activeDocumentDirty ? true : 'No unsaved changes in this file'
    case 'file.saveAll': return context.sessionDirty ? true : 'No unsaved changes'
    case 'file.closeEditor':
    case 'file.pinTab':
    case 'view.splitRight':
    case 'view.splitDown': return context.hasEditor ? true : 'No file is open'
    case 'file.closeOthers': return context.documentCount > 1 ? true : 'Only one tab is open'
    case 'file.closeAll': return context.documentCount > 0 ? true : 'No tabs are open'
    case 'file.reopenClosed': return context.hasClosedDocuments ? true : 'No recently closed tabs'
    case 'file.localHistory': return context.hasEditor ? true : 'Open a file first'
    case 'tools.httpRequest': return context.hasEditor ? true : 'Open a Go file with route registrations first'
    case 'tools.openInApiWorkspace': return context.hasEditor ? true : 'Open a handler first'
    case 'vcs.pull':
    case 'vcs.push':
    case 'vcs.fetch': return !context.vcsAvailable ? 'The project is not in a Git repository' : context.authorized ? true : NOT_TRUSTED
    case 'vcs.commit': return !context.vcsAvailable ? 'The project is not in a Git repository' : context.vcsChanges > 0 ? true : 'No local changes to commit'
    case 'vcs.resolveConflicts': return !context.vcsAvailable ? 'The project is not in a Git repository' : context.vcsConflicts > 0 ? true : 'No conflicted files'
    case 'vcs.history':
    case 'vcs.lineHistory':
    case 'vcs.annotate': return !context.vcsAvailable ? 'The project is not in a Git repository' : context.hasEditor ? true : 'Open a file first'
    case 'view.unsplit': return context.split ? true : 'The editor is not split'
    case 'view.apiWorkspaceSplit': return context.hasSession ? true : NO_PROJECT
    case 'go.toolchains':
    case 'go.detect': return context.authorized ? true : NOT_TRUSTED
    case 'go.tidy': return context.running ? 'Wait for the active process to finish' : runAvailability(context)
    case 'run.openWorkspaceApi':
    case 'run.runtimeSnapshots':
    case 'run.openWorkspaceLogs': return context.hasSession ? true : NO_PROJECT
    case 'run.analyzeStartup':
    case 'run.cleanWorkspace':
      if (!context.hasSession) return NO_PROJECT
      return context.authorized ? true : NOT_TRUSTED
    case 'run.startWorkspace':
      if (!context.hasSession) return NO_PROJECT
      if (!context.authorized) return NOT_TRUSTED
      return context.running ? 'Wait for the active process to finish' : true
    case 'run.run':
    case 'run.build':
    case 'run.buildPackage':
    case 'run.context':
    case 'run.testPackage':
    case 'run.testChanged':
    case 'run.benchPackage':
    case 'run.vetPackage':
    case 'run.buildAll':
    case 'run.testAll':
    case 'run.vetAll':
    case 'run.generateAll':
    case 'run.install':
    case 'run.testCoverage':
    case 'run.testRace':
    case 'run.runRace':
    case 'run.rerunFailedTests':
    case 'go.modVerify':
    case 'go.toolVet':
    case 'go.toolGenerate':
    case 'go.toolFix':
    case 'go.toolModWhy':
    case 'go.toolModGraph':
    case 'go.toolDoc': return runAvailability(context)
    case 'go.updateAll':
    case 'go.updatePatch':
    case 'go.modDownload': return context.running ? 'Wait for the active process to finish' : runAvailability(context)
    case 'run.stopWorkspace':
    case 'run.stop': return context.running ? true : 'Nothing is running'
    case 'debug.debug':
    case 'debug.attach':
    case 'go.installDelve': return runAvailability(context)
    case 'debug.remote': return context.authorized ? true : NOT_TRUSTED
    case 'debug.toggleBreakpoint': return context.hasEditor ? true : 'Open a file first'
    case 'debug.viewBreakpoints':
    case 'debug.muteBreakpoints': return true
    case 'debug.runToCursor': return context.debugState !== 'stopped' ? 'The debugger is not paused' : context.hasEditor ? true : 'Open a file first'
    case 'debug.resume':
    case 'debug.stepOver':
    case 'debug.stepInto':
    case 'debug.stepOut': return context.debugState === 'stopped' ? true : 'The debugger is not paused'
    case 'debug.pause': return context.debugState === 'running' ? true : 'The program is not running under the debugger'
    case 'debug.restart': return context.debugState === 'none' || context.debugState === 'starting' ? 'No restartable debug session is active' : true
    case 'debug.stop': return context.debugState === 'none' ? 'No debug session is active' : true
    case 'nav.symbol': return context.editorServerState === 'ready' ? true : serverAvailability(context.lspState)
    case 'go.lspStart':
      if (!context.authorized) return NOT_TRUSTED
      if (!context.goplsAvailable) return GOPLS_MISSING
      return context.lspState === 'ready' || context.lspState === 'starting' ? 'gopls is already running' : true
    case 'go.lspRestart':
      if (!context.authorized) return NOT_TRUSTED
      return context.goplsAvailable ? true : GOPLS_MISSING
    case 'go.lspStop': return context.lspState === 'ready' || context.lspState === 'starting' ? true : 'gopls is not running'
    case 'go.lspInstall':
    case 'go.installGolangci':
    case 'go.installStaticcheck': return runAvailability(context)
    case 'run.restart': return context.restartable ? commandAvailability('run.run', context) : 'Run or build first'
    default: return true
  }
}

/** Indica lo stato attivo dei comandi toggle mostrati con spunta nei menu. */
export function commandChecked(id: CodeStudioCommandId, context: CodeStudioCommandContext): boolean {
  switch (id) {
    case 'view.maximize': return context.maximized
    case 'view.zenMode': return !!context.zen
    case 'view.themeDark':
    case 'view.themeAnthracite':
    case 'view.themeWhite': return THEME_LOOKS.get(id) === context.look
    case 'view.stickyScroll': return !!context.editorPrefs?.stickyScroll
    case 'view.explainCard': return !!context.editorPrefs?.explainCard
    case 'blood.effect': return !!context.editorPrefs?.bloodEffect
    case 'view.previewTab': return !!context.editorPrefs?.previewTab
    case 'view.multilineTabs': return !!context.editorPrefs?.multilineTabs
    case 'view.lowResourceMode': return context.editorPrefs?.resourceMode === 'low'
    case 'view.lowResourceOnBattery': return context.editorPrefs?.resourceMode === 'auto'
    case 'view.vimMode': return context.editorPrefs?.editorMode === 'vim'
    case 'view.emacsMode': return context.editorPrefs?.editorMode === 'emacs'
    case 'view.fontLigatures': return !!context.editorPrefs?.fontLigatures
    case 'code.typeHints': return !!context.editorPrefs?.typeHints && context.inlayHints
    case 'file.autoSave': return !!context.editorPrefs?.autoSave
    case 'file.trimWhitespace': return !!context.editorPrefs?.trimTrailingWhitespace
    case 'view.maximizeEditor': return !context.projectOpen && !context.structureOpen && !context.bottomOpen
    case 'view.toggleProject': return context.projectOpen
    case 'view.toggleStructure': return context.structureOpen
    case 'view.toggleBottom': return context.bottomOpen
    case 'view.toggleIgnored': return context.showIgnored
    case 'go.trust': return context.authorized
    case 'code.formatOnSave': return context.formatOnSave
    case 'code.importsOnSave': return context.importsOnSave
    case 'code.gofumpt': return context.gofumpt
    case 'code.staticcheck': return context.staticcheck
    case 'code.vulncheck': return !!context.vulncheck
    case 'code.lintOnSave': return context.lintOnSave
    case 'code.semanticHighlighting': return context.semanticHighlighting
    case 'code.inlayHints': return context.inlayHints
    default: return false
  }
}
