import type { CodeStudioCommand } from '@/components/code-studio/codeStudioCommands'
import { PYTHON_LANGUAGE_ID } from '.'

export type PythonLanguageCommandId =
  | 'python.selectInterpreter' | 'python.installDebugpy' | 'python.attach'

/** Work on a Remote SSH server too: see `CodeStudioCommand.remote`. */
const REMOTE = new Set<string>(['python.selectInterpreter', 'python.installDebugpy'])
const requires = { language: PYTHON_LANGUAGE_ID }

/** Comandi Python: tutti nel menu "Python", visibili solo se il backend registra Python. */
export const PYTHON_LANGUAGE_COMMANDS: ReadonlyArray<CodeStudioCommand> = ([
  { id: 'python.selectInterpreter', menu: 'python', label: 'Select Python Interpreter…', group: 'Interpreter', separatorBefore: true },
  { id: 'python.installDebugpy', menu: 'python', label: 'Install debugpy…', group: 'Debugging' },
  { id: 'python.attach', menu: 'python', label: 'Attach to Running Debugpy…', group: 'Debugging', separatorBefore: true },
] satisfies ReadonlyArray<Omit<CodeStudioCommand, 'requires'>>).map((command) => ({ ...command, requires, remote: REMOTE.has(command.id) }))
