import { confirm } from '@/lib/confirmDialog'
import { subscribeGoIDEEvents } from '@/lib/code-studio-api'
import { installRustDebugger, previewRustDebuggerInstall } from '@/lib/code-studio-debug-api'
import { RUST_LANGUAGE_ID } from '@/components/ide/languages/rust'
import { beginToolInstall, endToolInstall } from '@/stores/codeStudioToolInstall'
import { studioToast } from '@/stores/codeStudioToast'
import type { CodeStudioCommandId } from './codeStudioCommands'
import { openCargoDialog, type CargoAction } from './CodeStudioCargoDependencies'
import { previewLintFix } from './codeStudioLanguageLint'
import { openRustEnvironmentDialog } from './CodeStudioRustEnvironment'
import { openRustToolchainDialog } from './CodeStudioRustToolchain'
import { openRustDependencyTree } from './CodeStudioRustTree'

const INSTALL_TASK = 'install-rust-debugger'

const CARGO_ACTIONS = new Map<CodeStudioCommandId, CargoAction>([
  ['rust.addDependency', 'add'], ['rust.removeDependency', 'remove'], ['rust.updateDependencies', 'update'], ['rust.doc', 'doc'],
])

/** Installa CodeLLDB: comando esatto nella conferma, output nella console Run, attività in status bar. */
async function installDebugger(sessionId: string): Promise<void> {
  try {
    const plan = await previewRustDebuggerInstall(sessionId)
    const approved = await confirm({ title: plan.title, message: `Command: ${plan.command}\n\n${plan.note}`, confirmLabel: 'Install CodeLLDB' })
    if (!approved) return
    const execution = await installRustDebugger(sessionId)
    beginToolInstall(sessionId, INSTALL_TASK, plan.label)
    const stop = subscribeGoIDEEvents((event) => {
      const finished = event.type === 'run.finished' ? (event.payload as { id?: string; exitCode?: number | null; status?: string }) : null
      if (!finished || finished.id !== execution.id) return
      stop()
      const succeeded = finished.exitCode === 0 || finished.status === 'exited'
      endToolInstall(sessionId, INSTALL_TASK, succeeded)
      if (succeeded) studioToast('CodeLLDB installed. Debug is now available for Rust.', 'success')
    })
  } catch (reason) {
    studioToast(reason instanceof Error ? reason.message : String(reason), 'info')
  }
}

/** Clippy compiles the project: the user agrees to run its code, then sees the fixes before they are written. */
function confirmClippyFix(): Promise<boolean> {
  return confirm({
    title: 'Prepare the Clippy fixes?',
    message: 'Cargo compiles a private copy of the project, so its build.rs files and procedural macros run. It downloads the dependencies that are missing, and a first build can take minutes. The copy is deleted at the end. Your files change only if you accept the preview.',
    details: [{ label: 'Command', value: 'cargo clippy --fix --allow-no-vcs --workspace --all-targets', mono: true }],
    confirmLabel: 'Prepare fixes',
  })
}

/** Comandi del menu Rust. Restituisce false se il comando non appartiene a questo linguaggio. */
export function runRustCommand(id: CodeStudioCommandId, sessionId: string | null): boolean {
  if (!id.startsWith('rust.')) return false
  if (sessionId && id === 'rust.installDebugger') void installDebugger(sessionId)
  if (sessionId && id === 'rust.selectToolchain') openRustToolchainDialog(sessionId)
  if (sessionId && id === 'rust.environment') openRustEnvironmentDialog(sessionId)
  if (sessionId && id === 'rust.dependencyTree') openRustDependencyTree(sessionId)
  const action = CARGO_ACTIONS.get(id)
  if (sessionId && action) openCargoDialog(sessionId, action)
  if (sessionId && id === 'rust.fixClippy') void previewLintFix(sessionId, RUST_LANGUAGE_ID, confirmClippyFix)
  return true
}
