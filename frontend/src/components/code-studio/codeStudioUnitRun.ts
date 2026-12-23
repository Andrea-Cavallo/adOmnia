import { getRunSuggestions, type GoIDERunConfiguration } from '@/lib/code-studio-api'
import { normalizePath } from '@/lib/code-studio/projectUnits'
import { cleanRunConfiguration, emptyRunConfiguration } from '@/lib/code-studio/runFormTypes'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { studioToast } from '@/stores/codeStudioToast'
import type { CodeStudioCommandId } from './codeStudioCommands'
import type { Suggestion } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/ide/run/models'

/** Kind che non avviano il servizio: una configurazione così non è la "Run" di un'unità. */
const NOT_A_START = new Set(['test', 'build', 'vet', 'tidy', 'generate', 'install', 'docker-build', 'docker-compose'])
const NOT_A_START_ARGUMENT = /^(test|package|compile|install|clean|verify|build|check)$/

const sameDir = (left: string | undefined, right: string): boolean =>
  (normalizePath(left ?? '').replace(/^\.$/, '')).toLowerCase() === normalizePath(right).replace(/^\.$/, '').toLowerCase()

/** La configurazione salvata che avvia l'unità: la prima (ordine della barra Run) nella sua cartella. */
export function savedStartConfiguration(configs: GoIDERunConfiguration[], unitDir: string): GoIDERunConfiguration | null {
  return configs.find((config) => sameDir(config.workingDirectory, unitDir) && !NOT_A_START.has(config.kind)
    && !(config.kind === 'command' && (config.programArguments ?? []).length > 0 && (config.programArguments ?? []).every((argument) => NOT_A_START_ARGUMENT.test(argument)))) ?? null
}

/** La proposta che avvia l'unità: le proposte arrivano già in ordine di preferenza (framework prima dello script). */
export function startSuggestion(suggestions: Suggestion[], unitDir: string): Suggestion | null {
  return suggestions.find((item) => item.action === 'run' && sameDir(item.configuration.workingDirectory, unitDir)) ?? null
}

async function startConfigurationFor(sessionId: string, unitDir: string): Promise<GoIDERunConfiguration | null> {
  const store = useCodeStudioStore.getState()
  const saved = savedStartConfiguration(store.runConfigsBySession[sessionId] ?? [], unitDir)
  if (saved) return saved
  const suggestion = startSuggestion((await getRunSuggestions(sessionId)) ?? [], unitDir)
  if (!suggestion) return null
  const draft = { ...emptyRunConfiguration(sessionId), ...(suggestion.configuration as unknown as Partial<GoIDERunConfiguration>), sessionId }
  return store.saveRunConfiguration(cleanRunConfiguration(draft))
}

/**
 * Run/Debug di un'unità dal suo nodo nell'albero: usa la configurazione dell'unità o salva quella
 * rilevata (FastAPI, Spring Boot, main Go…), la rende attiva e passa dal comando normale, così
 * segreti, Live Preview e debugger per linguaggio restano quelli della barra Run.
 */
export async function startUnit(sessionId: string, unitDir: string, command: Extract<CodeStudioCommandId, 'run.run' | 'debug.debug'>, onCommand: (id: CodeStudioCommandId) => void): Promise<void> {
  try {
    const config = await startConfigurationFor(sessionId, unitDir)
    if (!config) {
      // L'IDE non lascia l'utente col messaggio: apre subito l'editor delle configurazioni.
      studioToast(`Nothing to start was detected in ${unitDir || 'the project root'}: add a configuration for it.`, 'info')
      onCommand('run.configure')
      return
    }
    useCodeStudioStore.getState().selectRunConfiguration(config.id)
    // ponytail: i comandi leggono la configurazione attiva dal render del pannello (stesso attesa di adomnia:go-debug-start).
    await new Promise((resolve) => setTimeout(resolve, 60))
    onCommand(command)
  } catch (reason) {
    studioToast(reason instanceof Error ? reason.message : String(reason), 'info')
  }
}

/** Come startUnit, ma da fuori del pannello (▶ accanto al badge): il comando passa dall'evento del pannello. */
export function runUnitFromTree(sessionId: string, unitDir: string): void {
  void startUnit(sessionId, unitDir, 'run.run', (id) => document.dispatchEvent(new CustomEvent('adomnia:code-studio-command', { detail: id })))
}

interface RunRef { id: string; sessionId: string; kind: string; status: string; command: string; workingDirectory: string }

/** Esecuzioni ancora vive avviate nella cartella dell'unità (percorso assoluto `root/unitDir`). */
export function runningUnitExecutions(executions: readonly RunRef[], sessionId: string, roots: readonly string[], unitDir: string): string[] {
  const targets = roots.filter(Boolean).map((root) => `${normalizePath(root)}/${normalizePath(unitDir)}`.toLowerCase())
  return executions
    .filter((execution) => execution.sessionId === sessionId && execution.status === 'running'
      && targets.includes(normalizePath(execution.workingDirectory).toLowerCase()))
    .map((execution) => execution.id)
}

/** ■ accanto al badge: ferma tutte le esecuzioni dell'unità. */
export function stopUnitRuns(runIds: readonly string[]): void {
  const { stopRun } = useCodeStudioStore.getState()
  for (const id of runIds) void stopRun(id)
}

/** docker-compose.yml, compose.yaml, docker-compose.dev.yml… */
export const isComposeFile = (name: string): boolean => /^(docker-)?compose([.-][^/\\]*)?\.ya?ml$/i.test(name)

/** `up` ancora attivi di un file Compose: il loro Stop esegue già `docker compose stop`. */
export function runningComposeUps(executions: readonly RunRef[], sessionId: string, file: string): string[] {
  const name = (file.split('/').pop() ?? file).toLowerCase()
  return executions
    .filter((execution) => execution.sessionId === sessionId && execution.kind === 'docker-compose' && execution.status === 'running'
      && / up(\s|$)/.test(execution.command) && execution.command.toLowerCase().includes(name))
    .map((execution) => execution.id)
}

/**
 * ▶ / ■ accanto a un file Compose. ▶ = `up` (log nella console Run). ■ ferma l'`up` attivo, che
 * ferma i container; senza un `up` di adOmnia (stack avviato da terminale) esegue `down`.
 */
export function runCompose(sessionId: string, file: string, action: 'up' | 'down'): void {
  const store = useCodeStudioStore.getState()
  if (action === 'up') { void store.startRun('docker-compose', { target: file, programArguments: ['up'] }); return }
  const ups = runningComposeUps(store.executions, sessionId, file)
  if (ups.length > 0) stopUnitRuns(ups)
  else void store.startRun('docker-compose', { target: file, programArguments: ['down', '--remove-orphans'] })
}
