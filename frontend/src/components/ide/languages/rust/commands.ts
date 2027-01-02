import type { CodeStudioCommand } from '@/components/code-studio/codeStudioCommands'
import { RUST_LANGUAGE_ID } from '.'

export type RustLanguageCommandId = 'rust.installDebugger' | 'rust.selectToolchain' | 'rust.dependencyTree' | 'rust.environment' | 'rust.attach'
  | 'rust.addDependency' | 'rust.removeDependency' | 'rust.updateDependencies' | 'rust.doc' | 'rust.fixClippy'

/** Work on a Remote SSH server too: see `CodeStudioCommand.remote`. */
const REMOTE = new Set<string>(['rust.selectToolchain', 'rust.environment', 'rust.installDebugger', 'rust.dependencyTree'])
const requires = { language: RUST_LANGUAGE_ID }

/** Comandi Rust: menu "Rust", visibile solo se il backend registra Rust. */
export const RUST_LANGUAGE_COMMANDS: ReadonlyArray<CodeStudioCommand> = ([
  { id: 'rust.selectToolchain', menu: 'rust', label: 'Select Rust Toolchain…', group: 'Toolchains', separatorBefore: true },
  { id: 'rust.environment', menu: 'rust', label: 'Rust Environment…', group: 'Toolchains' },
  { id: 'rust.installDebugger', menu: 'rust', label: 'Install CodeLLDB (debugger)…', group: 'Debugging' },
  { id: 'rust.dependencyTree', menu: 'rust', label: 'Cargo.lock Dependency Tree…', group: 'Dependencies' },
  { id: 'rust.addDependency', menu: 'rust', label: 'Add Dependency…', group: 'Dependencies' },
  { id: 'rust.removeDependency', menu: 'rust', label: 'Remove Dependency…', group: 'Dependencies' },
  { id: 'rust.updateDependencies', menu: 'rust', label: 'Update Dependencies…', group: 'Dependencies' },
  { id: 'rust.doc', menu: 'rust', label: 'Build Documentation…', group: 'Cargo', separatorBefore: true },
  { id: 'rust.fixClippy', menu: 'rust', label: 'Fix Clippy Problems…', group: 'Lint & Quality' },
  { id: 'rust.attach', menu: 'rust', label: 'Attach to Rust Process…', group: 'Debugging', separatorBefore: true },
] satisfies ReadonlyArray<Omit<CodeStudioCommand, 'requires'>>).map((command) => ({ ...command, requires, remote: REMOTE.has(command.id) }))
