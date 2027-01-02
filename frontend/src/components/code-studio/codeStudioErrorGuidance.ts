import { Browser } from '@wailsio/runtime'
import { installRust, installSystemTool, previewRustInstall, previewSystemToolInstall } from '@/lib/code-studio-api'
import { installLanguageServer, previewServerInstall } from '@/lib/ide-servers-api'
import { confirm } from '@/lib/confirmDialog'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useIdeLanguageServersStore } from '@/stores/ideLanguageServers'
import { studioToast } from '@/stores/codeStudioToast'
import { beginToolInstall, endToolInstall } from '@/stores/codeStudioToolInstall'
import { openRustToolchainDialog } from './CodeStudioRustToolchain'
import { runVisibleInstall } from './codeStudioVisibleInstall'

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

/** Frasi del backend che nominano un tool di sistema assente, e il comando da installare. */
const MISSING_TOOLS: ReadonlyArray<{ match: RegExp; tool?: string }> = [
  { match: /(?:^|[\s:])([\w+.-]+) is not on PATH/ },
  { match: /(?:^|[\s:])blood not found in PATH/, tool: 'blood' },
  { match: /Node\.js was not found|\bnode was not found|npm is needed/i, tool: 'node' },
  { match: /no Python interpreter was found|Python 3 is required/i, tool: 'python' },
]

/** Tools the system package manager does not have: the language installs them like its language server. */
const LANGUAGE_TOOLS = new Map([['blood', 'Blood']])

/** Il tool di sistema che manca secondo il messaggio, o null se l'errore è un altro. */
export function missingTool(message: string): string | null {
  for (const { match, tool } of MISSING_TOOLS) {
    const found = match.exec(message)
    if (found) return tool ?? found[1]
  }
  return null
}

/** Conferma, installa nella console Run e fa ripartire l'avvio che era fallito. */
export function installMissingTool(sessionId: string, tool: string): Promise<void> {
  const { error, failedRun } = useCodeStudioStore.getState()
  const retry = failedRun && failedRun.message === error ? failedRun.retry : null
  const language = LANGUAGE_TOOLS.get(tool)
  return runVisibleInstall(sessionId, {
    preview: () => language ? previewServerInstall(sessionId, tool) : previewSystemToolInstall(sessionId, tool),
    install: () => language ? installLanguageServer(sessionId, tool) : installSystemTool(sessionId, tool, true),
    confirmLabel: retry ? 'Install and run' : 'Install',
    done: retry ? `${language ?? tool} is ready: starting your program.` : `${language ?? tool} is ready.`,
    onDone: () => {
      if (language) useIdeLanguageServersStore.getState().toolInstalled(sessionId, [tool])
      const store = useCodeStudioStore.getState()
      if (store.error === error) store.clearError()
      if (retry && store.activeSessionId === sessionId) void retry()
    },
  })
}

const offered = new Set<string>()

/**
 * Un Play fallito per un tool assente apre da solo la proposta d'installazione. Una volta sola per
 * progetto e tool: se dopo l'installazione manca ancora, resta il pulsante nel banner, non un ciclo di dialoghi.
 */
export function offerMissingTool(sessionId: string, message: string): void {
  const tool = missingTool(message)
  const key = `${sessionId}:${tool}`
  if (!tool || offered.has(key) || useCodeStudioStore.getState().failedRun?.message !== message) return
  offered.add(key)
  void installMissingTool(sessionId, tool)
}

const URL_PATTERN = /https:\/\/[^\s)'"]+/g

/** Azioni per un messaggio d'errore: quelle delle regole, poi un "Open <sito>" per ogni link citato. */
export function errorActions(message: string, sessionId: string | null): ErrorAction[] {
  const actions = sessionId ? RULES.filter((rule) => rule.match.test(message)).flatMap((rule) => rule.actions(sessionId)) : []
  const tool = sessionId ? missingTool(message) : null
  if (sessionId && tool) actions.push({ label: `Install ${LANGUAGE_TOOLS.get(tool) ?? tool}…`, primary: true, run: () => installMissingTool(sessionId, tool) })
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
