import { Browser } from '@wailsio/runtime'
import { installRust, previewRustInstall } from '@/lib/code-studio-api'
import { confirm } from '@/lib/confirmDialog'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { studioToast } from '@/stores/codeStudioToast'
import { beginToolInstall, endToolInstall } from '@/stores/codeStudioToolInstall'
import { openRustToolchainDialog } from './CodeStudioRustToolchain'

/** Un passo che il banner d'errore propone: l'IDE guida verso la soluzione invece di limitarsi a riportare. */
export interface ErrorAction {
  label: string
  primary?: boolean
  run: () => void | Promise<void>
}

/**
 * Regole errore → azioni. Aggiungerne una è una riga: il messaggio del backend resta la fonte, qui si
 * decide solo cosa può fare l'utente da lì (installare, scegliere un tool, aprire la pagina giusta).
 */
const RULES: ReadonlyArray<{ match: RegExp; actions: (sessionId: string) => ErrorAction[] }> = [
  {
    match: /no Rust toolchain was found/i,
    actions: (sessionId) => [
      { label: 'Install Rust…', primary: true, run: () => installRustGuided(sessionId) },
      { label: 'Choose cargo…', run: () => openRustToolchainDialog(sessionId) },
    ],
  },
]

const URL_PATTERN = /https:\/\/[^\s)'"]+/g

/** Azioni per un messaggio d'errore: quelle delle regole, poi un "Open <sito>" per ogni link citato. */
export function errorActions(message: string, sessionId: string | null): ErrorAction[] {
  const actions = sessionId ? RULES.filter((rule) => rule.match.test(message)).flatMap((rule) => rule.actions(sessionId)) : []
  const urls = [...new Set(message.match(URL_PATTERN) ?? [])].map((url) => url.replace(/[.,;:]+$/, ''))
  for (const url of urls) actions.push({ label: `Open ${new URL(url).host}`, run: () => void Browser.OpenURL(url) })
  return actions
}

/** Conferma con il comando esatto, poi installa nella console Run con l'attività nella status bar. */
export async function installRustGuided(sessionId: string): Promise<void> {
  try {
    const plan = await previewRustInstall(sessionId)
    const approved = await confirm({ title: plan.title, message: `Command: ${plan.command}\n\n${plan.note}`, confirmLabel: 'Install' })
    if (!approved) return
    const execution = await installRust(sessionId, true)
    useCodeStudioStore.getState().clearError()
    beginToolInstall(sessionId, plan.task, plan.label)
    followInstall(sessionId, execution.id, plan.task)
  } catch (error) {
    studioToast(error instanceof Error ? error.message : String(error), 'info')
  }
}

/** Chiude l'attività quando l'esecuzione finisce; su successo dice cosa fare dopo. */
function followInstall(sessionId: string, runId: string, task: string): void {
  const unsubscribe = useCodeStudioStore.subscribe((state) => {
    const execution = state.executions.find((item) => item.id === runId)
    if (!execution || execution.status === 'running') return
    unsubscribe()
    const succeeded = execution.exitCode === 0
    endToolInstall(sessionId, task, succeeded)
    studioToast(succeeded ? 'Rust installed: Run, Test and Debug now find cargo.' : 'Rust installation failed: see the Run console.', succeeded ? 'success' : 'info')
  })
}
