import type { CodeStudioCommand } from '@/components/code-studio/codeStudioCommands'
import { WEB_HTML_ID, WEB_SCRIPT_ID } from '.'

export type WebLanguageCommandId =
  | 'preview.goLive' | 'preview.stop' | 'preview.restart' | 'preview.show' | 'preview.openFile'
  | 'preview.placeSplit' | 'preview.placeTab' | 'preview.placePanel' | 'preview.placeWindow'
  | 'preview.openWindow' | 'preview.openBrowser' | 'web.installTools' | 'web.installDebugger'

const requires = { language: WEB_HTML_ID }

/** Comandi della Live Preview e degli strumenti web che valgono su un file HTML. */
const htmlCommands: ReadonlyArray<Omit<CodeStudioCommand, 'requires'>> = [
  { id: 'preview.goLive', menu: 'run', label: 'Go Live (Live Preview)', group: 'Live Preview', binding: { key: 'l', alt: true }, separatorBefore: true },
  { id: 'preview.stop', menu: 'run', label: 'Stop Live Preview', group: 'Live Preview' },
  { id: 'preview.restart', menu: 'run', label: 'Restart Live Preview', group: 'Live Preview' },
  { id: 'preview.show', menu: 'view', label: 'Live Preview', group: 'Live Preview', separatorBefore: true },
  { id: 'preview.placeSplit', menu: 'view', label: 'Live Preview: Split with Editor', group: 'Live Preview', subgroup: 'Placement' },
  { id: 'preview.placeTab', menu: 'view', label: 'Live Preview: Tab next to Files', group: 'Live Preview', subgroup: 'Placement' },
  { id: 'preview.placePanel', menu: 'view', label: 'Live Preview: Tool Window Panel', group: 'Live Preview', subgroup: 'Placement' },
  { id: 'preview.placeWindow', menu: 'view', label: 'Live Preview: Separate Window', group: 'Live Preview', subgroup: 'Placement' },
  { id: 'preview.openFile', menu: 'run', label: 'Open Current HTML File with Live Preview', group: 'Live Preview' },
  { id: 'preview.openWindow', menu: 'run', label: 'Open Live Preview in a Window', group: 'Live Preview' },
  { id: 'preview.openBrowser', menu: 'run', label: 'Open Live Preview in External Browser', group: 'Live Preview' },
  { id: 'web.installTools', menu: 'tools', label: 'Install Web Language Servers…', group: 'Install' },
]

/** Comandi della Live Preview e degli strumenti web: nei menu Run, View e Tools. */
export const WEB_LANGUAGE_COMMANDS: ReadonlyArray<CodeStudioCommand> = [
  ...htmlCommands.map((command) => ({ ...command, requires, remote: command.id === 'web.installTools' })),
  // js-debug serve JavaScript/TypeScript, non HTML: dichiara il proprio linguaggio.
  { id: 'web.installDebugger', menu: 'tools', label: 'Install the JavaScript debugger (js-debug)…', group: 'Install', requires: { language: WEB_SCRIPT_ID }, remote: true },
]
